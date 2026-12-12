package analyze

import (
	"fmt"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"unicode/utf16"

	"github.com/elaous/cloudgear/cli/internal/analyze/tsfront"
	"github.com/elaous/cloudgear/cli/internal/jsonx"
)

// Policy is an inline IAM policy: its name and its document as sorted compact JSON.
type Policy struct{ Name, Document string }

const maxPolicyChars = 10240

var policyName = regexp.MustCompile(`^[A-Za-z0-9_+=,.@-]{1,128}$`)

func assertPolicyName(name string) error {
	if !policyName.MatchString(name) {
		return fmt.Errorf(`Invalid policy name "%s": 1 to 128 letters, digits and + = , . @ _ -`, name)
	}
	if strings.HasPrefix(strings.ToLower(name), "cloudgear") {
		return fmt.Errorf(`Policy name "%s" is reserved: names starting with "cloudgear" belong to the policies cloudgear writes`, name)
	}
	return nil
}

func jsTruthy(v jsonx.Value, present bool) bool {
	if !present {
		return false
	}
	switch x := v.(type) {
	case jsonx.Null:
		return false
	case jsonx.Bool:
		return bool(x)
	case jsonx.String:
		return x != ""
	case jsonx.Number:
		return jsonx.FormatNumber(string(x)) != "0" && jsonx.FormatNumber(string(x)) != "NaN"
	}
	return true
}

func filled(v jsonx.Value, present bool) bool {
	if !present {
		return false
	}
	switch x := v.(type) {
	case jsonx.Array:
		return len(x) > 0
	case jsonx.Null:
		return false
	case jsonx.String:
		return x != ""
	}
	return true
}

func jsUnits(s string) int { return len(utf16.Encode([]rune(s))) }

func assertPolicyDocument(document jsonx.Value, name string) error {
	doc, ok := document.(jsonx.Object)
	if !ok {
		return fmt.Errorf("The document of %s must be an object", name)
	}
	if v, _ := doc.Get("Version"); v != jsonx.Value(jsonx.String("2012-10-17")) {
		return fmt.Errorf(`The document of %s needs Version "2012-10-17"`, name)
	}
	stmt, has := doc.Get("Statement")
	var statements []jsonx.Value
	if arr, isArr := stmt.(jsonx.Array); has && isArr {
		statements = arr
	} else if jsTruthy(stmt, has) {
		statements = []jsonx.Value{stmt}
	}
	if len(statements) == 0 {
		return fmt.Errorf("The document of %s needs at least one Statement", name)
	}
	sids := map[string]bool{}
	for index, statement := range statements {
		s, ok := statement.(jsonx.Object)
		if !ok {
			return fmt.Errorf("Statement %d of %s must be an object", index, name)
		}
		effect, _ := s.Get("Effect")
		if effect != jsonx.Value(jsonx.String("Allow")) && effect != jsonx.Value(jsonx.String("Deny")) {
			return fmt.Errorf(`Statement %d of %s needs Effect "Allow" or "Deny"`, index, name)
		}
		a, ha := s.Get("Action")
		na, hna := s.Get("NotAction")
		if !filled(a, ha) && !filled(na, hna) {
			return fmt.Errorf("Statement %d of %s needs an Action", index, name)
		}
		r, hr := s.Get("Resource")
		nr, hnr := s.Get("NotResource")
		if !filled(r, hr) && !filled(nr, hnr) {
			return fmt.Errorf("Statement %d of %s needs a Resource", index, name)
		}
		_, hp := s.Get("Principal")
		_, hnp := s.Get("NotPrincipal")
		if hp || hnp {
			return fmt.Errorf("Statement %d of %s has a Principal, which an identity policy cannot have", index, name)
		}
		if c, hc := s.Get("Condition"); hc {
			if _, isObj := c.(jsonx.Object); !isObj {
				return fmt.Errorf("Statement %d of %s: Condition must be an object of operators", index, name)
			}
		}
		if sid, hs := s.Get("Sid"); hs {
			str, isStr := sid.(jsonx.String)
			if !isStr || sids[string(str)] {
				return fmt.Errorf("Statement %d of %s: Sid %s is not a string, or is used twice", index, name, jsonx.MarshalCompact(sid))
			}
			sids[string(str)] = true
		}
	}
	if jsUnits(jsonx.MarshalCompact(document)) > maxPolicyChars {
		return fmt.Errorf("The document of %s is over IAM's %d characters", name, maxPolicyChars)
	}
	return nil
}

