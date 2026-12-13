package pyfront

import (
	"fmt"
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
	"get": {"read"}, "get_text": {"read"}, "get_json": {"read"}, "exists": {"read", "list"},
	"put": {"write"}, "delete": {"delete"}, "list": {"list"},
}

var blobOperation = map[string]string{
	"get": "get", "get_text": "getText", "get_json": "getJson", "exists": "exists",
	"put": "put", "delete": "delete", "list": "list",
}

var blobPlain = map[string]bool{"name": true, "provider": true, "path": true, "region": true, "location": true, "url": true, "env_var_for": true}

// pureStd lists standard modules that read no environment; any other module outside the project is unresolved.
var pureStd = map[string]bool{}

func init() {
	for _, m := range strings.Fields(`__future__ abc argparse array ast asyncio atexit base64 binascii bisect builtins bz2 calendar cmath
		codecs collections collections.abc concurrent concurrent.futures contextlib contextvars copy csv dataclasses datetime decimal
		difflib enum errno fnmatch fractions functools gc glob gzip hashlib heapq hmac html html.parser http http.client http.cookies
		http.server inspect io ipaddress itertools json keyword linecache logging math mimetypes numbers operator os os.path pathlib
		pprint queue random re reprlib secrets select shlex signal socket stat statistics string stringprep struct sys textwrap
		threading time traceback types typing typing_extensions unicodedata urllib.error urllib.parse uuid warnings weakref zipfile
		zlib email email.message email.utils email.mime xml.etree xml.etree.ElementTree cloudgear`) {
		pureStd[m] = true
	}
}

func isPureStd(dotted string) bool {
	for d := dotted; d != ""; {
		if pureStd[d] {
			return true
		}
		i := strings.LastIndexByte(d, '.')
		if i < 0 {
			break
		}
		d = d[:i]
	}
	return false
}

// implicitEnv lists calls that read the environment without naming a variable, and the reason.
var implicitEnv = map[string]string{
	"os.path.expanduser": "reads the environment implicitly", "os.path.expandvars": "reads the environment implicitly",
	"os.getlogin": "reads the environment implicitly", "os.system": "passes the environment to a child process",
	"os.popen": "passes the environment to a child process", "tempfile.gettempdir": "reads the environment implicitly",
	"tempfile.mkdtemp": "reads the environment implicitly", "tempfile.mkstemp": "reads the environment implicitly",
	"tempfile.TemporaryFile": "reads the environment implicitly", "tempfile.NamedTemporaryFile": "reads the environment implicitly",
	"tempfile.TemporaryDirectory": "reads the environment implicitly", "tempfile.SpooledTemporaryFile": "reads the environment implicitly",
	"pathlib.Path.home": "reads the environment implicitly", "pathlib.PurePath.home": "reads the environment implicitly",
	"shutil.which": "reads the environment implicitly", "platform.node": "reads the environment implicitly",
	"time.tzset": "reads the environment implicitly", "locale.getlocale": "reads the environment implicitly",
	"locale.setlocale": "reads the environment implicitly", "getpass.getuser": "reads the environment implicitly",
}

var implicitPrefixes = map[string]string{
	"subprocess.": "passes the environment to a child process", "os.exec": "passes the environment to a child process",
	"os.spawn": "passes the environment to a child process", "os.posix_spawn": "passes the environment to a child process",
}

// environRead lists the members of os.environ that name the variable they read, and whether it must exist.
var environRead = map[string]bool{"get": false, "setdefault": false, "pop": false, "__getitem__": true}

// environWrite lists the members of os.environ that only write.
var environWrite = map[string]bool{"update": true, "clear": true, "__setitem__": true, "__delitem__": true}

// envModules are modules whose bare use as a value can reach os.environ by any route.
var envModules = map[string]bool{"os": true, "posix": true, "sys": true, "builtins": true, "nt": true}

// leakyModules import os or sys, so an attribute of them named like one reaches it.
var leakyModules = map[string]bool{"os": true, "posix": true, "nt": true, "sys": true, "builtins": true, "posixpath": true, "ntpath": true,
	"genericpath": true, "subprocess": true, "shutil": true, "tempfile": true, "glob": true, "pathlib": true, "platform": true}

// dangerAttrs are attributes that reach a namespace, a code object or a loader from any object.
var dangerAttrs = map[string]bool{"__dict__": true, "__builtins__": true, "__globals__": true, "__closure__": true, "__code__": true,
	"__loader__": true, "__spec__": true, "__wrapped__": true}

