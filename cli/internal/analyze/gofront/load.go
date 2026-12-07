// Package gofront reads a Go setup with go/parser and go/ast: it parses and binds names, and never type-checks or
// runs the code.
package gofront

import (
	"fmt"
	"go/ast"
	"go/build"
	"go/parser"
	"go/scanner"
	"go/token"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"github.com/elaous/cloudgear/cli/internal/confine"
)

const libBase = "github.com/elaous/cloudgear/go/"

// Unsupported marks a construct the front end does not read.
type Unsupported struct{ What string }

func (u *Unsupported) Error() string { return "not supported by the Go front end: " + u.What }

func unsupported(format string, args ...any) error {
	return &Unsupported{What: fmt.Sprintf(format, args...)}
}

type declKind int

const (
	declVar declKind = iota
	declFunc
	declConst
	declType
)

// Decl is a package-level declaration.
type Decl struct {
	Kind  declKind
	Name  string
	File  *File
	Spec  *ast.ValueSpec
	Index int
	Func  *ast.FuncDecl
}

type method struct {
	recv string
	fn   *ast.FuncDecl
	file *File
}

// File is one parsed source file.
type File struct {
	Path    string
	AST     *ast.File
	Pkg     *Package
	Imports map[string]string
}

// Package is the files of one directory.
type Package struct {
	Dir, ImportPath, Name string
	Files                 []*File
	decls                 map[string]*Decl
	methods               map[string][]*method
}

// Project is the Go packages a setup reaches through its module.
type Project struct {
	Root, Module, ModDir string
	Mod                  *Module
	lexRoot, lexEntryDir string
	Fset                 *token.FileSet
	fs                   *confine.Root
	Entry                *Package
	Packages             []*Package
	byDir                map[string]*Package
	goarch               string
	// funcFields names the struct fields of function type declared in the project.
	funcFields map[string]bool
	fields     []fieldDecl
	funcTypes  map[string]bool
}

type fieldDecl struct {
	name string
	typ  ast.Expr
}

// maxSourceBytes caps one source file.
const maxSourceBytes = 2 << 20

type limited struct {
	io.Reader
	io.Closer
}

func recoverTo(err *error) {
	if r := recover(); r != nil {
		*err = fmt.Errorf("internal error while reading the Go setup: %v", r)
	}
}

// within reports whether path, with symbolic links resolved, is inside root. For a path that does not exist the
// deepest existing ancestor is resolved and the rest is appended. It returns the path under the unresolved root with
// every link and ".." resolved, which callers MUST use from then on.
func within(root, path string) (string, error) {
	absRoot, err := filepath.Abs(root)
	if err != nil {
		return "", err
	}
	realRoot := absRoot
	if resolved, err := filepath.EvalSymlinks(absRoot); err == nil {
		realRoot = resolved
	}
	target := path
	if !filepath.IsAbs(target) {
		if target, err = filepath.Abs(target); err != nil {
			return "", err
		}
	}
	var tail []string
	resolved := ""
	for existing := target; ; {
		r, err := filepath.EvalSymlinks(existing)
		if err == nil {
			resolved = r
			break
		}
		if !os.IsNotExist(err) {
			return "", err
		}
		seg := filepath.Base(existing)
		if seg == ".." {
			return "", fmt.Errorf("%s goes through \"..\" after a missing directory", path)
		}
		tail = append([]string{seg}, tail...)
		parent := filepath.Dir(existing)
		if parent == existing {
			return "", fmt.Errorf("%s does not exist", path)
		}
		existing = parent
	}
	resolved = filepath.Join(append([]string{resolved}, tail...)...)
	rel, err := filepath.Rel(realRoot, resolved)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) || filepath.IsAbs(rel) {
		return "", fmt.Errorf("%s is outside the project root", path)
	}
	if err := rootAgrees(absRoot, target); err != nil {
		return "", err
	}
	return filepath.Join(absRoot, rel), nil
}

// rootAgrees makes within refuse what os.Root refuses, such as a link with an absolute target, so the two checks
// give one answer. It stats the deepest existing ancestor of the path as given, links unresolved.
func rootAgrees(root, path string) error {
	c, err := confine.Open(root)
	if err != nil {
		return err
	}
	defer c.Close()
	if _, err := c.Rel(path); err != nil {
		return nil
	}
	for p := path; ; p = filepath.Dir(p) {
		_, err := c.Stat(p)
		if err == nil || !os.IsNotExist(err) {
			return err
		}
		if p == root || filepath.Dir(p) == p {
			return nil
		}
	}
}

