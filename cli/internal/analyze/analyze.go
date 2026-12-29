// Package analyze reads a TypeScript setup and finds what it declares: the router, its routes and the functions
// they name. What it cannot read is
// reported as *Unsupported, never guessed.
package analyze

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"unicode/utf16"

	"github.com/elaous/cloudgear/cli/internal/analyze/tsfront"
	"github.com/elaous/cloudgear/cli/internal/jsonx"
)

// Unsupported marks a construct the Go analyzer has not been ported for yet.
type Unsupported struct{ What string }

func (u *Unsupported) Error() string { return "not supported by the Go analyzer yet: " + u.What }

func unsupported(format string, args ...any) error {
	return &Unsupported{What: fmt.Sprintf(format, args...)}
}

type Route struct{ Method, Path, Name string }

type Function struct {
	Name         string
	DeclaredName string
	// File is relative to the project root, as the analyzer reports it.
	File       string
	ExportName string
	Member     string
	InputType  string
	HasInput   bool
	Routes     []Route
	Uses       []Use
	Secrets    []SecretBinding
	Policies   []Policy
	Schedules  []Schedule
	Events     []EventTrigger
	// Publishes are the buses the function publishes to, sorted.
	Publishes []string
	// Caches are the caches the function uses, sorted.
	Caches []string
	// Tables are the tables the function uses, sorted.
	Tables []string
	// Mails are the domains of the Mailers the function uses, sorted.
	Mails []string
	Calls []StoreCall
	// Include are the files added to the package; PassRequest hands the function the raw request; ResponseKind is
	// "helper" or "writer" when the function answers through a response object.
	Include []IncludeFile
	// Options are the function's own options: the router's functionOptions overridden by the routes' options.
	Options []Option
	// Anonymous marks a function whose routes are all public, when the router verifies tokens.
	Anonymous bool
	// OpenURL marks a function whose URL takes calls without AWS signing.
	OpenURL      bool
	PassRequest  bool
	ResponseKind string
	// Source is where the function is declared.
	Source SourceRef
	// scan is the front end's handle for the environment scan; nil for a foreign function.
	scan any
	// bundle are the app files the function's bundle holds; only their classes can implement what it calls.
	bundle map[*tsfront.File]bool
	// Foreign is set for a function that is a prebuilt zip.
	Foreign *Foreign
}

type Model struct {
	Provider      string
	Authenticated string
	Resources     []*Resource
	Functions     []*Function
	Region        string
	OptionalEnv   []string
	// FunctionOptions are the router's functionOptions, which every function gets.
	FunctionOptions []Option
	// Buses are the buses used by a trigger or a publish, in the order they were first used.
	Buses  []*Bus
	Caches []*Cache
	// Mailers are the declared Mailers.
	Mailers []*Mailer
	Tables  []*Table
	// Zones are the hosted zones the project creates.
	Zones        []Zone
	Instances    []*Instance
	Databases    []*Database
	Registries   []*Registry
	Streams      []*Stream
	Certificates []*Certificate
	CDNs         []*CDN
	API          *API
	Warnings     []string
	// Notices never fail a build.
	Notices []string

	routerNetwork     []Option
	routerSetsProject bool
	routerSecrets     []SecretBinding
	routerPolicies    []Policy
	hasAuthenticate   bool
	hasRateLimit      bool
	// publicOrder lists "METHOD path" in registration order; publicOf says whether each is public.
	publicOrder []string
	publicOf    map[string]bool
	// jwt is jwtAuth(...) on the router; JWT is it when a cert or CDN lets it run.
	jwt       *JwtSettings
	verifying bool
	JWT       *JwtSettings
}

type Analyzer struct {
	P *tsfront.Project
	// deep counts traces under way from a module namespace used as a value, where any method of a class reached
	// may run.
	deep int
	// bundle are the files the function being traced imports; only their classes can implement what it calls.
	bundle map[*tsfront.File]bool
	// Root is the working directory: paths in messages are relative to it.
	Root string
	// Env is the environment setup code can read; unused until a construct needs it.
	Env map[string]string
	// Build runs a site's build command in the project root; nil leaves it unrun.
	Build func(command, dir string) error

	files []*tsfront.File
	// resourceFree holds while tracing a function no resource can reach.
	resourceFree bool
	loadTimes    map[*tsfront.File][]*tsfront.Node
	skipped      map[*tsfront.Node][]*tsfront.Node
	handedOver   map[*tsfront.Node]bool
	loading      int
	loaderReads  map[*tsfront.Node]loaderReads
	keyLoaders   map[string]bool
	argLoaders   map[*tsfront.Node]bool
	program      []*tsfront.File
	stores       map[*tsfront.Node]*Store
	// secretStores are the SecretStore variables, by declarator.
	secretStores map[*tsfront.Node]*secretStore
	policies     map[*tsfront.Node]*Policy
	buses        map[*tsfront.Node]*Bus
	caches       map[*tsfront.Node]*Cache
	mailers      map[*tsfront.Node]*Mailer
	tables       map[*tsfront.Node]*Table
	zones        map[string]Zone
	model        *Model
	declared     map[string]bool
}

var routeMethods = map[string]bool{"GET": true, "POST": true, "PUT": true, "PATCH": true, "DELETE": true, "HEAD": true, "OPTIONS": true, "*": true}

const methodList = "GET, POST, PUT, PATCH, DELETE, HEAD, OPTIONS"

func (a *Analyzer) rel(path string) string {
	r, err := filepath.Rel(a.Root, path)
	if err != nil || r == "" {
		return path
	}
	return filepath.ToSlash(r)
}

func (a *Analyzer) where(n *tsfront.Node) string {
	return fmt.Sprintf("%s:%d", a.rel(n.File.Path), n.Line())
}

// closure loads the entry and every project file its imports reach. Two orders matter to the output: the
// compiler's program order (a file after what it imports) fixes the order references are found in, and ts-morph's
// project order (by directory depth, directory, then name) fixes the order `new` expressions are found in.
func (a *Analyzer) closure(entry string) error {
	seen := map[string]bool{}
	var visit func(path string) error
	visit = func(path string) error {
		if seen[path] {
			return nil
		}
		seen[path] = true
		f := a.P.Load(path)
		if f == nil {
			return fmt.Errorf("cannot read %s", a.rel(path))
		}
		for _, spec := range append(moduleSpecifiers(f), requiredSpecifiers(f)...) {
			if target := a.P.Resolve(path, spec); target != "" && a.P.IsAppFile(target) {
				if err := visit(target); err != nil {
					return err
				}
			}
		}
		if a.P.IsAppFile(path) {
			a.program = append(a.program, f)
		}
		return nil
	}
	if err := visit(entry); err != nil {
		return err
	}
	scanned := map[string]bool{}
	for added := true; added; {
		added = false
		for _, f := range append([]*tsfront.File{}, a.program...) {
			if scanned[f.Path] {
				continue
			}
			scanned[f.Path] = true
			var scripts []string
			f.Root.Walk(func(n *tsfront.Node) bool {
				if n.Type == "call_expression" {
					if script := a.scriptOf(n); script != "" && !seen[script] {
						if _, err := os.Stat(script); err == nil {
							scripts = append(scripts, script)
						}
					}
				}
				return true
			})
			for _, script := range scripts {
				if info, err := os.Stat(script); err == nil && info.IsDir() {
					return fmt.Errorf("EISDIR: illegal operation on a directory, read")
				}
				if !seen[script] {
					if err := visit(script); err != nil {
						return err
					}
					added = true
				}
			}
		}
	}
	a.files = append([]*tsfront.File{}, a.program...)
	sort.SliceStable(a.files, func(i, j int) bool { return projectBefore(a.files[i].Path, a.files[j].Path) })
	return nil
}

// projectBefore orders files the way ts-morph lists a project's source files.
func projectBefore(x, y string) bool {
	dx, dy := filepath.Dir(x), filepath.Dir(y)
	if dx != dy {
		sx, sy := strings.Split(dx, string(filepath.Separator)), strings.Split(dy, string(filepath.Separator))
		if len(sx) != len(sy) {
			return len(sx) < len(sy)
		}
		for i := range sx {
			if sx[i] != sy[i] {
				return localeLess(sx[i], sy[i])
			}
		}
	}
	return localeLess(filepath.Base(x), filepath.Base(y))
}

// localeLess approximates a locale comparison: case-insensitive, then lower case first.
func localeLess(a, b string) bool {
	la, lb := strings.ToLower(a), strings.ToLower(b)
	if la != lb {
		return la < lb
	}
	return a > b
}

