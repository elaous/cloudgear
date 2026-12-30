package analyze

import (
	"fmt"
	"regexp"
	"sort"
	"strings"

	"github.com/elaous/cloudgear/cli/internal/analyze/callgraph"
	"github.com/elaous/cloudgear/cli/internal/analyze/tsfront"
	"github.com/elaous/cloudgear/cli/internal/jsonx"
)

// Resource is a declared BlobStore.
type Resource struct {
	Name      string
	Provider  string
	Region    string
	HasRegion bool
	// Options keep their source order; the config sorts them.
	Options []Option
	// SiteDir is the absolute directory a web site uploads from; empty for a plain store.
	SiteDir string
	Dry     bool
	File    string
	Line    int
}

type Option struct{ Key, Value string }

// Store is a store variable with the path its options give.
type Store struct {
	Resource *Resource
	Path     string
}

// Use is what a function does to a store: the accesses it needs, in the order the analyzer first saw them.
type Use struct {
	Resource string
	Path     string
	Accesses []string
}

var plainInteger = regexp.MustCompile(`^(0|[1-9][0-9]{0,14})$`)

var (
	blobURI   = regexp.MustCompile(`^([a-z0-9]*)://([^/]+)$`)
	s3Bucket  = regexp.MustCompile(`^[a-z0-9][a-z0-9.-]{1,61}[a-z0-9]$`)
	directive = regexp.MustCompile(`^cloudgear:\s*(.+)$`)
	awsRegion = regexp.MustCompile(`^[a-z]{2,5}(-[a-z]+)+-\d$`)
	gcpRegion = regexp.MustCompile(`^[a-z]+-[a-z]+[0-9]+$`)
	optionKey = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_.]*$`)
	// commentEnds strips the comment markers around a directive.
	commentEnds = regexp.MustCompile(`^/[/*]\s*|\s*\*/$`)
)

var uriSchemes = map[string]string{"aws": "s3", "gcp": "gs", "azure": "az"}

// blobOperations is BLOB_STORE_OPERATIONS: the accesses each method of a store needs.
var blobOperations = map[string][]string{
	"get": {"read"}, "getText": {"read"}, "getJson": {"read"}, "exists": {"read", "list"},
	"put": {"write"}, "delete": {"delete"}, "list": {"list"},
}

// BlobAccesses is the accesses a store method needs; nil for an unknown method.
func BlobAccesses(operation string) []string { return blobOperations[operation] }

// allAccess is every access, in the order the operations first list them.
var allAccess = []string{"read", "list", "write", "delete"}

func parseBlobURI(provider, uri string) (string, error) {
	m := blobURI.FindStringSubmatch(uri)
	scheme := "undefined"
	if s, ok := uriSchemes[provider]; ok {
		scheme = s
	}
	if m == nil {
		return "", fmt.Errorf(`Invalid blob URI "%s", expected "://name" or "%s://name"`, uri, scheme)
	}
	if m[1] != "" && (scheme == "undefined" || m[1] != scheme) {
		return "", fmt.Errorf(`Blob URI "%s" uses scheme "%s", provider "%s" expects "%s"`, uri, m[1], provider, scheme)
	}
	if provider == "aws" && !s3Bucket.MatchString(envReferenceSyntax.ReplaceAllString(m[2], "xxx")) {
		return "", fmt.Errorf(`Invalid S3 bucket name "%s": use 3-63 lowercase letters, digits, dots and hyphens`, m[2])
	}
	return m[2], nil
}

func normalizeBlobPath(path string) (string, error) {
	start := 0
	for start < len(path) && path[start] == '/' {
		start++
	}
	end := len(path)
	for end > start && path[end-1] == '/' {
		end--
	}
	trimmed := path[start:end]
	if trimmed == "" {
		return "", nil
	}
	for _, seg := range strings.Split(trimmed, "/") {
		if seg == "" || seg == "." || seg == ".." {
			return "", fmt.Errorf(`Invalid blob path "%s": empty, "." and ".." segments are not allowed`, path)
		}
	}
	if strings.ContainsAny(trimmed, "*?$") {
		return "", fmt.Errorf(`Invalid blob path "%s": "*", "?" and "$" are not allowed`, path)
	}
	return trimmed + "/", nil
}

// findOption returns the member of an object literal with a name, failing on spreads.
func (a *Analyzer) findOption(options *tsfront.Node, name, at string, skipSpread bool) (*tsfront.Node, error) {
	for _, prop := range options.NamedChildren() {
		if prop.Type == "comment" {
			continue
		}
		if prop.Type == "spread_element" {
			if skipSpread {
				continue
			}
			return nil, fmt.Errorf("%s: spread cannot be analyzed", at)
		}
		key, computed := propName(prop)
		if computed {
			return nil, fmt.Errorf("%s:%d: computed property keys cannot be analyzed", a.rel(prop.File.Path), prop.Line())
		}
		if key == name {
			return prop, nil
		}
	}
	return nil, nil
}

// readStringOption reads options.name as a config string; ok is false when it is absent.
func (a *Analyzer) readStringOption(options *tsfront.Node, name, at string) (value string, ok bool, err error) {
	if options == nil {
		return "", false, nil
	}
	if options.Type != "object" {
		return "", false, fmt.Errorf("%s must be an object literal", at)
	}
	prop, err := a.findOption(options, name, at, false)
	if err != nil || prop == nil {
		return "", false, err
	}
	var node *tsfront.Node
	switch prop.Type {
	case "pair":
		node = prop.ChildByField("value")
	case "shorthand_property_identifier":
		node = prop
	}
	if node == nil {
		return "", false, fmt.Errorf("%s: %s must be a string literal", at, name)
	}
	read := a.ConfigString
	if name == "region" || name == "zone" || name == "domain" {
		read = a.ConfigStringRef
	}
	v, err := read(node, at+": "+name)
	return v, err == nil, err
}

func (a *Analyzer) readRegion(options *tsfront.Node, at, provider string) (string, bool, error) {
	region, ok, err := a.readStringOption(options, "region", at+" options")
	if err != nil || !ok {
		return "", false, err
	}
	if envReferenceSyntax.MatchString(region) {
		return region, true, nil
	}
	if provider == "gcp" {
		if !gcpRegion.MatchString(region) {
			return "", false, fmt.Errorf(`%s: "%s" is not a GCP region such as "us-central1"`, at, region)
		}
	} else if !awsRegion.MatchString(region) {
		return "", false, fmt.Errorf(`%s: "%s" is not an AWS region such as "eu-west-1"`, at, region)
	}
	return region, true, nil
}

func (a *Analyzer) readStorePath(options *tsfront.Node, at string) (string, error) {
	if options == nil {
		return "", nil
	}
	if options.Type != "object" {
		return "", fmt.Errorf("%s: BlobStore options must be an object literal", at)
	}
	for _, prop := range options.NamedChildren() {
		if prop.Type == "comment" {
			continue
		}
		if prop.Type == "spread_element" {
			return "", fmt.Errorf("%s: spread in BlobStore options cannot be analyzed", at)
		}
		key, computed := propName(prop)
		if computed {
			return "", fmt.Errorf("%s:%d: computed property keys cannot be analyzed", a.rel(prop.File.Path), prop.Line())
		}
		if prop.Type == "shorthand_property_identifier" && key == "path" {
			return "", fmt.Errorf("%s: BlobStore path must be a string literal", at)
		}
		if prop.Type == "pair" && key == "path" {
			raw, err := a.ConfigString(prop.ChildByField("value"), at+": BlobStore path")
			if err == nil {
				var norm string
				if norm, err = normalizeBlobPath(raw); err == nil {
					return norm, nil
				}
			}
			return "", fmt.Errorf("%s: %s", at, err.Error())
		}
	}
	return "", nil
}

// readOptionsMap reads options.name as an object of string, number and boolean literals.
func (a *Analyzer) readOptionsMap(options *tsfront.Node, name, at string) ([]Option, error) {
	if options == nil || options.Type != "object" {
		return nil, nil
	}
	prop, err := a.findOption(options, name, at, true)
	if err != nil || prop == nil {
		return nil, err
	}
	var m *tsfront.Node
	if prop.Type == "pair" {
		m = prop.ChildByField("value")
	}
	if m == nil || m.Type != "object" {
		return nil, fmt.Errorf("%s: %s must be an object literal", at, name)
	}
	var out []Option
	for _, entry := range m.NamedChildren() {
		if entry.Type == "comment" {
			continue
		}
		if entry.Type == "spread_element" {
			return nil, fmt.Errorf("%s: spread in %s cannot be analyzed", at, name)
		}
		key, computed := propName(entry)
		if computed {
			return nil, fmt.Errorf("%s:%d: computed property keys cannot be analyzed", a.rel(entry.File.Path), entry.Line())
		}
		var value *tsfront.Node
		if entry.Type == "pair" {
			value = entry.ChildByField("value")
		}
		if key == "" || value == nil {
			return nil, fmt.Errorf("%s: %s entries must be key: literal", at, name)
		}
		if !optionKey.MatchString(key) {
			return nil, fmt.Errorf(`%s: %s key "%s" must start with a letter and use letters, digits, "_" and "."`, at, name, key)
		}
		var text string
		if v, ok := value.StringValue(); ok {
			text = v
		} else if value.Type == "string" || (value.Type == "template_string" && !value.HasChildOfType("template_substitution")) {
			return nil, unsupported("an option string with escapes the port cannot read")
		} else if value.Type == "number" {
			printed, ok := jsonx.NumberLiteral(value.Text())
			if !ok {
				return nil, unsupported("an option number the port cannot print exactly")
			}
			text = printed
		} else if value.Type == "true" || value.Type == "false" {
			text = value.Text()
		} else {
			return nil, fmt.Errorf("%s: %s.%s must be a string, number or boolean literal, got: %s", at, name, key, value.Text())
		}
		replaced := false
		for i := range out {
			if out[i].Key == key {
				out[i].Value, replaced = text, true
			}
		}
		if !replaced {
			out = append(out, Option{key, text})
		}
	}
	return out, nil
}

// readDirectives reads `// cloudgear: dry` comments before or after a variable statement.
func (a *Analyzer) readDirectives(decl *tsfront.Node, at string) (map[string]bool, error) {
	stmt := decl
	for stmt.Parent != nil && stmt.Parent.Type != "program" && stmt.Parent.Type != "statement_block" {
		stmt = stmt.Parent
	}
	var comments []*tsfront.Node
	if p := stmt.Parent; p != nil {
		for i, c := range p.Children {
			if c != stmt {
				continue
			}
			j := i - 1
			for ; j >= 0 && p.Children[j].Type == "comment"; j-- {
				comments = append([]*tsfront.Node{p.Children[j]}, comments...)
			}
			// A comment on the line where the previous statement ends belongs to that statement.
			if j >= 0 {
				prevEnd := p.Children[j].Line() + strings.Count(p.Children[j].Text(), "\n")
				for len(comments) > 0 && comments[0].Line() == prevEnd {
					comments = comments[1:]
				}
			}
			endLine := stmt.Line() + strings.Count(stmt.Text(), "\n")
			for j := i + 1; j < len(p.Children) && p.Children[j].Type == "comment" && p.Children[j].Line() == endLine; j++ {
				comments = append(comments, p.Children[j])
			}
		}
	}
	found := map[string]bool{}
	for _, c := range comments {
		text := commentEnds.ReplaceAllString(c.Text(), "")
		m := directive.FindStringSubmatch(text)
		if m == nil {
			continue
		}
		for _, token := range regexp.MustCompile(`[\s,]+`).Split(m[1], -1) {
			if token == "" {
				continue
			}
			if token != "dry" {
				return nil, fmt.Errorf(`%s: unknown cloudgear directive "%s"`, at, token)
			}
			found[token] = true
		}
	}
	return found, nil
}

// BlobDecl is a BlobStore as written, before it is validated.
type BlobDecl struct {
	At, URI, StorePath, Provider, Region string
	HasRegion, IsSite, HasDir            bool
	Options, SiteOptions                 []Option
	Site                                 *WebSiteDecl
	SiteDir                              string
	Directives                           map[string]bool
}

func (a *Analyzer) readBlobArgs(expr *tsfront.Node, at string, isSite bool) (*BlobDecl, error) {
	d := &BlobDecl{At: at, IsSite: isSite}
	args := arguments(expr)
	var providerArg, uriArg, optionsArg *tsfront.Node
	if len(args) > 0 {
		providerArg = args[0]
	}
	if len(args) > 1 {
		uriArg = args[1]
	}
	if len(args) > 2 {
		optionsArg = args[2]
	}
	var err error
	if d.Provider, err = stringLiteral(providerArg, at+": BlobStore provider"); err != nil {
		return nil, err
	}
	if d.URI, err = a.ConfigStringRef(uriArg, at+": BlobStore URI"); err != nil {
		return nil, err
	}
	if d.StorePath, err = a.readStorePath(optionsArg, at); err != nil {
		return nil, err
	}
	if d.Region, d.HasRegion, err = a.readRegion(optionsArg, at+": BlobStore", "aws"); err != nil {
		return nil, err
	}
	if d.Options, err = a.readOptionsMap(optionsArg, "options", at+": BlobStore"); err != nil {
		return nil, err
	}
	if isSite {
		if d.Site, err = a.readWebSiteDecl(optionsArg, d.Provider, at, expr.File.Path); err != nil {
			return nil, err
		}
	}
	return d, nil
}

func (d *BlobDecl) mergeSiteOptions(build func(command, dir string) error) error {
	if !d.IsSite {
		return nil
	}
	var err error
	if d.SiteOptions, d.SiteDir, d.HasDir, err = d.Site.validate(build); err != nil {
		return err
	}
	for _, o := range d.SiteOptions {
		if _, ok := lookup(d.Options, o.Key); ok {
			return fmt.Errorf("%s: options.%s is set by the web site settings; remove it from options", d.At, o.Key)
		}
	}
	d.Options = append(append([]Option{}, d.Options...), d.SiteOptions...)
	if !d.HasDir {
		d.SiteDir = ""
	}
	return nil
}

func (d *BlobDecl) validate() (name string, err error) {
	return parseBlobURI(d.Provider, d.URI)
}

// readBlobStores finds every `new BlobStore(...)`, in project order.
func (a *Analyzer) readBlobStores(model *Model, news []*tsfront.Node) error {
	for _, expr := range news {
		id := a.P.NewIdentity(expr)
		if id == nil || id.Package != "@cloudgear/blob" || (id.Name != "BlobStore" && id.Name != "BlobStoreWebSite") || id.Kind != "ClassDeclaration" {
			continue
		}
		at := a.where(expr)
		d, err := a.readBlobArgs(expr, at, id.Name == "BlobStoreWebSite")
		if err != nil {
			return err
		}
		if err := d.mergeSiteOptions(a.Build); err != nil {
			return err
		}
		decl := expr.Parent
		if decl == nil || decl.Type != "variable_declarator" || decl.ChildByField("value") != expr {
			return fmt.Errorf("%s: assign new BlobStore(...) to a variable so its usage can be traced", at)
		}
		if d.Directives, err = a.readDirectives(decl, at); err != nil {
			return err
		}
		name, err := d.validate()
		if err != nil {
			return err
		}
		resource := &Resource{Name: name, Provider: d.Provider, Region: d.Region, HasRegion: d.HasRegion, Options: d.Options, Dry: d.Directives["dry"], File: a.rel(expr.File.Path), Line: expr.Line(), SiteDir: d.SiteDir}
		if resource, err = model.addResource(at, resource); err != nil {
			return err
		}
		a.stores[decl] = &Store{Resource: resource, Path: d.StorePath}
	}
	return nil
}

// addResource adds a declared store, or returns the one with the same name when the declarations agree.
func (m *Model) addResource(at string, resource *Resource) (*Resource, error) {
	for _, existing := range m.Resources {
		if existing.Name == resource.Name {
			if existing.Dry != resource.Dry || existing.Provider != resource.Provider || existing.Region != resource.Region || existing.HasRegion != resource.HasRegion || existing.SiteDir != resource.SiteDir || !sameOptions(existing.Options, resource.Options) {
				return nil, fmt.Errorf(`%s: BlobStore "%s" is also declared at %s:%d with a different provider, region, options or directives`, at, resource.Name, existing.File, existing.Line)
			}
			return existing, nil
		}
	}
	m.Resources = append(m.Resources, resource)
	return resource, nil
}

func contains(list []*Resource, r *Resource) bool {
	for _, x := range list {
		if x == r {
			return true
		}
	}
	return false
}

func sameOptions(a, b []Option) bool {
	key := func(o []Option) string {
		c := append([]Option{}, o...)
		sort.Slice(c, func(i, j int) bool { return c[i].Key < c[j].Key })
		parts := make([]string, len(c))
		for i, e := range c {
			parts[i] = e.Key + "\x00" + e.Value
		}
		return strings.Join(parts, "\x01")
	}
	return key(a) == key(b)
}

type tally struct {
	store     *Store
	ops       []string
	grants    []string
	widenedAt *tsfront.Node
}

func addUnique(list []string, items ...string) []string {
	for _, it := range items {
		found := false
		for _, x := range list {
			if x == it {
				found = true
			}
		}
		if !found {
			list = append(list, it)
		}
	}
	return list
}

type tallies struct {
	order   []string
	by      map[string]*tally
	secrets []SecretBinding
	// publishes are the buses published to, in first-use order; warnings are what tracing the code noticed.
	publishes []string
	caches    []string
	// mails are the domains of the Mailers the code refers to.
	mails    []string
	tables   []string
	warnings []string
	notices  []string
	calls    callgraph.Graph
	// deepSeen are the nodes already traced while deep is set; a node traced before only normally is walked again.
	deepSeen map[*tsfront.Node]bool
}

func (t *tallies) tallyOf(store *Store) *tally {
	key := store.Resource.Name + "\x00" + store.Path
	tl := t.by[key]
	if tl == nil {
		tl = &tally{store: store}
		t.by[key] = tl
		t.order = append(t.order, key)
	}
	return tl
}

// collectUsage walks a function's code and the project code it reaches, recording what it does to each store.
func (a *Analyzer) collectUsage(root *tsfront.Node, t *tallies, visited map[*tsfront.Node]bool) error {
	visited[root] = true
	var firstErr error
	record := func(at *tsfront.Node, site callgraph.Site) {
		scope := scopeOf(at, root)
		t.calls.Site(scope, site, inLoop(at, scope))
	}
	trace := func(target, from *tsfront.Node, callable bool) {
		if callable {
			scope := scopeOf(from, root)
			t.calls.Edge(scope, target, inLoop(from, scope))
		}
		if firstErr != nil {
			return
		}
		again := false
		if a.deep > 0 {
			if t.deepSeen == nil {
				t.deepSeen = map[*tsfront.Node]bool{}
			}
			again = !t.deepSeen[target]
			t.deepSeen[target] = true
		}
		if !visited[target] || again {
			if err := a.collectUsage(target, t, visited); err != nil {
				firstErr = err
			}
		}
	}
	traceClasses := func(chain, code []*tsfront.Node, n *tsfront.Node) {
		for _, c := range code {
			trace(c, n, false)
		}
		for _, c := range chain {
			body := c.ChildByField("body")
			if body == nil {
				continue
			}
			for _, m := range body.Children {
				switch {
				case m.Type == "method_definition" && (memberNameOf(m) == "constructor" || a.deep > 0 || strings.HasPrefix(memberNameOf(m), "[")):
					trace(m, n, true)
				case m.Type == "public_field_definition":
					if v := m.ChildByField("value"); v != nil {
						trace(v, n, true)
					}
				case m.Type == "class_static_block":
					trace(m, n, false)
				}
				// A container may build what a decorated field or setter is typed with.
				switch {
				case m.Type == "public_field_definition" && memberDecorated(m):
					if t := m.ChildByField("type"); t != nil {
						trace(t, n, false)
					}
				case accessorDecorated(m):
					if params := m.ChildByField("parameters"); params != nil {
						trace(params, n, false)
					}
					if t := m.ChildByField("return_type"); t != nil {
						trace(t, n, false)
					}
				}
			}
		}
	}
	visit := func(n *tsfront.Node) {
		if n.Type == "class" {
			// A class expression's walk does not reach its bases, whose constructors run when it is built.
			chain, code, err := a.classChain(n)
			if err != nil {
				if firstErr == nil {
					firstErr = err
				}
				return
			}
			traceClasses(chain[1:], code, n)
			return
		}
		if n.Type == "call_expression" {
			before := len(t.secrets)
			if err := a.noteSecretCall(n, &t.secrets); err != nil {
				if firstErr == nil {
					firstErr = err
				}
				return
			}
			if len(t.secrets) > before {
				used := t.secrets[len(t.secrets)-1]
				record(n, callgraph.Site{Kind: callgraph.KindSecret, Resource: used.Path + "/" + used.Name, Operation: "get", At: a.whereAt(n)})
			}
			a.noteBusCall(a.model, n, t)
		}
		lazy, err := a.loadedBy(n)
		if err != nil {
			if firstErr == nil {
				firstErr = err
			}
			return
		}
		if lazy.whole {
			a.deep++
			defer func() { a.deep-- }()
		}
		for _, c := range lazy.code {
			trace(c, n, false)
		}
		a.deep++
		for _, c := range lazy.values.code {
			trace(c, n, false)
		}
		a.deep--
		if err := a.sharedPattern(n); err != nil {
			if firstErr == nil {
				firstErr = err
			}
			return
		}
		decls, err := a.usageDeclarations(n)
		if err != nil {
			if firstErr == nil {
				firstErr = err
			}
			return
		}
		escapedFrom := len(decls)
		decls = append(decls, lazy.decls...)
		valuesFrom := len(decls)
		decls = append(decls, lazy.values.decls...)
		if a.namespaceValue(n) {
			a.deep++
			defer func() { a.deep-- }()
		}
		for i, decl := range decls {
			escaped := i >= escapedFrom
			if i == valuesFrom {
				a.deep++
				defer func() { a.deep-- }()
			}
			if decl.Type == "variable_declarator" && decl.ChildByField("name") == n {
				continue
			}
			if err := a.noteSecretRef(decl, &t.secrets); err != nil {
				if firstErr == nil {
					firstErr = err
				}
				return
			}
			if !escaped {
				a.noteBusValue(n, decl, t)
			} else if bus := a.buses[decl]; bus != nil {
				a.useBus(a.model, bus)
				t.publishes = addUnique(t.publishes, bus.Name)
			}
			if c := a.caches[decl]; c != nil {
				t.caches = addUnique(t.caches, c.Name)
			}
			if tb := a.tables[decl]; tb != nil {
				t.tables = addUnique(t.tables, tb.Name)
				if call, at, op := storeCall(n); call != nil {
					record(call, callgraph.Site{Kind: callgraph.KindTable, Resource: tb.Name, Operation: op, At: a.whereAt(at)})
				}
			}
			if m := a.mailers[decl]; m != nil {
				t.mails = addUnique(t.mails, m.Domain)
			}
			if alias, table := a.aliasOf(decl); alias != nil || table != nil {
				if call, at, op := storeCall(n); call != nil {
					if alias != nil && blobOperations[op] != nil {
						record(call, callgraph.Site{Kind: callgraph.KindBlob, Resource: alias.Resource.Name, Operation: op, At: a.whereAt(at)})
					}
					if table != nil {
						record(call, callgraph.Site{Kind: callgraph.KindTable, Resource: table.Name, Operation: op, At: a.whereAt(at)})
					}
				}
			}
			if store := a.stores[decl]; store != nil {
				tl := t.tallyOf(store)
				if escaped {
					if tl.widenedAt == nil {
						tl.widenedAt = n
					}
					continue
				}
				found, err := a.accessesAt(n)
				if err != nil {
					if firstErr == nil {
						firstErr = err
					}
					return
				}
				if call, at, op := storeCall(n); call != nil && blobOperations[op] != nil {
					record(call, callgraph.Site{Kind: callgraph.KindBlob, Resource: store.Resource.Name, Operation: op, At: a.whereAt(at)})
				}
				if found.widened && !isAliasInit(n) {
					t.notices = addUnique(t.notices, fmt.Sprintf(`%s: BlobStore "%s" %s; calls made through it are not counted`, a.where(n), store.Resource.Name, widenedHow(n)))
				}
				tl.ops = addUnique(tl.ops, found.ops...)
				tl.grants = addUnique(tl.grants, found.grants...)
				if found.widened && tl.widenedAt == nil {
					tl.widenedAt = n
				}
				continue
			}
			if !a.isLocal(decl) {
				continue
			}
			if callee := declFunction(decl); callee != nil {
				trace(callee, n, true)
				continue
			}
			switch decl.Type {
			case "class_declaration", "abstract_class_declaration":
				chain, code, err := a.classChain(decl)
				if err != nil && builds(n) == buildsNothing {
					chain, code, err = []*tsfront.Node{decl}, nil, nil
				}
				if err != nil {
					if firstErr == nil {
						firstErr = err
					}
					return
				}
				traceClasses(chain, code, n)
			case "variable_declarator", "pair", "public_field_definition":
				if decl.Type == "variable_declarator" && !plainDeclarator(decl) {
					if _, ok := a.loaderCallOf(decl.ChildByField("value")); !ok {
						if n.File == decl.File || !topLevel(decl) {
							break
						}
						trace(decl.ChildByField("name"), n, false)
					}
				}
				if v := decl.ChildByField("value"); v != nil {
					trace(v, n, false)
				}
			}
		}
	}
	var walk func(n *tsfront.Node) bool
	walk = func(n *tsfront.Node) bool {
		if work, ok := a.skippedCall(n); ok {
			for _, w := range work {
				w.Walk(walk)
			}
			return false
		}
		// A value handed to a call can have any of its methods run.
		if a.handedOver[n] {
			delete(a.handedOver, n)
			a.deep++
			n.Walk(walk)
			a.deep--
			a.handedOver[n] = true
			return false
		}
		if !a.resourceFree && n.Type == "call_expression" && !insideFunction(n) && a.dispatches(n) && !a.offLambda(n) {
			firstErr = unsupported("a router dispatch outside a function (%s)", a.where(n))
			return false
		}
		visit(n)
		return firstErr == nil
	}
	root.Walk(walk)
	return firstErr
}

func memberNameOf(n *tsfront.Node) string {
	if name := n.ChildByField("name"); name != nil {
		return name.Text()
	}
	return ""
}

type buildKind int

const (
	buildsMaybe buildKind = iota
	buildsNothing
)

// builds says whether a reference to a class can build it. A type builds nothing, except where a container may
// build it from decorator metadata: a decorated parameter or field, or a constructor parameter of a decorated class.
func builds(n *tsfront.Node) buildKind {
	if instanceofTarget(n) {
		return buildsNothing
	}
	if n.Type != "type_identifier" && n.Type != "nested_type_identifier" && (n.Parent == nil || n.Parent.Type != "type_query") {
		return buildsMaybe
	}
	for p := n.Parent; p != nil; p = p.Parent {
		switch p.Type {
		case "public_field_definition":
			if memberDecorated(p) {
				return buildsMaybe
			}
			return buildsNothing
		case "method_definition":
			if accessorDecorated(p) {
				return buildsMaybe
			}
			return buildsNothing
		case "required_parameter", "optional_parameter":
			if p.HasChildOfType("decorator") {
				return buildsMaybe
			}
			method := p.Parent
			if method != nil {
				method = method.Parent
			}
			if method == nil || method.Type != "method_definition" {
				return buildsNothing
			}
			if accessorDecorated(method) {
				return buildsMaybe
			}
			if memberNameOf(method) != "constructor" {
				return buildsNothing
			}
			// One decorated parameter makes the compiler record every constructor parameter's type.
			if params := method.ChildByField("parameters"); params != nil {
				for _, q := range params.NamedChildren() {
					if q.HasChildOfType("decorator") {
						return buildsMaybe
					}
				}
			}
			for c := method.Parent; c != nil; c = c.Parent {
				if c.Type == "class_declaration" || c.Type == "abstract_class_declaration" || c.Type == "class" {
					if decorated(c) {
						return buildsMaybe
					}
					return buildsNothing
				}
			}
			return buildsNothing
		}
	}
	return buildsNothing
}

// memberDecorated is a class member with a decorator, written on it or just before it in the class body.
func memberDecorated(m *tsfront.Node) bool {
	if m.HasChildOfType("decorator") {
		return true
	}
	if m.Parent == nil || m.Parent.Type != "class_body" {
		return false
	}
	siblings := m.Parent.Children
	for i, c := range siblings {
		if c != m {
			continue
		}
		for j := i - 1; j >= 0; j-- {
			switch siblings[j].Type {
			case "comment":
			case "decorator":
				return true
			default:
				return false
			}
		}
	}
	return false
}

// accessorDecorated is a get or set accessor whose pair has a decorator, which records the accessor's type.
func accessorDecorated(m *tsfront.Node) bool {
	if m.Type != "method_definition" || (!m.HasChildOfType("get") && !m.HasChildOfType("set")) {
		return false
	}
	if memberDecorated(m) {
		return true
	}
	if m.Parent == nil {
		return false
	}
	for _, c := range m.Parent.Children {
		if c != m && c.Type == "method_definition" && memberNameOf(c) == memberNameOf(m) && (c.HasChildOfType("get") || c.HasChildOfType("set")) && memberDecorated(c) {
			return true
		}
	}
	return false
}

// decorated is a class with a decorator, written before or after `export`.
func decorated(class *tsfront.Node) bool {
	if class.HasChildOfType("decorator") {
		return true
	}
	p := class.Parent
	return p != nil && p.Type == "export_statement" && p.HasChildOfType("decorator")
}

// instanceofTarget is the class on the right of `instanceof`, which tests a value without building one.
func instanceofTarget(n *tsfront.Node) bool {
	if p := n.Parent; p != nil && p.Type == "member_expression" && p.ChildByField("property") == n {
		n = p
	}
	for n.Parent != nil && n.Parent.Type == "parenthesized_expression" {
		n = n.Parent
	}
	p := n.Parent
	return p != nil && p.Type == "binary_expression" && p.ChildByField("right") == n && p.ChildByField("operator") != nil && p.ChildByField("operator").Text() == "instanceof"
}

// declFunction is the function a declaration is or holds.
func declFunction(decl *tsfront.Node) *tsfront.Node {
	switch decl.Type {
	case "method_definition":
		// The checker traces methods, not accessors.
		if decl.HasChildOfType("get") || decl.HasChildOfType("set") {
			return nil
		}
		return decl
	case "function_declaration", "generator_function_declaration", "arrow_function", "function_expression", "generator_function":
		return decl
	case "variable_declarator", "pair":
		if v := decl.ChildByField("value"); v != nil && (v.Type == "arrow_function" || v.Type == "function_expression") {
			return v
		}
	}
	return nil
}

func (a *Analyzer) isLocal(decl *tsfront.Node) bool {
	for _, f := range a.files {
		if f == decl.File {
			return true
		}
	}
	return false
}

// namespaceValue is a module namespace import used as a value rather than as `m.x` or in a type.
func (a *Analyzer) namespaceValue(n *tsfront.Node) bool {
	if n.Type != "identifier" && n.Type != "shorthand_property_identifier" {
		return false
	}
	b := a.P.Reference(n)
	if b == nil || b.Kind != "import" || b.Import == nil || b.Import.Imported != "*" {
		return false
	}
	p := n.Parent
	return p != nil && (p.Type != "member_expression" || p.ChildByField("object") != n) && p.Type != "nested_type_identifier" && p.Type != "nested_identifier" && p.Type != "type_query"
}

// classChain is a class and the project classes it extends, whose constructors and fields run when it is built,
// and the base expressions that are calls, which run as code when the class is defined.
func (a *Analyzer) classChain(decl *tsfront.Node) ([]*tsfront.Node, []*tsfront.Node, error) {
	out := []*tsfront.Node{decl}
	var code []*tsfront.Node
	seen := map[*tsfront.Node]bool{decl: true}
	for c := decl; c != nil; {
		ext := extendsOf(c)
		if ext == nil {
			break
		}
		v := ext.ChildByField("value")
		if v != nil && v.Unwrap().Type == "call_expression" && !a.outsideProject(v) {
			code = append(code, v)
			break
		}
		base, ok := a.classBase(v)
		if !ok {
			return nil, nil, unsupported("a class base that cannot be read (%s)", a.where(ext))
		}
		if base == nil || seen[base] {
			break
		}
		seen[base] = true
		out = append(out, base)
		c = base
	}
	return out, code, nil
}

// extendsOf is a class's own `extends` clause, not one inside a decorator.
func extendsOf(class *tsfront.Node) *tsfront.Node {
	if h := class.FirstChildOfType("class_heritage"); h != nil {
		return h.FirstChildOfType("extends_clause")
	}
	return nil
}

// classBase is the project class an `extends` expression names, or nil with ok set when it holds no project code.
func (a *Analyzer) classBase(v *tsfront.Node) (base *tsfront.Node, ok bool) {
	return a.classBaseAt(v, 0)
}

func (a *Analyzer) classBaseAt(v *tsfront.Node, depth int) (base *tsfront.Node, ok bool) {
	if v == nil || depth > 8 {
		return nil, false
	}
	if a.outsideProject(v) {
		return nil, true
	}
	var b *tsfront.Binding
	switch v.Type {
	case "identifier":
		raw := a.P.DeclaredAny(v)
		if raw != nil && raw.Kind == "param" {
			return nil, true
		}
		b = a.P.Ultimate(raw)
	case "member_expression":
		obj, prop := v.ChildByField("object"), v.ChildByField("property")
		if obj == nil || prop == nil || obj.Type != "identifier" {
			return nil, false
		}
		if ns := a.P.DeclaredAny(obj); ns != nil && ns.Kind == "import" && ns.Import != nil && ns.Import.Imported == "*" {
			hop := &tsfront.Binding{Name: prop.Text(), File: ns.File, Kind: "import", Import: &tsfront.ImportRef{Specifier: ns.Import.Specifier, Imported: prop.Text()}}
			if a.P.LeavesApp(hop) {
				return nil, true
			}
		}
		b = a.P.Ultimate(a.P.Member(v))
	}
	if b == nil || b.Decl == nil {
		return nil, false
	}
	if !a.isLocal(b.Decl) {
		return nil, true
	}
	switch {
	case b.Kind == "class":
		return b.Decl, true
	case b.Kind == "const" && b.Decl.Type == "variable_declarator" && plainDeclarator(b.Decl):
		if c := b.Decl.ChildByField("value"); c != nil && c.Unwrap().Type == "class" {
			return c.Unwrap(), true
		} else if c != nil && (c.Unwrap().Type == "identifier" || c.Unwrap().Type == "member_expression") {
			return a.classBaseAt(c.Unwrap(), depth+1)
		}
	}
	return nil, false
}

// outsideProject says whether every name in an expression is a global or comes from outside the app's source.
func (a *Analyzer) outsideProject(e *tsfront.Node) bool {
	inside := false
	e.Walk(func(n *tsfront.Node) bool {
		if inside {
			return false
		}
		switch n.Type {
		case "arrow_function", "function_expression", "function", "generator_function", "class":
			inside = true
			return false
		case "identifier", "shorthand_property_identifier":
			if raw := a.P.DeclaredAny(n); raw != nil && !a.P.LeavesApp(raw) {
				inside = true
			}
			return false
		}
		return true
	})
	return !inside
}

// usageDeclarations are the declarations an identifier-like node names, as the type checker reports them. Where
// the checker would resolve a name but this cannot, it is an error: skipping it would drop a permission.
func (a *Analyzer) usageDeclarations(n *tsfront.Node) ([]*tsfront.Node, error) {
	switch n.Type {
	case "identifier", "shorthand_property_identifier":
		var b *tsfront.Binding
		if n.Parent != nil && n.Parent.Type == "type_query" {
			b = a.P.ReferenceInType(n)
		} else {
			b = a.P.Reference(n)
		}
		if b != nil && b.Kind == "import" && b.Import != nil && b.Import.Imported == "*" {
			if p := n.Parent; p == nil || (p.Type != "member_expression" || p.ChildByField("object") != n) && p.Type != "nested_type_identifier" && p.Type != "nested_identifier" {
				if p != nil && p.Type == "type_query" {
					return nil, nil
				}
				// A module namespace used as a value may reach any of its members, so all of them count as used here.
				exports, ok := a.P.NamespaceTarget(b)
				if !ok {
					if a.P.PackageWithout(b.File.Path, b.Import.Specifier, "@cloudgear/") {
						return nil, nil
					}
					return nil, unsupported("a module namespace used as a value (%s)", a.where(n))
				}
				var decls []*tsfront.Node
				for _, x := range exports {
					decls = append(decls, a.bindingDecls(x)...)
					// Methods are reached through the value too, so trace each one.
					if x.Kind == "class" {
						if body := x.Decl.ChildByField("body"); body != nil {
							for _, m := range body.Children {
								if m.Type == "method_definition" && memberNameOf(m) != "constructor" {
									decls = append(decls, m)
								}
							}
						}
					}
				}
				return decls, nil
			}
		}
		if b != nil && b.Overloaded {
			return nil, unsupported("a declaration with several parts (%s)", a.where(n))
		}
		// A shorthand member `{ store }` names the value it copies, as the checker's declarations do.
		return a.bindingDecls(b), nil
	case "type_identifier":
		if c := a.P.ClassOfType(n); c != nil {
			return []*tsfront.Node{c}, nil
		}
	case "nested_type_identifier":
		b, outside := a.P.NestedType(n)
		switch {
		case outside:
			return nil, nil
		case b != nil && b.Kind == "class":
			return []*tsfront.Node{b.Decl}, nil
		case b != nil && (b.Kind == "interface" || b.Kind == "type" || b.Kind == "enum"):
			// Decorator metadata records a plain Object, Number or String for these, so nothing is built.
			return nil, nil
		case builds(n) == buildsMaybe:
			return nil, unsupported("a type a container may build that cannot be read (%s)", a.where(n))
		}
	case "property_identifier":
		parent := n.Parent
		if parent == nil || parent.Type != "member_expression" || parent.ChildByField("property") != n {
			return nil, nil
		}
		if b := a.P.Ultimate(a.P.Member(parent)); b != nil && b.Kind == "default" {
			if decls := a.bindingDecls(b); decls != nil {
				return decls, nil
			}
		}
		m := a.P.MemberNode(parent)
		if obj := parent.ChildByField("object"); m == nil && (a.isLibraryEnvObject(obj) || a.P.LibraryMembers(obj)) {
			return nil, nil
		}
		if m == nil {
			// The receiver's type is unknown. If project code declares something by this name, the checker may
			// know a declaration this cannot find, and any store it uses would be missed.
			if !a.resourceFree && !a.readFromLoader(parent) && !a.readsSecret(parent) && a.declaredName(n.Text()) {
				// Untyped module values count every declaration of the name.
				if a.P.ModuleWithout(n.File, "@cloudgear/") || a.returnedByModule(parent.ChildByField("object")) {
					return a.declarationsNamed(n.Text()), nil
				}
				return nil, unsupported("%q on a receiver whose type cannot be read (%s)", n.Text(), a.where(n))
			}
			return nil, nil
		}
		switch {
		case m.Type == "shorthand_property_identifier":
			return a.bindingDecls(a.P.Reference(m)), nil
		case m.Type == "method_signature" && m.Parent != nil && m.Parent.Type == "class_body":
			// A project class may override a package method.
			if a.P.DeclaredByPackage(m.File, "@cloudgear/") {
				return a.declarationsNamed(n.Text()), nil
			}
			return nil, unsupported("an overloaded method (%s)", a.where(n))
		}
		decls := []*tsfront.Node{m}
		obj := parent.ChildByField("object")
		if a.P.ExactReceiver(obj) {
			return decls, nil
		}
		// A call through an interface, a type literal or a class may run any implementation or override.
		thisOnly := obj != nil && obj.Type == "this"
		impls := a.P.Implementations(m, a.bundle, thisOnly)
		if tsfront.ReadOnlyAccess(parent) {
			impls = a.P.ImplementationsRead(m, a.bundle, thisOnly)
		}
		if len(impls) == 0 && m.Type == "abstract_method_signature" {
			return nil, unsupported("an abstract method with no implementation this can find (%s)", a.where(n))
		}
		for _, impl := range impls {
			if impl.Type == "shorthand_property_identifier" {
				decls = append(decls, a.bindingDecls(a.P.Reference(impl))...)
				continue
			}
			decls = append(decls, impl)
		}
		return decls, nil
	}
	return nil, nil
}

// declaredName says whether the project's reached files declare a function, a class, a store, or a member that
// holds something other than a plain literal, under this name: the things a call through an unknown receiver
// could reach.
func (a *Analyzer) declaredName(name string) bool {
	if a.declared == nil {
		a.declared = map[string]bool{}
		for _, f := range a.files {
			f.Root.Walk(func(n *tsfront.Node) bool {
				switch n.Type {
				case "method_definition":
					a.declared[memberNameOf(n)] = true
				case "public_field_definition":
					if v := n.ChildByField("value"); v != nil && !plainLiteral(v) {
						a.declared[memberNameOf(n)] = true
					}
				case "pair":
					if v := n.ChildByField("value"); v != nil && !plainLiteral(v) {
						if k, computed := propName(n); !computed {
							a.declared[k] = true
						}
					}
				case "shorthand_property_identifier":
					a.declared[n.Text()] = true
				}
				return true
			})
			for _, e := range f.ExportNames() {
				if b := a.P.ExportOf(f, e); b != nil && (b.Kind == "function" || b.Kind == "class" || a.stores[b.Decl] != nil) {
					a.declared[e] = true
				}
			}
		}
	}
	return a.declared[name]
}

// returnedByModule says a const holds what a resource-free module returned.
func (a *Analyzer) returnedByModule(object *tsfront.Node) bool {
	if object == nil || object.Type != "identifier" {
		return false
	}
	binding := a.P.Reference(object)
	if binding == nil || binding.Decl == nil || binding.Decl.Type != "variable_declarator" || !plainDeclarator(binding.Decl) ||
		binding.Decl.Parent == nil || !binding.Decl.Parent.HasChildOfType("const") {
		return false
	}
	value := tsfront.Unwrapped(binding.Decl.ChildByField("value"))
	if value != nil && value.Type == "await_expression" && len(value.NamedChildren()) == 1 {
		value = tsfront.Unwrapped(value.NamedChildren()[0])
	}
	if value == nil || value.Type != "call_expression" {
		return false
	}
	for value != nil && value.Type == "call_expression" {
		value = tsfront.Unwrapped(value.ChildByField("function"))
	}
	if value == nil || value.Type != "identifier" {
		return false
	}
	callee := a.P.Ultimate(a.P.Reference(value))
	return callee != nil && callee.File != nil && a.P.ModuleWithout(callee.File, "@cloudgear/")
}

// declarationsNamed is everything a loaded file declares under a name.
func (a *Analyzer) declarationsNamed(name string) []*tsfront.Node {
	var out []*tsfront.Node
	for _, f := range a.files {
		f.Root.Walk(func(n *tsfront.Node) bool {
			switch n.Type {
			case "method_definition":
				if memberNameOf(n) == name {
					out = append(out, n)
				}
			case "public_field_definition":
				if v := n.ChildByField("value"); v != nil && memberNameOf(n) == name && !plainLiteral(v) {
					out = append(out, v)
				}
			case "pair":
				if v := n.ChildByField("value"); v != nil && !plainLiteral(v) {
					if k, computed := propName(n); !computed && k == name {
						out = append(out, v)
					}
				}
			case "shorthand_property_identifier":
				if n.Text() == name {
					out = append(out, n)
				}
			}
			return true
		})
		for _, e := range f.ExportNames() {
			if b := a.P.ExportOf(f, e); e == name && b != nil {
				out = append(out, a.bindingDecls(b)...)
			}
		}
	}
	return out
}

// plainLiteral is a value that cannot hold code or a store.
func plainLiteral(n *tsfront.Node) bool {
	switch n.Type {
	case "string", "number", "true", "false", "null", "undefined":
		return true
	case "template_string":
		return !n.HasChildOfType("template_substitution")
	}
	return false
}

func (a *Analyzer) bindingDecls(b *tsfront.Binding) []*tsfront.Node {
	if b != nil && b.Decl != nil {
		switch b.Kind {
		case "function", "class", "const", "let", "var":
			return []*tsfront.Node{b.Decl}
		case "default":
			// An unnamed default function has no name to bind.
			node := b.Init
			if node == nil {
				node = b.Decl
			}
			if declFunction(node) != nil {
				return []*tsfront.Node{node}
			}
		}
	}
	return nil
}

type accessFound struct {
	ops, grants []string
	widened     bool
}

var grantCall = struct{ pkg, name string }{"@cloudgear/blob", "grant"}

func (a *Analyzer) accessesAt(start *tsfront.Node) (accessFound, error) {
	var out accessFound
	// A property access names the store when it goes through a namespace; judge the whole expression.
	node := start
	if o := start.Parent; o != nil && o.Type == "member_expression" && o.ChildByField("property") == start {
		node = o
	}
	parent := node.Parent
	if parent != nil && parent.Type == "member_expression" && parent.ChildByField("object") == node {
		member := parent.ChildByField("property").Text()
		if ops, ok := blobOperations[member]; ok {
			out.ops = ops
			return out, nil
		}
		if member == "client" {
			out.widened = true
		}
		return out, nil
	}
	if parent != nil && parent.Type == "arguments" && parent.Parent != nil && parent.Parent.Type == "call_expression" {
		call := parent.Parent
		args := arguments(call)
		if len(args) > 0 && args[0] == node && a.isGrantCall(call) {
			grants, err := a.readGrant(call)
			out.grants = grants
			return out, err
		}
	}
	out.widened = true
	return out, nil
}

func (a *Analyzer) isGrantCall(call *tsfront.Node) bool {
	fn := call.ChildByField("function")
	if fn == nil || fn.Type != "identifier" {
		return false
	}
	b := a.P.Reference(fn)
	return b != nil && b.Kind == "function" && b.Name == grantCall.name && a.P.PackageOf(b.File.Path) == grantCall.pkg
}

func (a *Analyzer) readGrant(call *tsfront.Node) ([]string, error) {
	args := arguments(call)
	if len(args) < 2 {
		return nil, fmt.Errorf("%s: grant(store, ...) needs at least one access", a.where(call))
	}
	var out []string
	for _, arg := range args[1:] {
		v, err := stringLiteral(arg, a.where(call)+": grant access")
		if err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	for _, v := range out {
		ok := false
		for _, k := range allAccess {
			if k == v {
				ok = true
			}
		}
		if !ok {
			quoted := make([]string, len(allAccess))
			for i, k := range allAccess {
				quoted[i] = `"` + k + `"`
			}
			return nil, fmt.Errorf(`%s: unknown access "%s" in grant(); expected %s`, a.where(call), v, strings.Join(quoted, ", "))
		}
	}
	return out, nil
}

func widenedHow(n *tsfront.Node) string {
	if p := n.Parent; p != nil && p.Type == "member_expression" && p.ChildByField("object") == n && p.ChildByField("property").Text() == "client" {
		return "uses its raw client()"
	}
	return "is passed around as a value"
}

// isLibraryEnvObject is `process`, `Bun` or `import.meta` as the runtime's own globals: they name library
// declarations, never project code.
func (a *Analyzer) isLibraryEnvObject(obj *tsfront.Node) bool {
	if obj == nil {
		return false
	}
	if obj.Type == "identifier" && (obj.Text() == "process" || obj.Text() == "Bun") {
		return a.P.Reference(obj) == nil
	}
	return obj.Text() == "import.meta"
}
