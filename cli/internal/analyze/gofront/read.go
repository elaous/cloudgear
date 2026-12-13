package gofront

import (
	"fmt"
	"go/ast"
	"go/token"
	"path/filepath"
	"strings"

	"github.com/elaous/cloudgear/cli/internal/analyze/callgraph"
	"github.com/elaous/cloudgear/cli/internal/confine"
)

// Artifact is the zip a router names with functions.WithArtifact.
type Artifact struct {
	At, Raw, Architecture, Name, Runtime, EntryPoint string
	// Abs is the zip's absolute path.
	Abs string
}

// Blob is a blob.New declaration.
type Blob struct {
	At, File            string
	Line                int
	Provider, URI, Path string
	Region              string
	HasRegion           bool
	decl                *Decl
}

// SecretStore is a secrets.New declaration.
type SecretStore struct {
	At, Provider, Service, Region, KMSKey string
	decl                                  *Decl
}

// Schedule is a functions.WithSchedule option.
type Schedule struct {
	At, Expression string
	Query          [][2]string
}

// Event is a functions.OnEvent option.
type Event struct{ At, Type string }

// Route is a Router.URL call.
type Route struct {
	At, Method, Path, Name string
	Public                 bool
	Schedules              []Schedule
	Events                 []Event
	handler                ast.Expr
	file                   *File
}

// Router is the functions.New declaration.
type Router struct {
	At, File, Provider string
	Line               int
	Artifact           *Artifact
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
	// Module is the verified go.mod and go.sum of the project.
	Module *Module
	// Root and EntryDir are the physical paths of the project root and of the setup file's directory.
	Root, EntryDir string
}

const newHint = "assign %s.New(...) to a package-level var, as in `var x, err = %s.New(...)`, so its usage can be traced"

// runtimeOnlyOptions configure calls and local serving, not the deployment.
var runtimeOnlyOptions = map[string]bool{
	"WithMode": true, "WithEndpoints": true, "WithEndpointsFile": true, "WithAuthentication": true,
	"WithCredentials": true, "WithRegion": true, "WithTokenHeader": true, "WithHTTPClient": true,
}

var routerMethods = map[string]bool{
	"URL": true, "URLs": true, "URLFrom": true, "Fetch": true, "FetchVia": true, "FetchPath": true, "Listen": true,
	"Close": true, "GcpHandler": true, "LambdaHandler": true, "Mode": true, "Routes": true, "ServeHTTP": true,
}

type newCall struct {
	lib  string
	call *ast.CallExpr
	decl *Decl
	file *File
}

// Read finds the declarations, the routes and the code they reach.
func (p *Project) Read() (result *Setup, err error) {
	defer recoverTo(&err)
	if p.Entry.Name != "main" {
		return nil, fmt.Errorf("%s: the setup package is %q; a Lambda artifact is built from package main", p.rel(p.Entry.Dir), p.Entry.Name)
	}
	setup := &Setup{Module: p.Mod, Root: p.Root, EntryDir: p.Entry.Dir}
	var news []*newCall
	known := map[*ast.CallExpr]bool{}
	for _, pkg := range p.Packages {
		for _, f := range pkg.Files {
			for _, decl := range f.AST.Decls {
				gen, ok := decl.(*ast.GenDecl)
				if !ok || gen.Tok != token.VAR {
					continue
				}
				for _, s := range gen.Specs {
					spec := s.(*ast.ValueSpec)
					if len(spec.Values) != 1 {
						continue
					}
					call, ok := spec.Values[0].(*ast.CallExpr)
					if !ok {
						continue
					}
					for _, lib := range []string{"functions", "blob", "secrets"} {
						if libCall(f, call, lib, "New") {
							if len(spec.Names) != 2 || spec.Names[0].Name == "_" {
								return nil, fmt.Errorf("%s: "+newHint, p.pos(call), lib, lib)
							}
							known[call] = true
							news = append(news, &newCall{lib: lib, call: call, decl: pkg.decls[spec.Names[0].Name], file: f})
						}
					}
				}
			}
			var misplaced error
			ast.Inspect(f.AST, func(n ast.Node) bool {
				call, ok := n.(*ast.CallExpr)
				if !ok || known[call] || misplaced != nil {
					return true
				}
				for _, lib := range []string{"functions", "blob", "secrets"} {
					if libCall(f, call, lib, "New") {
						misplaced = fmt.Errorf("%s: "+newHint, p.pos(call), lib, lib)
					}
				}
				return true
			})
			if misplaced != nil {
				return nil, misplaced
			}
		}
	}
	var routers []*newCall
	blobs := map[*Decl]*Blob{}
	stores := map[*Decl]*SecretStore{}
	for _, n := range news {
		switch n.lib {
		case "functions":
			routers = append(routers, n)
		case "blob":
			b, err := p.readBlob(n)
			if err != nil {
				return nil, err
			}
			blobs[n.decl] = b
			setup.Blobs = append(setup.Blobs, b)
		case "secrets":
			s, err := p.readSecretStore(n)
			if err != nil {
				return nil, err
			}
			s.decl = n.decl
			stores[n.decl] = s
			setup.Secrets = append(setup.Secrets, s)
		}
	}
	switch {
	case len(routers) == 0:
		return nil, fmt.Errorf("No functions.New(...) found in %s or its imports", p.rel(p.Entry.Dir))
	case len(routers) > 1:
		var places []string
		for _, r := range routers {
			places = append(places, p.pos(r.call))
		}
		return nil, fmt.Errorf("Only one functions.New per app is supported, found: %s", strings.Join(places, ", "))
	}
	router, err := p.readRouter(routers[0])
	if err != nil {
		return nil, err
	}
	setup.Router = router
	if err := p.readRoutes(setup, routers[0].decl); err != nil {
		return nil, err
	}
	if len(setup.Routes) == 0 {
		return nil, fmt.Errorf("%s: the router has no .URL(...) routes", router.At)
	}
	return setup, p.scan(setup, routers[0].decl, blobs, stores)
}