func bucketWildcard(arn string) bool {
	const prefix = "arn:aws:s3:::"
	if !strings.HasPrefix(arn, prefix) {
		return false
	}
	bucket, _, _ := strings.Cut(arn[len(prefix):], "/")
	return strings.ContainsAny(bucket, "*?")
}

// broadStatements is what a reader of a plan should look at twice.
func broadStatements(document jsonx.Object) []string {
	stmt, _ := document.Get("Statement")
	statements := []jsonx.Value{stmt}
	if arr, ok := stmt.(jsonx.Array); ok {
		statements = arr
	}
	many := func(v jsonx.Value) []jsonx.Value {
		if arr, ok := v.(jsonx.Array); ok {
			return arr
		}
		return []jsonx.Value{v}
	}
	includesStar := func(list []jsonx.Value) bool {
		for _, item := range list {
			if s, ok := item.(jsonx.String); ok && s == "*" {
				return true
			}
		}
		return false
	}
	var found []string
	for index, statement := range statements {
		s, ok := statement.(jsonx.Object)
		if !ok {
			continue
		}
		if effect, _ := s.Get("Effect"); effect != jsonx.Value(jsonx.String("Allow")) {
			continue
		}
		action, _ := s.Get("Action")
		if includesStar(many(action)) {
			found = append(found, fmt.Sprintf(`statement %d allows every action ("Action": "*")`, index))
		}
		resource, _ := s.Get("Resource")
		resources := many(resource)
		if includesStar(resources) {
			found = append(found, fmt.Sprintf(`statement %d applies to every resource ("Resource": "*")`, index))
		}
		for _, item := range resources {
			if str, ok := item.(jsonx.String); ok && str != "*" && bucketWildcard(string(str)) {
				found = append(found, fmt.Sprintf(`statement %d names a wildcard bucket in "%s"`, index, str))
			}
		}
	}
	return found
}

var surrogateEscape = regexp.MustCompile(`(?i)\\u[dD][89a-fA-F]`)

func finiteJSON(v jsonx.Value) bool {
	switch x := v.(type) {
	case jsonx.Number:
		f := jsonx.FormatNumber(string(x))
		return f != "Infinity" && f != "-Infinity"
	case jsonx.Array:
		for _, item := range x {
			if !finiteJSON(item) {
				return false
			}
		}
	case jsonx.Object:
		for _, m := range x {
			if !finiteJSON(m.Value) {
				return false
			}
		}
	}
	return true
}

