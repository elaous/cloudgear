package pyfront

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"path/filepath"
	"regexp"
	"strings"
	"syscall"
	"unicode/utf8"

	"github.com/elaous/cloudgear/cli/internal/confine"
)

const (
	maxModules    = 256
	maxTotalBytes = 32 << 20
)

var identifier = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)

// Module is one parsed source file of the project, a package's __init__.py, or a directory without one.
type Module struct {
	// Name is the dotted import name; Pkg is the package a relative import starts from.
	Name, Pkg string
	// Path is the physical absolute path of the file, or of the directory for a namespace package.
	Path string
	// Dir is the directory the module's submodules are searched in; "" for a plain module.
	Dir       string
	Namespace bool
	Root      *Node
	Src       []byte
	imports   map[*Node][]importBinding
	globals   map[string]bool
}

// ImportRef is what an import binds: an external dotted name, a project module, or an attribute of one.
type ImportRef struct {
	Dotted string
	Mod    *Module
	From   *Module
	Attr   string
}

type importBinding struct {
	Name string
	Ref  *ImportRef
}

// Project is the modules a setup reaches through its imports, all under the directory of the setup file.
type Project struct {
	Root            string
	lexRoot, lexDir string
	Dir             string
	fs              *confine.Root
	Entry           *Module
	Modules         []*Module
	byName          map[string]*Module
	totalBytes      int
	spend           *budget
	scopes          map[*Node]*Scope
}

func recoverTo(err *error) {
	if r := recover(); r != nil {
		*err = fmt.Errorf("internal error while reading the Python setup: %v", r)
	}
}

// Load parses the setup file and the project modules its imports reach. Only files under root are read.
func Load(root, entry string, fsOptions ...confine.Option) (project *Project, err error) {
	defer recoverTo(&err)
	if root, err = filepath.Abs(root); err != nil {
		return nil, err
	}
	if entry, err = filepath.Abs(entry); err != nil {
		return nil, err
	}
	if _, err := confine.Within(root, entry); err != nil {
		return nil, fmt.Errorf("the setup file %s", err)
	}
	lexRoot, lexDir := root, filepath.Dir(entry)
	if root, entry, err = confine.Physical(root, entry); err != nil {
		return nil, err
	}
	c, err := confine.Open(root, fsOptions...)
	if err != nil {
		return nil, err
	}
	defer c.Close()
	p := &Project{Root: root, lexRoot: lexRoot, lexDir: lexDir, Dir: filepath.Dir(entry), fs: c, spend: newSpend(), byName: map[string]*Module{}, scopes: map[*Node]*Scope{}}
	stem := strings.TrimSuffix(filepath.Base(entry), filepath.Ext(entry))
	if p.Entry, err = p.loadFile(entry, stem, "", ""); err != nil {
		return nil, err
	}
	for _, m := range p.Modules {
		if err := p.checkDynamic(m); err != nil {
			return nil, err
		}
	}
	return p, nil
}

// rel is the project-relative path used in messages. A file under the setup directory keeps the path the user typed
// to reach it, even when that path goes through a link.
func (p *Project) rel(path string) string {
	base := p.Root
	if p.lexDir != p.Dir {
		if r, err := filepath.Rel(p.Dir, path); err == nil && r != ".." && !strings.HasPrefix(r, ".."+string(filepath.Separator)) {
			path, base = filepath.Join(p.lexDir, r), p.lexRoot
		}
	}
	r, err := filepath.Rel(base, path)
	if err != nil || r == "" {
		return path
	}
	return filepath.ToSlash(r)
}

func (p *Project) pos(n *Node) string { return p.posAt(n.Mod, n.Start) }

func (p *Project) posAt(m *Module, offset uint32) string {
	line, col := position(m.Src, offset)
	return fmt.Sprintf("%s:%d:%d", p.rel(m.Path), line, col)
}

// Pos is the file, line and column of a node as `file:line:col`, plus the file and line apart.
func (p *Project) location(n *Node) (file string, line int) {
	l, _ := position(n.Mod.Src, n.Start)
	return p.rel(n.Mod.Path), l
}