func (p *Project) callArgs(f *File, call *ast.CallExpr, what string) ([]ast.Expr, error) {
	if call.Ellipsis.IsValid() {
		return nil, fmt.Errorf("%s: %s cannot take a spread argument", p.pos(call), what)
	}
	return call.Args, nil
}

// optionCalls checks every argument is a call of an option of the library package and returns them.
func (p *Project) optionCalls(f *File, args []ast.Expr, lib, what string) ([]*ast.CallExpr, []string, error) {
	var calls []*ast.CallExpr
	var names []string
	for _, arg := range args {
		call, ok := arg.(*ast.CallExpr)
		if ok {
			if sel, isSel := call.Fun.(*ast.SelectorExpr); isSel && importOf(f, sel.X) == libBase+lib {
				if _, err := p.callArgs(f, call, what+" option"); err != nil {
					return nil, nil, err
				}
				calls = append(calls, call)
				names = append(names, sel.Sel.Name)
				continue
			}
		}
		return nil, nil, fmt.Errorf("%s: %s options must be calls of %s options written in place", p.pos(arg), what, lib)
	}
	return calls, names, nil
}

func (p *Project) oneString(f *File, call *ast.CallExpr, what string) (string, error) {
	if len(call.Args) != 1 {
		return "", fmt.Errorf("%s: %s takes one argument", p.pos(call), what)
	}
	return p.fold(f, call.Args[0], what)
}

func (p *Project) readBlob(n *newCall) (*Blob, error) {
	f, call := n.file, n.call
	at := p.pos(call)
	pos := p.Fset.Position(call.Pos())
	b := &Blob{At: at, File: p.rel(pos.Filename), Line: pos.Line, decl: n.decl}
	args, err := p.callArgs(f, call, "blob.New")
	if err != nil {
		return nil, err
	}
	if len(args) < 2 {
		return nil, fmt.Errorf("%s: blob.New needs a provider and a URI", at)
	}
	if b.Provider, err = p.fold(f, args[0], "BlobStore provider"); err != nil {
		return nil, err
	}
	if b.URI, err = p.fold(f, args[1], "BlobStore URI"); err != nil {
		return nil, err
	}
	calls, names, err := p.optionCalls(f, args[2:], "blob", "BlobStore")
	if err != nil {
		return nil, err
	}
	for i, c := range calls {
		switch names[i] {
		case "WithPath":
			b.Path, err = p.oneString(f, c, "BlobStore path")
		case "WithRegion":
			b.Region, err = p.oneString(f, c, "BlobStore region")
			b.HasRegion = true
		default:
			return nil, unsupported("blob.%s (%s)", names[i], p.pos(c))
		}
		if err != nil {
			return nil, err
		}
	}
	return b, nil
}