// Within is within for callers outside the package.
func Within(root, path string) (string, error) { return within(root, path) }

// Load parses the package of the entry file and the project packages it imports.
// Only files under root are read; a symbolic link that leaves root is an error. goarch selects build constraints.
func Load(root, entry, goarch string, fsOptions ...confine.Option) (project *Project, err error) {
	defer recoverTo(&err)
	if root, err = filepath.Abs(root); err != nil {
		return nil, err
	}
	if entry, err = filepath.Abs(entry); err != nil {
		return nil, err
	}
	if _, err := within(root, entry); err != nil {
		return nil, fmt.Errorf("the setup file %s", err)
	}
	lexRoot, lexEntryDir := root, filepath.Dir(entry)
	if root, entry, err = physical(root, entry); err != nil {
		return nil, err
	}
	c, err := confine.Open(root, fsOptions...)
	if err != nil {
		return nil, err
	}
	defer c.Close()
	mod, err := ReadModule(c, filepath.Dir(entry))
	if err != nil {
		return nil, err
	}
	p := &Project{Root: root, Module: mod.Path, ModDir: mod.Dir, Mod: mod, fs: c, lexRoot: lexRoot, lexEntryDir: lexEntryDir, Fset: token.NewFileSet(), byDir: map[string]*Package{}, goarch: goarch, funcFields: map[string]bool{}, funcTypes: map[string]bool{}}
	if p.Entry, err = p.load(filepath.Dir(entry)); err != nil {
		return nil, err
	}
	for _, f := range p.fields {
		if p.isFuncType(f.typ) {
			p.funcFields[f.name] = true
		}
	}
	for _, f := range p.Entry.Files {
		if f.Path == entry {
			return p, nil
		}
	}
	return nil, fmt.Errorf("%s is not part of its package (a build constraint or _test suffix excludes it)", p.rel(entry))
}

// physical returns the root and the entry with every link in their directories resolved. Everything after Load, and the
// directory `go build` runs in, MUST use these paths: the module search and the replace targets resolve against the
// physical directory, as the go command does.
func physical(root, entry string) (realRoot, realEntry string, err error) {
	if realRoot, err = filepath.EvalSymlinks(root); err != nil {
		return "", "", err
	}
	dir, err := filepath.EvalSymlinks(filepath.Dir(entry))
	if err != nil {
		return "", "", err
	}
	if rel, err := filepath.Rel(realRoot, dir); err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "", "", fmt.Errorf("the setup file %s is outside the project root", entry)
	}
	return realRoot, filepath.Join(dir, filepath.Base(entry)), nil
}

// isFuncType says whether a field type is a function, a named function type, or a slice, array or map of those.
func (p *Project) isFuncType(e ast.Expr) bool {
	switch t := e.(type) {
	case *ast.FuncType:
		return true
	case *ast.Ident:
		return p.funcTypes[t.Name]
	case *ast.SelectorExpr:
		return p.funcTypes[t.Sel.Name]
	case *ast.StarExpr:
		return p.isFuncType(t.X)
	case *ast.ParenExpr:
		return p.isFuncType(t.X)
	case *ast.ArrayType:
		return p.isFuncType(t.Elt)
	case *ast.MapType:
		return p.isFuncType(t.Value)
	}
	return false
}

// rel is the project-relative path used in messages. A file under the setup directory keeps the path the user typed
// to reach it, even when that path goes through a link.
func (p *Project) rel(path string) string {
	base := p.Root
	if p.Entry != nil && p.lexEntryDir != p.Entry.Dir {
		if r, err := filepath.Rel(p.Entry.Dir, path); err == nil && r != ".." && !strings.HasPrefix(r, ".."+string(filepath.Separator)) {
			path, base = filepath.Join(p.lexEntryDir, r), p.lexRoot
		}
	}
	r, err := filepath.Rel(base, path)
	if err != nil || r == "" {
		return path
	}
	return filepath.ToSlash(r)
}

func (p *Project) pos(n ast.Node) string {
	return p.posAt(n.Pos())
}

func (p *Project) posAt(pos token.Pos) string {
	at := p.Fset.Position(pos)
	return fmt.Sprintf("%s:%d:%d", p.rel(at.Filename), at.Line, at.Column)
}

func (p *Project) importPathOf(dir string) string {
	rel, err := filepath.Rel(p.ModDir, dir)
	if err != nil || rel == "." {
		return p.Module
	}
	return p.Module + "/" + filepath.ToSlash(rel)
}