// moduleSpecifiers lists what a file imports, re-exports, or loads with a literal import().
func moduleSpecifiers(f *tsfront.File) []string {
	var out []string
	f.Root.Walk(func(n *tsfront.Node) bool {
		switch n.Type {
		case "import_statement", "export_statement":
			if spec, ok := n.ChildByField("source").StringValue(); ok {
				out = append(out, spec)
			} else if req := n.FirstChildOfType("import_require_clause"); req != nil {
				if spec, ok := req.ChildByField("source").StringValue(); ok {
					out = append(out, spec)
				}
			}
		case "call_expression":
			if fn := n.ChildByField("function"); fn != nil && fn.Type == "import" {
				if args := n.ChildByField("arguments"); args != nil {
					if named := args.NamedChildren(); len(named) > 0 {
						if spec, ok := tsfront.Unwrapped(named[0]).StringValue(); ok {
							out = append(out, spec)
						}
					}
				}
			}
		}
		return true
	})
	return out
}

func stringLiteral(n *tsfront.Node, what string) (string, error) {
	if v, ok := n.StringValue(); ok {
		return v, nil
	}
	if undecodable(n) {
		return "", unsupported("a string the port cannot decode exactly")
	}
	got := "nothing"
	if n != nil {
		got = n.Text()
	}
	return "", fmt.Errorf("%s must be a string literal, got: %s", what, got)
}

// Analyze reads the setup at entry.
func (a *Analyzer) Analyze(entry string) (*Model, error) {
	if err := a.closure(entry); err != nil {
		return nil, err
	}
	for _, f := range a.files {
		if f.HasError {
			return nil, unsupported("a syntax error in %s", a.rel(f.Path))
		}
		// The TypeScript reads only @policy, @schedule and @on on plain methods and ignores a decorator on anything else.
		// A decorator of another kind on a plain method counts for what it uses (it is part of the method), and one on a
		// constructor fails the bundler, so those stay declined.
		var decorated *tsfront.Node
		f.Root.Walk(func(n *tsfront.Node) bool {
			if n.Type != "decorator" || decorated != nil {
				return true
			}
			target := decoratedMethod(n)
			if target == nil && decoratesSignature(n) {
				decorated = n
				return true
			}
			known := a.isPolicyDecorator(n) || a.isScheduleDecorator(n) || a.isOnDecorator(n)
			if target != nil && (memberNameOf(target) == "constructor" || (plainMethod(target) && !known)) {
				decorated = n
			}
			return true
		})
		if decorated != nil {
			return nil, unsupported("decorators (%s)", a.where(decorated))
		}
		for _, spec := range moduleSpecifiers(f) {
			if a.P.Resolve(f.Path, spec) == "" && !a.P.IsDataFile(f.Path, spec) && !a.P.IsExternalModule(f.Path, spec) {
				return nil, unsupported("an import the bundler would fail on (%s)", spec)
			}
		}
	}
	a.stores = map[*tsfront.Node]*Store{}
	model := &Model{}
	a.model = model
	var news, routers []*tsfront.Node
	for _, f := range a.files {
		f.Root.Walk(func(n *tsfront.Node) bool {
			if n.Type == "new_expression" {
				news = append(news, n)
			}
			return true
		})
	}
	if err := a.readBlobStores(model, news); err != nil {
		return nil, err
	}
	if err := a.readSecretStores(news); err != nil {
		return nil, err
	}
	for _, n := range news {
		id := a.P.NewIdentity(n)
		if id == nil || !strings.HasPrefix(id.Package, "@cloudgear/") {
			continue
		}
		switch {
		case id.Package == "@cloudgear/functions" && id.Name == "FunctionRouter" && id.Kind == "ClassDeclaration":
			routers = append(routers, n)
		case id.Package == "@cloudgear/blob" && (id.Name == "BlobStore" || id.Name == "BlobStoreWebSite") && id.Kind == "ClassDeclaration":
		case id.Package == "@cloudgear/secrets" && id.Name == "SecretStore" && id.Kind == "ClassDeclaration":
		case id.Package == "@cloudgear/iam" && id.Name == "Policy" && id.Kind == "ClassDeclaration":
		case id.Package == "@cloudgear/events" && id.Name == "EventBus" && id.Kind == "ClassDeclaration":
		case id.Package == "@cloudgear/network" && id.Name == "Network" && id.Kind == "ClassDeclaration":
		case id.Package == "@cloudgear/cache" && id.Name == "Cache" && id.Kind == "ClassDeclaration":
		case id.Package == "@cloudgear/instance" && id.Name == "Instance" && id.Kind == "ClassDeclaration":
		case id.Package == "@cloudgear/database" && id.Name == "Database" && id.Kind == "ClassDeclaration":
		case id.Package == "@cloudgear/registry" && id.Name == "Registry" && id.Kind == "ClassDeclaration":
		case id.Package == "@cloudgear/stream" && id.Name == "Stream" && id.Kind == "ClassDeclaration":
		case id.Package == "@cloudgear/mail" && id.Name == "Mailer" && id.Kind == "ClassDeclaration":
		case id.Package == "@cloudgear/table" && id.Name == "Table" && id.Kind == "ClassDeclaration":
		case id.Package == "@cloudgear/dns" && id.Name == "DNS" && id.Kind == "ClassDeclaration":
		case id.Package == "@cloudgear/cdn" && (id.Name == "Cert" || id.Name == "CDN") && id.Kind == "ClassDeclaration":
		default:
			return nil, unsupported("new %s from %s", id.Name, id.Package)
		}
	}
	if err := a.readBusDecls(news); err != nil {
		return nil, err
	}
	if err := a.readResourceDecls(model, news); err != nil {
		return nil, err
	}
	if err := a.readCacheAndInstanceDecls(model, news); err != nil {
		return nil, err
	}
	if err := a.readPolicyDecls(model, news); err != nil {
		return nil, err
	}
	if err := a.readMailerDecls(model, news); err != nil {
		return nil, err
	}
	if err := a.readTableDecls(model, news); err != nil {
		return nil, err
	}
	if len(routers) == 0 {
		return nil, fmt.Errorf("No new FunctionRouter(...) found in %s or its imports", a.rel(entry))
	}
	if len(routers) > 1 {
		var places []string
		for _, r := range routers {
			places = append(places, a.where(r))
		}
		return nil, fmt.Errorf("Only one FunctionRouter per app is supported, found: %s", strings.Join(places, ", "))
	}
	router := routers[0]
	args := arguments(router)
	if len(args) == 0 {
		return nil, fmt.Errorf("%s: FunctionRouter provider must be a string literal, got: nothing", a.where(router))
	}
	provider, err := stringLiteral(args[0], a.where(router)+": FunctionRouter provider")
	if err != nil {
		return nil, err
	}
	var optionsArg *tsfront.Node
	if len(args) > 1 {
		optionsArg = args[1]
	}
	authenticated, err := a.readAuthenticated(optionsArg, a.where(router))
	if err != nil {
		return nil, err
	}
	model.Provider, model.Authenticated = provider, authenticated
	if err := a.readRouterOptions(model, router, optionsArg, provider, authenticated); err != nil {
		return nil, err
	}

	calls, err := a.collectAddCalls(router)
	if err != nil {
		return nil, err
	}
	scheduled, err := a.findScheduledMethods()
	if err != nil {
		return nil, err
	}
	eventMethods, err := a.findEventMethods(model)
	if err != nil {
		return nil, err
	}
	if len(calls) == 0 && len(scheduled) == 0 && len(eventMethods) == 0 {
		return nil, fmt.Errorf("%s: FunctionRouter has no .url(...) routes", a.where(router))
	}
	if err := a.readRoutes(model, calls, scheduled, eventMethods); err != nil {
		return nil, err
	}
	for _, fn := range model.Functions {
		fn.Secrets = uniqueSecrets(append(append([]SecretBinding{}, model.routerSecrets...), fn.Secrets...))
		routerKeys := make([]string, 0, len(model.routerNetwork)+1)
		for _, n := range model.routerNetwork {
			routerKeys = append(routerKeys, n.Key)
		}
		if model.routerSetsProject {
			routerKeys = append(routerKeys, "project")
		}
		for _, key := range routerKeys {
			if _, ok := lookup(fn.Options, key); ok {
				return nil, fmt.Errorf(`%s: the route options of "%s" set %s, which the router already sets; change it on the router instead`, a.where(router), fn.Name, key)
			}
		}
		fn.Options = mergeOptions(model.FunctionOptions, fn.Options)
		for _, cacheName := range fn.Caches {
			var cache *Cache
			for _, c := range model.Caches {
				if c.Name == cacheName {
					cache = c
				}
			}
			differs := false
			for _, key := range networkKeys {
				mine, hasMine := lookup(fn.Options, key)
				theirs, hasTheirs := lookup(cache.Network, key)
				if (hasMine || hasTheirs) && (hasMine != hasTheirs || mine != theirs) {
					differs = true
				}
			}
			if _, hasVPC := lookup(fn.Options, "vpc"); hasVPC && differs {
				return nil, fmt.Errorf(`%s:%d: "%s" uses cache "%s", which is in a different network than the one it runs in; give the router and the cache the same network`, cache.File, cache.Line, fn.Name, cache.Name)
			}
			fn.Options = mergeOptions(fn.Options, cache.Network)
		}
		fn.Policies = uniquePolicies(append(append([]Policy{}, model.routerPolicies...), fn.Policies...))
	}
	a.warnModuleLevelUse(model)
	if err := a.analyzeEdge(model, news, router, optionsArg); err != nil {
		return nil, err
	}
	model.Zones = a.zoneList()
	model.verifying = model.jwt != nil && model.API != nil
	if model.Authenticated == "none" && model.jwt != nil && !model.verifying {
		model.Warnings = append(model.Warnings, fmt.Sprintf(`%s: authenticated is "none" and no cert or CDN fronts the router, so jwtAuth never runs; routes that are not { public: true } are publicly callable without a token`, a.where(router)))
	}
	if model.verifying {
		for _, fn := range model.Functions {
			any, all := false, true
			for _, r := range fn.Routes {
				public := model.publicOf[r.Method+" "+r.Path] || fn.OpenURL
				any = any || public
				all = all && public
			}
			if any && !all {
				return nil, fmt.Errorf(`%s: "%s" serves both public and protected routes; with a cert or a CDN on the router a function verifies tokens as a whole, so give each its own function`, fn.File, fn.Name)
			}
			fn.Anonymous = all
		}
		model.JWT = model.jwt
	}
	optional, err := a.readOptionalEnv(optionsArg, a.where(router)+": FunctionRouter")
	if err != nil {
		return nil, err
	}
	model.OptionalEnv = optional
	model.Warnings = append(model.Warnings, a.unreadScripts()...)
	return model, nil
}