func (p *Project) readSecretStore(n *newCall) (*SecretStore, error) {
	f, call := n.file, n.call
	s := &SecretStore{At: p.pos(call), Service: ""}
	args, err := p.callArgs(f, call, "secrets.New")
	if err != nil {
		return nil, err
	}
	if len(args) < 1 {
		return nil, fmt.Errorf("%s: secrets.New needs a provider", s.At)
	}
	if s.Provider, err = p.fold(f, args[0], "SecretStore provider"); err != nil {
		return nil, err
	}
	calls, names, err := p.optionCalls(f, args[1:], "secrets", "SecretStore")
	if err != nil {
		return nil, err
	}
	for i, c := range calls {
		switch names[i] {
		case "WithService":
			s.Service, err = p.oneString(f, c, "SecretStore service")
		case "WithRegion":
			s.Region, err = p.oneString(f, c, "SecretStore region")
		case "WithKMSKey":
			s.KMSKey, err = p.oneString(f, c, "SecretStore KMS key")
		default:
			return nil, unsupported("secrets.%s (%s)", names[i], p.pos(c))
		}
		if err != nil {
			return nil, err
		}
	}
	return s, nil
}

func (p *Project) readRouter(n *newCall) (*Router, error) {
	f, call := n.file, n.call
	pos := p.Fset.Position(call.Pos())
	r := &Router{At: p.pos(call), File: p.rel(pos.Filename), Line: pos.Line}
	args, err := p.callArgs(f, call, "functions.New")
	if err != nil {
		return nil, err
	}
	if len(args) == 0 {
		return nil, fmt.Errorf("%s: functions.New provider must be a string literal, got: nothing", r.At)
	}
	if r.Provider, err = p.fold(f, args[0], "functions.New provider"); err != nil {
		return nil, err
	}
	calls, names, err := p.optionCalls(f, args[1:], "functions", "functions.New")
	if err != nil {
		return nil, err
	}
	for i, c := range calls {
		name := names[i]
		switch {
		case name == "WithArtifact":
			if r.Artifact, err = p.readArtifact(f, c); err != nil {
				return nil, err
			}
		case name == "WithAuthenticator":
			return nil, unsupported("functions.WithAuthenticator (%s): no verifying runtime exists for a Go function yet", p.pos(c))
		case name == "WithRateLimit":
			return nil, unsupported("functions.WithRateLimit (%s)", p.pos(c))
		case runtimeOnlyOptions[name]:
		default:
			return nil, unsupported("functions.%s (%s)", name, p.pos(c))
		}
	}
	return r, nil
}

func (p *Project) readArtifact(f *File, call *ast.CallExpr) (*Artifact, error) {
	if len(call.Args) == 0 {
		return nil, fmt.Errorf("%s: WithArtifact needs the path of the zip", p.pos(call))
	}
	a := &Artifact{At: p.pos(call)}
	var err error
	if a.Raw, err = p.fold(f, call.Args[0], "the artifact path"); err != nil {
		return nil, err
	}
	if a.Raw == "" {
		return nil, fmt.Errorf("%s: the artifact path must not be empty", p.pos(call.Args[0]))
	}
	joined := a.Raw
	if !filepath.IsAbs(joined) {
		joined = filepath.Dir(f.Path) + string(filepath.Separator) + filepath.FromSlash(a.Raw)
	}
	if a.Abs, err = confine.Within(p.Root, joined); err != nil {
		return nil, fmt.Errorf(`%s: the artifact "%s" must be inside the project: %w`, p.pos(call.Args[0]), a.Raw, err)
	}
	calls, names, err := p.optionCalls(f, call.Args[1:], "functions", "WithArtifact")
	if err != nil {
		return nil, err
	}
	for i, c := range calls {
		switch names[i] {
		case "WithArchitecture":
			if a.Architecture, err = p.oneString(f, c, "the artifact architecture"); err == nil && a.Architecture != "x86_64" && a.Architecture != "arm64" {
				err = fmt.Errorf(`%s: the artifact architecture must be "x86_64" or "arm64", got "%s"`, p.pos(c), a.Architecture)
			}
		case "WithFunctionName":
			a.Name, err = p.oneString(f, c, "the function name")
		case "WithRuntime":
			a.Runtime, err = p.oneString(f, c, "the runtime")
		case "WithEntryPoint":
			a.EntryPoint, err = p.oneString(f, c, "the entry point")
		default:
			return nil, unsupported("functions.%s as an artifact option (%s)", names[i], p.pos(c))
		}
		if err != nil {
			return nil, err
		}
	}
	return a, nil
}

