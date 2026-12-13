package gofront

import (
	"fmt"
	"go/ast"
	"go/token"
	"sort"
	"strings"

	"github.com/elaous/cloudgear/cli/internal/analyze/callgraph"
)

// BlobUse is what the handlers do to one blob store, as the accesses its methods need.
type BlobUse struct {
	Blob     *Blob
	Accesses []string
	// WidenedAt and WidenedHow say where the store escaped the analysis: passed as a value or its raw client used.
	WidenedAt, WidenedHow string
}

// SecretUse is a secret read by name through a path of a secret store.
type SecretUse struct {
	Store *SecretStore
	Path  string
	At    string
	Name  string
}

// EnvVar is one environment variable the code reads.
type EnvVar struct {
	Required bool
	Files    []string
}

// EnvUse is the environment reached from the handlers, the reads too dynamic to name, and the places the scan could
// not follow (`file:line:col: name (kind)`).
type EnvUse struct {
	Variables  map[string]EnvVar
	Dynamic    []string
	Unresolved []string
}

var blobAccess = map[string][]string{
	"Get": {"read"}, "GetText": {"read"}, "GetJSON": {"read"}, "Exists": {"read", "list"},
	"Put": {"write"}, "PutText": {"write"}, "PutJSON": {"write"}, "Delete": {"delete"}, "List": {"list"},
}

var blobOperation = map[string]string{
	"Get": "get", "GetText": "getText", "GetJSON": "getJson", "Exists": "exists",
	"Put": "put", "PutText": "put", "PutJSON": "put", "Delete": "delete", "List": "list",
}

var blobPlain = map[string]bool{"Name": true, "Provider": true, "Path": true, "Location": true, "URL": true}

// pureStd lists standard packages that read no environment; any other package outside the project is unresolved.
var pureStd = map[string]bool{
	"fmt": true, "strings": true, "errors": true, "context": true, "time": true, "sort": true, "strconv": true,
	"net/http": true, "net/url": true, "io": true, "bytes": true, "bufio": true, "math": true, "regexp": true,
	"sync": true, "sync/atomic": true, "log": true, "path": true, "slices": true, "maps": true, "unicode": true,
	"unicode/utf8": true, "html": true, "encoding": true, "iter": true, "cmp": true, "os": true,
}

func isPureStd(path string) bool {
	if pureStd[path] {
		return true
	}
	for _, prefix := range []string{"encoding/", "crypto/", "hash/", "math/", "unicode/"} {
		if len(path) > len(prefix) && path[:len(prefix)] == prefix {
			return true
		}
	}
	return false
}

// implicitEnv lists calls that read the environment without naming a variable.
var implicitEnv = map[string]map[string]bool{
	"os":          {"UserHomeDir": true, "UserCacheDir": true, "UserConfigDir": true, "TempDir": true},
	"net/http":    {"ProxyFromEnvironment": true},
	"time":        {"LoadLocation": true},
	"crypto/x509": {"SystemCertPool": true},
}

var envReads = map[string]bool{"Getenv": true, "LookupEnv": true, "Environ": true, "ExpandEnv": true, "Expand": true}

var universe = map[string]bool{
	"append": true, "cap": true, "clear": true, "close": true, "complex": true, "copy": true, "delete": true, "imag": true,
	"len": true, "make": true, "max": true, "min": true, "new": true, "panic": true, "print": true, "println": true,
	"real": true, "recover": true, "string": true, "int": true, "int8": true, "int16": true, "int32": true, "int64": true,
	"uint": true, "uint8": true, "uint16": true, "uint32": true, "uint64": true, "uintptr": true, "float32": true,
	"float64": true, "bool": true, "byte": true, "rune": true, "error": true, "any": true, "nil": true, "true": true,
	"false": true, "iota": true, "complex64": true, "complex128": true,
}

type bindKey struct {
	decl ast.Node
	name string
}

type pathVar struct {
	store *SecretStore
	path  string
	at    string
}