func arguments(call *tsfront.Node) []*tsfront.Node {
	args := call.ChildByField("arguments")
	if args == nil || args.Type != "arguments" {
		return nil
	}
	var out []*tsfront.Node
	for _, c := range args.NamedChildren() {
		if c.Type != "comment" {
			out = append(out, c)
		}
	}
	return out
}

// propName is the key of an object literal member, or "" when it has none; a computed key is an error.
func propName(prop *tsfront.Node) (name string, computed bool) {
	switch prop.Type {
	case "pair":
		key := prop.ChildByField("key")
		switch key.Type {
		case "property_identifier":
			return key.Text(), false
		case "number":
			printed, ok := jsonx.NumberLiteral(key.Text())
			if !ok {
				return "", true
			}
			return printed, false
		case "string":
			v, _ := key.StringValue()
			return v, false
		}
		return "", true
	case "shorthand_property_identifier":
		return prop.Text(), false
	case "method_definition":
		// The checker reads names from methods only, not from accessors.
		if prop.HasChildOfType("get") || prop.HasChildOfType("set") {
			return "", false
		}
		if name := prop.ChildByField("name"); name != nil {
			switch name.Type {
			case "property_identifier":
				return name.Text(), false
			case "string":
				v, _ := name.StringValue()
				return v, false
			case "number":
				printed, ok := jsonx.NumberLiteral(name.Text())
				if !ok {
					return "", true
				}
				return printed, false
			}
		}
		return "", true
	}
	return "", false
}

func (a *Analyzer) readAuthenticated(options *tsfront.Node, at string) (string, error) {
	if options == nil {
		return "iam", nil
	}
	if options.Type != "object" {
		return "", fmt.Errorf("%s: FunctionRouter options must be an object literal so cloudgear can read them", at)
	}
	authenticated := "iam"
	for _, prop := range options.NamedChildren() {
		if prop.Type == "comment" {
			continue
		}
		if prop.Type == "spread_element" {
			return "", fmt.Errorf("%s: spread in FunctionRouter options cannot be analyzed", at)
		}
		name, computed := propName(prop)
		if computed {
			return "", fmt.Errorf("%s:%d: computed property keys cannot be analyzed", a.rel(prop.File.Path), prop.Line())
		}
		if name != "authenticated" {
			continue
		}
		var value *tsfront.Node
		if prop.Type == "pair" {
			value = prop.ChildByField("value")
		}
		v := ""
		if value != nil {
			var err error
			if v, err = stringLiteral(value, at+": authenticated"); err != nil {
				return "", err
			}
		}
		if v != "iam" && v != "none" {
			return "", fmt.Errorf(`%s: authenticated must be the literal "iam" or "none"`, at)
		}
		authenticated = v
	}
	return authenticated, nil
}

var routerMembers = map[string]bool{"listen": true, "fetch": true, "provider": true, "mode": true}

// collectAddCalls finds every `.url(...)` call on the router, following it through variables.
func (a *Analyzer) collectAddCalls(router *tsfront.Node) ([]*tsfront.Node, error) {
	var calls []*tsfront.Node
	followed := map[*tsfront.Node]bool{}
	var follow func(start *tsfront.Node) error
	follow = func(start *tsfront.Node) error {
		// The checker finds the router by its name: through a namespace (`R.router`) or a default import it never
		// chains `.url` calls, so both are routers it cannot trace.
		if start.Type == "member_expression" || (start.Parent != nil && start.Parent.Type == "import_clause") {
			return fmt.Errorf(`%s: the router is used in a way cloudgear cannot trace ("%s"); keep .url(...) calls on the router variable`, a.where(start), firstUnits(start.Text(), 60))
		}
		top := walkChain(start, &calls)
		parent := top.Parent
		// The checker's parent of an argument is the call.
		if parent != nil && parent.Type == "arguments" {
			parent = parent.Parent
		}
		switch {
		case parent != nil && parent.Type == "variable_declarator" && parent.ChildByField("value") == top:
			name := parent.ChildByField("name")
			if name == nil || name.Type != "identifier" {
				return fmt.Errorf("%s: assign the router to a plain variable so its routes can be traced", a.where(parent))
			}
			if followed[parent] {
				return nil
			}
			followed[parent] = true
			b := name.File.ScopeBinding(name)
			if b == nil {
				return nil
			}
			for _, ref := range a.P.ReferencesOf(b, a.program) {
				if err := follow(ref); err != nil {
					return err
				}
			}
			return nil
		case parent != nil && parent.Type == "expression_statement":
			return nil
		case parent != nil && (parent.Type == "import_specifier" || parent.Type == "export_specifier" || parent.Type == "type_query"):
			return nil
		case parent != nil && parent.Type == "unary_expression" && parent.ChildByField("operator") != nil && parent.ChildByField("operator").Type == "void":
			return nil
		case parent != nil && parent.Type == "export_statement" && (parent.HasChildOfType("default") || parent.HasChildOfType("=")):
			return fmt.Errorf("%s: export the router with a name (export const router = ...) so its routes can be traced", a.where(top))
		case parent != nil && parent.Type == "member_expression" && parent.ChildByField("object") == top && routerMembers[parent.ChildByField("property").Text()]:
			return nil
		case parent != nil && parent.Type == "member_expression" && parent.ChildByField("object") == top && parent.ChildByField("property").Text() == "url" &&
			parent.Parent != nil && parent.Parent.Type == "call_expression" && parent.Parent.ChildByField("function") == parent && isRouteLookup(parent.Parent):
			return nil
		}
		if a.isCdnRouterOption(parent) || a.isCdnRouterOption(top) {
			return nil
		}
		if parent != nil && (parent.Type == "pair" || parent.Type == "shorthand_property_identifier") {
			return unsupported("the router passed in an object (a CDN router option)")
		}
		text := ""
		if parent != nil {
			text = firstUnits(parent.Text(), 60)
		}
		return fmt.Errorf(`%s: the router is used in a way cloudgear cannot trace ("%s"); keep .url(...) calls on the router variable`, a.where(top), text)
	}
	if err := follow(router); err != nil {
		return nil, err
	}
	return calls, nil
}

// walkChain follows `.url(...)` calls chained from a node, returning the last expression of the chain.
func walkChain(start *tsfront.Node, calls *[]*tsfront.Node) *tsfront.Node {
	node := start
	for {
		parent := node.Parent
		if parent != nil && parent.Type == "parenthesized_expression" {
			node = parent
			continue
		}
		if parent != nil && parent.Type == "member_expression" && parent.ChildByField("object") == node {
			if prop := parent.ChildByField("property"); prop != nil && prop.Text() == "url" {
				if call := parent.Parent; call != nil && call.Type == "call_expression" && call.ChildByField("function") == parent && !isRouteLookup(call) {
					*calls = append(*calls, call)
					node = call
					continue
				}
			}
		}
		return node
	}
}