func (a *Analyzer) literalToJSON(n *tsfront.Node, at string) (jsonx.Value, error) {
	switch n.Type {
	case "object":
		out := jsonx.Object{}
		for _, prop := range n.NamedChildren() {
			if prop.Type == "comment" {
				continue
			}
			if prop.Type != "pair" {
				return nil, fmt.Errorf("%s: a policy document cannot use spreads, shorthands or methods", at)
			}
			key, computed := propName(prop)
			if computed {
				return nil, fmt.Errorf("%s:%d: computed property keys cannot be analyzed", a.rel(prop.File.Path), prop.Line())
			}
			if key == "" {
				return nil, fmt.Errorf("%s: a policy document's keys must be plain names or strings", at)
			}
			value, err := a.literalToJSON(prop.ChildByField("value"), at)
			if err != nil {
				return nil, err
			}
			if key == "__proto__" {
				// Assigning to __proto__ sets the prototype and adds no key: a plain value is dropped, but an object,
				// an array or null become what the statement inherits, which the port does not model.
				switch value.(type) {
				case jsonx.String, jsonx.Number, jsonx.Bool:
					continue
				}
				return nil, unsupported("a policy document key named __proto__ that holds an object")
			}
			out = out.Set(key, value)
		}
		return out, nil
	case "array":
		items, err := a.arrayItems(n, at)
		if err != nil {
			return nil, err
		}
		out := jsonx.Array{}
		for _, item := range items {
			if item == nil {
				return nil, fmt.Errorf("%s: a policy document can only hold literals, got: ", at)
			}
			v, err := a.literalToJSON(item, at)
			if err != nil {
				return nil, err
			}
			out = append(out, v)
		}
		return out, nil
	case "string", "template_string":
		if n.Type == "template_string" && n.HasChildOfType("template_substitution") {
			break
		}
		v, ok := n.StringValue()
		if !ok {
			return nil, unsupported("a policy string with escapes the port cannot read")
		}
		return jsonx.String(v), nil
	case "number":
		f, ok := jsonx.LiteralValue(n.Text())
		if !ok || math.IsInf(f, 0) {
			return nil, unsupported("a policy number the port cannot print exactly")
		}
		return jsonx.Number(jsonx.FormatFloat(f)), nil
	case "unary_expression":
		if op := n.ChildByField("operator"); op != nil && op.Type == "-" {
			if arg := n.ChildByField("argument"); arg != nil && arg.Type == "number" {
				f, ok := jsonx.LiteralValue(arg.Text())
				if !ok || math.IsInf(f, 0) {
					return nil, unsupported("a policy number the port cannot print exactly")
				}
				return jsonx.Number(jsonx.FormatFloat(-f)), nil
			}
		}
	case "true":
		return jsonx.Bool(true), nil
	case "false":
		return jsonx.Bool(false), nil
	case "null":
		return jsonx.Null{}, nil
	case "parenthesized_expression", "as_expression", "satisfies_expression":
		if inner := n.Unwrap1(); inner != nil {
			return a.literalToJSON(inner, at)
		}
	}
	return nil, fmt.Errorf("%s: a policy document can only hold literals, got: %s", at, n.Text())
}

func (a *Analyzer) readPolicyDocument(n *tsfront.Node, at string) (jsonx.Value, error) {
	if n != nil && n.Type == "object" {
		return a.literalToJSON(n, at)
	}
	if n != nil && n.Type == "identifier" {
		if b := a.P.RawReference(n); b != nil && b.Kind == "import" && b.Import != nil && b.Import.Imported == "default" && b.Decl != nil && b.Decl.Type == "import_statement" && b.Node != nil && b.Node.Parent != nil && b.Node.Parent.Type == "import_clause" {
			spec := b.Import.Specifier
			if strings.HasSuffix(spec, ".json") && strings.HasPrefix(spec, ".") {
				file := filepath.Join(filepath.Dir(b.File.Path), spec)
				raw, err := os.ReadFile(file)
				if err != nil {
					return nil, unsupported("a policy JSON file that cannot be read")
				}
				if surrogateEscape.Match(raw) {
					return nil, unsupported("a policy JSON file with a surrogate escape")
				}
				v, err := jsonx.Parse(strings.TrimPrefix(string(raw), "\xef\xbb\xbf"))
				if err != nil || !finiteJSON(v) {
					return nil, unsupported("a policy JSON file the port cannot parse like JavaScript")
				}
				return v, nil
			}
		}
	}
	return nil, fmt.Errorf(`%s: a policy document must be an object literal or a default import of a .json file (import document from "./policies/x.json")`, at)
}

// PolicyDecl is a Policy declaration as written. Document is nil when none was given.
type PolicyDecl struct {
	At, Provider, Name string
	Document           jsonx.Value
}

func (d *PolicyDecl) wrap(err error) error {
	if _, ok := err.(*Unsupported); ok {
		return err
	}
	if strings.HasPrefix(err.Error(), d.At) {
		return err
	}
	return fmt.Errorf("%s: %s", d.At, err.Error())
}