type walker struct {
	p                   *Project
	setup               *Setup
	router              *Decl
	blobs               map[*Decl]*Blob
	stores              map[*Decl]*SecretStore
	paths               map[bindKey]*pathVar
	pathCalls           map[*ast.CallExpr]bool
	claimed             map[ast.Node]bool
	funcs               map[*ast.FuncDecl]bool
	pkgs                map[*Package]bool
	uses                map[*Blob]*BlobUse
	vars                map[string]*EnvVar
	dynamic, unresolved map[string]bool
	warned              map[string]bool
	err                 error
	graph               callgraph.Graph
	// stack runs from cur to the visited node.
	cur     ast.Node
	stack   []ast.Node
	lits    map[*ast.FuncLit]bool
	litVars map[bindKey][]*ast.FuncLit
	gotos   []span
}

type span struct{ from, to token.Pos }

func (p *Project) scan(setup *Setup, router *Decl, blobs map[*Decl]*Blob, stores map[*Decl]*SecretStore) error {
	w := &walker{p: p, setup: setup, router: router, blobs: blobs, stores: stores, paths: map[bindKey]*pathVar{}, pathCalls: map[*ast.CallExpr]bool{},
		claimed: map[ast.Node]bool{}, funcs: map[*ast.FuncDecl]bool{}, pkgs: map[*Package]bool{}, uses: map[*Blob]*BlobUse{},
		vars: map[string]*EnvVar{}, lits: map[*ast.FuncLit]bool{}, litVars: map[bindKey][]*ast.FuncLit{}, dynamic: map[string]bool{}, unresolved: map[string]bool{}, warned: map[string]bool{}}
	if err := w.findPaths(); err != nil {
		return err
	}
	w.bindPackageLiterals()
	for _, pkg := range p.Packages {
		w.reach(pkg)
	}
	for _, r := range setup.Routes {
		w.root(r)
	}
	if w.err != nil {
		return w.err
	}
	setup.Calls = w.graph.Calls()
	setup.Env = EnvUse{Variables: map[string]EnvVar{}}
	for name, v := range w.vars {
		sort.Strings(v.Files)
		setup.Env.Variables[name] = *v
	}
	setup.Env.Dynamic = sortedKeys(w.dynamic)
	setup.Env.Unresolved = sortedKeys(w.unresolved)
	return nil
}