// isRouteLookup reports a `.url(name)` call, which registers nothing.
func isRouteLookup(call *tsfront.Node) bool {
	args := arguments(call)
	return len(args) == 1 && args[0].Type != "spread_element"
}

var identName = regexp.MustCompile(`^[A-Za-z_$][\w$]*$`)

func (a *Analyzer) readRoutes(model *Model, calls []*tsfront.Node, scheduled []scheduledMethod, eventMethods []eventMethod) error {
	byDecl := map[*tsfront.Node]*Function{}
	extrasOf := map[*Function]struct{ key, at string }{}
	optionsOf := map[*Function]struct {
		options []Option
		at      string
	}{}
	model.publicOf = map[string]bool{}
	routeNames := map[string]string{}
	for _, call := range calls {
		args := arguments(call)
		at := a.where(call)
		var methodArg, pathArg, fnArg, optArg *tsfront.Node
		if len(args) > 0 {
			methodArg = args[0]
		}
		if len(args) > 1 {
			pathArg = args[1]
		}
		if len(args) > 2 {
			fnArg = args[2]
		}
		if len(args) > 3 {
			optArg = args[3]
		}
		m, err := stringLiteral(methodArg, at+": route method")
		if err != nil {
			return err
		}
		method := strings.ToUpper(m)
		if !routeMethods[method] {
			return fmt.Errorf(`%s: unsupported HTTP method "%s", expected one of %s or "*"`, at, method, methodList)
		}
		routePath, err := stringLiteral(pathArg, at+": route path")
		if err != nil {
			return err
		}
		if fnArg == nil {
			return fmt.Errorf("%s: missing function argument", at)
		}
		var foreign *Foreign
		if fnArg.Type == "object" {
			var err error
			if foreign, err = a.readForeign(fnArg, at, call.File.Path); err != nil {
				return err
			}
		}
		scriptText, isScript := literalScript(fnArg)
		var scriptFile string
		var b *tsfront.Binding
		var fnNode, memberDecl *tsfront.Node
		if foreign == nil && isScript {
			if scriptText == nil {
				return unsupported("a script path with escapes")
			}
			scriptFile = a.scriptOf(call)
			var file *tsfront.File
			if scriptFile != "" {
				for _, f := range a.program {
					if f.Path == scriptFile {
						file = f
					}
				}
			}
			if file == nil {
				if scriptFile != "" {
					if _, err := os.Stat(scriptFile); err == nil {
						return fmt.Errorf(`%s: script "%s" must export a function as its default export`, at, *scriptText)
					}
				}
				return fmt.Errorf(`%s: script "%s" not found; "./x" is relative to this file, any other path to the project root`, at, *scriptText)
			}
			if !compiledExtension(scriptFile) || wrappedDefaultExport(file) {
				return fmt.Errorf(`%s: script "%s" must export a function as its default export`, at, *scriptText)
			}
			b = a.P.ExportOf(file, "default")
			if b != nil {
				fnNode = functionNode(b)
				if fnNode == nil && b.Kind == "default" && b.Init != nil && (b.Init.Type == "arrow_function" || b.Init.Type == "function_expression") {
					fnNode = b.Init
				}
			}
			if b == nil || fnNode == nil || b.Decl == nil || !a.isLocal(b.Decl) {
				return fmt.Errorf(`%s: script "%s" must export a function as its default export`, at, *scriptText)
			}
			if b.Overloaded {
				return unsupported("an overloaded handler")
			}
		}
		if foreign == nil && !isScript {
			// The type checker has no symbol for a parenthesized, asserted or non-null handler.
			if fnArg.Type == "identifier" || fnArg.Type == "member_expression" {
				b = a.P.BindingOf(fnArg)
			}
			if b != nil && b.Kind != "function" && b.Kind != "const" && b.Kind != "let" && b.Kind != "var" && b.Kind != "default" {
				b = nil
			}
			if b != nil {
				fnNode = functionNode(b)
			}
			if b == nil && fnArg.Type == "member_expression" {
				memberDecl = a.P.MemberNode(fnArg)
				if memberDecl == nil {
					return unsupported("a route handler that is a member of a receiver the port cannot read")
				}
				if memberDecl.Type == "method_signature" && memberDecl.Parent != nil && memberDecl.Parent.Type == "class_body" {
					return unsupported("an overloaded method handler")
				}
				fnNode = memberFunction(memberDecl)
				if fnNode == nil || !a.P.IsAppFile(memberDecl.File.Path) {
					return fmt.Errorf(`%s: "%s" must reference a named function declared in your project`, at, fnArg.Text())
				}
				if overloadedMember(memberDecl) {
					return unsupported("an overloaded method handler")
				}
				if !a.memberAccessMatches(fnArg, memberDecl) {
					return fmt.Errorf(`%s: "%s" must reference a named function declared in your project`, at, fnArg.Text())
				}
			} else {
				if b == nil || fnNode == nil {
					return fmt.Errorf(`%s: "%s" must reference a named function declared in your project`, at, fnArg.Text())
				}
				if b.Overloaded {
					return unsupported("an overloaded handler")
				}
				if !a.P.IsAppFile(b.File.Path) {
					return fmt.Errorf(`%s: "%s" must reference a named function declared in your project`, at, fnArg.Text())
				}
			}
		}
		settings, err := a.readRouteOptions(optArg, at, call.File.Path)
		if err != nil {
			return err
		}
		if settings.openURL && model.Provider != "aws" {
			return fmt.Errorf(`%s: route authenticated "none" needs provider "aws", but the router uses "%s"`, at, model.Provider)
		}
		if settings.openURL {
			model.Warnings = append(model.Warnings, fmt.Sprintf(`%s: route "%s %s" has authenticated "none"; anyone with its function URL can call it, so the handler MUST verify the caller`, at, method, routePath))
		}
		scriptName := ""
		if isScript {
			scriptName = a.scriptNameOf(scriptFile, call.File.Path)
		}
		var receiver *tsfront.Node
		if memberDecl != nil || (fnArg.Type == "member_expression" && !isScript) {
			receiver = fnArg.ChildByField("object")
		}
		var fn *Function
		if foreign != nil {
			if len(settings.include) > 0 || settings.request || settings.response != "" || settings.openURL {
				return fmt.Errorf("%s: a foreign handler is uploaded as it is, so it cannot have include, request or response", at)
			}
			fn = foreignFunction(model, foreign)
			if fn == nil {
				return fmt.Errorf(`%s: the foreign handler "%s" is already declared with other settings`, at, foreign.Name)
			}
		} else {
			var err error
			if fn, err = a.functionFor(model, byDecl, b, memberDecl, fnNode, fnArg.Text(), scriptName, !settings.request, receiver); err != nil {
				return err
			}
		}
		for _, r := range fn.Routes {
			if r.Method == method && r.Path == routePath {
				return fmt.Errorf(`%s: route "%s %s" is registered twice`, at, method, routePath)
			}
		}
		rels := make([]string, len(settings.include))
		for i, f := range settings.include {
			rels[i] = f.Rel
		}
		extras := fmt.Sprintf("%q|%v|%q|%v", rels, settings.request, settings.response, settings.openURL)
		if earlier, ok := extrasOf[fn]; ok && earlier.key != extras {
			return fmt.Errorf("%s: the routes of \"%s\" give it different include, request or response settings (%s); set them identically", at, fn.Name, earlier.at)
		} else if !ok {
			extrasOf[fn] = struct{ key, at string }{extras, at}
		}
		fn.Include, fn.PassRequest, fn.ResponseKind, fn.OpenURL = settings.include, settings.request, settings.response, settings.openURL
		if foreign == nil && !settings.request {
			if err := a.checkPathParams(routePath, fnNode); err != nil {
				return err
			}
		}
		key := method + " " + routePath
		if _, seen := model.publicOf[key]; !seen {
			model.publicOrder = append(model.publicOrder, key)
		}
		model.publicOf[key] = settings.public
		routeName := settings.name
		if routeName == "" {
			if !isScript && foreign == nil {
				routeName = fn.DeclaredName
			}
			if routeName == "" {
				routeName = method + " " + routePath
			}
		}
		if clash, ok := routeNames[routeName]; ok {
			return fmt.Errorf(`%s: route name "%s" is already used by %s; pass { name } to tell them apart`, at, routeName, clash)
		}
		routeNames[routeName] = method + " " + routePath
		fn.Routes = append(fn.Routes, Route{method, routePath, routeName})
		schedules, err := a.readScheduleOption(optArg, at+": route")
		if err != nil {
			return err
		}
		addSchedules(fn, schedules)
		events, err := a.readEventOption(model, optArg, at+": route")
		if err != nil {
			return err
		}
		addEvents(fn, events)
		secrets, err := a.readEnvOption(optArg, at+": route")
		if err != nil {
			return err
		}
		fn.Secrets = uniqueSecrets(append(fn.Secrets, secrets...))
		policies, err := a.readPolicyOption(optArg, at+": route")
		if err != nil {
			return err
		}
		fn.Policies = uniquePolicies(append(fn.Policies, policies...))
		routeOptions, err := a.readOptionsMap(optArg, "options", at+": route")
		if err != nil {
			return err
		}
		if earlier, ok := optionsOf[fn]; ok && !sameOptions(earlier.options, routeOptions) {
			return fmt.Errorf(`%s: the routes of "%s" give it different options (%s); set them identically or use functionOptions`, at, fn.Name, earlier.at)
		} else if !ok {
			optionsOf[fn] = struct {
				options []Option
				at      string
			}{routeOptions, at}
		}
		fn.Options = routeOptions
	}
	for _, method := range scheduled {
		fn, err := a.functionFor(model, byDecl, nil, method.node, method.node, method.label, "", true, nil)
		if err != nil {
			return err
		}
		addSchedules(fn, method.schedules)
	}
	for _, method := range eventMethods {
		fn, err := a.functionFor(model, byDecl, nil, method.node, method.node, method.label, "", true, nil)
		if err != nil {
			return err
		}
		addEvents(fn, method.events)
	}
	byName := map[string]*Function{}
	for _, fn := range model.Functions {
		if clash, ok := byName[fn.Name]; ok {
			return fmt.Errorf(`Two functions are named "%s" (%s, %s); rename one`, fn.Name, clash.File, fn.File)
		}
		byName[fn.Name] = fn
	}
	return nil
}

