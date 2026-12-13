package pyfront

import (
	"fmt"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/elaous/cloudgear/cli/internal/analyze/callgraph"
	"github.com/elaous/cloudgear/cli/internal/confine"
)

// Artifact is the zip a router names with artifact=.
type Artifact struct {
	At, Raw, Architecture, Name, Runtime, Handler string
	// Abs is the zip's absolute path.
	Abs string
}

// Blob is a BlobStore declaration.
type Blob struct {
	At, File            string
	Line                int
	Provider, URI, Path string
	Region              string
	HasRegion           bool
	bind                *Binding
}

// SecretStore is a SecretStore declaration.
type SecretStore struct {
	At, Provider, Service, Region, KMSKey string
	bind                                  *Binding
}

// Schedule is a route's schedule= entry.
type Schedule struct {
	At, Expression string
	Query          [][2]string
}

// Event is a route's on= entry.
type Event struct{ At, Type string }

// Route is a Router.url registration.
type Route struct {
	At, Method, Path, Name string
	Public                 bool
	Schedules              []Schedule
	Events                 []Event
	// handler is the handler expression, and def the decorated function when the route is a decorator.
	handler *Node
	def     *Node
}

// Router is the Router declaration.
type Router struct {
	At, File, Provider string
	Line               int
	Artifact           *Artifact
	bind               *Binding
}

// Setup is everything the front end reads from the project.
type Setup struct {
	Router  *Router
	Blobs   []*Blob
	Secrets []*SecretStore
	Routes  []*Route
	// Uses, SecretUses and Warnings come from walking the handlers' code.
	Uses       []*BlobUse
	SecretUses []SecretUse
	// Calls counts the store calls of the handlers' code.
	Calls    []callgraph.Call
	Warnings []string
	Env      EnvUse
	// Root and EntryDir are the physical paths of the project root and of the setup file's directory.
	Root, EntryDir string
	// EntryModule is the import name of the setup file.
	EntryModule string
	// EntryBindsHandler says whether the setup file binds the name handler at module level.
	EntryBindsHandler bool
}

// maxRoutes and maxDecls bound what one setup may declare, as the derivation compares them pairwise.
const (
	maxRoutes = 5000
	maxDecls  = 2000
)

const newHint = "assign %s(...) to a module-level name, as in `x = %s(...)`, so its usage can be traced"

var libClasses = map[string]string{
	"cloudgear.functions.Router": "router", "cloudgear.blob.BlobStore": "blob", "cloudgear.BlobStore": "blob",
	"cloudgear.secrets.SecretStore": "secrets", "cloudgear.SecretStore": "secrets",
}

var libNames = map[string]string{"router": "Router", "blob": "BlobStore", "secrets": "SecretStore"}

// runtimeOnlyOptions configure calls and local serving, not the deployment.
var runtimeOnlyOptions = map[string]bool{
	"mode": true, "endpoints": true, "endpoints_file": true, "authentication": true, "credentials": true, "region": true,
	"token_header": true, "timeout": true,
}

var routerMembers = map[string]bool{
	"url": true, "urls": true, "url_from": true, "fetch": true, "fetch_path": true, "fetch_via": true, "listen": true, "close": true,
	"routes": true, "mode": true, "lambda_handler": true, "gcp_handler": true, "handle": true, "provider": true,
}

type newCall struct {
	kind string
	call *Node
	bind *Binding
}