func sortedKeys(m map[string]bool) []string {
	var out []string
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

func (w *walker) warn(format string, args ...any) {
	msg := fmt.Sprintf(format, args...)
	if !w.warned[msg] {
		w.warned[msg] = true
		w.setup.Warnings = append(w.setup.Warnings, msg)
	}
}

// keyOf identifies a variable by its declaration, so a local and a package-level name never meet.
func (w *walker) keyOf(f *File, id *ast.Ident) (bindKey, bool) {
	if id.Obj != nil && id.Obj.Decl != nil {
		if node, ok := id.Obj.Decl.(ast.Node); ok {
			return bindKey{node, id.Name}, true
		}
	}
	if d := w.p.resolveIdent(f, id); d != nil && d.Spec != nil {
		return bindKey{d.Spec, id.Name}, true
	}
	return bindKey{}, false
}

// findPaths records `p, err := store.Path("/literal")` wherever it is written.
func (w *walker) findPaths() error {
	for _, pkg := range w.p.Packages {
		for _, f := range pkg.Files {
			var failure error
			bind := func(lhs ast.Expr, rhs ast.Expr) {
				call, ok := rhs.(*ast.CallExpr)
				if !ok || failure != nil {
					return
				}
				sel, ok := call.Fun.(*ast.SelectorExpr)
				if !ok || sel.Sel.Name != "Path" {
					return
				}
				store := w.stores[w.p.resolveExpr(f, sel.X)]
				id, isID := lhs.(*ast.Ident)
				if store == nil || !isID || id.Name == "_" || len(call.Args) != 1 {
					return
				}
				path, err := w.p.fold(f, call.Args[0], "the secret path")
				if err != nil {
					failure = err
					return
				}
				if key, ok := w.keyOf(f, id); ok {
					w.paths[key] = &pathVar{store: store, path: path, at: w.p.pos(call)}
					w.pathCalls[call] = true
				}
			}
			ast.Inspect(f.AST, func(n ast.Node) bool {
				switch x := n.(type) {
				case *ast.AssignStmt:
					if len(x.Rhs) == 1 && len(x.Lhs) >= 1 {
						bind(x.Lhs[0], x.Rhs[0])
					}
				case *ast.ValueSpec:
					if len(x.Values) == 1 && len(x.Names) >= 1 {
						bind(x.Names[0], x.Values[0])
					}
				}
				return failure == nil
			})
			if failure != nil {
				return failure
			}
		}
	}
	return nil
}

// reach scans what runs when a package loads: its variable initializers and init functions.
func (w *walker) reach(pkg *Package) {
	if w.pkgs[pkg] {
		return
	}
	w.pkgs[pkg] = true
	outerCur, outerStack := w.cur, w.stack
	w.cur, w.stack = nil, nil
	defer func() { w.cur, w.stack = outerCur, outerStack }()
	for _, f := range pkg.Files {
		for _, decl := range f.AST.Decls {
			switch d := decl.(type) {
			case *ast.FuncDecl:
				if d.Recv == nil && d.Name.Name == "init" {
					w.walkFunc(f, d)
				}
			case *ast.GenDecl:
				if d.Tok != token.VAR {
					continue
				}
				for _, s := range d.Specs {
					spec := s.(*ast.ValueSpec)
					if isDeclaration(w, f, spec) {
						continue
					}
					for _, v := range spec.Values {
						w.walk(f, v)
					}
				}
			}
		}
	}
}

// isDeclaration says whether a var spec is a store, secret store, router or secret path declaration.
func isDeclaration(w *walker, f *File, spec *ast.ValueSpec) bool {
	if len(spec.Values) != 1 {
		return false
	}
	call, ok := spec.Values[0].(*ast.CallExpr)
	if !ok {
		return false
	}
	for _, lib := range []string{"functions", "blob", "secrets"} {
		if libCall(f, call, lib, "New") {
			return true
		}
	}
	return w.pathCalls[call]
}

func (w *walker) walkFunc(f *File, fn *ast.FuncDecl) {
	if fn.Body == nil {
		return
	}
	_, owner := w.scope()
	w.graph.Edge(owner, fn.Body, w.inLoop())
	if w.funcs[fn] {
		return
	}
	w.funcs[fn] = true
	w.reach(f.Pkg)
	w.walk(f, fn.Body)
}

func (w *walker) root(r *Route) {
	h := r.handler
	for {
		paren, ok := h.(*ast.ParenExpr)
		if !ok {
			break
		}
		h = paren.X
	}
	f := r.file
	switch x := h.(type) {
	case *ast.FuncLit:
		w.walk(f, x)
		return
	case *ast.Ident:
		if d := w.p.resolveIdent(f, x); d != nil && d.Kind == declFunc {
			w.walk(f, x)
			return
		}
	case *ast.SelectorExpr:
		if d := w.p.resolveExpr(f, x); d != nil && d.Kind == declFunc {
			w.walk(f, x)
			return
		}
		if len(w.methodTargets(f, x)) > 0 {
			w.claimed[x] = true
			w.follow(f, x)
			return
		}
	}
	if w.err == nil {
		w.err = fmt.Errorf(`%s: "%s" must name a function declared in your project`, w.p.pos(r.handler), w.p.exprText(f, r.handler))
	}
}

func (p *Project) exprText(f *File, e ast.Expr) string {
	start := p.Fset.Position(e.Pos())
	switch x := e.(type) {
	case *ast.Ident:
		return x.Name
	case *ast.SelectorExpr:
		return p.exprText(f, x.X) + "." + x.Sel.Name
	case *ast.CallExpr:
		return p.exprText(f, x.Fun) + "(...)"
	}
	return fmt.Sprintf("the expression at %d:%d", start.Line, start.Column)
}

func (w *walker) walk(f *File, n ast.Node) {
	outerCur, outerStack := w.cur, w.stack
	w.cur, w.stack = n, nil
	w.findGotos(n)
	ast.Inspect(n, func(c ast.Node) bool {
		if c == nil {
			w.stack = w.stack[:len(w.stack)-1]
			return false
		}
		w.stack = append(w.stack, c)
		w.visit(f, c)
		if w.err != nil {
			w.stack = w.stack[:len(w.stack)-1]
			return false
		}
		return true
	})
	w.cur, w.stack = outerCur, outerStack
}

// scope is the innermost bound function literal, else the walk root.
func (w *walker) scope() (int, ast.Node) {
	for i := len(w.stack) - 1; i >= 0; i-- {
		if lit, ok := w.stack[i].(*ast.FuncLit); ok && w.lits[lit] {
			return i, lit
		}
	}
	return -1, w.cur
}

// inLoop excludes range expressions and for initializers.
func (w *walker) inLoop() bool {
	if len(w.stack) == 0 {
		return false
	}
	at := w.stack[len(w.stack)-1].Pos()
	for _, g := range w.gotos {
		if at >= g.from && at <= g.to {
			return true
		}
	}
	lower, _ := w.scope()
	for i := len(w.stack) - 1; i > max(lower, 0); i-- {
		child := w.stack[i]
		switch p := w.stack[i-1].(type) {
		case *ast.ForStmt:
			if child != ast.Node(p.Init) {
				return true
			}
		case *ast.RangeStmt:
			if child == ast.Node(p.Body) {
				return true
			}
		}
	}
	return false
}

func (w *walker) findGotos(root ast.Node) {
	ast.Inspect(root, func(n ast.Node) bool {
		if b, ok := n.(*ast.BranchStmt); ok && b.Tok == token.GOTO && b.Label != nil && b.Label.Obj != nil {
			if target, ok := b.Label.Obj.Decl.(*ast.LabeledStmt); ok && target.Pos() < b.Pos() {
				w.gotos = append(w.gotos, span{target.Pos(), b.End()})
			}
		}
		return true
	})
}

func (w *walker) bindLiterals(f *File, names []*ast.Ident, values []ast.Expr) {
	if len(names) != len(values) {
		return
	}
	for i, v := range values {
		lit, ok := v.(*ast.FuncLit)
		if !ok || names[i] == nil {
			continue
		}
		if key, ok := w.keyOf(f, names[i]); ok {
			w.lits[lit] = true
			w.litVars[key] = append(w.litVars[key], lit)
		}
	}
}

func (w *walker) site(s callgraph.Site) {
	_, owner := w.scope()
	w.graph.Site(owner, s, w.inLoop())
}

func (w *walker) calledAs(x *ast.SelectorExpr) *ast.CallExpr {
	if len(w.stack) < 2 {
		return nil
	}
	if call, ok := w.stack[len(w.stack)-2].(*ast.CallExpr); ok && call.Fun == ast.Expr(x) {
		return call
	}
	return nil
}

func (w *walker) visit(f *File, n ast.Node) {
	switch x := n.(type) {
	case *ast.CompositeLit:
		if _, isMap := x.Type.(*ast.MapType); !isMap {
			for _, e := range x.Elts {
				if kv, ok := e.(*ast.KeyValueExpr); ok {
					if id, ok := kv.Key.(*ast.Ident); ok {
						w.claimed[id] = true
					}
				}
			}
		}
	case *ast.CallExpr:
		if id, ok := x.Fun.(*ast.Ident); ok {
			if key, ok := w.keyOf(f, id); ok {
				_, owner := w.scope()
				for _, lit := range w.litVars[key] {
					w.graph.Edge(owner, lit, w.inLoop())
				}
			}
		}
		w.call(f, x)
	case *ast.SelectorExpr:
		w.selector(f, x)
	case *ast.Ident:
		w.ident(f, x)
	}
}

func (w *walker) ident(f *File, id *ast.Ident) {
	if w.claimed[id] {
		return
	}
	d := w.p.resolveIdent(f, id)
	if d == nil {
		return
	}
	w.declValue(f, d, id)
}

// declValue handles a use of a package-level declaration other than as the receiver of a store method.
func (w *walker) declValue(f *File, d *Decl, at ast.Node) {
	switch {
	case d.Kind == declFunc:
		w.walkFunc(d.File, d.Func)
	case d.Kind == declVar:
		w.reach(d.File.Pkg)
		if b := w.blobs[d]; b != nil {
			w.widen(b, at, "is passed around as a value")
		}
		if w.stores[d] != nil {
			w.warn("%s: SecretStore \"%s\" is passed around as a value; secrets read through it elsewhere are not granted", w.p.pos(at), d.Name)
		}
		if d == w.router {
			w.warn("%s: the router is passed around as a value; routes registered through it are not found", w.p.pos(at))
		}
		if key, ok := w.keyOfDecl(d); ok && w.paths[key] != nil {
			w.warn("%s: the secret path \"%s\" is passed around as a value; secrets read through it elsewhere are not granted", w.p.pos(at), d.Name)
		}
	}
}

func (w *walker) keyOfDecl(d *Decl) (bindKey, bool) {
	if d.Spec == nil {
		return bindKey{}, false
	}
	return bindKey{d.Spec, d.Name}, true
}

func (w *walker) use(b *Blob) *BlobUse {
	u := w.uses[b]
	if u == nil {
		u = &BlobUse{Blob: b}
		w.uses[b] = u
		w.setup.Uses = append(w.setup.Uses, u)
	}
	return u
}

func (w *walker) widen(b *Blob, at ast.Node, how string) {
	u := w.use(b)
	if u.WidenedAt == "" {
		u.WidenedAt, u.WidenedHow = w.p.pos(at), how
	}
}

func (w *walker) selector(f *File, x *ast.SelectorExpr) {
	w.claimed[x.Sel] = true
	if w.claimed[x] {
		return
	}
	if pkg := importOf(f, x.X); pkg != "" {
		switch {
		case (pkg == "os" || pkg == "syscall") && envReads[x.Sel.Name]:
			w.dynamic[fmt.Sprintf("%s: %s.%s used as a value", w.p.pos(x), pkg, x.Sel.Name)] = true
		case implicitEnv[pkg][x.Sel.Name]:
			w.dynamic[fmt.Sprintf("%s: %s.%s used as a value (reads the environment implicitly)", w.p.pos(x), pkg, x.Sel.Name)] = true
		case w.p.dirOf(pkg) != "":
			if d := w.p.resolveExpr(f, x); d != nil {
				w.declValue(f, d, x)
			}
		case !isPureStd(pkg) && !strings.HasPrefix(pkg, libBase) && pkg != "os" && pkg != "syscall":
			w.unresolvedAt(x.Sel, w.p.exprText(f, x), "external reference")
		}
		return
	}
	d := w.p.resolveExpr(f, x.X)
	if d == nil || d.Kind != declVar {
		if d == nil {
			w.methodValue(f, x)
		}
		return
	}
	w.claimed[x.X] = true
	if inner, ok := x.X.(*ast.SelectorExpr); ok {
		w.claimed[inner.Sel] = true
	}
	w.reach(d.File.Pkg)
	switch {
	case w.blobs[d] != nil:
		b := w.blobs[d]
		switch name := x.Sel.Name; {
		case blobAccess[name] != nil:
			u := w.use(b)
			u.Accesses = addUnique(u.Accesses, blobAccess[name]...)
			if call := w.calledAs(x); call != nil {
				w.site(callgraph.Site{Kind: callgraph.KindBlob, Subject: b, Operation: blobOperation[name], At: w.p.pos(call)})
			}
		case blobPlain[name]:
			w.use(b)
		case name == "ProviderClient":
			w.widen(b, x, "uses its raw ProviderClient()")
		}
	case w.stores[d] != nil:
		if x.Sel.Name != "Path" {
			w.warn("%s: SecretStore \"%s\" is used through %s, which the front end does not read", w.p.pos(x), d.Name, x.Sel.Name)
		}
	case d == w.router:
		if !routerMethods[x.Sel.Name] {
			w.warn("%s: the router is used through %s, which the front end does not read", w.p.pos(x), x.Sel.Name)
		}
	default:
		w.methodValue(f, x)
	}
}

// methodValue follows `x.M` used as a value (not called) when the receiver's type is visible, and reports it
// otherwise when the project declares a method of that name.
func (w *walker) methodValue(f *File, x *ast.SelectorExpr) {
	if len(w.methodTargets(f, x)) > 0 {
		w.follow(f, x)
		return
	}
	if w.p.declaresMethod(x.Sel.Name) {
		w.unresolvedAt(x.Sel, x.Sel.Name, "method")
	}
}

func addUnique(list []string, items ...string) []string {
	for _, it := range items {
		found := false
		for _, x := range list {
			found = found || x == it
		}
		if !found {
			list = append(list, it)
		}
	}
	return list
}

func (w *walker) note(name string, required bool, f *File) {
	v := w.vars[name]
	if v == nil {
		v = &EnvVar{}
		w.vars[name] = v
	}
	v.Required = v.Required || required
	rel := w.p.rel(f.Path)
	for _, existing := range v.Files {
		if existing == rel {
			return
		}
	}
	v.Files = append(v.Files, rel)
}

func (w *walker) unresolvedAt(at ast.Node, name, kind string) {
	w.unresolved[fmt.Sprintf("%s: %s (%s)", w.p.pos(at), name, kind)] = true
}

func unparen(e ast.Expr) ast.Expr {
	for {
		switch x := e.(type) {
		case *ast.ParenExpr:
			e = x.X
		case *ast.IndexExpr:
			e = x.X
		case *ast.IndexListExpr:
			e = x.X
		default:
			return e
		}
	}
}

func (w *walker) call(f *File, call *ast.CallExpr) {
	switch fun := unparen(call.Fun).(type) {
	case *ast.Ident:
		w.callIdent(f, call, fun)
	case *ast.SelectorExpr:
		w.callSelector(f, call, fun)
	}
}

func (w *walker) callIdent(f *File, call *ast.CallExpr, id *ast.Ident) {
	if id.Obj != nil {
		if !w.localFunc(id) && w.p.resolveIdent(f, id) == nil {
			w.unresolvedAt(id, id.Name, "value")
		}
		return
	}
	if d := w.p.resolveIdent(f, id); d != nil {
		if d.Kind == declVar {
			w.unresolvedAt(id, id.Name, "value")
		}
		return
	}
	if _, imported := f.Imports[id.Name]; !imported && !universe[id.Name] {
		w.unresolvedAt(id, id.Name, "identifier")
	}
}

// localFunc says whether a local variable was initialized with a function literal, which the walk reads in place.
func (w *walker) localFunc(id *ast.Ident) bool {
	var values []ast.Expr
	var names []ast.Expr
	switch d := id.Obj.Decl.(type) {
	case *ast.AssignStmt:
		values, names = d.Rhs, d.Lhs
	case *ast.ValueSpec:
		values = d.Values
		for _, n := range d.Names {
			names = append(names, n)
		}
	}
	if len(values) != len(names) {
		return false
	}
	for i, n := range names {
		if ni, ok := n.(*ast.Ident); ok && ni.Name == id.Name {
			_, lit := values[i].(*ast.FuncLit)
			return lit
		}
	}
	return false
}

func (w *walker) callSelector(f *File, call *ast.CallExpr, sel *ast.SelectorExpr) {
	if pkg := importOf(f, sel.X); pkg != "" {
		w.claimed[sel] = true
		w.claimed[sel.Sel] = true
		switch {
		case implicitEnv[pkg][sel.Sel.Name]:
			w.dynamic[fmt.Sprintf("%s: %s.%s (reads the environment implicitly)", w.p.pos(call), pkg, sel.Sel.Name)] = true
		case (pkg == "os" || pkg == "syscall") && envReads[sel.Sel.Name]:
			w.envCall(f, call, sel, pkg)
		case pkg != "os" && pkg != "syscall" && w.p.dirOf(pkg) == "" && !isPureStd(pkg) && !strings.HasPrefix(pkg, libBase):
			w.unresolvedAt(sel, w.p.exprText(f, sel), "external")
		case w.p.dirOf(pkg) != "":
			if d := w.p.resolveExpr(f, sel); d == nil {
				w.unresolvedAt(sel, w.p.exprText(f, sel), "identifier")
			} else {
				w.declValue(f, d, sel)
			}
		}
		return
	}
	if id, ok := sel.X.(*ast.Ident); ok {
		if key, ok := w.keyOf(f, id); ok {
			if pv := w.paths[key]; pv != nil {
				w.claimed[id] = true
				w.pathCall(f, call, sel, pv)
				return
			}
		}
	}
	if d := w.p.resolveExpr(f, sel.X); d != nil && d.Kind == declVar && w.stores[d] != nil && sel.Sel.Name == "Path" && !w.pathCalls[call] {
		w.warn("%s: assign store.Path(\"/literal\") to a variable so the secrets read through it can be traced", w.p.pos(call))
		return
	}
	if d := w.p.resolveExpr(f, sel.X); d != nil && d.Kind == declVar && (w.blobs[d] != nil || w.stores[d] != nil || d == w.router) {
		return
	}
	targets := w.methodTargets(f, sel)
	if len(targets) > 0 {
		w.claimed[sel] = true
		w.follow(f, sel)
		return
	}
	if w.p.declaresMethod(sel.Sel.Name) {
		w.unresolvedAt(sel.Sel, sel.Sel.Name, "method")
	} else if w.p.funcFields[sel.Sel.Name] {
		w.unresolvedAt(sel.Sel, sel.Sel.Name, "function field")
	}
}

func (w *walker) pathCall(f *File, call *ast.CallExpr, sel *ast.SelectorExpr, pv *pathVar) {
	switch sel.Sel.Name {
	case "Get":
		if len(call.Args) != 2 {
			return
		}
		name, ok, err := w.p.foldString(f, call.Args[1])
		if err != nil {
			if w.err == nil {
				w.err = err
			}
			return
		}
		if !ok {
			w.warn("%s: the secret name is not a literal, so no access to it is granted; name it with a string literal or a constant of this file", w.p.pos(call.Args[1]))
			return
		}
		w.setup.SecretUses = append(w.setup.SecretUses, SecretUse{Store: pv.store, Path: pv.path, At: w.p.pos(call), Name: name})
		w.site(callgraph.Site{Kind: callgraph.KindSecret, Resource: strings.TrimRight(pv.path, "/") + "/" + name, Operation: "get", At: w.p.pos(call)})
	case "Env":
		if w.err == nil {
			w.err = unsupported("secrets Path.Env (%s): a Go function reads its secrets itself", w.p.pos(call))
		}
	}
}

func (w *walker) envCall(f *File, call *ast.CallExpr, sel *ast.SelectorExpr, pkg string) {
	name := sel.Sel.Name
	switch name {
	case "Getenv", "LookupEnv":
		if len(call.Args) == 1 {
			key, ok, err := w.p.foldString(f, call.Args[0])
			if err != nil && w.err == nil {
				w.err = err
			}
			if ok {
				w.note(key, pkg == "os" && name == "Getenv", f)
				return
			}
		}
	}
	w.dynamic[fmt.Sprintf("%s: %s.%s", w.p.pos(call), pkg, name)] = true
}

// declaresMethod says whether any project package declares a method with that name.
func (p *Project) declaresMethod(name string) bool {
	for _, pkg := range p.Packages {
		if len(pkg.methods[name]) > 0 {
			return true
		}
	}
	return false
}

// methodTargets finds the methods x.M names when the receiver's type is visible without type checking.
func (w *walker) methodTargets(f *File, sel *ast.SelectorExpr) []*method {
	pkg, typ := w.typeOf(f, sel.X, 0)
	if pkg == nil {
		return nil
	}
	var out []*method
	for _, m := range pkg.methods[sel.Sel.Name] {
		if m.recv == typ {
			out = append(out, m)
		}
	}
	return out
}

func (w *walker) follow(f *File, sel *ast.SelectorExpr) {
	for _, m := range w.methodTargets(f, sel) {
		w.walkFunc(m.file, m.fn)
	}
}

// typeOf names the project type of an identifier from its declared type or a composite literal initializer.
func (w *walker) typeOf(f *File, e ast.Expr, depth int) (*Package, string) {
	id, ok := unparen(e).(*ast.Ident)
	if !ok || depth > 4 {
		return nil, ""
	}
	var typ ast.Expr
	var init ast.Expr
	switch {
	case id.Obj != nil:
		switch d := id.Obj.Decl.(type) {
		case *ast.Field:
			typ = d.Type
		case *ast.AssignStmt:
			if len(d.Lhs) == len(d.Rhs) {
				for i, l := range d.Lhs {
					if li, ok := l.(*ast.Ident); ok && li.Name == id.Name {
						init = d.Rhs[i]
					}
				}
			}
		case *ast.ValueSpec:
			typ = d.Type
			if len(d.Values) == len(d.Names) {
				for i, n := range d.Names {
					if n.Name == id.Name {
						init = d.Values[i]
					}
				}
			}
		}
	default:
		if d := w.p.resolveIdent(f, id); d != nil && d.Kind == declVar {
			typ = d.Spec.Type
			if len(d.Spec.Values) == len(d.Spec.Names) {
				init = d.Spec.Values[d.Index]
			}
			f = d.File
		}
	}
	if typ == nil && init != nil {
		if u, ok := init.(*ast.UnaryExpr); ok && u.Op == token.AND {
			init = u.X
		}
		if lit, ok := init.(*ast.CompositeLit); ok {
			typ = lit.Type
		}
	}
	if typ == nil {
		return nil, ""
	}
	return w.typeName(f, typ)
}

func (w *walker) typeName(f *File, t ast.Expr) (*Package, string) {
	switch x := t.(type) {
	case *ast.StarExpr:
		return w.typeName(f, x.X)
	case *ast.ParenExpr:
		return w.typeName(f, x.X)
	case *ast.IndexExpr:
		return w.typeName(f, x.X)
	case *ast.Ident:
		if d := f.Pkg.decls[x.Name]; d != nil && d.Kind == declType {
			return f.Pkg, x.Name
		}
	case *ast.SelectorExpr:
		if dir := w.p.dirOf(importOf(f, x.X)); dir != "" {
			if pkg := w.p.byDir[dir]; pkg != nil {
				return pkg, x.Sel.Name
			}
		}
	}
	return nil, ""
}

func (w *walker) bindPackageLiterals() {
	for _, pkg := range w.p.Packages {
		for _, f := range pkg.Files {
			ast.Inspect(f.AST, func(n ast.Node) bool {
				switch x := n.(type) {
				case *ast.AssignStmt:
					w.bindLiterals(f, identsOf(x.Lhs), x.Rhs)
				case *ast.ValueSpec:
					w.bindLiterals(f, x.Names, x.Values)
				}
				return true
			})
		}
	}
}

func identsOf(exprs []ast.Expr) []*ast.Ident {
	names := make([]*ast.Ident, len(exprs))
	for i, e := range exprs {
		names[i], _ = e.(*ast.Ident)
	}
	return names
}