// validate checks the policy against those declared before it, and adds its warnings to the model.
func (d *PolicyDecl) validate(model *Model, names map[string]string) (*Policy, error) {
	if d.Provider != "aws" {
		return nil, fmt.Errorf(`%s: Policy provider must be "aws"`, d.At)
	}
	if d.Name == "" {
		return nil, fmt.Errorf("%s: a Policy needs a name", d.At)
	}
	if d.Document == nil {
		return nil, fmt.Errorf("%s: a Policy needs a document", d.At)
	}
	if err := assertPolicyName(d.Name); err != nil {
		return nil, d.wrap(err)
	}
	if err := assertPolicyDocument(d.Document, d.Name); err != nil {
		return nil, d.wrap(err)
	}
	if earlier, ok := names[d.Name]; ok {
		return nil, d.wrap(fmt.Errorf(`a policy named "%s" is also declared at %s`, d.Name, earlier))
	}
	names[d.Name] = d.At
	for _, finding := range broadStatements(d.Document.(jsonx.Object)) {
		model.Warnings = append(model.Warnings, fmt.Sprintf(`%s: policy "%s": %s`, d.At, d.Name, finding))
	}
	return &Policy{Name: d.Name, Document: jsonx.MarshalCompact(jsonx.SortKeys(d.Document))}, nil
}

// readPolicyDecl reads one `new Policy(...)`, which must be assigned to a variable so it can be attached.
func (a *Analyzer) readPolicyDecl(expr *tsfront.Node) (*PolicyDecl, error) {
	at := a.where(expr)
	decl := expr.Parent
	if decl == nil || decl.Type != "variable_declarator" || decl.ChildByField("value") != expr {
		return nil, fmt.Errorf("%s: assign new Policy(...) to a variable so it can be attached", at)
	}
	args := arguments(expr)
	var providerArg, optionsArg *tsfront.Node
	if len(args) > 0 {
		providerArg = args[0]
	}
	if len(args) > 1 {
		optionsArg = args[1]
	}
	provider, err := stringLiteral(providerArg, at+": Policy provider")
	if err != nil {
		return nil, err
	}
	d := &PolicyDecl{At: at, Provider: provider}
	if optionsArg == nil || optionsArg.Type != "object" {
		return nil, fmt.Errorf("%s: Policy options must be an object literal with a name and a document", at)
	}
	if d.Name, _, err = a.readStringOption(optionsArg, "name", at+": Policy options"); err != nil {
		return nil, err
	}
	documentProp, err := a.namedProperty(optionsArg, "document")
	if err != nil {
		return nil, err
	}
	if documentProp == nil {
		return d, nil
	}
	var documentNode *tsfront.Node
	switch documentProp.Type {
	case "pair":
		documentNode = documentProp.ChildByField("value")
	case "shorthand_property_identifier":
		documentNode = documentProp
	}
	if d.Document, err = a.readPolicyDocument(documentNode, at); err != nil {
		return nil, d.wrap(err)
	}
	return d, nil
}

// readPolicyDecls reads every `new Policy(...)`.
func (a *Analyzer) readPolicyDecls(model *Model, news []*tsfront.Node) error {
	a.policies = map[*tsfront.Node]*Policy{}
	names := map[string]string{}
	for _, expr := range news {
		if !isClassNew(a.P, expr, "@cloudgear/iam", "Policy") {
			continue
		}
		d, err := a.readPolicyDecl(expr)
		if err != nil {
			return err
		}
		policy, err := d.validate(model, names)
		if err != nil {
			return err
		}
		a.policies[expr.Parent] = policy
	}
	return nil
}

func uniquePolicies(items []Policy) []Policy {
	var out []Policy
	index := map[string]int{}
	for _, p := range items {
		if i, ok := index[p.Name]; ok {
			out[i] = p
			continue
		}
		index[p.Name] = len(out)
		out = append(out, p)
	}
	return out
}