// Read finds the declarations, the routes and the code they reach.
func (p *Project) Read() (result *Setup, err error) {
	defer recoverTo(&err)
	setup := &Setup{Root: p.Root, EntryDir: p.Dir, EntryModule: p.Entry.Name}
	if p.Entry.Root != nil {
		setup.EntryBindsHandler = len(p.scopeOf(p.Entry.Root).names["handler"]) > 0
	}
	var news []*newCall
	for _, m := range p.Modules {
		if m.Root == nil {
			continue
		}
		found, err := p.findNews(m)
		if err != nil {
			return nil, err
		}
		news = append(news, found...)
	}
	if len(news) > maxDecls {
		return nil, fmt.Errorf("the setup declares more than %d routers and stores", maxDecls)
	}
	var routers []*newCall
	blobs := map[*Binding]*Blob{}
	stores := map[*Binding]*SecretStore{}
	skip := map[*Node]bool{}
	for _, n := range news {
		switch n.kind {
		case "router":
			routers = append(routers, n)
		case "blob":
			b, err := p.readBlob(n, skip)
			if err != nil {
				return nil, err
			}
			blobs[n.bind] = b
			setup.Blobs = append(setup.Blobs, b)
		case "secrets":
			s, err := p.readSecretStore(n, skip)
			if err != nil {
				return nil, err
			}
			stores[n.bind] = s
			setup.Secrets = append(setup.Secrets, s)
		}
	}
	switch {
	case len(routers) == 0:
		return nil, fmt.Errorf("No Router(...) found in %s or its imports", p.rel(p.Dir))
	case len(routers) > 1:
		var places []string
		for _, r := range routers {
			places = append(places, p.pos(r.call))
		}
		return nil, fmt.Errorf("Only one Router per app is supported, found: %s", strings.Join(places, ", "))
	}
	router, err := p.readRouter(routers[0], skip)
	if err != nil {
		return nil, err
	}
	setup.Router = router
	if err := p.readRoutes(setup, routers[0].bind, skip); err != nil {
		return nil, err
	}
	if len(setup.Routes) == 0 {
		return nil, fmt.Errorf("%s: the router has no .url(...) routes", router.At)
	}
	return setup, p.scan(setup, routers[0].bind, blobs, stores, skip)
}

func (p *Project) libKind(callee *Node) string {
	if r := p.resolveExpr(callee); r.Kind == refExternal {
		return libClasses[r.Dotted]
	}
	return ""
}

// findNews finds the library declarations of a module and refuses every other use of a library class.
func (p *Project) findNews(m *Module) ([]*newCall, error) {
	var out []*newCall
	var failure error
	calleeOK := map[*Node]bool{}
	m.Root.Walk(func(n *Node) bool {
		if failure != nil {
			return false
		}
		switch n.Type {
		case "import_statement", "import_from_statement", "type":
			return false
		case "call":
			callee := n.Child("function")
			kind := p.libKind(callee)
			if kind == "" {
				return true
			}
			bind := p.declBinding(n)
			if bind == nil {
				failure = fmt.Errorf("%s: "+newHint, p.pos(n), libNames[kind], libNames[kind])
				return false
			}
			out = append(out, &newCall{kind: kind, call: n, bind: bind})
			calleeOK[callee] = true
			return true
		case "identifier", "attribute":
			if n.Type == "identifier" && !isLoad(n) || calleeOK[n] {
				return true
			}
			if r := p.resolveExpr(n); r.Kind == refExternal && libClasses[r.Dotted] != "" {
				if n.Parent != nil && n.Parent.Type == "attribute" && n.Field == "object" {
					return true
				}
				failure = fmt.Errorf("%s: %s is used as a value; call it in an assignment to a module-level name so its usage can be traced", p.pos(n), n.Text())
				return false
			}
		}
		return true
	})
	return out, failure
}

// declBinding is the module-level binding of `name = call`, when the call is the whole right side and the name is
// bound nowhere else in the module.
func (p *Project) declBinding(call *Node) *Binding {
	assign := call.Parent
	if assign == nil || assign.Type != "assignment" || assign.Child("right") != call {
		return nil
	}
	left := assign.Child("left")
	stmt := assign.Parent
	if left == nil || left.Type != "identifier" || stmt == nil || stmt.Type != "expression_statement" || stmt.Parent == nil || stmt.Parent.Type != "module" {
		return nil
	}
	binds := p.scopeOf(stmt.Parent).names[left.Text()]
	if len(binds) != 1 || binds[0].Node != assign {
		return nil
	}
	return binds[0]
}

// args holds the positional and keyword arguments of a call.
type args struct {
	pos []*Node
	kw  map[string]*Node
	// order is the keywords in source order.
	order []string
}

func (p *Project) callArgs(call *Node, what string) (*args, error) {
	out := &args{kw: map[string]*Node{}}
	list := call.Child("arguments")
	if list == nil || list.Type != "argument_list" {
		return nil, fmt.Errorf("%s: %s must be called with parenthesized arguments", p.pos(call), what)
	}
	for _, c := range list.NamedChildren() {
		switch c.Type {
		case "keyword_argument":
			name, v := c.Child("name"), c.Child("value")
			if name == nil || v == nil {
				return nil, fmt.Errorf("%s: this argument cannot be read", p.pos(c))
			}
			if _, dup := out.kw[name.Text()]; dup {
				return nil, fmt.Errorf("%s: %s is given twice", p.pos(c), name.Text())
			}
			out.kw[name.Text()] = v
			out.order = append(out.order, name.Text())
		case "list_splat", "dictionary_splat":
			return nil, fmt.Errorf("%s: %s cannot take a spread argument", p.pos(c), what)
		case "generator_expression":
			return nil, fmt.Errorf("%s: %s cannot take a generator argument", p.pos(c), what)
		default:
			if len(out.kw) > 0 {
				return nil, fmt.Errorf("%s: a positional argument follows a keyword argument", p.pos(c))
			}
			out.pos = append(out.pos, c)
		}
	}
	return out, nil
}

