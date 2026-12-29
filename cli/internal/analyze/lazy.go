package analyze

import (
	"slices"
	"strings"

	"github.com/elaous/cloudgear/cli/internal/analyze/tsfront"
)

// loaded is what loading a module adds: code to trace and declarations to count.
type loaded struct {
	code, decls []*tsfront.Node
	// whole means every export counts, methods included.
	whole bool
}

// loadedFile is the app file a load names, when something in it can reach a resource.
func (a *Analyzer) loadedFile(from *tsfront.File, spec string) *tsfront.File {
	path := a.P.Resolve(from.Path, spec)
	if path == "" || !a.P.IsAppFile(path) {
		return nil
	}
	f := a.P.Load(path)
	if f == nil || !a.P.MayReach(f, "@cloudgear/") {
		return nil
	}
	return f
}

// loadedBy is what a `load` call or a use of its module runs beyond what references reach.
func (a *Analyzer) loadedBy(n *tsfront.Node) (loaded, error) {
	var out loaded
	a.defaultValue(n, &out)
	if spec, ok := tsfront.LoadedSpecifier(n); ok {
		if f := a.loadedFile(n.File, spec); f != nil {
			out.code = append(out.code, a.loadTime(f)...)
			if !tsfront.LoadFollowed(n) {
				if names, ok := a.narrowed(n); ok {
					return out, a.namedExports(f, n, names, &out)
				}
				out.whole = true
				return out, a.everyExport(f, n, map[*tsfront.File]bool{}, &out)
			}
		}
		return out, nil
	}
	if n.Type != "identifier" && n.Type != "shorthand_property_identifier" {
		return out, nil
	}
	b := a.P.RawReference(n)
	if b == nil || !b.Lazy {
		return out, nil
	}
	f := a.loadedFile(b.File, b.Import.Specifier)
	if f == nil {
		return out, nil
	}
	out.code = append(out.code, a.loadTime(f)...)
	if b.Import.Imported == "*" && a.namespaceValue(n) {
		out.whole = true
		return out, a.everyExport(f, n, map[*tsfront.File]bool{}, &out)
	}
	return out, nil
}

// defaultValue adds the value behind a default export that is not a function.
func (a *Analyzer) defaultValue(n *tsfront.Node, out *loaded) {
	var b *tsfront.Binding
	switch n.Type {
	case "identifier", "shorthand_property_identifier":
		b = a.P.Reference(n)
	case "property_identifier":
		if p := n.Parent; p != nil && p.Type == "member_expression" && p.ChildByField("property") == n {
			b = a.P.Ultimate(a.P.Member(p))
		}
	}
	if b == nil || b.Kind != "default" {
		return
	}
	if v := b.Init; v != nil && declFunction(v) == nil && !a.declares(v) {
		out.code, out.whole = append(out.code, v), true
	} else if v == nil && declFunction(b.Decl) == nil {
		out.code, out.whole = append(out.code, b.Decl), true
	}
}

// declares says n only sets up infrastructure: a `new` of a cloudgear class or a router chain.
func (a *Analyzer) declares(n *tsfront.Node) bool {
	if n.Type == "expression_statement" && len(n.NamedChildren()) == 1 {
		n = n.NamedChildren()[0]
	}
	method := ""
	for depth, chained := 0, false; n != nil && depth < 64; depth++ {
		n = tsfront.Unwrapped(n)
		switch n.Type {
		case "new_expression":
			id := a.P.NewIdentity(n)
			return id != nil && strings.HasPrefix(id.Package, "@cloudgear/") && (!chained || id.Name == "FunctionRouter" || method == "on")
		case "call_expression":
			n = n.ChildByField("function")
		case "member_expression":
			if p := n.ChildByField("property"); p != nil && method == "" {
				method = p.Text()
			}
			chained = true
			n = n.ChildByField("object")
		case "identifier":
			b := a.P.Reference(n)
			if !chained || b == nil || b.Kind != "const" {
				return false
			}
			n = b.Init
		default:
			return false
		}
	}
	return false
}

// loadTime is the code that runs when f and its static imports are first loaded.
func (a *Analyzer) loadTime(f *tsfront.File) []*tsfront.Node {
	if code, ok := a.loadTimes[f]; ok {
		return code
	}
	var out []*tsfront.Node
	seen := map[*tsfront.File]bool{}
	var visit func(f *tsfront.File)
	visit = func(f *tsfront.File) {
		if f == nil || seen[f] {
			return
		}
		seen[f] = true
		for _, c := range f.Root.Children {
			source, ok := c.ChildByField("source").StringValue()
			if !ok || c.FirstChildOfType("type") != nil {
				continue
			}
			if path := a.P.Resolve(f.Path, source); path != "" && a.P.IsAppFile(path) {
				visit(a.P.Load(path))
			}
		}
		for _, c := range f.Root.Children {
			runsOnLoad(c, &out)
		}
	}
	visit(f)
	out = slices.DeleteFunc(out, a.declares)
	if a.loadTimes == nil {
		a.loadTimes = map[*tsfront.File][]*tsfront.Node{}
	}
	a.loadTimes[f] = out
	return out
}