// loadFile reads, parses and registers one file; pkg is the package of a plain module and dir the directory of a package.
func (p *Project) loadFile(path, name, pkg, dir string) (*Module, error) {
	if len(p.Modules) >= maxModules {
		return nil, fmt.Errorf("%s: the setup reaches more than %d modules", p.rel(path), maxModules)
	}
	info, err := p.fs.Stat(path)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", p.rel(path), err)
	}
	if !info.Mode().IsRegular() {
		return nil, fmt.Errorf("%s: not a regular file", p.rel(path))
	}
	src, err := p.fs.ReadFile(path, maxSourceBytes)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", p.rel(path), err)
	}
	if p.totalBytes += len(src); p.totalBytes > maxTotalBytes {
		return nil, fmt.Errorf("%s: the modules of the setup hold more than %d MB", p.rel(path), maxTotalBytes>>20)
	}
	if !utf8.Valid(src) {
		return nil, fmt.Errorf("%s: the source is not valid UTF-8", p.rel(path))
	}
	if bytes.IndexByte(src, 0) >= 0 {
		return nil, fmt.Errorf("%s: the source contains a null byte", p.rel(path))
	}
	m := &Module{Name: name, Pkg: pkg, Path: path, Dir: dir, Src: src, imports: map[*Node][]importBinding{}, globals: map[string]bool{}}
	root, syntax, err := parseSource(src, m, p.spend)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", p.rel(path), err)
	}
	if syntax != nil {
		return nil, fmt.Errorf("%s: %s", p.posAt(m, syntax.At), syntax.Msg)
	}
	m.Root = root
	root.Walk(func(n *Node) bool {
		if n.Type == "global_statement" {
			for _, c := range n.Children {
				if c.Type == "identifier" {
					m.globals[c.Text()] = true
				}
			}
		}
		return true
	})
	p.byName[name] = m
	p.Modules = append(p.Modules, m)
	if err := p.collectImports(m); err != nil {
		return nil, err
	}
	return m, nil
}

// probe says whether path exists; an error other than absence, such as a link that leaves the root, is returned.
func (p *Project) probe(path string) (fs.FileInfo, bool, error) {
	info, err := p.fs.Stat(path)
	switch {
	case err == nil:
		return info, true, nil
	case errors.Is(err, fs.ErrNotExist), errors.Is(err, syscall.ENOTDIR):
		return nil, false, nil
	}
	return nil, false, fmt.Errorf("%s: %w", p.rel(path), err)
}

// importModule loads the project module with the dotted name and its parents. It returns nil when the first segment
// is not in the project, and an error when a later one is missing.
func (p *Project) importModule(dotted string, at *Node) (*Module, error) {
	parts := strings.Split(dotted, ".")
	if parts[0] == "cloudgear" {
		return nil, nil
	}
	var parent *Module
	for i := range parts {
		name := strings.Join(parts[:i+1], ".")
		if m, ok := p.byName[name]; ok {
			parent = m
			continue
		}
		seg := parts[i]
		dir := p.Dir
		if parent != nil {
			if parent.Dir == "" {
				return nil, fmt.Errorf("%s: no module named %q: %q is not a package", p.pos(at), name, parent.Name)
			}
			dir = parent.Dir
		}
		if !identifier.MatchString(seg) {
			return p.missing(parent, name, at)
		}
		pkgDir := filepath.Join(dir, seg)
		init := filepath.Join(pkgDir, "__init__.py")
		module := filepath.Join(dir, seg+".py")
		var m *Module
		var err error
		if info, ok, perr := p.probe(init); perr != nil {
			return nil, perr
		} else if ok && !info.Mode().IsRegular() {
			return nil, fmt.Errorf("%s: not a regular file", p.rel(init))
		} else if ok {
			m, err = p.loadFile(init, name, name, pkgDir)
		} else if info, ok, perr := p.probe(module); perr != nil {
			return nil, perr
		} else if ok && !info.Mode().IsRegular() {
			return nil, fmt.Errorf("%s: not a regular file", p.rel(module))
		} else if ok {
			m, err = p.loadFile(module, name, parentName(name), "")
		} else if info, ok, perr := p.probe(pkgDir); perr != nil {
			return nil, perr
		} else if ok && info.IsDir() {
			m = &Module{Name: name, Pkg: name, Path: pkgDir, Dir: pkgDir, Namespace: true, imports: map[*Node][]importBinding{}, globals: map[string]bool{}}
			p.byName[name] = m
		} else {
			return p.missing(parent, name, at)
		}
		if err != nil {
			return nil, err
		}
		parent = m
	}
	return parent, nil
}