// take returns the argument at a position or given by name; it is an error to give both.
func (p *Project) take(a *args, call *Node, index int, name string) (*Node, error) {
	var byPos *Node
	if index >= 0 && index < len(a.pos) {
		byPos = a.pos[index]
	}
	byName := a.kw[name]
	if byPos != nil && byName != nil {
		return nil, fmt.Errorf("%s: %s is given twice", p.pos(call), name)
	}
	if byPos != nil {
		return byPos, nil
	}
	return byName, nil
}

func isNone(n *Node) bool { return n != nil && n.Type == "none" }

func (p *Project) readBlob(n *newCall, skip map[*Node]bool) (*Blob, error) {
	call := n.call
	at := p.pos(call)
	file, line := p.location(call)
	b := &Blob{At: at, File: file, Line: line, bind: n.bind}
	a, err := p.callArgs(call, "BlobStore")
	if err != nil {
		return nil, err
	}
	if len(a.pos) > 2 {
		return nil, fmt.Errorf("%s: BlobStore takes a provider and a URI, and the rest by keyword", at)
	}
	for _, name := range a.order {
		switch name {
		case "provider", "uri", "path", "region":
		case "driver":
			return nil, unsupported("BlobStore driver= (%s): a custom driver cannot be read", p.pos(a.kw[name]))
		default:
			return nil, unsupported("BlobStore option %s (%s)", name, p.pos(a.kw[name]))
		}
	}
	providerNode, err := p.take(a, call, 0, "provider")
	if err != nil {
		return nil, err
	}
	uriNode, err := p.take(a, call, 1, "uri")
	if err != nil {
		return nil, err
	}
	if providerNode == nil || uriNode == nil {
		return nil, fmt.Errorf("%s: BlobStore needs a provider and a URI", at)
	}
	if b.Provider, err = p.fold(providerNode, "BlobStore provider"); err != nil {
		return nil, err
	}
	if b.URI, err = p.fold(uriNode, "BlobStore URI"); err != nil {
		return nil, err
	}
	if v := a.kw["path"]; v != nil {
		if b.Path, err = p.fold(v, "BlobStore path"); err != nil {
			return nil, err
		}
	}
	if v := a.kw["region"]; v != nil && !isNone(v) {
		if b.Region, err = p.fold(v, "BlobStore region"); err != nil {
			return nil, err
		}
		b.HasRegion = true
	}
	skip[call] = true
	return b, nil
}

func (p *Project) readSecretStore(n *newCall, skip map[*Node]bool) (*SecretStore, error) {
	call := n.call
	s := &SecretStore{At: p.pos(call), bind: n.bind}
	a, err := p.callArgs(call, "SecretStore")
	if err != nil {
		return nil, err
	}
	if len(a.pos) > 1 {
		return nil, fmt.Errorf("%s: SecretStore takes a provider, and the rest by keyword", s.At)
	}
	for _, name := range a.order {
		switch name {
		case "provider", "service", "region", "kms_key":
		case "driver":
			return nil, unsupported("SecretStore driver= (%s): a custom driver cannot be read", p.pos(a.kw[name]))
		default:
			return nil, unsupported("SecretStore option %s (%s)", name, p.pos(a.kw[name]))
		}
	}
	providerNode, err := p.take(a, call, 0, "provider")
	if err != nil {
		return nil, err
	}
	if providerNode == nil {
		return nil, fmt.Errorf("%s: SecretStore needs a provider", s.At)
	}
	if s.Provider, err = p.fold(providerNode, "SecretStore provider"); err != nil {
		return nil, err
	}
	fields := []struct {
		name, what string
		into       *string
	}{{"service", "SecretStore service", &s.Service}, {"region", "SecretStore region", &s.Region}, {"kms_key", "SecretStore KMS key", &s.KMSKey}}
	for _, f := range fields {
		if v := a.kw[f.name]; v != nil && !isNone(v) {
			if *f.into, err = p.fold(v, f.what); err != nil {
				return nil, err
			}
		}
	}
	skip[call] = true
	return s, nil
}

