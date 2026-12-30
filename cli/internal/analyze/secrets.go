package analyze

import (
	"fmt"
	"regexp"
	"strings"

	"github.com/elaous/cloudgear/cli/internal/analyze/tsfront"
)

// SecretBinding is a secret a function reads, or with Env empty and All false, one it only needs access to.
// A DNS token uses the same shape with only the reference fields.
type SecretBinding struct {
	Provider, Service, Region, KMSKey, Path string
	// Name is empty for a wildcard binding.
	Name string
	Env  string
	All  bool
}

type secretStore struct{ service, region, kmsKey string }

type secretPath struct {
	store  *secretStore
	prefix string
	all    bool
}

var secretSegment = regexp.MustCompile(`^[A-Za-z0-9_.-]+$`)

func parseSecretPath(text string) (prefix string, all bool, err error) {
	all = strings.HasSuffix(text, "/*")
	base := text
	if all {
		base = text[:len(text)-2]
	}
	prefix = strings.TrimRight(base, "/")
	var segments []string
	if parts := strings.Split(prefix, "/"); len(parts) > 1 {
		segments = parts[1:]
	}
	bad := !strings.HasPrefix(prefix, "/") || len(segments) == 0 || len(segments) > 14
	for _, s := range segments {
		if !secretSegment.MatchString(s) || strings.Trim(s, ".") == "" {
			bad = true
		}
	}
	if bad {
		return "", false, fmt.Errorf(`Invalid secret path "%s": expected "/segment/segment" using letters, digits, "_", "." and "-"`, text)
	}
	return prefix, all, nil
}

// SecretDecl is a SecretStore as written.
type SecretDecl struct {
	At, Provider, Service, Region, KMSKey string
}

// Each value is checked before the next is read; error order depends on it.
func (a *Analyzer) readSecretDecl(expr *tsfront.Node, at string) (*SecretDecl, error) {
	d := &SecretDecl{At: at}
	args := arguments(expr)
	var providerArg, optionsArg *tsfront.Node
	if len(args) > 0 {
		providerArg = args[0]
	}
	if len(args) > 1 {
		optionsArg = args[1]
	}
	var err error
	if d.Provider, err = stringLiteral(providerArg, at+": SecretStore provider"); err != nil {
		return nil, err
	}
	if err := d.checkProvider(); err != nil {
		return nil, err
	}
	service, ok, err := a.readStringOption(optionsArg, "service", at+": SecretStore options")
	if err != nil {
		return nil, err
	}
	d.Service = service
	if !ok {
		d.Service = "ssm"
	}
	if err := d.checkService(); err != nil {
		return nil, err
	}
	if d.Region, _, err = a.readRegion(optionsArg, at+": SecretStore", "aws"); err != nil {
		return nil, err
	}
	if d.KMSKey, _, err = a.readStringOption(optionsArg, "kmsKey", at+": SecretStore options"); err != nil {
		return nil, err
	}
	return d, nil
}

func (d *SecretDecl) checkProvider() error {
	if d.Provider != "aws" {
		return fmt.Errorf(`%s: SecretStore provider must be "aws"`, d.At)
	}
	return nil
}

func (d *SecretDecl) checkService() error {
	if d.Service != "ssm" && d.Service != "secretsmanager" {
		return fmt.Errorf(`%s: SecretStore service must be "ssm" or "secretsmanager"`, d.At)
	}
	return nil
}

// readSecretStores reads every `new SecretStore(...)`, which must be assigned to a variable.
func (a *Analyzer) readSecretStores(news []*tsfront.Node) error {
	a.secretStores = map[*tsfront.Node]*secretStore{}
	for _, expr := range news {
		if !isClassNew(a.P, expr, "@cloudgear/secrets", "SecretStore") {
			continue
		}
		at := a.where(expr)
		decl := expr.Parent
		if decl == nil || decl.Type != "variable_declarator" || decl.ChildByField("value") != expr {
			return fmt.Errorf("%s: assign new SecretStore(...) to a variable so its paths can be traced", at)
		}
		d, err := a.readSecretDecl(expr, at)
		if err != nil {
			return err
		}
		a.secretStores[decl] = &secretStore{service: d.Service, region: d.Region, kmsKey: d.KMSKey}
	}
	return nil
}

var variableKinds = map[string]bool{"const": true, "let": true, "var": true}