// reflectiveExternal lists calls that reach live objects or frames.
var reflectiveExternal = map[string]bool{"inspect.getmodule": true, "inspect.currentframe": true, "inspect.stack": true, "inspect.trace": true,
	"inspect.getmembers": true, "inspect.getframeinfo": true, "inspect.unwrap": true, "inspect.getouterframes": true, "inspect.getinnerframes": true,
	"gc.get_objects": true, "gc.get_referrers": true, "gc.get_referents": true, "sys._getframe": true, "sys._current_frames": true,
	"operator.attrgetter": true, "operator.methodcaller": true}

// safePath lists the os.path members that read no environment and reach no module.
var safePath = map[string]bool{"join": true, "exists": true, "lexists": true, "dirname": true, "basename": true, "abspath": true, "isfile": true,
	"isdir": true, "islink": true, "isabs": true, "split": true, "splitext": true, "splitdrive": true, "normpath": true, "normcase": true,
	"relpath": true, "realpath": true, "commonpath": true, "commonprefix": true, "getsize": true, "getmtime": true, "getatime": true,
	"getctime": true, "samefile": true, "sep": true, "pathsep": true, "curdir": true, "pardir": true, "extsep": true, "altsep": true,
	"devnull": true, "defpath": true, "ismount": true}

// envEscape says why a reference to dotted can reach the environment without naming a variable; "" when it cannot.
func envEscape(dotted string) string {
	if reflectiveExternal[dotted] {
		return "reflection"
	}
	parts := strings.Split(dotted, ".")
	head, rest := parts[0], parts[1:]
	if !leakyModules[head] {
		return ""
	}
	if len(rest) == 0 {
		if envModules[head] {
			return "the module is used as a value"
		}
		return ""
	}
	for _, p := range rest {
		if envModules[p] {
			return "reaches " + p + " through another module"
		}
	}
	switch {
	case head == "sys" && rest[0] == "modules":
		return "reaches every loaded module"
	case head == "builtins" && (reflective[rest[0]] || rest[0] == "eval" || rest[0] == "exec" || rest[0] == "compile" || rest[0] == "__import__"):
		return "reflection"
	case head == "os" && (rest[0] == "abc" || rest[0] == "st"):
		return "reaches a module through os"
	case head == "os" && rest[0] == "path" || head == "posixpath" || head == "ntpath":
		member := rest
		if head == "os" {
			member = rest[1:]
		}
		switch {
		case implicitEnv[dotted] != "":
		case len(member) == 0 || !safePath[member[0]] || len(member) > 1:
			return "reaches the path module"
		}
	}
	return ""
}

// dangerAt reports an attribute of the chain that reaches a namespace, wherever the chain starts.
func (w *walker) dangerAt(n *Node) {
	for n != nil && n.Type == "attribute" {
		if attr := n.Child("attribute"); attr != nil && dangerAttrs[attr.Text()] {
			w.dynamicAt(attr, attr.Text()+" reaches a namespace")
		}
		n = n.Child("object")
	}
}

var reflective = map[string]bool{"getattr": true, "setattr": true, "delattr": true, "vars": true, "globals": true, "locals": true, "dir": true, "__builtins__": true}

type pathVar struct {
	store *SecretStore
	path  string
}

type walker struct {
	p                   *Project
	setup               *Setup
	router              *Binding
	blobs               map[*Binding]*Blob
	stores              map[*Binding]*SecretStore
	paths               map[*Binding]*pathVar
	pathCalls           map[*Node]bool
	skip                map[*Node]bool
	claimed             map[*Node]bool
	funcs               map[*Node]bool
	uses                map[*Blob]*BlobUse
	vars                map[string]*EnvVar
	dynamic, unresolved map[string]bool
	warned              map[string]bool
	methods             map[string]bool
	inFunc              int
	inType              int
	err                 error
	graph               callgraph.Graph
	node                *Node
}

