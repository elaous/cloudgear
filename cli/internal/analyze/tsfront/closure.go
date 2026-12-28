package tsfront

import (
	"os"
	"path/filepath"
	"strings"
)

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

// MayReach says whether f's imports lead to a package under scope, or cannot be followed.
func (p *Project) MayReach(f *File, scope string) bool {
	seen := map[*File]bool{}
	var visit func(f *File) bool
	visit = func(f *File) bool {
		if f == nil {
			return true
		}
		if seen[f] {
			return false
		}
		seen[f] = true
		specs, computed := moduleSpecifiers(f)
		if computed && p.IsAppFile(f.Path) {
			return true
		}
		for _, spec := range specs {
			if strings.HasPrefix(spec, scope) || p.opaqueImport(f.Path, spec, scope) {
				return true
			}
			if path := p.Resolve(f.Path, spec); path != "" && (strings.HasPrefix(p.PackageOf(path), scope) || visit(p.Load(path))) {
				return true
			}
		}
		return false
	}
	return visit(f)
}

// opaqueImport says an import may reach scope in a way resolution does not show.
func (p *Project) opaqueImport(from, specifier, scope string) bool {
	dir := filepath.Dir(from)
	if strings.HasPrefix(specifier, ".") {
		if p.Resolve(from, specifier) != "" {
			return false
		}
		path := filepath.Join(dir, specifier)
		for _, c := range []string{path, path + ".js", path + ".jsx", path + ".mjs", path + ".cjs", filepath.Join(path, "index.js")} {
			switch filepath.Ext(c) {
			case ".js", ".jsx", ".mjs", ".cjs":
				if st, err := os.Stat(c); err == nil && !st.IsDir() {
					return true
				}
			}
		}
		return false
	}
	name, _ := packageName(specifier)
	manifest := findUp(dir, filepath.Join("node_modules", name, "package.json"))
	if manifest == "" {
		return false
	}
	var pkg struct {
		Name                 string            `json:"name"`
		Dependencies         map[string]string `json:"dependencies"`
		PeerDependencies     map[string]string `json:"peerDependencies"`
		OptionalDependencies map[string]string `json:"optionalDependencies"`
	}
	if readJSONC(manifest, &pkg) != nil || strings.HasPrefix(pkg.Name, scope) {
		return true
	}
	for _, deps := range []map[string]string{pkg.Dependencies, pkg.PeerDependencies, pkg.OptionalDependencies} {
		for dep, version := range deps {
			if strings.HasPrefix(dep, scope) || strings.Contains(version, scope) {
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
