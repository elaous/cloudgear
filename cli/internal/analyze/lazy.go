package analyze

import "github.com/elaous/cloudgear/cli/internal/analyze/tsfront"

// lazyModule is the statements and exports a literal `import()` or `require()` of an app module reaches.
func (a *Analyzer) lazyModule(call *tsfront.Node) (statements, exports []*tsfront.Node, err error) {
	spec, ok := loadedSpecifier(call)
	if !ok {
		return nil, nil, nil
	}
	cannotRead := func() error {
		return unsupported("an export of a lazily imported module that cannot be read (%s)", a.where(call))
	}
	seen := map[string]bool{}
	var visit func(path string)
	visit = func(path string) {
		if path == "" || seen[path] || !a.P.IsAppFile(path) {
			return
		}
		seen[path] = true
		f := a.P.Load(path)
		if f == nil {
			return
		}
		for _, c := range f.Root.Children {
			if source, ok := c.ChildByField("source").StringValue(); ok {
				if c.Type == "export_statement" || c.FirstChildOfType("import_clause") == nil {
					visit(a.P.Resolve(path, source))
				}
				continue
			}
			statements = append(statements, c)
		}
		for _, name := range f.ExportNames() {
			b := a.P.Ultimate(a.P.ExportOf(f, name))
			switch {
			case b != nil && b.Kind == "import" && b.Import != nil:
				target := a.P.Resolve(b.File.Path, b.Import.Specifier)
				if target == "" && !a.P.LeavesApp(b) {
					err = cannotRead()
				}
				visit(target)
			case b != nil:
				if b.File != nil {
					visit(b.File.Path)
				}
				exports = append(exports, a.bindingDecls(b)...)
			default:
				err = cannotRead()
			}
		}
	}
	visit(a.P.Resolve(call.File.Path, spec))
	return statements, exports, err
}

// loadedSpecifier is the literal a runtime `import()` or `require()` loads.
func loadedSpecifier(call *tsfront.Node) (string, bool) {
	if call.Type != "call_expression" {
		return "", false
	}
	fn := unwrapped(call.ChildByField("function"))
	if fn == nil || fn.Type != "import" && !isRequire(fn) {
		return "", false
	}
	for p := call.Parent; p != nil; p = p.Parent {
		if p.Type == "type_query" || p.Type == "type_annotation" {
			return "", false
		}
	}
	args := call.ChildByField("arguments")
	if args == nil || len(args.NamedChildren()) == 0 {
		return "", false
	}
	return unwrapped(args.NamedChildren()[0]).StringValue()
}

// requiredSpecifiers are loaded into the program but not checked for bundling.
func requiredSpecifiers(f *tsfront.File) []string {
	var out []string
	f.Root.Walk(func(n *tsfront.Node) bool {
		if n.Type == "call_expression" && isRequire(unwrapped(n.ChildByField("function"))) {
			if spec, ok := loadedSpecifier(n); ok {
				out = append(out, spec)
			}
		}
		return true
	})
	return out
}

func isRequire(n *tsfront.Node) bool {
	return n != nil && n.Type == "identifier" && n.Text() == "require"
}

// loadsModule says whether n holds a runtime module load.
func loadsModule(n *tsfront.Node) bool {
	found := false
	n.Walk(func(c *tsfront.Node) bool {
		_, ok := loadedSpecifier(c)
		found = found || ok
		return !found
	})
	return found
}

// unwrapped strips parentheses and type assertions.
func unwrapped(n *tsfront.Node) *tsfront.Node {
	for n != nil {
		switch n.Type {
		case "parenthesized_expression", "as_expression", "satisfies_expression", "non_null_expression":
			named := n.NamedChildren()
			if len(named) == 0 {
				return n
			}
			n = named[0]
		default:
			return n
		}
	}
	return nil
}

// statementFunctions are the functions a top-level statement declares.
func statementFunctions(s *tsfront.Node) []*tsfront.Node {
	if d := s.ChildByField("declaration"); d != nil {
		s = d
	}
	decls := []*tsfront.Node{s}
	if s.Type == "lexical_declaration" {
		decls = s.NamedChildren()
	}
	var out []*tsfront.Node
	for _, d := range decls {
		f := declFunction(d)
		if f == nil {
			return nil
		}
		out = append(out, f)
	}
	return out
}