var (
	entryPoint    = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]{0,127}$`)
	lambdaHandler = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*(\.[A-Za-z_][A-Za-z0-9_]*)+$`)
	runtimeName   = regexp.MustCompile(`^python3\.[0-9]{1,2}$`)
)

func (p *Project) readRouter(n *newCall, skip map[*Node]bool) (*Router, error) {
	call := n.call
	file, line := p.location(call)
	r := &Router{At: p.pos(call), File: file, Line: line, bind: n.bind}
	a, err := p.callArgs(call, "Router")
	if err != nil {
		return nil, err
	}
	if len(a.pos) > 1 {
		return nil, fmt.Errorf("%s: Router takes the provider positionally and the rest by keyword", r.At)
	}
	providerNode, err := p.take(a, call, 0, "provider")
	if err != nil {
		return nil, err
	}
	if providerNode == nil {
		return nil, fmt.Errorf("%s: Router provider must be a string literal, got: nothing", r.At)
	}
	if r.Provider, err = p.fold(providerNode, "Router provider"); err != nil {
		return nil, err
	}
	skip[providerNode] = true
	artifact := &Artifact{At: r.At}
	known := map[string]*string{"artifact": &artifact.Raw, "architecture": &artifact.Architecture, "function_name": &artifact.Name, "runtime": &artifact.Runtime, "handler": &artifact.Handler}
	for _, name := range a.order {
		v := a.kw[name]
		switch {
		case name == "provider":
		case known[name] != nil:
			if isNone(v) {
				skip[v] = true
				continue
			}
			what := map[string]string{"artifact": "the artifact path", "architecture": "the artifact architecture", "function_name": "the function name", "runtime": "the runtime", "handler": "the handler"}[name]
			if *known[name], err = p.fold(v, what); err != nil {
				return nil, err
			}
			skip[v] = true
		case name == "authenticate":
			return nil, unsupported("Router authenticate= (%s): no verifying runtime exists for a Python function yet", p.pos(v))
		case name == "rate_limit":
			return nil, unsupported("Router rate_limit= (%s)", p.pos(v))
		case runtimeOnlyOptions[name]:
		default:
			return nil, unsupported("Router option %s (%s)", name, p.pos(a.kw[name]))
		}
	}
	artifactNode := a.kw["artifact"]
	if artifactNode == nil || isNone(artifactNode) {
		for _, name := range []string{"architecture", "function_name", "runtime", "handler"} {
			if v := a.kw[name]; v != nil && !isNone(v) {
				return nil, fmt.Errorf("%s: %s= needs artifact= naming the zip you built from this program", p.pos(v), name)
			}
		}
		return r, nil
	}
	if artifact.Raw == "" {
		return nil, fmt.Errorf("%s: the artifact path must not be empty", p.pos(artifactNode))
	}
	if err := p.checkArtifact(artifact, artifactNode, call, r.Provider); err != nil {
		return nil, err
	}
	r.Artifact = artifact
	return r, nil
}

func (p *Project) checkArtifact(art *Artifact, node, call *Node, provider string) error {
	if art.Architecture != "" && art.Architecture != "x86_64" && art.Architecture != "arm64" {
		return fmt.Errorf(`%s: the artifact architecture must be "x86_64" or "arm64", got "%s"`, p.pos(call.Child("arguments")), art.Architecture)
	}
	if art.Runtime != "" && !runtimeName.MatchString(art.Runtime) {
		return fmt.Errorf(`%s: the runtime "%s" must look like "python3.13"`, p.pos(call.Child("arguments")), art.Runtime)
	}
	if art.Handler != "" && provider == "gcp" {
		if !entryPoint.MatchString(art.Handler) {
			return fmt.Errorf(`%s: the handler "%s" must be the name of the function in main.py`, p.pos(call.Child("arguments")), art.Handler)
		}
	} else if art.Handler != "" && (!lambdaHandler.MatchString(art.Handler) || len(art.Handler) > 128) {
		return fmt.Errorf(`%s: the handler "%s" must be "module.function", with identifiers for names`, p.pos(call.Child("arguments")), art.Handler)
	}
	joined := art.Raw
	if !filepath.IsAbs(joined) {
		joined = filepath.Dir(call.Mod.Path) + string(filepath.Separator) + filepath.FromSlash(art.Raw)
	}
	abs, err := confine.Within(p.Root, joined)
	if err != nil {
		return fmt.Errorf(`%s: the artifact "%s" must be inside the project: %w`, p.pos(node), art.Raw, err)
	}
	art.Abs = abs
	return nil
}