// initOf follows parentheses, `as`, `!` and constant variables to the expression a value comes from.
func (a *Analyzer) initOf(n *tsfront.Node, depth int) *tsfront.Node {
	if n == nil {
		return nil
	}
	switch n.Type {
	case "parenthesized_expression", "as_expression", "non_null_expression":
		if inner := n.Unwrap1(); inner != nil {
			return a.initOf(inner, depth)
		}
		return n
	case "identifier":
		if depth < 8 {
			if b := a.P.Reference(n); b != nil && variableKinds[b.Kind] && b.Init != nil {
				return a.initOf(b.Init, depth+1)
			}
		}
	}
	return n
}

// literalText is a string or substitution-free template argument, as the TypeScript's isStringLiteral sees it.
func literalText(n *tsfront.Node) (text string, isLiteral bool, err error) {
	if n == nil {
		return "", false, nil
	}
	if n.Type != "string" && !(n.Type == "template_string" && !n.HasChildOfType("template_substitution")) {
		return "", false, nil
	}
	v, ok := n.StringValue()
	if !ok {
		return "", true, unsupported("a secret name with escapes the port cannot read")
	}
	return v, true, nil
}

// isCall is a call with an argument list; a tagged template is a call_expression in the syntax tree only.
func isCall(n *tsfront.Node) bool {
	if n == nil || n.Type != "call_expression" {
		return false
	}
	args := n.ChildByField("arguments")
	return args != nil && args.Type == "arguments"
}

// secretString is stringLiteral for text the port may not be able to decode exactly: that is declined, not an error.
func secretString(n *tsfront.Node, what string) (string, error) {
	if n != nil && (n.Type == "string" || (n.Type == "template_string" && !n.HasChildOfType("template_substitution"))) {
		if _, ok := n.StringValue(); !ok {
			return "", unsupported("a secret path or name with escapes the port cannot read")
		}
	}
	return stringLiteral(n, what)
}

func (a *Analyzer) pathOf(n *tsfront.Node) (*secretPath, error) {
	e := a.initOf(n, 0)
	if !isCall(e) {
		return nil, nil
	}
	callee := e.ChildByField("function")
	if callee == nil || callee.Type != "member_expression" || callee.ChildByField("property").Text() != "path" {
		return nil, nil
	}
	owner := callee.ChildByField("object")
	if owner == nil || owner.Type != "identifier" {
		return nil, nil
	}
	b := a.P.Reference(owner)
	if b == nil || b.Decl == nil {
		return nil, nil
	}
	store := a.secretStores[b.Decl]
	if store == nil {
		return nil, nil
	}
	args := arguments(e)
	var first *tsfront.Node
	if len(args) > 0 {
		first = args[0]
	}
	if ref, ok := a.deferredSecretPath(first); ok {
		all := strings.HasSuffix(ref, "/*")
		return &secretPath{store: store, prefix: strings.TrimRight(strings.TrimSuffix(ref, "/*"), "/"), all: all}, nil
	}
	text, err := secretString(first, a.where(e)+": SecretStore path")
	if err != nil {
		return nil, err
	}
	prefix, all, err := parseSecretPath(text)
	if err != nil {
		return nil, fmt.Errorf("%s: %s", a.where(e), err.Error())
	}
	return &secretPath{store: store, prefix: prefix, all: all}, nil
}

type pathCall struct {
	path *secretPath
	arg  *tsfront.Node
}

func (a *Analyzer) callOnPath(n *tsfront.Node) (*pathCall, error) {
	e := a.initOf(n, 0)
	if !isCall(e) {
		return nil, nil
	}
	path, err := a.pathOf(e.ChildByField("function"))
	if err != nil || path == nil {
		return nil, err
	}
	var arg *tsfront.Node
	if args := arguments(e); len(args) > 0 {
		arg = args[0]
	}
	return &pathCall{path: path, arg: arg}, nil
}

func (p *secretPath) fields() SecretBinding {
	return SecretBinding{Provider: "aws", Service: p.store.service, Region: p.store.region, KMSKey: p.store.kmsKey, Path: p.prefix}
}

// refOf is `store.path("/p")("NAME")`: one secret by name.
func (a *Analyzer) refOf(n *tsfront.Node) (*SecretBinding, error) {
	found, err := a.callOnPath(n)
	if err != nil || found == nil {
		return nil, err
	}
	name, isLiteral, err := literalText(a.initOf(found.arg, 0))
	if err != nil || !isLiteral {
		return nil, err
	}
	ref := found.path.fields()
	ref.Name = name
	return &ref, nil
}

