package analyze

import "github.com/elaous/cloudgear/cli/internal/analyze/tsfront"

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
	if spec, ok := tsfront.LoadedSpecifier(n); ok {
		if f := a.loadedFile(n.File, spec); f != nil {
			out.code = a.loadTime(f)
			if !tsfront.LoadFollowed(n) {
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
	out.code = a.loadTime(f)
	if b.Import.Imported == "*" && a.namespaceValue(n) {
		out.whole = true
		return out, a.everyExport(f, n, map[*tsfront.File]bool{}, &out)
	}
	return out, nil
}

// loadTime is the code that runs when f and its static imports are first loaded.
func (a *Analyzer) loadTime(f *tsfront.File) []*tsfront.Node {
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
		if v := n.ChildByField("value"); v != nil {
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
	cannotRead := unsupported("an export of a lazily imported module that cannot be read (%s)", a.where(at))
	for _, name := range f.ExportNames() {
		b := a.P.Ultimate(a.P.ExportOf(f, name))
		switch {
		case b == nil:
			return cannotRead
		case b.Kind == "import":
			path := a.P.Resolve(b.File.Path, b.Import.Specifier)
			if path == "" {
				if !a.P.LeavesApp(b) {
					return cannotRead
				}
				continue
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