var urlScheme = regexp.MustCompile(`(?i)^[a-z][a-z\d+.-]*://`)

func (p *Project) readRoutes(setup *Setup, router *Binding, skip map[*Node]bool) error {
	for _, m := range p.Modules {
		if m.Root == nil {
			continue
		}
		var failure error
		m.Root.Walk(func(n *Node) bool {
			if failure != nil {
				return false
			}
			switch n.Type {
			case "import_statement", "import_from_statement", "type":
				return false
			case "attribute":
				attr := n.Child("attribute")
				if attr == nil || !p.isRouter(n.Child("object"), router) {
					return true
				}
				call := n.Parent
				isCallee := call != nil && call.Type == "call" && call.Child("function") == n
				switch {
				case attr.Text() == "foreign":
					failure = unsupported("Router.foreign (%s); declare the zip with the artifact option of Router", p.pos(n))
				case attr.Text() == "url" && !isCallee:
					failure = fmt.Errorf("%s: router.url must be called, as in router.url(\"GET\", \"/path\", handler)", p.pos(n))
				case attr.Text() == "url":
					route, err := p.readRoute(call, skip)
					if err == nil && len(setup.Routes) >= maxRoutes {
						err = fmt.Errorf("%s: the setup declares more than %d routes", p.pos(call), maxRoutes)
					}
					if err != nil {
						failure = err
					} else {
						setup.Routes = append(setup.Routes, route)
					}
				}
			}
			return failure == nil
		})
		if failure != nil {
			return failure
		}
	}
	return nil
}

func (p *Project) isRouter(n *Node, router *Binding) bool {
	if n == nil {
		return false
	}
	r := p.resolveExpr(n)
	return r.Kind == refDecl && len(r.Binds) == 1 && r.Binds[0] == router
}

var methodNames = map[string]bool{"GET": true, "POST": true, "PUT": true, "PATCH": true, "DELETE": true, "HEAD": true, "OPTIONS": true, "*": true}

func (p *Project) readRoute(call *Node, skip map[*Node]bool) (*Route, error) {
	at := p.pos(call)
	a, err := p.callArgs(call, "url")
	if err != nil {
		return nil, err
	}
	if len(a.pos) > 3 {
		return nil, fmt.Errorf("%s: url takes a method, a path and a handler, and the rest by keyword", at)
	}
	for _, name := range a.order {
		switch name {
		case "method", "path", "handler", "name", "public", "request", "schedule", "on":
		default:
			return nil, unsupported("Router.url option %s (%s)", name, p.pos(a.kw[name]))
		}
	}
	r := &Route{At: at}
	methodNode, err := p.take(a, call, 0, "method")
	if err != nil {
		return nil, err
	}
	pathNode, err := p.take(a, call, 1, "path")
	if err != nil {
		return nil, err
	}
	handler, err := p.take(a, call, 2, "handler")
	if err != nil {
		return nil, err
	}
	if methodNode == nil || pathNode == nil {
		return nil, fmt.Errorf("%s: url needs a method and a path", at)
	}
	decorator := call.Parent
	if decorator != nil && decorator.Type == "decorator" && decorator.Parent != nil && decorator.Parent.Type == "decorated_definition" {
		def := decorator.Parent.Child("definition")
		if handler != nil {
			return nil, fmt.Errorf("%s: a route used as a decorator must not also pass a handler", at)
		}
		if def == nil || def.Type != "function_definition" {
			return nil, fmt.Errorf("%s: a route decorator must decorate a function", at)
		}
		r.def = def
	} else if handler == nil {
		return nil, fmt.Errorf("%s: url without a handler must be used directly as a decorator", at)
	}
	r.handler = handler
	method, err := p.fold(methodNode, "the route method")
	if err != nil {
		return nil, err
	}
	r.Method = method
	if method != "*" {
		r.Method = strings.ToUpper(method)
	}
	if !methodNames[r.Method] {
		return nil, fmt.Errorf(`%s: unsupported HTTP method "%s", expected one of GET, POST, PUT, PATCH, DELETE, HEAD, OPTIONS or "*"`, p.pos(methodNode), method)
	}
	if r.Path, err = p.fold(pathNode, "the route path"); err != nil {
		return nil, err
	}
	if !strings.HasPrefix(r.Path, "/") {
		return nil, fmt.Errorf(`%s: route path "%s" must start with "/"`, p.pos(pathNode), r.Path)
	}
	for _, name := range []string{"public", "request"} {
		v := a.kw[name]
		if v == nil {
			continue
		}
		flag, err := p.foldBool(v, "the "+name+" option")
		if err != nil {
			return nil, err
		}
		if name == "public" {
			r.Public = flag
		}
	}
	explicit := false
	if v := a.kw["name"]; v != nil {
		explicit = true
		if r.Name, err = p.fold(v, "the route name"); err != nil {
			return nil, err
		}
		if r.Name == "" || strings.HasPrefix(r.Name, "/") || strings.HasPrefix(r.Name, `\`) || urlScheme.MatchString(r.Name) {
			return nil, fmt.Errorf(`%s: the route name "%s" must not be empty, start with "/" or "\" or look like a URL`, p.pos(v), r.Name)
		}
	}
	if !explicit {
		if r.Name, err = p.defaultRouteName(r, call); err != nil {
			return nil, err
		}
	}
	if v := a.kw["schedule"]; v != nil && !isNone(v) {
		if r.Schedules, err = p.readSchedules(v); err != nil {
			return nil, err
		}
	}
	if v := a.kw["on"]; v != nil && !isNone(v) {
		if r.Events, err = p.readEvents(v); err != nil {
			return nil, err
		}
	}
	return r, nil
}