// noteSecretCall records `store.path("/p")("NAME")` read in code: access without filling env.
func (a *Analyzer) noteSecretCall(call *tsfront.Node, uses *[]SecretBinding) error {
	found, err := a.callOnPath(call)
	if err != nil || found == nil {
		return err
	}
	name, isLiteral, err := literalText(a.initOf(found.arg, 0))
	if err != nil || !isLiteral {
		return err
	}
	use := found.path.fields()
	use.Name = name
	*uses = append(*uses, use)
	return nil
}

// readsSecret says a member reads `.get` off a literal-named secret call.
func (a *Analyzer) readsSecret(member *tsfront.Node) bool {
	object, property := member.ChildByField("object"), member.ChildByField("property")
	if object == nil || property == nil || property.Text() != "get" || object.Type != "call_expression" {
		return false
	}
	path := object.ChildByField("function")
	if path == nil || path.Type != "identifier" || !a.isConst(path) {
		return false
	}
	ref, err := a.refOf(object)
	return err == nil && ref != nil
}

// isConst says an identifier names a binding that cannot be reassigned.
func (a *Analyzer) isConst(id *tsfront.Node) bool {
	b := a.P.Ultimate(a.P.Reference(id))
	return b != nil && b.Decl != nil && b.Decl.Type == "variable_declarator" &&
		b.Decl.Parent != nil && b.Decl.Parent.HasChildOfType("const")
}

// noteSecretRef records a variable whose initializer is a secret reference.
func (a *Analyzer) noteSecretRef(decl *tsfront.Node, uses *[]SecretBinding) error {
	if decl.Type != "variable_declarator" || !plainDeclarator(decl) {
		return nil
	}
	ref, err := a.refOf(decl.ChildByField("value"))
	if err != nil || ref == nil {
		return err
	}
	*uses = append(*uses, *ref)
	return nil
}

func (a *Analyzer) namesOf(arg *tsfront.Node, at string) ([][2]string, error) {
	e := a.initOf(arg, 0)
	switch {
	case e != nil && e.Type == "array":
		items, err := a.arrayItems(e, at+": secret name")
		if err != nil {
			return nil, err
		}
		out := make([][2]string, len(items))
		for i, item := range items {
			if item == nil {
				return nil, fmt.Errorf("%s: secret name must be a string literal, got: ", at)
			}
			name, err := secretString(item, at+": secret name")
			if err != nil {
				return nil, err
			}
			out[i] = [2]string{name, name}
		}
		return out, nil
	case e != nil && e.Type == "object":
		var out [][2]string
		for _, prop := range e.NamedChildren() {
			if prop.Type == "comment" {
				continue
			}
			if prop.Type == "spread_element" {
				return nil, fmt.Errorf("%s: spread in a secret map cannot be analyzed", at)
			}
			key, computed := propName(prop)
			if computed {
				return nil, fmt.Errorf("%s:%d: computed property keys cannot be analyzed", a.rel(prop.File.Path), prop.Line())
			}
			var value *tsfront.Node
			if prop.Type == "pair" {
				value = prop.ChildByField("value")
			}
			if key == "" {
				return nil, fmt.Errorf(`%s: secret map entries must be NAME: "secret-name"`, at)
			}
			name, err := secretString(value, fmt.Sprintf("%s: secret %s", at, key))
			if err != nil {
				return nil, err
			}
			out = append(out, [2]string{key, name})
		}
		return out, nil
	}
	got := "nothing"
	if arg != nil {
		got = arg.Text()
	}
	return nil, fmt.Errorf("%s: expected an array of names or a map of environment variable to secret name, got: %s", at, got)
}

// arrayItems lists the elements of an array literal; a hole is a nil entry, which the callers reject as a non-literal.
func (a *Analyzer) arrayItems(array *tsfront.Node, what string) ([]*tsfront.Node, error) {
	var items []*tsfront.Node
	expectElement := true
	for _, c := range array.Children {
		switch c.Type {
		case "[", "]", "comment":
			continue
		case ",":
			if expectElement {
				items = append(items, nil)
			}
			expectElement = true
			continue
		}
		expectElement = false
		items = append(items, c)
	}
	return items, nil
}