func (p *Project) missing(parent *Module, name string, at *Node) (*Module, error) {
	if parent == nil {
		return nil, nil
	}
	return nil, fmt.Errorf("%s: no module named %q in the project", p.pos(at), name)
}

func parentName(dotted string) string {
	if i := strings.LastIndexByte(dotted, '.'); i >= 0 {
		return dotted[:i]
	}
	return ""
}

// submodule loads name.attr when the project has such a module; nil otherwise.
func (p *Project) submodule(m *Module, attr string, at *Node) (*Module, error) {
	if m == nil || m.Dir == "" || !identifier.MatchString(attr) {
		return nil, nil
	}
	dotted := m.Name + "." + attr
	if sub, ok := p.byName[dotted]; ok {
		return sub, nil
	}
	pkgDir, file := filepath.Join(m.Dir, attr), filepath.Join(m.Dir, attr+".py")
	for _, path := range []string{filepath.Join(pkgDir, "__init__.py"), file, pkgDir} {
		if _, ok, err := p.probe(path); err != nil {
			return nil, err
		} else if ok {
			return p.importModule(dotted, at)
		}
	}
	return nil, nil
}

// collectImports resolves every import statement of the module, loading the project modules they name.
func (p *Project) collectImports(m *Module) error {
	var failure error
	m.Root.Walk(func(n *Node) bool {
		if failure != nil {
			return false
		}
		switch n.Type {
		case "import_statement":
			failure = p.importPlain(m, n)
		case "import_from_statement":
			failure = p.importFrom(m, n)
		}
		return failure == nil
	})
	return failure
}

func (p *Project) importPlain(m *Module, n *Node) error {
	for _, c := range n.Children {
		if c.Field != "name" {
			continue
		}
		dotted, alias := c, (*Node)(nil)
		if c.Type == "aliased_import" {
			dotted, alias = c.Child("name"), c.Child("alias")
		}
		name := dottedText(dotted)
		if name == "" {
			return fmt.Errorf("%s: this import cannot be read", p.pos(c))
		}
		if err := checkForbiddenImport(p, name, c); err != nil {
			return err
		}
		mod, err := p.importModule(name, c)
		if err != nil {
			return err
		}
		first := strings.SplitN(name, ".", 2)[0]
		binding := importBinding{Name: first}
		switch {
		case alias != nil:
			binding.Name = alias.Text()
			binding.Ref = refFor(mod, name)
		case mod != nil:
			top := p.byName[first]
			binding.Ref = &ImportRef{Mod: top}
		default:
			binding.Ref = &ImportRef{Dotted: first}
		}
		m.imports[n] = append(m.imports[n], binding)
	}
	return nil
}

func refFor(mod *Module, dotted string) *ImportRef {
	if mod != nil {
		return &ImportRef{Mod: mod}
	}
	return &ImportRef{Dotted: dotted}
}

func dottedText(n *Node) string {
	if n == nil || n.Type != "dotted_name" {
		return ""
	}
	var parts []string
	for _, c := range n.Children {
		if c.Type == "identifier" {
			parts = append(parts, c.Text())
		}
	}
	return strings.Join(parts, ".")
}

