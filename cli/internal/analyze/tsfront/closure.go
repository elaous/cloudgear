package tsfront

import "strings"

// ImportClosure is a file and every app file its static and literal dynamic imports reach. It is nil when a file
// on the way imports a computed path, since a bundler then takes in files this cannot name.
func (p *Project) ImportClosure(f *File) map[*File]bool {
	if c, ok := p.closures[f]; ok && c.files == len(p.files) {
		return c.set
	}
	set := map[*File]bool{}
	open := false
	var visit func(f *File)
	visit = func(f *File) {
		if f == nil || set[f] || open {
			return
		}
		set[f] = true
		specs, computed := moduleSpecifiers(f)
		if computed {
			open = true
			return
		}
		for _, spec := range specs {
			if path := p.Resolve(f.Path, spec); path != "" && p.IsAppFile(path) {
				visit(p.Load(path))
			}
		}
	}
	visit(f)
	if open {
		set = nil
	}
	if p.closures == nil {
		p.closures = map[*File]closureEntry{}
	}
	p.closures[f] = closureEntry{set, len(p.files)}
	return set
}

type closureEntry struct {
	set   map[*File]bool
	files int
}

// ImportsScope says whether any of the files names a module under prefix.
func ImportsScope(files map[*File]bool, prefix string) bool {
	for f := range files {
		specs, _ := moduleSpecifiers(f)
		for _, spec := range specs {
			if strings.HasPrefix(spec, prefix) {
				return true
			}
		}
	}
	return false
}

// moduleSpecifiers are the modules a file imports, and whether it also imports one by a computed path.
func moduleSpecifiers(f *File) (specs []string, computed bool) {
	f.Root.Walk(func(n *Node) bool {
		switch n.Type {
		case "import_statement", "export_statement":
			if spec, ok := n.ChildByField("source").StringValue(); ok {
				specs = append(specs, spec)
			} else if req := n.FirstChildOfType("import_require_clause"); req != nil {
				if spec, ok := req.ChildByField("source").StringValue(); ok {
					specs = append(specs, spec)
				}
			}
		case "call_expression":
			if fn := n.ChildByField("function"); fn != nil && (fn.Type == "import" || (fn.Type == "identifier" && fn.Text() == "require")) {
				if args := n.ChildByField("arguments"); args != nil {
					if named := args.NamedChildren(); len(named) > 0 {
						if spec, ok := named[0].StringValue(); ok {
							specs = append(specs, spec)
						} else {
							computed = true
						}
					}
				}
			}
		}
		return true
	})
	return specs, computed
}