// IncludeFile is a file added to a function's package.
type IncludeFile struct{ Rel, Abs string }

type routeSettings struct {
	name    string
	public  bool
	openURL bool
	request bool
	// response is "helper", "writer" or "".
	response string
	include  []IncludeFile
}

func (a *Analyzer) literalBool(prop *tsfront.Node, what, at string) (bool, error) {
	text := ""
	if prop.Type == "pair" {
		if v := prop.ChildByField("value"); v != nil {
			text = v.Text()
		}
	}
	if text != "true" && text != "false" {
		return false, fmt.Errorf("%s: route %s must be the literal true or false", at, what)
	}
	return text == "true", nil
}

func (a *Analyzer) responseKindOf(prop *tsfront.Node) string {
	b := a.valueBinding(prop)
	if b == nil {
		return ""
	}
	id := a.P.BindingIdentity(b)
	if id == nil || id.Package != "@cloudgear/functions" {
		return ""
	}
	switch {
	case id.Kind == "FunctionDeclaration" && id.Name == "response":
		return "helper"
	case id.Kind == "ClassDeclaration" && id.Name == "VercelResponse":
		return "writer"
	}
	return ""
}

func (a *Analyzer) readRouteOptions(options *tsfront.Node, at, callerFile string) (routeSettings, error) {
	var out routeSettings
	if options == nil {
		return out, nil
	}
	if options.Type != "object" {
		return out, fmt.Errorf("%s: route options must be an object literal", at)
	}
	for _, prop := range options.NamedChildren() {
		if prop.Type == "comment" {
			continue
		}
		if prop.Type == "spread_element" {
			return out, fmt.Errorf("%s: spread in route options cannot be analyzed", at)
		}
		key, computed := propName(prop)
		if computed {
			return out, fmt.Errorf("%s:%d: computed property keys cannot be analyzed", a.rel(prop.File.Path), prop.Line())
		}
		switch key {
		case "name":
			if prop.Type != "pair" {
				return out, fmt.Errorf("%s: route name must be a string literal", at)
			}
			name, err := stringLiteral(prop.ChildByField("value"), at+": route name")
			if err != nil {
				return out, err
			}
			if name == "" {
				return out, fmt.Errorf("%s: route name must not be empty", at)
			}
			out.name = name
		case "authenticated":
			if prop.Type != "pair" {
				return out, fmt.Errorf(`%s: route authenticated must be the literal "none"`, at)
			}
			v, err := stringLiteral(prop.ChildByField("value"), at+": route authenticated")
			if err != nil || v != "none" {
				return out, fmt.Errorf(`%s: route authenticated must be the literal "none"; a route is signed by default`, at)
			}
			out.openURL = true
		case "public":
			v, err := a.literalBool(prop, "public", at)
			if err != nil {
				return out, err
			}
			out.public = v
		case "request":
			v, err := a.literalBool(prop, "request", at)
			if err != nil {
				return out, err
			}
			out.request = v
		case "response":
			out.response = a.responseKindOf(prop)
			if out.response == "" {
				return out, fmt.Errorf("%s: route response must be `response` or `VercelResponse`, imported from @cloudgear/functions", at)
			}
		case "include":
			files, err := a.readInclude(prop, at, callerFile)
			if err != nil {
				return out, err
			}
			out.include = files
		}
	}
	return out, nil
}

// readInclude reads a route's `include`: a path or an array of paths, expanded to the files they name.
func (a *Analyzer) readInclude(prop *tsfront.Node, at, callerFile string) ([]IncludeFile, error) {
	var value *tsfront.Node
	if prop.Type == "pair" {
		value = prop.ChildByField("value")
	}
	var items []*tsfront.Node
	switch {
	case value == nil:
	case value.Type == "array":
		var err error
		if items, err = a.arrayItems(value, at); err != nil {
			return nil, err
		}
	default:
		items = []*tsfront.Node{value}
	}
	if len(items) == 0 {
		return nil, fmt.Errorf("%s: route include must be a string literal or an array of them", at)
	}
	byRel := map[string]IncludeFile{}
	for _, item := range items {
		if item == nil {
			return nil, fmt.Errorf("%s: route include must be a string literal, got: ", at)
		}
		spec, err := secretString(item, at+": route include")
		if err != nil {
			return nil, err
		}
		files, err := a.expandInclude(spec, callerFile, at)
		if err != nil {
			return nil, err
		}
		for _, f := range files {
			byRel[f.Rel] = f
		}
	}
	var out []IncludeFile
	for _, f := range byRel {
		out = append(out, f)
	}
	sort.Slice(out, func(i, j int) bool { return utf16Less(out[i].Rel, out[j].Rel) })
	return out, nil
}

func outsideRoot(rel string) bool {
	return rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) || filepath.IsAbs(rel)
}

func (a *Analyzer) expandInclude(spec, callerFile, at string) ([]IncludeFile, error) {
	root := projectRootOf(callerFile)
	abs := resolveRoutePath(spec, callerFile)
	rel, err := filepath.Rel(root, abs)
	if err != nil {
		rel = abs
	}
	if rel == "." {
		return nil, fmt.Errorf(`%s: include "%s" must name a file or directory below the project root`, at, spec)
	}
	if outsideRoot(rel) {
		return nil, fmt.Errorf(`%s: include "%s" is outside the project`, at, spec)
	}
	if rel == ".cloudgear" || strings.HasPrefix(rel, ".cloudgear"+string(filepath.Separator)) {
		return nil, fmt.Errorf(`%s: include "%s" is generated output`, at, spec)
	}
	if _, err := os.Stat(abs); err != nil {
		return nil, fmt.Errorf(`%s: include "%s" not found (paths start at %s)`, at, spec, a.rel(root))
	}
	realRoot, err1 := filepath.EvalSymlinks(root)
	realAbs, err2 := filepath.EvalSymlinks(abs)
	if err1 != nil || err2 != nil {
		return nil, unsupported("an include whose real path cannot be read")
	}
	if r, err := filepath.Rel(realRoot, realAbs); err != nil || outsideRoot(r) {
		return nil, fmt.Errorf(`%s: include "%s" resolves outside the project`, at, spec)
	}
	var files []string
	var walk func(entry string) error
	walk = func(entry string) error {
		info, err := os.Lstat(entry)
		if err != nil {
			return unsupported("an include that cannot be read")
		}
		if info.Mode()&os.ModeSymlink != 0 {
			return fmt.Errorf(`%s: include "%s" contains a symbolic link (%s); include the real files`, at, spec, a.rel(entry))
		}
		if !info.IsDir() {
			files = append(files, entry)
			return nil
		}
		names, err := os.ReadDir(entry)
		if err != nil {
			return unsupported("an include directory that cannot be read")
		}
		for _, n := range names {
			if err := walk(filepath.Join(entry, n.Name())); err != nil {
				return err
			}
		}
		return nil
	}
	if err := walk(abs); err != nil {
		return nil, err
	}
	var out []IncludeFile
	for _, f := range files {
		r, _ := filepath.Rel(root, f)
		out = append(out, IncludeFile{Rel: filepath.ToSlash(r), Abs: f})
		if filepath.ToSlash(r) == "index.mjs" {
			return nil, fmt.Errorf(`%s: include "%s" would replace the function's index.mjs`, at, spec)
		}
	}
	return out, nil
}