// runsOnLoad collects the parts of a top-level statement that do not wait for a call.
func runsOnLoad(n *tsfront.Node, out *[]*tsfront.Node) {
	switch n.Type {
	case "function_declaration", "generator_function_declaration", "arrow_function", "function_expression", "generator_function", "method_definition",
		"import_statement", "interface_declaration", "type_alias_declaration", "ambient_declaration", "function_signature", "export_clause",
		"identifier", "property_identifier", "shorthand_property_identifier", "string", "number", "comment":
	case "export_statement":
		if n.FirstChildOfType("=") != nil {
			*out = append(*out, n)
			return
		}
		for _, c := range n.NamedChildren() {
			runsOnLoad(c, out)
		}
	case "variable_declarator":
		v, name := n.ChildByField("value"), n.ChildByField("name")
		switch {
		case v == nil:
		case name != nil && name.Type != "identifier":
			// What a pattern takes out cannot be followed.
			*out = append(*out, v)
		default:
			runsOnLoad(v, out)
		}
	case "lexical_declaration", "variable_declaration", "object", "array", "pair", "parenthesized_expression", "as_expression", "satisfies_expression":
		for _, c := range n.NamedChildren() {
			runsOnLoad(c, out)
		}
	case "class_declaration", "abstract_class_declaration", "class":
		for _, c := range n.NamedChildren() {
			switch c.Type {
			case "class_heritage", "decorator":
				*out = append(*out, c)
			case "class_body":
				for _, m := range c.NamedChildren() {
					switch {
					case m.Type == "class_static_block":
						*out = append(*out, m)
					case m.Type == "public_field_definition" && m.FirstChildOfType("static") != nil:
						if v := m.ChildByField("value"); v != nil {
							runsOnLoad(v, out)
						}
					}
				}
			}
		}
	default:
		*out = append(*out, n)
	}
}

// everyExport counts all a module hands out, for a value whose uses cannot be followed.
func (a *Analyzer) everyExport(f *tsfront.File, at *tsfront.Node, seen map[*tsfront.File]bool, out *loaded) error {
	if f == nil || seen[f] || !a.P.IsAppFile(f.Path) {
		return nil
	}
	seen[f] = true
	for _, name := range f.ExportNames() {
		if err := a.oneExport(f, name, at, seen, out); err != nil {
			return err
		}
	}
	for _, star := range f.StarSources() {
		if path := a.P.Resolve(f.Path, star); path != "" {
			if err := a.everyExport(a.P.Load(path), at, seen, out); err != nil {
				return err
			}
		}
	}
	return nil
}

// namedExports counts the exports a loader's consumers read.
func (a *Analyzer) namedExports(f *tsfront.File, at *tsfront.Node, names []string, out *loaded) error {
	for _, name := range names {
		if a.P.ExportOf(f, name) == nil {
			continue
		}
		if err := a.oneExport(f, name, at, map[*tsfront.File]bool{f: true}, out); err != nil {
			return err
		}
	}
	return nil
}

func (a *Analyzer) oneExport(f *tsfront.File, name string, at *tsfront.Node, seen map[*tsfront.File]bool, out *loaded) error {
	cannotRead := func() error {
		return unsupported("an export of a lazily imported module that cannot be read (%s)", a.where(at))
	}
	b := a.P.Ultimate(a.P.ExportOf(f, name))
	switch {
	case b == nil:
		return cannotRead()
	case b.Kind == "import":
		path := a.P.Resolve(b.File.Path, b.Import.Specifier)
		if path == "" {
			if !a.P.LeavesApp(b) && !a.P.IsDataFile(b.File.Path, b.Import.Specifier) {
				return cannotRead()
			}
			return nil
		}
		if err := a.everyExport(a.P.Load(path), at, seen, out); err != nil {
			return err
		}
	case b.Kind == "default":
		if b.Init != nil {
			out.code = append(out.code, b.Init)
		} else {
			out.code = append(out.code, b.Decl)
		}
	default:
		out.decls = append(out.decls, a.bindingDecls(b)...)
		if b.Kind == "class" {
			if body := b.Decl.ChildByField("body"); body != nil {
				for _, m := range body.Children {
					if m.Type == "method_definition" && memberNameOf(m) != "constructor" {
						out.decls = append(out.decls, m)
					}
				}
			}
		}
	}
	return nil
}

// requiredSpecifiers are loaded into the program but not checked for bundling.
func requiredSpecifiers(f *tsfront.File) []string {
	var out []string
	f.Root.Walk(func(n *tsfront.Node) bool {
		if n.Type == "call_expression" && tsfront.IsRequire(tsfront.Unwrapped(n.ChildByField("function"))) {
			if spec, ok := tsfront.LoadedSpecifier(n); ok {
				out = append(out, spec)
			}
		}
		return true
	})
	return out
}