func (p *Project) readRoutes(setup *Setup, router *Decl) error {
	for _, pkg := range p.Packages {
		for _, f := range pkg.Files {
			var failure error
			ast.Inspect(f.AST, func(n ast.Node) bool {
				call, ok := n.(*ast.CallExpr)
				if !ok || failure != nil {
					return failure == nil
				}
				sel, ok := call.Fun.(*ast.SelectorExpr)
				if !ok || p.resolveExpr(f, sel.X) != router {
					return true
				}
				switch sel.Sel.Name {
				case "URL":
					route, err := p.readRoute(f, call)
					if err != nil {
						failure = err
						return false
					}
					setup.Routes = append(setup.Routes, route)
				case "Foreign":
					failure = unsupported("Router.Foreign (%s); declare the zip with functions.WithArtifact", p.pos(call))
				}
				return true
			})
			if failure != nil {
				return failure
			}
		}
	}
	return nil
}

var methodNames = map[string]bool{"GET": true, "POST": true, "PUT": true, "PATCH": true, "DELETE": true, "HEAD": true, "OPTIONS": true, "*": true}

func (p *Project) readRoute(f *File, call *ast.CallExpr) (*Route, error) {
	at := p.pos(call)
	args, err := p.callArgs(f, call, "URL")
	if err != nil {
		return nil, err
	}
	if len(args) < 3 {
		return nil, fmt.Errorf("%s: URL needs a method, a path and a handler", at)
	}
	r := &Route{At: at, handler: args[2], file: f}
	method, err := p.fold(f, args[0], "the route method")
	if err != nil {
		return nil, err
	}
	r.Method = strings.ToUpper(method)
	if !methodNames[r.Method] {
		return nil, fmt.Errorf(`%s: unsupported HTTP method "%s", expected one of GET, POST, PUT, PATCH, DELETE, HEAD, OPTIONS or "*"`, p.pos(args[0]), r.Method)
	}
	if r.Path, err = p.fold(f, args[1], "the route path"); err != nil {
		return nil, err
	}
	calls, names, err := p.optionCalls(f, args[3:], "functions", "route")
	if err != nil {
		return nil, err
	}
	for i, c := range calls {
		switch names[i] {
		case "WithName":
			if r.Name, err = p.oneString(f, c, "the route name"); err == nil && (r.Name == "" || strings.HasPrefix(r.Name, "/") || strings.HasPrefix(r.Name, `\`) || strings.Contains(r.Name, "://")) {
				err = fmt.Errorf(`%s: the route name "%s" must not be empty, start with "/" or "\" or look like a URL`, p.pos(c), r.Name)
			}
		case "Public":
			r.Public = true
		case "WithRequest":
		case "WithSchedule":
			var s Schedule
			if s, err = p.readSchedule(f, c); err == nil {
				r.Schedules = append(r.Schedules, s)
			}
		case "OnEvent":
			var t string
			if t, err = p.oneString(f, c, "the event type"); err == nil {
				r.Events = append(r.Events, Event{At: p.pos(c), Type: t})
			}
		default:
			return nil, unsupported("functions.%s as a route option (%s)", names[i], p.pos(c))
		}
		if err != nil {
			return nil, err
		}
	}
	return r, nil
}

func (p *Project) readSchedule(f *File, call *ast.CallExpr) (Schedule, error) {
	s := Schedule{At: p.pos(call)}
	if len(call.Args) == 0 || len(call.Args) > 2 {
		return s, fmt.Errorf("%s: WithSchedule takes a cron expression and optional query parameters", s.At)
	}
	var err error
	if s.Expression, err = p.fold(f, call.Args[0], "the cron expression"); err != nil {
		return s, err
	}
	if len(call.Args) == 2 {
		lit, ok := call.Args[1].(*ast.CompositeLit)
		if !ok {
			return s, fmt.Errorf("%s: the schedule query must be a map literal", p.pos(call.Args[1]))
		}
		for _, elt := range lit.Elts {
			kv, ok := elt.(*ast.KeyValueExpr)
			if !ok {
				return s, fmt.Errorf("%s: the schedule query must hold key: value pairs", p.pos(elt))
			}
			key, err := p.fold(f, kv.Key, "a schedule query name")
			if err != nil {
				return s, err
			}
			value, err := p.fold(f, kv.Value, "a schedule query value")
			if err != nil {
				return s, err
			}
			s.Query = append(s.Query, [2]string{key, value})
		}
	}
	return s, nil
}