// functionNode is the function a declaration is or holds.
func functionNode(b *tsfront.Binding) *tsfront.Node {
	switch b.Kind {
	case "function":
		return b.Decl
	case "default":
		// `export default function (...) {}`; a default-exported arrow is an assignment, not a function declaration.
		node := b.Decl
		if b.Init != nil {
			node = b.Init
		}
		if node.Type == "function_declaration" || node.Type == "function_expression" || node.Type == "generator_function" || node.Type == "generator_function_declaration" {
			return node
		}
	case "const", "let", "var":
		if b.Decl != nil && b.Decl.Type == "variable_declarator" && b.Decl.ChildByField("name") == b.Node {
			if v := b.Decl.ChildByField("value"); v != nil && (v.Type == "arrow_function" || v.Type == "function_expression") {
				return v
			}
		}
	}
	return nil
}

func declaredNameOf(b *tsfront.Binding) string {
	if b.Kind == "default" {
		node := b.Decl
		if b.Init != nil {
			node = b.Init
		}
		if name := node.ChildByField("name"); name != nil {
			return name.Text()
		}
		return ""
	}
	if b.Kind == "function" {
		if name := b.Decl.ChildByField("name"); name != nil {
			return name.Text()
		}
		return ""
	}
	if v := b.Decl.ChildByField("value"); v != nil && v.Type == "function_expression" {
		if name := v.ChildByField("name"); name != nil {
			return name.Text()
		}
	}
	return b.Name
}

func (a *Analyzer) functionFor(model *Model, byDecl map[*tsfront.Node]*Function, b *tsfront.Binding, member, fnNode *tsfront.Node, label, scriptName string, hasInput bool, receiver *tsfront.Node) (*Function, error) {
	key := member
	file := (*tsfront.File)(nil)
	if b != nil {
		key, file = b.Decl, b.File
	} else {
		file = member.File
	}
	if existing, ok := byDecl[key]; ok {
		if receiver != nil && member != nil {
			if again, err := a.exportTargetOf(member, receiver); err == nil && again != nil && again.exportName != existing.ExportName {
				return nil, fmt.Errorf(`%s: "%s" is routed through two different instances (%s, %s); a method belongs to one instance`, a.whereDecl(member), label, existing.ExportName, again.exportName)
			}
		}
		return existing, nil
	}
	var target *exportTarget
	if b != nil {
		if name := a.P.ExportName(b); name != "" {
			target = &exportTarget{exportName: name}
		}
	} else {
		var err error
		if target, err = a.exportTargetOf(member, receiver); err != nil {
			return nil, err
		}
	}
	if target == nil {
		decl := key
		problem := ""
		if member != nil {
			problem = a.instanceProblem(member, receiver)
		}
		suffix := ""
		if problem != "" {
			suffix = ": " + problem
		}
		return nil, fmt.Errorf("%s: \"%s\" must be exported so it can be bundled on its own (a named function, a method of an exported object, a static method of an exported class, or a method of an exported instance of a class)%s", a.whereDecl(decl), label, suffix)
	}
	declared := ""
	if b != nil {
		declared = declaredNameOf(b)
	} else {
		name, computed := propName(member)
		if computed {
			return nil, fmt.Errorf("%s:%d: computed property keys cannot be analyzed", a.rel(member.File.Path), member.Line())
		}
		declared = name
	}
	fileOf := file
	exportName := target.exportName
	fn := &Function{DeclaredName: declared, ExportName: exportName, File: a.rel(fileOf.Path), Member: target.member, scan: fnNode}
	if target.file != "" {
		fn.File = target.file
	}
	switch {
	case target.member != "":
		fn.Name = exportName + "-" + target.member
	case exportName == "default":
		fn.Name = strings.TrimSuffix(filepath.Base(fileOf.Path), filepath.Ext(fileOf.Path))
		if scriptName != "" {
			fn.Name = scriptName
		}
	default:
		fn.Name = exportName
	}
	fn.Source = SourceRef{File: fn.File, Line: fnNode.Line(), Symbol: fn.Name}
	if params := fnNode.ChildByField("parameters"); params != nil && hasInput {
		if first := firstParameter(params); first != nil {
			if t := first.ChildByField("type"); t != nil {
				for _, c := range t.NamedChildren() {
					fn.InputType, fn.HasInput = c.Text(), true
					break
				}
			}
		}
	} else if p := fnNode.ChildByField("parameter"); p != nil {
		_ = p
	}
	t := &tallies{by: map[string]*tally{}}
	a.bundle = map[*tsfront.File]bool{}
	entries := []*tsfront.File{file, fnNode.File}
	if target.file != "" {
		entries = append(entries, a.P.Load(filepath.Join(a.Root, target.file)))
	}
	for _, entry := range entries {
		if entry == nil {
			continue
		}
		closure := a.P.ImportClosure(entry)
		if closure == nil {
			// A computed import can reach any file, so every loaded one counts.
			a.bundle = nil
			break
		}
		for f := range closure {
			a.bundle[f] = true
		}
	}
	fn.bundle = a.bundle
	a.resourceFree = a.reachesNoResource(fnNode.File, target.file)
	if err := a.collectUsage(fnNode, t, map[*tsfront.Node]bool{}); err != nil {
		return nil, err
	}
	fn.Secrets = uniqueSecrets(t.secrets)
	fn.Publishes = sortedPublishes(t.publishes)
	fn.Caches = sortedPublishes(t.caches)
	fn.Mails = sortedPublishes(t.mails)
	fn.Tables = sortedPublishes(t.tables)
	fn.Calls = storeCalls(t.calls.Calls(), nil)
	model.Warnings = append(model.Warnings, t.warnings...)
	model.Notices = append(model.Notices, t.notices...)
	policies, err := a.readStorePolicies(fnNode, fn.Name)
	if err != nil {
		return nil, err
	}
	for _, p := range policies {
		tl := t.by[p.key]
		var extra []string
		if tl != nil {
			for _, access := range addUnique(append([]string{}, tl.ops...), tl.grants...) {
				if !contains2(p.accesses, access) {
					extra = append(extra, access)
				}
			}
		}
		if tl != nil && tl.widenedAt != nil && len(tl.grants) == 0 {
			return nil, fmt.Errorf(`%s: BlobStore "%s" %s, so the @policy of "%s" cannot guard it; call it directly or declare grant(store, ...)`, a.where(tl.widenedAt), tl.store.Resource.Name, widenedHow(tl.widenedAt), fn.Name)
		}
		if tl != nil && len(extra) > 0 {
			names := make([]string, len(extra))
			for i, access := range extra {
				names[i] = permissionName(access)
			}
			return nil, fmt.Errorf(`%s: "%s" needs %s on "%s", which its @policy does not allow`, a.whereDecl(fnNode), fn.Name, strings.Join(names, ", "), tl.store.Resource.Name)
		}
	}
	for _, key := range t.order {
		tl := t.by[key]
		if hasPolicyKey(policies, key) {
			continue
		}
		accesses := addUnique(append([]string{}, tl.ops...), tl.grants...)
		if tl.widenedAt != nil && len(tl.grants) == 0 {
			accesses = append([]string{}, allAccess...)
			model.Warnings = append(model.Warnings, fmt.Sprintf(`%s: BlobStore "%s" %s; granting every operation on it (use grant(store, ...) to narrow)`, a.where(tl.widenedAt), tl.store.Resource.Name, widenedHow(tl.widenedAt)))
		}
		fn.Uses = append(fn.Uses, Use{Resource: tl.store.Resource.Name, Path: tl.store.Path, Accesses: accesses})
	}
	for _, p := range policies {
		fn.Uses = append(fn.Uses, Use{Resource: p.resource, Path: p.path, Accesses: p.accesses})
	}
	byDecl[key] = fn
	model.Functions = append(model.Functions, fn)
	return fn, nil
}

func firstParameter(params *tsfront.Node) *tsfront.Node {
	for _, p := range params.NamedChildren() {
		if p.Type == "required_parameter" || p.Type == "optional_parameter" {
			return p
		}
	}
	return nil
}

var pathParam = regexp.MustCompile(`\{([A-Za-z_$][\w$]*)\}`)