func (p *Project) importFrom(m *Module, n *Node) error {
	moduleNode := n.Child("module_name")
	if moduleNode == nil {
		return fmt.Errorf("%s: this import cannot be read", p.pos(n))
	}
	var target *Module
	dotted := ""
	switch moduleNode.Type {
	case "dotted_name":
		dotted = dottedText(moduleNode)
	case "relative_import":
		level, rest := 0, ""
		for _, c := range moduleNode.Children {
			switch c.Type {
			case "import_prefix":
				level = strings.Count(c.Text(), ".")
			case "dotted_name":
				rest = dottedText(c)
			}
		}
		base, err := p.relativeBase(m, level, moduleNode)
		if err != nil {
			return err
		}
		dotted = strings.Trim(base+"."+rest, ".")
		if dotted == "" {
			return fmt.Errorf("%s: attempted relative import beyond the top-level package", p.pos(moduleNode))
		}
		var perr error
		if target, perr = p.importModule(dotted, moduleNode); perr != nil {
			return perr
		}
		if target == nil {
			return fmt.Errorf("%s: no module named %q in the project", p.pos(moduleNode), dotted)
		}
	}
	if err := checkForbiddenImport(p, dotted, moduleNode); err != nil {
		return err
	}
	if target == nil {
		var err error
		if target, err = p.importModule(dotted, moduleNode); err != nil {
			return err
		}
	}
	for _, c := range n.Children {
		if c.Type == "wildcard_import" {
			return unsupported("a star import from %q (%s)", dotted, p.pos(c))
		}
		if c.Field != "name" {
			continue
		}
		nameNode, alias := c, ""
		if c.Type == "aliased_import" {
			nameNode, alias = c.Child("name"), c.Child("alias").Text()
		}
		name := dottedText(nameNode)
		if name == "" || strings.Contains(name, ".") {
			return fmt.Errorf("%s: this import cannot be read", p.pos(c))
		}
		bound := name
		if alias != "" {
			bound = alias
		}
		if target == nil {
			if err := checkForbiddenImport(p, dotted+"."+name, c); err != nil {
				return err
			}
			m.imports[n] = append(m.imports[n], importBinding{Name: bound, Ref: &ImportRef{Dotted: dotted + "." + name}})
			continue
		}
		if _, err := p.submodule(target, name, c); err != nil {
			return err
		}
		m.imports[n] = append(m.imports[n], importBinding{Name: bound, Ref: &ImportRef{From: target, Attr: name}})
	}
	return nil
}

// relativeBase is the package a relative import of the given level starts from; a level that leaves the top-level
// package, and so the project, is an error.
func (p *Project) relativeBase(m *Module, level int, at *Node) (string, error) {
	var parts []string
	if m.Pkg != "" {
		parts = strings.Split(m.Pkg, ".")
	}
	keep := len(parts) - (level - 1)
	if level < 1 || keep < 1 {
		return "", fmt.Errorf("%s: attempted relative import beyond the top-level package", p.pos(at))
	}
	return strings.Join(parts[:keep], "."), nil
}

// forbiddenImports name modules and calls that load code the front end cannot see.
var forbiddenImports = []string{
	"runpy", "imp", "importlib.import_module", "importlib.__import__", "importlib.util", "importlib.machinery",
	"importlib.abc", "importlib.reload", "pkgutil.iter_modules", "pkgutil.walk_packages", "pkgutil.find_loader",
	"pkgutil.get_loader", "pkgutil.resolve_name", "pkgutil.get_importer", "builtins.__import__", "builtins.exec",
	"builtins.eval", "builtins.compile",
}

func forbiddenDotted(dotted string) bool {
	for _, f := range forbiddenImports {
		if dotted == f || strings.HasPrefix(dotted, f+".") {
			return true
		}
	}
	return false
}

func checkForbiddenImport(p *Project, dotted string, at *Node) error {
	if forbiddenDotted(dotted) {
		return unsupported("a dynamic import or code load (%s) at %s", dotted, p.pos(at))
	}
	return nil
}

// checkDynamic refuses __import__, exec, eval and compile, and attribute chains that reach a forbidden import.
func (p *Project) checkDynamic(m *Module) error {
	var failure error
	m.Root.Walk(func(n *Node) bool {
		if failure != nil {
			return false
		}
		switch n.Type {
		case "import_statement", "import_from_statement":
			return false
		case "identifier":
			if !isLoad(n) {
				return true
			}
			if r := p.resolveExpr(n); r.Kind == refBuiltin && (n.Text() == "__import__" || n.Text() == "exec" || n.Text() == "eval" || n.Text() == "compile") {
				failure = unsupported("a dynamic import or code load (%s) at %s", n.Text(), p.pos(n))
			} else if r.Kind == refExternal && forbiddenDotted(r.Dotted) {
				failure = unsupported("a dynamic import or code load (%s) at %s", r.Dotted, p.pos(n))
			}
		case "attribute":
			if r := p.resolveExpr(n); r.Kind == refExternal && forbiddenDotted(r.Dotted) {
				failure = unsupported("a dynamic import or code load (%s) at %s", r.Dotted, p.pos(n))
			}
		}
		return failure == nil
	})
	return failure
}