// readPolicyOption reads a `policies` option: Policy variables.
func (a *Analyzer) readPolicyOption(options *tsfront.Node, at string) ([]Policy, error) {
	prop, err := a.namedProperty(options, "policies")
	if err != nil || prop == nil {
		return nil, err
	}
	var value *tsfront.Node
	switch prop.Type {
	case "pair":
		value = prop.ChildByField("value")
	case "shorthand_property_identifier":
		// The checker's symbol for a shorthand's name is the property, not the variable: never a Policy.
		value = nil
	}
	items := []*tsfront.Node{value}
	if value != nil && value.Type == "array" {
		var err error
		if items, err = a.arrayItems(value, at); err != nil {
			return nil, err
		}
	}
	var out []Policy
	for _, item := range items {
		var model *Policy
		if item != nil && (item.Type == "identifier" || item.Type == "shorthand_property_identifier") {
			if b := a.P.Reference(item); b != nil && b.Decl != nil {
				model = a.policies[b.Decl]
			}
		}
		if model == nil {
			got := "nothing"
			if item != nil {
				got = item.Text()
			} else if prop.Type == "shorthand_property_identifier" {
				got = prop.Text()
			} else if value != nil && value.Type == "array" {
				got = ""
			}
			return nil, fmt.Errorf("%s: policies must be Policy variables declared in your project, got: %s", at, got)
		}
		out = append(out, *model)
	}
	return out, nil
}

// decoratedMethod is the method a decorator in a class body applies to: the next member after its decorators.
func decoratedMethod(dec *tsfront.Node) *tsfront.Node {
	if dec.Parent == nil || dec.Parent.Type != "class_body" {
		return nil
	}
	siblings := dec.Parent.Children
	for i, c := range siblings {
		if c != dec {
			continue
		}
		for _, next := range siblings[i+1:] {
			switch next.Type {
			case "decorator", "comment":
				continue
			case "method_definition":
				return next
			}
			return nil
		}
	}
	return nil
}

// methodDecorators are the decorators written directly before a method.
func methodDecorators(method *tsfront.Node) []*tsfront.Node {
	if method.Parent == nil || method.Parent.Type != "class_body" {
		return nil
	}
	var out []*tsfront.Node
	for _, c := range method.Parent.Children {
		switch {
		case c == method:
			return out
		case c.Type == "decorator":
			out = append(out, c)
		case c.Type == "comment":
		default:
			out = nil
		}
	}
	return nil
}

// whereDecl is a declaration's location: a decorated method starts at its first decorator.
func (a *Analyzer) whereDecl(n *tsfront.Node) string {
	if n.Type == "method_definition" {
		if decorators := methodDecorators(n); len(decorators) > 0 {
			return a.where(decorators[0])
		}
	}
	return a.where(n)
}

func (a *Analyzer) isPolicyDecorator(dec *tsfront.Node) bool {
	var call *tsfront.Node
	for _, c := range dec.Children {
		if c.Type == "call_expression" {
			call = c
		}
	}
	if !isCall(call) {
		return false
	}
	callee := call.ChildByField("function")
	if callee == nil || callee.Type != "identifier" {
		return false
	}
	id := a.P.RefIdentity(callee)
	return id != nil && id.Package == "@cloudgear/blob" && id.Name == "policy" && id.Kind == "FunctionDeclaration"
}

type storePolicy struct {
	key, resource, path string
	accesses            []string
}

var permissionAccess = map[string]string{"Get": "read", "Put": "write", "Delete": "delete", "List": "list"}

func permissionName(access string) string {
	for _, name := range []string{"Get", "Put", "Delete", "List"} {
		if permissionAccess[name] == access {
			return "permissions." + name
		}
	}
	return "permissions."
}

func contains2(list []string, item string) bool {
	for _, x := range list {
		if x == item {
			return true
		}
	}
	return false
}

func hasPolicyKey(policies []storePolicy, key string) bool {
	for _, p := range policies {
		if p.key == key {
			return true
		}
	}
	return false
}