func (p *Project) scan(setup *Setup, router *Binding, blobs map[*Binding]*Blob, stores map[*Binding]*SecretStore, skip map[*Node]bool) error {
	w := &walker{p: p, setup: setup, router: router, blobs: blobs, stores: stores, paths: map[*Binding]*pathVar{}, pathCalls: map[*Node]bool{},
		skip: skip, claimed: map[*Node]bool{}, funcs: map[*Node]bool{}, uses: map[*Blob]*BlobUse{}, vars: map[string]*EnvVar{},
		dynamic: map[string]bool{}, unresolved: map[string]bool{}, warned: map[string]bool{}}
	if err := w.findPaths(); err != nil {
		return err
	}
	for _, m := range p.Modules {
		if m.Root != nil {
			w.walk(m.Root)
		}
	}
	w.node = nil
	for _, m := range p.Modules {
		if m.Root == nil {
			continue
		}
		for _, b := range p.scopeOf(m.Root).names["__getattr__"] {
			if b.Kind == bindDef && b.TopLevel {
				w.walkFunc(b.Node)
			}
		}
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

func (w *walker) fail(err error) {
	if w.err == nil {
		w.err = err
	}
}

func (w *walker) unresolvedAt(at *Node, name, kind string) {
	w.unresolved[fmt.Sprintf("%s: %s (%s)", w.p.pos(at), name, kind)] = true
}

func (w *walker) dynamicAt(at *Node, what string) {
	w.dynamic[fmt.Sprintf("%s: %s", w.p.pos(at), what)] = true
}

func (w *walker) note(name string, required bool, at *Node) {
	v := w.vars[name]
	if v == nil {
		v = &EnvVar{}
		w.vars[name] = v
	}
	v.Required = v.Required || required
	rel := w.p.rel(at.Mod.Path)
	for _, existing := range v.Files {
		if existing == rel {
			return
		}
	}
	v.Files = append(v.Files, rel)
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

// findPaths records `name = store.path("/literal")` wherever it is written.
func (w *walker) findPaths() error {
	for _, m := range w.p.Modules {
		if m.Root == nil {
			continue
		}
		var failure error
		m.Root.Walk(func(n *Node) bool {
			if failure != nil {
				return false
			}
			if n.Type != "assignment" {
				return true
			}
			left, call := n.Child("left"), n.Child("right")
			if left == nil || call == nil || left.Type != "identifier" || call.Type != "call" {
				return true
			}
			callee := call.Child("function")
			if callee == nil || callee.Type != "attribute" || callee.Child("attribute").Text() != "path" {
				return true
			}
			obj := w.p.resolveExpr(callee.Child("object"))
			store := w.storeOf(obj)
			if store == nil {
				return true
			}
			a, err := w.p.callArgs(call, "path")
			if err != nil {
				failure = err
				return false
			}
			node, err := w.p.take(a, call, 0, "path")
			if err != nil || node == nil || len(a.pos) > 1 {
				failure = fmt.Errorf("%s: path takes the secret path", w.p.pos(call))
				return false
			}
			path, err := w.p.fold(node, "the secret path")
			if err != nil {
				failure = err
				return false
			}
			_, binds := w.p.lookup(left, left.Text())
			var mine *Binding
			for _, b := range binds {
				if b.Node == n {
					mine = b
				}
			}
			if mine == nil || len(binds) != 1 {
				w.warn("%s: the secret path \"%s\" is assigned more than once; secrets read through it are not granted", w.p.pos(call), left.Text())
				return true
			}
			w.paths[mine] = &pathVar{store: store, path: path}
			w.pathCalls[call] = true
			return true
		})
		if failure != nil {
			return failure
		}
	}
	return nil
}

func (w *walker) storeOf(r Ref) *SecretStore {
	if r.Kind == refDecl && len(r.Binds) == 1 {
		return w.stores[r.Binds[0]]
	}
	return nil
}

func (w *walker) blobOf(r Ref) *Blob {
	if r.Kind == refDecl && len(r.Binds) == 1 {
		return w.blobs[r.Binds[0]]
	}
	return nil
}

func (w *walker) pathOf(r Ref) *pathVar {
	if r.Kind == refDecl && len(r.Binds) == 1 {
		return w.paths[r.Binds[0]]
	}
	return nil
}

func (w *walker) isRouter(r Ref) bool {
	return r.Kind == refDecl && len(r.Binds) == 1 && r.Binds[0] == w.router
}

func (w *walker) walk(n *Node) {
	if w.err != nil {
		return
	}
	w.node = n
	if !w.visit(n) {
		return
	}
	for _, c := range n.Children {
		w.walk(c)
	}
}

func (w *walker) visit(n *Node) bool {
	if w.skip[n] || w.claimed[n] && (n.Type == "attribute" || n.Type == "identifier") {
		return false
	}
	switch n.Type {
	case "import_statement", "import_from_statement":
		return false
	case "type":
		w.inType++
		for _, c := range n.Children {
			w.walk(c)
		}
		w.inType--
		return false
	case "function_definition":
		if w.inFunc == 0 {
			for _, c := range n.Children {
				if c.Field != "body" {
					w.walk(c)
				}
			}
			return false
		}
	case "lambda":
		w.inFunc++
		for _, c := range n.Children {
			w.walk(c)
		}
		w.inFunc--
		return false
	case "call":
		if w.pathCalls[n] {
			return false
		}
		w.call(n)
	case "attribute":
		w.attribute(n)
	case "identifier":
		if isLoad(n) {
			w.ident(n)
		}
	case "subscript":
		w.subscript(n)
	case "comparison_operator":
		w.comparison(n)
	}
	return true
}

func (w *walker) claimChain(n *Node) {
	for n != nil {
		w.claimed[n] = true
		if n.Type != "attribute" {
			return
		}
		n = n.Child("object")
	}
}

func (w *walker) root(r *Route) {
	w.node = nil
	if r.def != nil {
		w.walkFunc(r.def)
		return
	}
	h := r.handler.Unparen()
	if h.Type == "lambda" {
		w.inFunc++
		w.walk(h)
		w.inFunc--
		return
	}
	ref := w.p.resolveExpr(h)
	if ref.Kind == refDecl {
		ok := len(ref.Binds) > 0
		for _, b := range ref.Binds {
			switch {
			case b.Kind == bindDef:
				w.walkFunc(b.Node)
			case b.Kind == bindAssign && b.Value != nil && b.Value.Unparen().Type == "lambda":
			default:
				ok = false
			}
		}
		if ok {
			return
		}
	}
	if h.Type == "attribute" {
		if targets := w.methodTargets(h.Child("object"), h.Child("attribute").Text()); len(targets) > 0 {
			for _, t := range targets {
				w.walkFunc(t)
			}
			return
		}
	}
	w.fail(fmt.Errorf(`%s: "%s" must name a function declared in your project`, w.p.pos(r.handler), w.p.exprText(r.handler)))
}

func (p *Project) exprText(n *Node) string {
	switch n.Type {
	case "identifier":
		return n.Text()
	case "attribute":
		return p.exprText(n.Child("object")) + "." + n.Child("attribute").Text()
	case "call":
		return p.exprText(n.Child("function")) + "(...)"
	}
	line, col := position(n.Mod.Src, n.Start)
	return fmt.Sprintf("the expression at %d:%d", line, col)
}

func (w *walker) walkFunc(def *Node) {
	if w.node != nil {
		w.graph.Edge(ownerOf(w.node), def, inLoop(w.node))
	}
	if w.funcs[def] {
		return
	}
	w.funcs[def] = true
	body := def.Child("body")
	if body == nil {
		return
	}
	outerNode := w.node
	w.inFunc++
	w.walk(body)
	w.inFunc--
	w.node = outerNode
}

// implicitMethods run without being called by name when an instance is built, used or dropped.
var implicitMethods = []string{"__init__", "__new__", "__post_init__", "__init_subclass__", "__set_name__", "__enter__", "__exit__",
	"__aenter__", "__aexit__", "__str__", "__repr__", "__format__", "__del__", "__getitem__", "__setitem__", "__delitem__",
	"__getattr__", "__getattribute__", "__setattr__", "__delattr__", "__call__", "__iter__", "__next__", "__len__", "__bool__",
	"__contains__", "__eq__", "__hash__", "__lt__", "__add__", "__get__", "__set__", "__class_getitem__"}

// walkClass reads what constructing an instance runs.
func (w *walker) walkClass(class *Node) {
	for _, name := range implicitMethods {
		for _, m := range w.classMethods(class, name, map[*Node]bool{}) {
			w.walkFunc(m)
		}
	}
}

// declValue handles a use of a module-level binding as a value or as a callee.
func (w *walker) declValue(binds []*Binding, at *Node) {
	for _, b := range binds {
		switch b.Kind {
		case bindDef:
			w.walkFunc(b.Node)
		case bindClass:
			w.walkClass(b.Node)
		case bindAssign:
			if blob := w.blobs[b]; blob != nil {
				w.widen(blob, at, "is passed around as a value")
			}
			if store := w.stores[b]; store != nil {
				w.warn("%s: SecretStore is passed around as a value; secrets read through it elsewhere are not granted", w.p.pos(at))
			}
			if b == w.router {
				w.warn("%s: the router is passed around as a value; routes registered through it are not found", w.p.pos(at))
			}
			if w.paths[b] != nil {
				w.warn("%s: the secret path \"%s\" is passed around as a value; secrets read through it elsewhere are not granted", w.p.pos(at), b.Name)
			}
		}
	}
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

func (w *walker) widen(b *Blob, at *Node, how string) {
	u := w.use(b)
	if u.WidenedAt == "" {
		u.WidenedAt, u.WidenedHow = w.p.pos(at), how
	}
}

func (w *walker) ident(n *Node) {
	if n.Parent != nil && n.Parent.Type == "attribute" && n.Field == "object" {
		return
	}
	ref := w.p.resolveExpr(n)
	switch ref.Kind {
	case refDecl:
		if w.inType == 0 {
			w.declValue(ref.Binds, n)
		}
	case refAmbiguous:
		w.unresolvedAt(n, n.Text(), "ambiguous name")
	case refExternal:
		w.externalValue(n, ref.Dotted)
	case refBuiltin:
		if reflective[ref.Dotted] {
			w.unresolvedAt(n, ref.Dotted, "reflection")
		}
	}
}

func (w *walker) attribute(n *Node) {
	if w.claimed[n] {
		return
	}
	w.dangerAt(n)
	object, attr := n.Child("object"), n.Child("attribute")
	if object == nil || attr == nil {
		return
	}
	name := attr.Text()
	callee := n.Parent != nil && n.Parent.Type == "call" && n.Parent.Child("function") == n
	if obj := w.p.resolveExpr(object); (obj.Kind == refDecl || obj.Kind == refLocal) && len(obj.Binds) == 1 {
		b := obj.Binds[0]
		switch {
		case w.blobs[b] != nil:
			w.claimChain(n)
			blob := w.blobs[b]
			switch {
			case blobAccess[name] != nil:
				u := w.use(blob)
				u.Accesses = addUnique(u.Accesses, blobAccess[name]...)
				if callee {
					w.graph.Site(ownerOf(n), callgraph.Site{Kind: callgraph.KindBlob, Subject: blob, Operation: blobOperation[name], At: w.p.pos(n.Parent)}, inLoop(n.Parent))
				}
			case blobPlain[name]:
				w.use(blob)
			case name == "client":
				w.widen(blob, n, "uses its raw client()")
			default:
				w.warn("%s: BlobStore is used through %s, which the front end does not read; access through it is not granted", w.p.pos(n), name)
			}
			return
		case w.stores[b] != nil:
			w.claimChain(n)
			if name != "path" {
				w.warn("%s: SecretStore is used through %s, which the front end does not read", w.p.pos(n), name)
			}
			return
		case w.paths[b] != nil:
			w.claimChain(n)
			return
		case b == w.router:
			w.claimChain(n)
			if !routerMembers[name] {
				w.warn("%s: the router is used through %s, which the front end does not read", w.p.pos(n), name)
			}
			return
		}
	}
	ref := w.p.resolveExpr(n)
	switch ref.Kind {
	case refExternal:
		w.claimChain(n)
		if !callee {
			w.externalValue(n, ref.Dotted)
		}
	case refDecl:
		w.claimChain(n)
		if w.inType == 0 {
			w.declValue(ref.Binds, n)
		}
	case refAmbiguous:
		w.claimChain(n)
		w.unresolvedAt(n, w.p.exprText(n), "ambiguous name")
	case refModule, refLocal, refBuiltin:
		w.claimChain(n)
	default:
		if !callee {
			w.methodValue(n)
		}
	}
}

// methodValue follows `x.m` used as a value when the receiver's class is visible, and reports it otherwise when the
// project declares a method of that name.
func (w *walker) methodValue(n *Node) {
	name := n.Child("attribute").Text()
	if targets := w.methodTargets(n.Child("object"), name); len(targets) > 0 {
		for _, t := range targets {
			w.walkFunc(t)
		}
		return
	}
	if w.declaresMethod(name) {
		w.unresolvedAt(n.Child("attribute"), name, "method")
	}
}

// externalValue reads a reference to something outside the project that is not called.
func (w *walker) externalValue(n *Node, dotted string) {
	switch {
	case envEscape(dotted) != "" && dotted != "os.environ" && !strings.HasPrefix(dotted, "os.environ."):
		w.dynamicAt(n, fmt.Sprintf("%s used as a value (%s)", dotted, envEscape(dotted)))
	case dotted == "os.environ" || dotted == "os.environb":
		w.dynamicAt(n, dotted+" used as a value")
	case strings.HasPrefix(dotted, "os.environ.") || strings.HasPrefix(dotted, "os.environb."):
		w.dynamicAt(n, dotted+" used as a value")
	case dotted == "os.getenv" || dotted == "os.getenvb" || dotted == "os.putenv" || dotted == "os.unsetenv":
		w.dynamicAt(n, dotted+" used as a value")
	case implicitEnv[dotted] != "":
		w.dynamicAt(n, fmt.Sprintf("%s used as a value (%s)", dotted, implicitEnv[dotted]))
	case !isPureStd(dotted) && !strings.HasPrefix(dotted, "cloudgear."):
		if _, why := implicitPrefix(dotted); why != "" {
			w.dynamicAt(n, fmt.Sprintf("%s used as a value (%s)", dotted, why))
			return
		}
		w.unresolvedAt(n, w.p.exprText(n), "external reference")
	}
}

func implicitPrefix(dotted string) (string, string) {
	for prefix, why := range implicitPrefixes {
		if strings.HasPrefix(dotted, prefix) {
			return prefix, why
		}
	}
	return "", ""
}

func (w *walker) call(n *Node) {
	callee := n.Child("function")
	if callee == nil {
		return
	}
	callee = callee.Unparen()
	switch callee.Type {
	case "identifier":
		w.callName(n, callee)
	case "attribute":
		w.callAttribute(n, callee)
	}
}

func (w *walker) callName(call, id *Node) {
	ref := w.p.resolveExpr(id)
	w.claimed[id] = true
	switch ref.Kind {
	case refBuiltin:
		if reflective[ref.Dotted] {
			w.unresolvedAt(id, ref.Dotted, "reflection")
		}
	case refExternal:
		w.externalCall(call, id, ref.Dotted)
	case refDecl:
		w.callDecl(id, ref)
	case refLocal:
		for _, b := range ref.Binds {
			if b.Kind == bindDef {
				w.graph.Edge(ownerOf(call), b.Node, inLoop(call))
			}
		}
		if !localFunc(ref.Binds) {
			w.unresolvedAt(id, id.Text(), "value")
		}
	case refModule:
		w.unresolvedAt(id, id.Text(), "value")
	case refAmbiguous:
		w.unresolvedAt(id, id.Text(), "ambiguous name")
	default:
		w.unresolvedAt(id, id.Text(), "identifier")
	}
}

func (w *walker) callDecl(callee *Node, ref Ref) {
	for _, b := range ref.Binds {
		switch b.Kind {
		case bindDef, bindClass:
			w.declValue([]*Binding{b}, callee)
		case bindAssign:
			if b.Value != nil && b.Value.Unparen().Type == "lambda" {
				continue
			}
			w.unresolvedAt(callee, w.p.exprText(callee), "value")
		default:
			w.unresolvedAt(callee, w.p.exprText(callee), "value")
		}
	}
}

// localFunc says whether a local name is a nested function or a lambda, which the walk reads in place.
func localFunc(binds []*Binding) bool {
	for _, b := range binds {
		switch {
		case b.Kind == bindDef:
		case b.Kind == bindAssign && b.Value != nil && b.Value.Unparen().Type == "lambda":
		default:
			return false
		}
	}
	return len(binds) > 0
}

func (w *walker) callAttribute(call, callee *Node) {
	w.dangerAt(callee)
	object, attr := callee.Child("object"), callee.Child("attribute")
	name := attr.Text()
	obj := w.p.resolveExpr(object)
	if (obj.Kind == refDecl || obj.Kind == refLocal) && len(obj.Binds) == 1 {
		b := obj.Binds[0]
		switch {
		case w.paths[b] != nil:
			w.claimChain(callee)
			w.pathCall(call, name, w.paths[b])
			return
		case w.stores[b] != nil && name == "path" && !w.pathCalls[call]:
			w.claimChain(callee)
			w.warn("%s: assign store.path(\"/literal\") to a variable so the secrets read through it can be traced", w.p.pos(call))
			return
		case w.blobs[b] != nil || w.stores[b] != nil || b == w.router:
			return
		}
	}
	ref := w.p.resolveExpr(callee)
	switch ref.Kind {
	case refExternal:
		w.claimChain(callee)
		w.externalCall(call, callee, ref.Dotted)
		return
	case refDecl:
		w.claimChain(callee)
		w.callDecl(callee, ref)
		return
	case refModule:
		w.claimChain(callee)
		w.unresolvedAt(callee, w.p.exprText(callee), "value")
		return
	case refAmbiguous:
		w.claimChain(callee)
		w.unresolvedAt(callee, w.p.exprText(callee), "ambiguous name")
		return
	}
	if obj.Kind == refModule {
		w.unresolvedAt(callee, w.p.exprText(callee), "identifier")
		return
	}
	if targets := w.methodTargets(object, name); len(targets) > 0 {
		w.claimChain(callee)
		for _, t := range targets {
			w.walkFunc(t)
		}
		return
	}
	if len(w.classesOf(object, 0)) > 0 {
		w.claimChain(callee)
		w.unresolvedAt(attr, name, "function field")
		return
	}
	if w.declaresMethod(name) {
		w.claimChain(callee)
		w.unresolvedAt(attr, name, "method")
	}
}

func (w *walker) pathCall(call *Node, name string, pv *pathVar) {
	switch name {
	case "get":
		a, err := w.p.callArgs(call, "get")
		if err != nil {
			w.fail(err)
			return
		}
		node, err := w.p.take(a, call, 0, "name")
		if err != nil || node == nil || len(a.pos) > 1 {
			return
		}
		secret, ok, err := w.p.foldString(node)
		if err != nil {
			w.fail(err)
			return
		}
		if !ok {
			w.warn("%s: the secret name is not a literal, so no access to it is granted; name it with a string literal or a constant of this file", w.p.pos(node))
			return
		}
		w.setup.SecretUses = append(w.setup.SecretUses, SecretUse{Store: pv.store, Path: pv.path, At: w.p.pos(call), Name: secret})
		w.graph.Site(ownerOf(call), callgraph.Site{Kind: callgraph.KindSecret, Resource: strings.TrimRight(pv.path, "/") + "/" + secret, Operation: "get", At: w.p.pos(call)}, inLoop(call))
	case "env":
		w.fail(unsupported("secrets path .env (%s): a Python function reads its secrets itself", w.p.pos(call)))
	}
}

// externalCall reads a call of something outside the project.
func (w *walker) externalCall(call, callee *Node, dotted string) {
	switch {
	case envEscape(dotted) != "" && dotted != "os":
		w.dynamicAt(call, fmt.Sprintf("%s (%s)", dotted, envEscape(dotted)))
	case dotted == "os.getenv" || dotted == "os.getenvb":
		w.envKey(call, dotted, 0, "key", false, dotted == "os.getenv")
	case strings.HasPrefix(dotted, "os.environ."):
		member := strings.TrimPrefix(dotted, "os.environ.")
		switch required, named := environRead[member]; {
		case named:
			if member == "pop" || member == "__getitem__" {
				a, err := w.p.callArgs(call, member)
				required = err == nil && len(a.pos)+len(a.kw) == 1
			}
			w.envKey(call, dotted, 0, "key", required, true)
		case environWrite[member]:
		default:
			w.dynamicAt(call, dotted)
		}
	case strings.HasPrefix(dotted, "os.environb."):
		w.dynamicAt(call, dotted)
	case implicitEnv[dotted] != "":
		w.dynamicAt(call, fmt.Sprintf("%s (%s)", dotted, implicitEnv[dotted]))
	case dotted == "os.putenv" || dotted == "os.unsetenv":
	default:
		if _, why := implicitPrefix(dotted); why != "" {
			w.dynamicAt(call, fmt.Sprintf("%s (%s)", dotted, why))
		} else if !isPureStd(dotted) {
			w.unresolvedAt(callee, w.p.exprText(callee), "external")
		}
	}
}

// envKey records the variable a call reads by its first argument; a name that does not fold is a dynamic read.
func (w *walker) envKey(call *Node, dotted string, index int, keyword string, required, text bool) {
	a, err := w.p.callArgs(call, dotted)
	if err == nil {
		if node, terr := w.p.take(a, call, index, keyword); terr == nil && node != nil && text {
			key, ok, ferr := w.p.foldString(node)
			if ferr != nil {
				w.fail(ferr)
			}
			if ok {
				w.note(key, required, call)
				return
			}
		}
	}
	w.dynamicAt(call, dotted)
}

func (w *walker) environChain(n *Node) bool {
	if n == nil {
		return false
	}
	r := w.p.resolveExpr(n)
	return r.Kind == refExternal && r.Dotted == "os.environ"
}

func (w *walker) subscript(n *Node) {
	value := n.Child("value")
	if !w.environChain(value) {
		return
	}
	w.claimChain(value)
	parent := n.Parent
	if parent != nil && parent.Type == "delete_statement" || inStore(n) {
		return
	}
	key := n.Child("subscript")
	if key == nil {
		w.dynamicAt(n, "os.environ[...]")
		return
	}
	name, ok, err := w.p.foldString(key)
	if err != nil {
		w.fail(err)
		return
	}
	if !ok {
		w.dynamicAt(n, "os.environ[...]")
		return
	}
	w.note(name, true, n)
}

func (w *walker) comparison(n *Node) {
	var operands []*Node
	var ops []string
	for _, c := range n.Children {
		switch {
		case c.Field == "operators":
			ops = append(ops, strings.Join(strings.Fields(c.Text()), " "))
		case c.Named && c.Type != "comment":
			operands = append(operands, c)
		}
	}
	if len(operands) != 2 || len(ops) != 1 || ops[0] != "in" && ops[0] != "not in" || !w.environChain(operands[1]) {
		return
	}
	w.claimChain(operands[1])
	name, ok, err := w.p.foldString(operands[0])
	if err != nil {
		w.fail(err)
		return
	}
	if !ok {
		w.dynamicAt(n, "in os.environ")
		return
	}
	w.note(name, false, n)
}

// declaresMethod says whether any project class declares a method with that name.
func (w *walker) declaresMethod(name string) bool {
	if w.methods == nil {
		w.methods = map[string]bool{}
		for _, m := range w.p.Modules {
			if m.Root == nil {
				continue
			}
			m.Root.Walk(func(n *Node) bool {
				if n.Type == "function_definition" && enclosingClass(n) != nil {
					w.methods[n.Child("name").Text()] = true
				}
				return true
			})
		}
	}
	return w.methods[name]
}

// enclosingClass is the class whose body directly holds the function.
func enclosingClass(def *Node) *Node {
	n := def.Parent
	if n != nil && n.Type == "decorated_definition" {
		n = n.Parent
	}
	if n != nil && n.Type == "block" && n.Parent != nil && n.Parent.Type == "class_definition" {
		return n.Parent
	}
	return nil
}

// classMethods finds the methods of a class by name, looking in its project base classes too.
func (w *walker) classMethods(class *Node, name string, seen map[*Node]bool) []*Node {
	if seen[class] || len(seen) > 16 {
		return nil
	}
	seen[class] = true
	var out []*Node
	if body := class.Child("body"); body != nil {
		for _, c := range body.Children {
			def := c
			if c.Type == "decorated_definition" {
				def = c.Child("definition")
			}
			if def != nil && def.Type == "function_definition" && def.Child("name").Text() == name {
				out = append(out, def)
			}
		}
	}
	if len(out) > 0 {
		return out
	}
	if supers := class.Child("superclasses"); supers != nil {
		for _, base := range supers.NamedChildren() {
			if base.Type == "keyword_argument" {
				continue
			}
			ref := w.p.resolveExpr(base)
			for _, b := range ref.Binds {
				if ref.Kind == refDecl && b.Kind == bindClass {
					out = append(out, w.classMethods(b.Node, name, seen)...)
				}
			}
		}
	}
	return out
}

// methodTargets finds the methods `x.name` can be when the class of x is visible without type inference.
func (w *walker) methodTargets(x *Node, name string) []*Node {
	var out []*Node
	for _, class := range w.classesOf(x, 0) {
		out = append(out, w.classMethods(class, name, map[*Node]bool{})...)
	}
	return out
}

// classesOf names the project classes of a receiver: self or cls in a method, a variable assigned from a class call, or
// a parameter or variable annotated with a class.
func (w *walker) classesOf(x *Node, depth int) []*Node {
	x = x.Unparen()
	if depth > 4 {
		return nil
	}
	switch x.Type {
	case "call":
		return w.classOfCallee(x.Child("function"))
	case "identifier":
	default:
		return nil
	}
	scope, binds := w.p.lookup(x, x.Text())
	if scope == nil || len(binds) != 1 {
		return nil
	}
	b := binds[0]
	switch b.Kind {
	case bindParam:
		def := scope.Node
		if def.Type == "function_definition" {
			if class := enclosingClass(def); class != nil && firstParam(def) == b.Node {
				return []*Node{class}
			}
		}
		return w.classOfAnnotation(b.Node)
	case bindAssign:
		if b.Value != nil && b.Value.Type == "call" {
			return w.classOfCallee(b.Value.Child("function"))
		}
		if b.Node.Type == "assignment" {
			if t := b.Node.Child("type"); t != nil {
				return w.classOfExpr(t)
			}
		}
	}
	return nil
}

func firstParam(def *Node) *Node {
	params := def.Child("parameters")
	if params == nil {
		return nil
	}
	for _, c := range params.Children {
		switch c.Type {
		case "identifier":
			return c
		case "typed_parameter":
			for _, cc := range c.Children {
				if cc.Type == "identifier" {
					return cc
				}
			}
		case "default_parameter", "typed_default_parameter":
			return c.Child("name")
		}
		if c.Named {
			return nil
		}
	}
	return nil
}

func (w *walker) classOfCallee(callee *Node) []*Node {
	if callee == nil {
		return nil
	}
	return w.classOfExpr(callee)
}

func (w *walker) classOfExpr(e *Node) []*Node {
	if e.Type == "type" {
		for _, c := range e.NamedChildren() {
			return w.classOfExpr(c)
		}
		return nil
	}
	ref := w.p.resolveExpr(e)
	var out []*Node
	if ref.Kind == refDecl {
		for _, b := range ref.Binds {
			if b.Kind == bindClass {
				out = append(out, b.Node)
			}
		}
	}
	return out
}

func (w *walker) classOfAnnotation(param *Node) []*Node {
	parent := param.Parent
	if parent == nil {
		return nil
	}
	switch parent.Type {
	case "typed_parameter", "typed_default_parameter":
		if t := parent.Child("type"); t != nil {
			return w.classOfExpr(t)
		}
	}
	return nil
}