// checkPathParams requires the handler's input type to have the route's path parameters. A type this cannot read
// is reported as unsupported rather than passed.
func (a *Analyzer) checkPathParams(routePath string, fnNode *tsfront.Node) error {
	var params []string
	for _, m := range pathParam.FindAllStringSubmatch(routePath, -1) {
		params = append(params, m[1])
	}
	if len(params) == 0 {
		return nil
	}
	list := fnNode.ChildByField("parameters")
	if list == nil {
		// A single unparenthesized arrow parameter has no annotation, so its type is any.
		return nil
	}
	first := firstParameter(list)
	if first == nil {
		return nil
	}
	names, isAny, ok := a.P.TypeProperties(first)
	if !ok {
		return unsupported("checking the path parameters against an input type")
	}
	if isAny {
		return nil
	}
	for _, p := range params {
		if !names[p] {
			return unsupported("a path parameter missing from the input type (the message prints the compiler's type)")
		}
	}
	return nil
}

// firstUnits keeps the first n UTF-16 code units of s, as String.prototype.slice(0, n) does.
func firstUnits(s string, n int) string {
	units := utf16.Encode([]rune(s))
	if len(units) <= n {
		return s
	}
	return string(utf16.Decode(units[:n]))
}

// warnModuleLevelUse notes store operations outside any function, which grant nothing.
func (a *Analyzer) warnModuleLevelUse(model *Model) {
	var decls []*tsfront.Node
	for decl := range a.stores {
		decls = append(decls, decl)
	}
	sort.Slice(decls, func(i, j int) bool { return a.declBefore(decls[i], decls[j]) })
	for _, decl := range decls {
		name := decl.ChildByField("name")
		if name == nil || name.Type != "identifier" {
			continue
		}
		b := name.File.ScopeBinding(name)
		if b == nil {
			continue
		}
		for _, ref := range a.P.ReferencesOf(b, a.program) {
			if ref.Type != "identifier" {
				continue
			}
			parent := ref.Parent
			if parent == nil || parent.Type != "member_expression" || parent.ChildByField("object") != ref {
				continue
			}
			member := parent.ChildByField("property").Text()
			if _, ok := blobOperations[member]; !ok && member != "client" {
				continue
			}
			inside := false
			for n := ref.Parent; n != nil; n = n.Parent {
				if n.Type == "class_declaration" || n.Type == "abstract_class_declaration" || functionLike[n.Type] {
					inside = true
					break
				}
			}
			if !inside {
				model.Warnings = append(model.Warnings, fmt.Sprintf(`%s: BlobStore "%s" is used outside any function; no permission is inferred for it`, a.where(ref), a.stores[decl].Resource.Name))
			}
		}
	}
}

var functionLike = map[string]bool{
	"function_declaration": true, "generator_function_declaration": true, "function_expression": true, "generator_function": true,
	"arrow_function": true, "method_definition": true,
}

// declBefore orders declarations by file (project order) and position, as the type checker's map keeps them.
func (a *Analyzer) declBefore(x, y *tsfront.Node) bool {
	if x.File != y.File {
		return projectBefore(x.File.Path, y.File.Path)
	}
	return x.Start < y.Start
}

// isCdnRouterOption is `router` in the options of a `new CDN(...)`.
func (a *Analyzer) isCdnRouterOption(n *tsfront.Node) bool {
	if n == nil || (n.Type != "pair" && n.Type != "shorthand_property_identifier") {
		return false
	}
	if name, _ := propName(n); name != "router" {
		return false
	}
	object := n.Parent
	if object == nil || object.Type != "object" || object.Parent == nil || object.Parent.Type != "arguments" {
		return false
	}
	created := object.Parent.Parent
	return created != nil && created.Type == "new_expression" && isClassNew(a.P, created, "@cloudgear/cdn", "CDN")
}

// namedProperty finds a member of an object literal by name, skipping spreads; a computed key is an error.
func (a *Analyzer) namedProperty(options *tsfront.Node, name string) (*tsfront.Node, error) {
	if options == nil || options.Type != "object" {
		return nil, nil
	}
	for _, prop := range options.NamedChildren() {
		if prop.Type == "comment" || prop.Type == "spread_element" {
			continue
		}
		key, computed := propName(prop)
		if computed {
			return nil, fmt.Errorf("%s:%d: computed property keys cannot be analyzed", a.rel(prop.File.Path), prop.Line())
		}
		if key == name {
			return prop, nil
		}
	}
	return nil, nil
}

// readRouterOptions reads the router options after `authenticated`, in the order the TypeScript reads them.
func (a *Analyzer) readRouterOptions(model *Model, router, options *tsfront.Node, provider, authenticated string) error {
	at := a.where(router)
	region, hasRegion, err := a.readRegion(options, at+": FunctionRouter", provider)
	if err != nil {
		return err
	}
	if hasRegion {
		model.Region = region
	}
	project, hasProject, err := a.readStringOption(options, "project", at+": FunctionRouter options")
	if err != nil {
		return err
	}
	if hasProject && provider != "gcp" {
		return fmt.Errorf(`%s: the project option is for GCP routers; it is not used with provider "%s"`, at, provider)
	}
	if authenticated == "none" {
		model.Warnings = append(model.Warnings, fmt.Sprintf(`%s: authenticated is "none"; deployed functions can be invoked by anyone with their URL`, at))
	}
	auth, err := a.namedProperty(options, "authenticate")
	if err != nil {
		return err
	}
	if auth != nil {
		if auth.Type == "pair" {
			if v := auth.ChildByField("value"); isCall(v) {
				id := a.P.RefIdentity(v.ChildByField("function"))
				if id != nil && id.Package == "@cloudgear/functions" && id.Kind == "FunctionDeclaration" && id.Name == "jwtAuth" {
					settings, err := a.readJwtSettings(v, at)
					if err != nil {
						return err
					}
					model.jwt = settings
				}
			}
		}
		model.hasAuthenticate = true
		if authenticated == "none" && model.jwt == nil {
			model.Warnings = append(model.Warnings, fmt.Sprintf(`%s: authenticate is set but authenticated is "none"; deployed functions will not receive the caller's identity`, at))
		}
	}
	secrets, err := a.readEnvOption(options, at+": FunctionRouter")
	if err != nil {
		return err
	}
	model.routerSecrets = secrets
	policies, err := a.readPolicyOption(options, at+": FunctionRouter")
	if err != nil {
		return err
	}
	model.routerPolicies = policies
	network, err := a.readNetworkOption(options, at)
	if err != nil {
		return err
	}
	model.routerNetwork = network
	functionOptions, err := a.readOptionsMap(options, "functionOptions", at+": FunctionRouter")
	if err != nil {
		return err
	}
	functionOptions, err = mergeNetwork(functionOptions, network, at)
	if err != nil {
		return err
	}
	if hasProject {
		if _, ok := lookup(functionOptions, "project"); ok {
			return fmt.Errorf("%s: give the project option or functionOptions.project, not both", at)
		}
		functionOptions = append(append([]Option{}, functionOptions...), Option{Key: "project", Value: project})
		model.routerSetsProject = true
	}
	model.FunctionOptions = functionOptions
	rate, err := a.namedProperty(options, "rateLimit")
	if err != nil {
		return err
	}
	model.hasRateLimit = rate != nil
	return nil
}

var optionalEnvName = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)

func (a *Analyzer) readOptionalEnv(options *tsfront.Node, at string) ([]string, error) {
	prop, err := a.namedProperty(options, "optionalEnv")
	if err != nil || prop == nil {
		return nil, err
	}
	var value *tsfront.Node
	if prop.Type == "pair" {
		value = prop.ChildByField("value")
	}
	for value != nil && (value.Type == "as_expression" || value.Type == "satisfies_expression" || value.Type == "parenthesized_expression") {
		value = value.Unwrap1()
	}
	if value == nil || value.Type != "array" {
		return nil, fmt.Errorf("%s: optionalEnv must be an array of string literals", at)
	}
	var names []string
	expectElement := true
	for _, item := range value.Children {
		switch item.Type {
		case "[", "]", "comment":
			continue
		case ",":
			if expectElement {
				return nil, fmt.Errorf("%s: optionalEnv must be a string literal, got: ", at)
			}
			expectElement = true
			continue
		}
		expectElement = false
		name, err := stringLiteral(item, at+": optionalEnv")
		if err != nil {
			return nil, err
		}
		if !optionalEnvName.MatchString(name) {
			return nil, fmt.Errorf(`%s: optionalEnv "%s" is not an environment variable name`, at, name)
		}
		names = append(names, name)
	}
	return names, nil
}

// literalScript is a route handler written as a string: the script path. A string it cannot decode is nil.
func literalScript(n *tsfront.Node) (*string, bool) {
	if n.Type != "string" && !(n.Type == "template_string" && !n.HasChildOfType("template_substitution")) {
		return nil, false
	}
	v, ok := n.StringValue()
	if !ok {
		return nil, true
	}
	return &v, true
}