func (a *Analyzer) readPermission(element *tsfront.Node, at string) (string, error) {
	if element != nil && element.Type == "member_expression" {
		root := element.ChildByField("object")
		name := element.ChildByField("property").Text()
		if objectPrototypeMembers[name] {
			return "", unsupported("a permission named like an Object.prototype member")
		}
		if access, ok := permissionAccess[name]; ok && root != nil && root.Type == "identifier" {
			if id := a.P.BindingIdentity(a.P.Reference(root)); id != nil && id.Package == "@cloudgear/blob" {
				return access, nil
			}
		}
	} else if element != nil && element.Type == "string" {
		v, ok := element.StringValue()
		if !ok {
			return "", unsupported("a permission string with escapes")
		}
		if contains2(allAccess, v) {
			return v, nil
		}
	}
	got := ""
	if element != nil {
		got = element.Text()
	}
	return "", fmt.Errorf("%s: @policy permissions must be permissions.Get/Put/Delete/List from @cloudgear/blob, got: %s", at, got)
}

// readStorePolicies reads the @policy decorators of a method: the accesses it declares on each store.
func (a *Analyzer) readStorePolicies(fnNode *tsfront.Node, fnName string) ([]storePolicy, error) {
	if fnNode.Type != "method_definition" {
		return nil, nil
	}
	var result []storePolicy
	for _, dec := range methodDecorators(fnNode) {
		if !a.isPolicyDecorator(dec) {
			continue
		}
		var call *tsfront.Node
		for _, c := range dec.Children {
			if c.Type == "call_expression" {
				call = c
			}
		}
		at := a.where(dec)
		args := arguments(call)
		var storeArg, optionsArg *tsfront.Node
		if len(args) > 0 {
			storeArg = args[0]
		}
		if len(args) > 1 {
			optionsArg = args[1]
		}
		var store *Store
		if storeArg != nil && storeArg.Type == "identifier" {
			if b := a.P.Reference(storeArg); b != nil && b.Decl != nil {
				store = a.stores[b.Decl]
			}
		}
		if store == nil {
			return nil, fmt.Errorf("%s: @policy needs a BlobStore variable declared in your project as its first argument", at)
		}
		var array *tsfront.Node
		if optionsArg != nil && optionsArg.Type == "object" {
			for _, p := range optionsArg.NamedChildren() {
				if p.Type == "comment" || p.Type == "spread_element" {
					continue
				}
				key, computed := propName(p)
				if computed {
					return nil, fmt.Errorf("%s:%d: computed property keys cannot be analyzed", a.rel(p.File.Path), p.Line())
				}
				if key == "permissions" {
					if p.Type == "pair" {
						array = p.ChildByField("value")
					}
					break
				}
			}
		}
		if array == nil || array.Type != "array" {
			return nil, fmt.Errorf("%s: @policy needs { permissions: [...] } as an array literal", at)
		}
		items, err := a.arrayItems(array, at)
		if err != nil {
			return nil, err
		}
		var accesses []string
		for _, item := range items {
			access, err := a.readPermission(item, at)
			if err != nil {
				return nil, err
			}
			accesses = addUnique(accesses, access)
		}
		if len(accesses) == 0 {
			return nil, fmt.Errorf(`%s: @policy for "%s" lists no permissions`, at, fnName)
		}
		key := store.Resource.Name + "\x00" + store.Path
		merged := false
		for i := range result {
			if result[i].key == key {
				result[i].accesses = addUnique(result[i].accesses, accesses...)
				merged = true
			}
		}
		if !merged {
			result = append(result, storePolicy{key: key, resource: store.Resource.Name, path: store.Path, accesses: accesses})
		}
	}
	return result, nil
}

var objectPrototypeMembers = map[string]bool{
	"constructor": true, "hasOwnProperty": true, "isPrototypeOf": true, "propertyIsEnumerable": true, "toLocaleString": true,
	"toString": true, "valueOf": true, "__proto__": true, "__defineGetter__": true, "__defineSetter__": true,
	"__lookupGetter__": true, "__lookupSetter__": true,
}