// dirOf is the directory of an import path inside the module; "" for any other path, and for one with a "." or ".."
// segment.
func (p *Project) dirOf(path string) string {
	rest := ""
	switch {
	case path == p.Module:
		return p.ModDir
	case strings.HasPrefix(path, p.Module+"/"):
		rest = strings.TrimPrefix(path, p.Module+"/")
	default:
		return ""
	}
	for _, seg := range strings.Split(rest, "/") {
		if seg == "" || seg == "." || seg == ".." {
			return ""
		}
	}
	return filepath.Join(p.ModDir, filepath.FromSlash(rest))
}

func (p *Project) load(dir string) (*Package, error) {
	if pkg, ok := p.byDir[dir]; ok {
		return pkg, nil
	}
	if _, err := within(p.Root, dir); err != nil {
		return nil, fmt.Errorf("the package directory %s", err)
	}
	ctx := build.Default
	ctx.CgoEnabled = false
	ctx.GOOS = "linux"
	ctx.GOARCH = p.goarch
	ctx.BuildTags = []string{"lambda.norpc"}
	ctx.ReadDir = p.fs.ReadDir
	ctx.IsDir = func(path string) bool {
		st, err := p.fs.Stat(path)
		return err == nil && st.IsDir()
	}
	ctx.OpenFile = func(path string) (io.ReadCloser, error) {
		f, err := p.fs.Open(path)
		if err != nil {
			return nil, err
		}
		return limited{io.LimitReader(f, maxSourceBytes+1), f}, nil
	}
	info, err := ctx.ImportDir(dir, 0)
	if err != nil {
		if _, none := err.(*build.NoGoError); none {
			return nil, fmt.Errorf("%s has no Go files", p.rel(dir))
		}
		if multi, many := err.(*build.MultiplePackageError); many {
			return nil, fmt.Errorf("%s holds more than one package (%s, %s)", p.rel(dir), multi.Packages[0], multi.Packages[1])
		}
		return nil, fmt.Errorf("%s: %s", p.rel(dir), err)
	}
	pkg := &Package{Dir: dir, ImportPath: p.importPathOf(dir), Name: info.Name, decls: map[string]*Decl{}, methods: map[string][]*method{}}
	p.byDir[dir] = pkg
	names := append([]string{}, info.GoFiles...)
	sort.Strings(names)
	for _, name := range names {
		path := filepath.Join(dir, name)
		src, err := p.fs.ReadFile(path, maxSourceBytes)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", p.rel(path), err)
		}
		tree, err := parser.ParseFile(p.Fset, path, src, parser.ParseComments)
		if err != nil {
			if list, ok := err.(scanner.ErrorList); ok && len(list) > 0 {
				e := list[0]
				return nil, fmt.Errorf("%s:%d:%d: %s", p.rel(e.Pos.Filename), e.Pos.Line, e.Pos.Column, e.Msg)
			}
			return nil, err
		}
		pkg.Files = append(pkg.Files, &File{Path: path, AST: tree, Pkg: pkg, Imports: map[string]string{}})
	}
	p.Packages = append(p.Packages, pkg)
	for _, f := range pkg.Files {
		if err := p.bind(f); err != nil {
			return nil, err
		}
	}
	return pkg, nil
}

func defaultName(path string) string {
	parts := strings.Split(path, "/")
	last := parts[len(parts)-1]
	if majorSuffix.MatchString(last) && len(parts) > 1 {
		last = parts[len(parts)-2]
	}
	if i := strings.Index(last, "."); i > 0 {
		last = last[:i]
	}
	return last
}