// projectRootOf is the directory of the nearest package.json above a file, or the file's own directory.
func projectRootOf(file string) string {
	for dir := filepath.Dir(file); ; dir = filepath.Dir(dir) {
		if _, err := os.Stat(filepath.Join(dir, "package.json")); err == nil {
			return dir
		}
		if filepath.Dir(dir) == dir {
			return filepath.Dir(file)
		}
	}
}

func resolveRoutePath(spec, callerFile string) string {
	if strings.HasPrefix(spec, "./") || strings.HasPrefix(spec, "../") {
		return filepath.Join(filepath.Dir(callerFile), spec)
	}
	return filepath.Join(projectRootOf(callerFile), strings.TrimLeft(spec, "/"))
}

// scriptOf is the file a `.url("METHOD", path, "script")` call names, or "".
func (a *Analyzer) scriptOf(call *tsfront.Node) string {
	callee := call.ChildByField("function")
	if callee == nil || callee.Type != "member_expression" || callee.ChildByField("property").Text() != "url" {
		return ""
	}
	args := arguments(call)
	if len(args) < 3 || args[0].Type != "string" {
		return ""
	}
	method, ok := args[0].StringValue()
	if !ok || !routeMethods[strings.ToUpper(method)] {
		return ""
	}
	script, isScript := literalScript(args[2])
	if !isScript || script == nil {
		return ""
	}
	return resolveRoutePath(*script, call.File.Path)
}

var scriptNameStrip = regexp.MustCompile(`\.[^./\\]+$`)
var scriptNameRuns = regexp.MustCompile(`[^A-Za-z0-9_]+`)

// scriptNameOf names a script function after its path from the project root: "api/v/[slug].ts" is "api-v-slug".
func (a *Analyzer) scriptNameOf(scriptFile, callerFile string) string {
	rel, err := filepath.Rel(projectRootOf(callerFile), scriptFile)
	if err != nil {
		rel = scriptFile
	}
	name := strings.Trim(scriptNameRuns.ReplaceAllString(scriptNameStrip.ReplaceAllString(rel, ""), "-"), "-")
	if name == "" {
		return "script"
	}
	return name
}

// mergeOptions is `{ ...base, ...over }`: a key keeps the place it first had.
func mergeOptions(base, over []Option) []Option {
	out := append([]Option{}, base...)
	for _, o := range over {
		replaced := false
		for i := range out {
			if out[i].Key == o.Key {
				out[i].Value, replaced = o.Value, true
			}
		}
		if !replaced {
			out = append(out, o)
		}
	}
	return out
}

// JwtSettings are the options of jwtAuth(...).
type JwtSettings struct {
	Issuer string
	// Header is lower case.
	Header         string
	JwksURI        string
	HasJwksURI     bool
	Audience       []string
	AudienceIsList bool
	HasAudience    bool
	ClockTolerance string
	// Order lists jwksUri, audience and clockToleranceSeconds by first assignment, as the TypeScript object keeps them.
	Order []string
}

func (s *JwtSettings) noteKey(key string) {
	for _, k := range s.Order {
		if k == key {
			return
		}
	}
	s.Order = append(s.Order, key)
}

func (a *Analyzer) readJwtSettings(call *tsfront.Node, at string) (*JwtSettings, error) {
	what := at + ": jwtAuth"
	args := arguments(call)
	if len(args) == 0 || args[0].Type != "object" {
		return nil, fmt.Errorf("%s options must be an object literal so cloudgear can read them", what)
	}
	settings := &JwtSettings{Header: "authorization"}
	for _, p := range args[0].NamedChildren() {
		if p.Type == "comment" {
			continue
		}
		if p.Type == "spread_element" {
			return nil, fmt.Errorf("%s: spread in options cannot be analyzed", what)
		}
		key, computed := propName(p)
		if computed {
			return nil, fmt.Errorf("%s:%d: computed property keys cannot be analyzed", a.rel(p.File.Path), p.Line())
		}
		var value *tsfront.Node
		if p.Type == "pair" {
			value = p.ChildByField("value")
		}
		switch key {
		case "issuer":
			v, err := secretString(value, what+" issuer")
			if err != nil {
				return nil, err
			}
			settings.Issuer = v
		case "jwksUri":
			v, err := secretString(value, what+" jwksUri")
			if err != nil {
				return nil, err
			}
			settings.JwksURI, settings.HasJwksURI = v, true
			settings.noteKey("jwksUri")
		case "header":
			v, err := secretString(value, what+" header")
			if err != nil {
				return nil, err
			}
			if !asciiOnly(v) {
				return nil, unsupported("a non-ASCII jwtAuth header")
			}
			settings.Header = strings.ToLower(v)
		case "audience":
			settings.HasAudience = true
			settings.noteKey("audience")
			if value != nil && value.Type == "array" {
				items, err := a.arrayItems(value, what)
				if err != nil {
					return nil, err
				}
				settings.AudienceIsList = true
				settings.Audience = nil
				for _, item := range items {
					if item == nil {
						return nil, fmt.Errorf("%s audience must be a string literal, got: ", what)
					}
					v, err := secretString(item, what+" audience")
					if err != nil {
						return nil, err
					}
					settings.Audience = append(settings.Audience, v)
				}
			} else {
				v, err := secretString(value, what+" audience")
				if err != nil {
					return nil, err
				}
				settings.AudienceIsList = false
				settings.Audience = []string{v}
			}
		case "clockToleranceSeconds":
			if value == nil || value.Type != "number" {
				return nil, fmt.Errorf("%s clockToleranceSeconds must be a number literal", what)
			}
			printed, ok := jsonx.NumberLiteral(value.Text())
			if !ok {
				return nil, unsupported("a clockToleranceSeconds the port cannot print exactly")
			}
			settings.ClockTolerance = printed
			settings.noteKey("clockToleranceSeconds")
		default:
			if p.Type == "pair" || p.Type == "shorthand_property_identifier" || (p.Type == "method_definition" && !p.HasChildOfType("get") && !p.HasChildOfType("set")) {
				return nil, fmt.Errorf(`%s: unknown option "%s"`, what, key)
			}
		}
	}
	if settings.Issuer == "" {
		return nil, fmt.Errorf("%s needs an issuer", what)
	}
	return settings, nil
}

// compiledExtension is a file the compiler reads as TypeScript, with the project's default options.
func compiledExtension(path string) bool {
	if strings.HasSuffix(path, ".d.ts") || strings.HasSuffix(path, ".d.mts") || strings.HasSuffix(path, ".d.cts") {
		return false
	}
	switch filepath.Ext(path) {
	case ".ts", ".tsx", ".mts", ".cts":
		return true
	}
	return false
}

// wrappedDefaultExport is `export default (expr)`, `expr as T`, `expr!` and the like: the compiler's exported
// declaration is then the wrapper, not a function.
func wrappedDefaultExport(f *tsfront.File) bool {
	for _, n := range f.Root.Children {
		if n.Type != "export_statement" || !n.HasChildOfType("default") {
			continue
		}
		if v := n.ChildByField("value"); v != nil {
			switch v.Type {
			case "parenthesized_expression", "as_expression", "satisfies_expression", "non_null_expression", "type_assertion":
				return true
			}
		}
	}
	return false
}

// plainMethod is a method that is neither an accessor nor a constructor.
func plainMethod(m *tsfront.Node) bool {
	return m != nil && !m.HasChildOfType("get") && !m.HasChildOfType("set") && memberNameOf(m) != "constructor"
}

// undecodable is a string or template literal whose value the port cannot compute (a lone surrogate, an escape the
// compiler cooks differently): the TypeScript reads such a value, so the port declines instead of reporting an error.
func undecodable(n *tsfront.Node) bool {
	return n != nil && (n.Type == "string" || (n.Type == "template_string" && !n.HasChildOfType("template_substitution")))
}

// decoratesSignature says the decorator is written before an overload or abstract method signature, which the TypeScript
// reads as a method.
func decoratesSignature(dec *tsfront.Node) bool {
	if dec.Parent == nil || dec.Parent.Type != "class_body" {
		return false
	}
	siblings := dec.Parent.Children
	for i, c := range siblings {
		if c != dec {
			continue
		}
		for _, next := range siblings[i+1:] {
			switch next.Type {
			case "decorator", "comment":
				continue
			case "method_signature", "abstract_method_signature":
				return true
			}
			return false
		}
	}
	return false
}

// reachesNoResource says a handler's modules cannot import anything grantable.
func (a *Analyzer) reachesNoResource(handler *tsfront.File, target string) bool {
	entries := []*tsfront.File{handler}
	if target != "" {
		entries = append(entries, a.P.Load(filepath.Join(a.Root, target)))
	}
	for _, entry := range entries {
		if entry == nil {
			return false
		}
		if a.P.MayReach(entry, "@cloudgear/") {
			return false
		}
	}
	return true
}