func (a *Analyzer) bindingsOf(n *tsfront.Node, at string) ([]SecretBinding, error) {
	e := a.initOf(n, 0)
	if e == nil {
		return nil, nil
	}
	if e.Type == "array" {
		items, err := a.arrayItems(e, at)
		if err != nil {
			return nil, err
		}
		var out []SecretBinding
		for _, item := range items {
			if item == nil {
				return nil, fmt.Errorf(`%s: env must be built from a SecretStore path, for example ss.path("/app")(["NAME"]); got: `, at)
			}
			part, err := a.bindingsOf(item, at)
			if err != nil {
				return nil, err
			}
			out = append(out, part...)
		}
		return out, nil
	}
	whole, err := a.pathOf(e)
	if err != nil {
		return nil, err
	}
	if whole != nil {
		if !whole.all {
			return nil, fmt.Errorf(`%s: env needs the names to read, %s(["NAME"]), or a path ending in /* for everything under it`, at, e.Text())
		}
		b := whole.fields()
		b.All = true
		return []SecretBinding{b}, nil
	}
	call, err := a.callOnPath(e)
	if err != nil {
		return nil, err
	}
	if call == nil {
		return nil, fmt.Errorf(`%s: env must be built from a SecretStore path, for example ss.path("/app")(["NAME"]); got: %s`, at, n.Text())
	}
	if _, isLiteral, err := literalText(a.initOf(call.arg, 0)); err != nil {
		return nil, err
	} else if isLiteral {
		return nil, fmt.Errorf(`%s: a single secret is read in code with env("NAME").get(); an env binding takes a list or a map`, at)
	}
	names, err := a.namesOf(call.arg, at)
	if err != nil {
		return nil, err
	}
	out := make([]SecretBinding, len(names))
	for i, pair := range names {
		b := call.path.fields()
		b.Env, b.Name = pair[0], pair[1]
		out[i] = b
	}
	return out, nil
}

// readEnvOption reads the router's `env` option.
func (a *Analyzer) readEnvOption(options *tsfront.Node, at string) ([]SecretBinding, error) {
	prop, err := a.namedProperty(options, "env")
	if err != nil || prop == nil {
		return nil, err
	}
	var value *tsfront.Node
	switch prop.Type {
	case "pair":
		value = prop.ChildByField("value")
	case "shorthand_property_identifier":
		if b := a.P.Reference(prop); b != nil && variableKinds[b.Kind] {
			value = b.Init
		}
	}
	if value == nil {
		return nil, nil
	}
	return a.bindingsOf(value, at)
}

// uniqueSecrets keeps the first position of each binding and the last one's fields.
func uniqueSecrets(items []SecretBinding) []SecretBinding {
	var out []SecretBinding
	index := map[string]int{}
	for _, item := range items {
		key := fmt.Sprintf("%q", []any{item.Service, item.Region, item.Path, item.Name, item.Env, item.All})
		if i, ok := index[key]; ok {
			out[i] = item
			continue
		}
		index[key] = len(out)
		out = append(out, item)
	}
	return out
}

// readSecretToken reads a DNS `token` option, which must be a secret reference.
func (a *Analyzer) readSecretToken(options *tsfront.Node, at string) (*SecretBinding, error) {
	if options == nil || options.Type != "object" {
		return nil, nil
	}
	for _, prop := range options.NamedChildren() {
		if prop.Type == "comment" || prop.Type == "spread_element" {
			continue
		}
		name, computed := propName(prop)
		if computed {
			return nil, fmt.Errorf("%s:%d: computed property keys cannot be analyzed", a.rel(prop.File.Path), prop.Line())
		}
		if name != "token" {
			continue
		}
		var value *tsfront.Node
		if prop.Type == "pair" {
			value = prop.ChildByField("value")
		}
		ref, err := a.refOf(value)
		if err != nil {
			return nil, err
		}
		if ref == nil {
			return nil, fmt.Errorf(`%s: the DNS token must be a secret, for example token: ss.path("/app")("GANDI_TOKEN"); a literal would be committed with the code`, at)
		}
		return ref, nil
	}
	return nil, nil
}

// plainDeclarator is a variable declared with a plain name; a destructured name's declaration is a binding element.
func plainDeclarator(decl *tsfront.Node) bool {
	name := decl.ChildByField("name")
	return name != nil && name.Type == "identifier"
}

// deferredSecretPath is a path built from env references; the replaced value is checked when a command loads it.
func (a *Analyzer) deferredSecretPath(n *tsfront.Node) (string, bool) {
	if n == nil {
		return "", false
	}
	r := a.resolve(n, map[*tsfront.Node]bool{})
	if !r.ok || r.unset != "" || !envReferenceSyntax.MatchString(r.value) {
		return "", false
	}
	return r.value, true
}