// defaultRouteName is the handler's __name__, as the runtime names a route; "" (the method and path) for a lambda.
func (p *Project) defaultRouteName(r *Route, call *Node) (string, error) {
	var def *Node
	switch {
	case r.def != nil:
		def = r.def
	case r.handler.Unparen().Type == "lambda":
		return "", nil
	default:
		ref := p.resolveExpr(r.handler)
		if ref.Kind == refDecl && len(ref.Binds) == 1 && ref.Binds[0].Kind == bindDef {
			def = ref.Binds[0].Node
		}
	}
	if def == nil {
		return "", nil
	}
	if parent := def.Parent; parent != nil && parent.Type == "decorated_definition" {
		extra := 0
		for _, c := range parent.Children {
			if c.Type == "decorator" {
				extra++
			}
		}
		if extra > 1 || r.def == nil && extra > 0 {
			return "", fmt.Errorf("%s: the handler has decorators besides the route, so its name cannot be read; pass name=", p.pos(call))
		}
	}
	return def.Child("name").Text(), nil
}

func (p *Project) readSchedules(n *Node) ([]Schedule, error) {
	n = n.Unparen()
	if n.Type == "list" {
		var out []Schedule
		for _, c := range n.NamedChildren() {
			s, err := p.readSchedule(c)
			if err != nil {
				return nil, err
			}
			out = append(out, s)
		}
		return out, nil
	}
	s, err := p.readSchedule(n)
	return []Schedule{s}, err
}

func (p *Project) readSchedule(n *Node) (Schedule, error) {
	n = n.Unparen()
	s := Schedule{At: p.pos(n)}
	if n.Type != "tuple" {
		var err error
		s.Expression, err = p.fold(n, "the cron expression")
		return s, err
	}
	items := n.NamedChildren()
	if len(items) != 2 {
		return s, fmt.Errorf("%s: a schedule tuple is (cron, query)", s.At)
	}
	var err error
	if s.Expression, err = p.fold(items[0], "the cron expression"); err != nil {
		return s, err
	}
	dict := items[1].Unparen()
	if dict.Type != "dictionary" {
		return s, fmt.Errorf("%s: the schedule query must be a dict literal", p.pos(items[1]))
	}
	for _, c := range dict.NamedChildren() {
		if c.Type != "pair" {
			return s, fmt.Errorf("%s: the schedule query must hold key: value pairs", p.pos(c))
		}
		key, err := p.fold(c.Child("key"), "a schedule query name")
		if err != nil {
			return s, err
		}
		value, err := p.fold(c.Child("value"), "a schedule query value")
		if err != nil {
			return s, err
		}
		s.Query = append(s.Query, [2]string{key, value})
	}
	return s, nil
}

func (p *Project) readEvents(n *Node) ([]Event, error) {
	n = n.Unparen()
	if n.Type == "list" || n.Type == "tuple" {
		var out []Event
		for _, c := range n.NamedChildren() {
			t, err := p.fold(c, "the event type")
			if err != nil {
				return nil, err
			}
			out = append(out, Event{At: p.pos(c), Type: t})
		}
		return out, nil
	}
	t, err := p.fold(n, "the event type")
	return []Event{{At: p.pos(n), Type: t}}, err
}
