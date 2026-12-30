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
	queue := []*File{f}
	for len(queue) > 0 {
		f, queue = queue[0], queue[1:]
		if f == nil {
			return true
		}
		if seen[f] {
			continue
		}
		seen[f] = true
		s := p.step(f, scope)
		if s.open {
			return true
		}
		queue = append(queue, s.next...)
	}
	return false
}

type reachStep struct {
	open bool
	next []*File
}

type reachKey struct {
	file  *File
	scope string
}

func (p *Project) step(f *File, scope string) reachStep {
	key := reachKey{f, scope}
	if s, ok := p.steps[key]; ok {
		return s
	}
	app := p.IsAppFile(f.Path)
	specs, computed := moduleSpecifiers(f)
	s := reachStep{open: app && (computed || indirectRequire(f))}
	for _, spec := range specs {
		path := p.Resolve(f.Path, spec)
		if path == "" && !app {
			path = declarationFor(f.Path, spec)
		}
		switch {
		case strings.HasPrefix(spec, scope):
			s.open = true
		case path != "" && strings.HasPrefix(p.PackageOf(path), scope):
			s.open = true
		case app && !p.followed(f.Path, spec, path):
			s.open = true
		case !strings.HasPrefix(spec, ".") && dependsOn(filepath.Dir(f.Path), spec, scope):
			s.open = true
		case path != "":
			s.next = append(s.next, p.Load(path))
		}
	}
	if p.steps == nil {
		p.steps = map[reachKey]reachStep{}
	}
	p.steps[key] = s
	return s
}

// followed says an app file's import is what the bundler takes, or holds no code.
func (p *Project) followed(from, specifier, path string) bool {
	target := filepath.Join(filepath.Dir(from), specifier)
	relative := strings.HasPrefix(specifier, ".")
	if path != "" {
		if strings.HasSuffix(path, ".d.ts") && !strings.Contains(path, "/node_modules/") {
			return false
		}
		return !relative || path == target || !strings.HasPrefix(filepath.Base(path), "index.") || !hasScript(target)
	}
	if relative {
		st, err := os.Stat(target)
		return err == nil && !st.IsDir() && !scripts[filepath.Ext(target)]
	}
	name, _ := packageName(specifier)
	root, _, _ := strings.Cut(specifier, "/")
	return strings.HasPrefix(specifier, "node:") || builtins[root] || findUp(filepath.Dir(from), filepath.Join("node_modules", name, "package.json")) != ""
}

var scripts = map[string]bool{".js": true, ".jsx": true, ".mjs": true, ".cjs": true, ".ts": true, ".tsx": true, ".mts": true, ".cts": true}

var builtins = map[string]bool{}

func init() {
	for _, name := range strings.Fields("assert async_hooks buffer child_process cluster console constants crypto dgram diagnostics_channel dns domain events fs http http2 https inspector module net os path perf_hooks process punycode querystring readline repl stream string_decoder sys timers tls trace_events tty url util v8 vm wasi worker_threads zlib") {
		builtins[name] = true
	}
}

func hasScript(stem string) bool {
	for _, ext := range []string{".js", ".jsx", ".mjs", ".cjs"} {
		if st, err := os.Stat(stem + ext); err == nil && !st.IsDir() {
			return true
		}
	}
	return false
}

// declarationFor finds the `.d.ts` behind a package's relative `.js` specifier.
func declarationFor(from, specifier string) string {
	stem, ok := strings.CutSuffix(specifier, ".js")
	if !ok || !strings.HasPrefix(specifier, ".") {
		return ""
	}
	path := filepath.Join(filepath.Dir(from), stem+".d.ts")
	if _, err := os.Stat(path); err != nil {
		return ""
	}
	return path
}

// ModuleWithout says a file is a `.mjs` module whose imports cannot lead under scope.
func (p *Project) ModuleWithout(f *File, scope string) bool {
	return filepath.Ext(f.Path) == ".mjs" && !p.MayReach(f, scope)
}

// PackageWithout says an import takes an installed package that cannot lead under scope.
func (p *Project) PackageWithout(from, specifier, scope string) bool {
	return p.IsExternalModule(from, specifier) && !p.IsProjectSpecifier(from, specifier) && !linkedFromApp(from, specifier) &&
		!strings.HasPrefix(specifier, scope) && !dependsOn(filepath.Dir(from), specifier, scope)
}

// linkedFromApp says the installed package is a symlink to app code.
func linkedFromApp(from, specifier string) bool {
	name, _ := packageName(specifier)
	dir := findUp(filepath.Dir(from), filepath.Join("node_modules", name))
	if dir == "" {
		return false
	}
	real, err := filepath.EvalSymlinks(dir)
	return err != nil || !strings.Contains(filepath.ToSlash(real), "/node_modules/")
}

// DeclaredByPackage says a file only declares an installed package outside scope.
func (p *Project) DeclaredByPackage(f *File, scope string) bool {
	return strings.HasSuffix(f.Path, ".d.ts") && strings.Contains(filepath.ToSlash(f.Path), "/node_modules/") &&
		!strings.HasPrefix(p.PackageOf(f.Path), scope)
}

// indirectRequire says require is used other than by calling it by name.
func indirectRequire(f *File) bool {
	found := false
	f.Root.Walk(func(n *Node) bool {
		switch {
		case n.Type == "identifier" && n.Text() == "require":
			found = found || n.Parent == nil || n.Parent.Type != "call_expression" || n.Parent.ChildByField("function") != n
		case n.Type == "member_expression":
			object, property := n.ChildByField("object"), n.ChildByField("property")
			found = found || object != nil && property != nil && object.Text() == "module" && property.Text() == "require"
		}
		return !found
	})
	return found
}

// dependsOn says the installed package is, or depends on, one under scope.
func dependsOn(dir, specifier, scope string) bool {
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
