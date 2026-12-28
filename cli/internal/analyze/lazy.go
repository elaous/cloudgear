package analyze

import "github.com/elaous/cloudgear/cli/internal/analyze/tsfront"

// lazyModule is the statements a literal `import()` of an app module can run.
func (a *Analyzer) lazyModule(call *tsfront.Node) []*tsfront.Node {
	fn := call.ChildByField("function")
	if fn == nil || fn.Type != "import" {
		return nil
	}
	for p := call.Parent; p != nil; p = p.Parent {
		if p.Type == "type_query" || p.Type == "type_annotation" {
			return nil
		}
	}
	args := call.ChildByField("arguments")
	if args == nil || len(args.NamedChildren()) == 0 {
		return nil
	}
	spec, ok := args.NamedChildren()[0].StringValue()
	if !ok {
		return nil
	}
	var out []*tsfront.Node
	seen := map[string]bool{}
	var visit func(from, spec string)
	visit = func(from, spec string) {
		path := a.P.Resolve(from, spec)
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
				if c.Type == "export_statement" {
					visit(path, source)
				}
				continue
			}
			out = append(out, c)
		}
	}
	visit(call.File.Path, spec)
	return out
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