// bind records the file's imports and the package's declarations.
func (p *Project) bind(f *File) error {
	for _, spec := range f.AST.Imports {
		path, _ := strconv.Unquote(spec.Path.Value)
		name := ""
		if spec.Name != nil {
			name = spec.Name.Name
		}
		if name == "." {
			return unsupported("a dot import of %s (%s)", path, p.pos(spec))
		}
		if strings.HasPrefix(path, p.Module+"/") && p.dirOf(path) == "" {
			return fmt.Errorf(`%s: import "%s" has an empty, "." or ".." path element`, p.pos(spec), path)
		}
		if dir := p.dirOf(path); dir != "" {
			imported, err := p.load(dir)
			if err != nil {
				return fmt.Errorf("%s: import %q: %w", p.pos(spec), path, err)
			}
			if name == "" {
				name = imported.Name
			}
		}
		if name == "_" {
			continue
		}
		if name == "" {
			name = defaultName(path)
		}
		f.Imports[name] = path
	}
	pkg := f.Pkg
	add := func(d *Decl) error {
		if d.Name == "_" || d.Name == "init" && d.Kind == declFunc {
			return nil
		}
		if prior, ok := pkg.decls[d.Name]; ok {
			return fmt.Errorf("%s: %s is already declared at %s", p.posAt(d.pos()), d.Name, p.posAt(prior.pos()))
		}
		pkg.decls[d.Name] = d
		return nil
	}
	for _, decl := range f.AST.Decls {
		switch d := decl.(type) {
		case *ast.FuncDecl:
			if d.Recv != nil && len(d.Recv.List) == 1 {
				pkg.methods[d.Name.Name] = append(pkg.methods[d.Name.Name], &method{recv: typeIdent(d.Recv.List[0].Type), fn: d, file: f})
				continue
			}
			if err := add(&Decl{Kind: declFunc, Name: d.Name.Name, File: f, Func: d}); err != nil {
				return err
			}
		case *ast.GenDecl:
			for _, s := range d.Specs {
				switch spec := s.(type) {
				case *ast.ValueSpec:
					kind := declVar
					if d.Tok == token.CONST {
						kind = declConst
					}
					for i, name := range spec.Names {
						if err := add(&Decl{Kind: kind, Name: name.Name, File: f, Spec: spec, Index: i}); err != nil {
							return err
						}
					}
				case *ast.TypeSpec:
					if st, ok := spec.Type.(*ast.StructType); ok {
						for _, field := range st.Fields.List {
							for _, n := range field.Names {
								p.fields = append(p.fields, fieldDecl{n.Name, field.Type})
							}
						}
					}
					if _, isFunc := spec.Type.(*ast.FuncType); isFunc {
						p.funcTypes[spec.Name.Name] = true
					}
					if err := add(&Decl{Kind: declType, Name: spec.Name.Name, File: f}); err != nil {
						return err
					}
				}
			}
		}
	}
	return nil
}

func (d *Decl) pos() token.Pos {
	switch {
	case d.Func != nil:
		return d.Func.Name.Pos()
	case d.Spec != nil:
		return d.Spec.Names[d.Index].Pos()
	}
	return token.NoPos
}

// typeIdent is the name of T in T, *T and T[...].
func typeIdent(e ast.Expr) string {
	switch t := e.(type) {
	case *ast.Ident:
		return t.Name
	case *ast.StarExpr:
		return typeIdent(t.X)
	case *ast.IndexExpr:
		return typeIdent(t.X)
	case *ast.IndexListExpr:
		return typeIdent(t.X)
	case *ast.ParenExpr:
		return typeIdent(t.X)
	}
	return ""
}

// resolveIdent finds the package-level declaration an identifier names; nil for a local, an import or an unknown name.
func (p *Project) resolveIdent(f *File, id *ast.Ident) *Decl {
	if id.Obj != nil {
		spec, isSpec := id.Obj.Decl.(*ast.ValueSpec)
		if fn, isFn := id.Obj.Decl.(*ast.FuncDecl); isFn {
			if d := f.Pkg.decls[fn.Name.Name]; d != nil && d.Func == fn {
				return d
			}
			return nil
		}
		if !isSpec {
			return nil
		}
		if d := f.Pkg.decls[id.Name]; d != nil && d.Spec == spec {
			return d
		}
		return nil
	}
	if _, imported := f.Imports[id.Name]; imported {
		return nil
	}
	return f.Pkg.decls[id.Name]
}

// importOf is the import path an identifier names as a package; "" otherwise.
func importOf(f *File, e ast.Expr) string {
	id, ok := e.(*ast.Ident)
	if !ok || id.Obj != nil {
		return ""
	}
	return f.Imports[id.Name]
}

// resolveExpr is resolveIdent for `name` and `pkg.Name` of a project package.
func (p *Project) resolveExpr(f *File, e ast.Expr) *Decl {
	switch x := e.(type) {
	case *ast.ParenExpr:
		return p.resolveExpr(f, x.X)
	case *ast.Ident:
		return p.resolveIdent(f, x)
	case *ast.SelectorExpr:
		if dir := p.dirOf(importOf(f, x.X)); dir != "" {
			if pkg := p.byDir[dir]; pkg != nil {
				return pkg.decls[x.Sel.Name]
			}
		}
	}
	return nil
}

// libCall says whether call is pkg.Name(...) of the library package named last ("functions", "blob" or "secrets").
func libCall(f *File, call *ast.CallExpr, last, name string) bool {
	return libSel(f, call.Fun, last, name)
}

func libSel(f *File, e ast.Expr, last, name string) bool {
	sel, ok := e.(*ast.SelectorExpr)
	if !ok || sel.Sel.Name != name {
		return false
	}
	return importOf(f, sel.X) == libBase+last
}
