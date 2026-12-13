package analyze

import (
	"archive/zip"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/elaous/cloudgear/cli/internal/analyze/pyfront"
	"github.com/elaous/cloudgear/cli/internal/confine"
)

// pythonRuntimes are the Lambda Python runtimes a function may declare.
var pythonRuntimes = map[string]bool{"python3.11": true, "python3.12": true, "python3.13": true, "python3.14": true, "python3.15": true}

// DefaultPythonRuntime is the runtime of a function that declares none.
const DefaultPythonRuntime = "python3.13"

// Python is the front end for setup.py. It parses the project's modules and never imports or runs them.
type Python struct {
	root      string
	fsOptions []confine.Option
}

// NewPython makes the front end; root bounds where pyproject.toml is searched for. The options configure its confined reads.
func NewPython(root string, fsOptions ...confine.Option) *Python {
	return &Python{root: root, fsOptions: fsOptions}
}

func (*Python) Language() string { return "python" }

func (*Python) Detect(entry string) bool { return strings.ToLower(filepath.Ext(entry)) == ".py" }

func (py *Python) ProjectName(dir string) (string, error) {
	return pyfront.ProjectName(dir, py.root, py.fsOptions...)
}

func (*Python) EnvUse(fn *Function) EnvUse {
	use, ok := fn.scan.(pyfront.EnvUse)
	if !ok {
		return EnvUse{}
	}
	out := EnvUse{Dynamic: use.Dynamic, Unresolved: use.Unresolved, Variables: make(map[string]EnvVar, len(use.Variables))}
	for name, v := range use.Variables {
		out.Variables[name] = EnvVar{Required: v.Required, Files: v.Files}
	}
	return out
}

func (py *Python) Analyze(in Input) (model *Model, err error) {
	defer func() {
		if r := recover(); r != nil {
			model, err = nil, fmt.Errorf("internal error while analyzing the Python setup: %v", r)
		}
	}()
	model, err = py.analyze(in)
	var u *pyfront.Unsupported
	if errors.As(err, &u) {
		return nil, &Unsupported{What: u.What}
	}
	return model, err
}

func (py *Python) analyze(in Input) (*Model, error) {
	project, err := pyfront.Load(in.Root, in.Entry, py.fsOptions...)
	if err != nil {
		return nil, err
	}
	setup, err := project.Read()
	if err != nil {
		return nil, err
	}
	model := &Model{publicOf: map[string]bool{}, Authenticated: "iam", Provider: setup.Router.Provider}
	switch model.Provider {
	case "aws", "gcp":
	case "azure":
		return nil, unsupported("a Python function on provider %q; the CLI deploys Python functions on aws and gcp only", model.Provider)
	default:
		return nil, fmt.Errorf(`%s: Provider must be "aws", "gcp" or "azure", got %q`, setup.Router.At, model.Provider)
	}
	shared := pyNeutral(setup)
	if err := checkGCPForeign(model.Provider, shared); err != nil {
		return nil, err
	}
	stores, err := foreignStores(model, shared)
	if err != nil {
		return nil, err
	}
	fn, err := pyFunction(in, model, setup, py.fsOptions)
	if err != nil {
		return nil, err
	}
	if err := foreignRoutes(model, fn, shared); err != nil {
		return nil, err
	}
	model.Warnings = append(model.Warnings, shared.Warnings...)
	if err := foreignUses(model, fn, shared, stores); err != nil {
		return nil, err
	}
	fn.scan = setup.Env
	return model, nil
}

func pyFunction(in Input, model *Model, setup *pyfront.Setup, fsOptions []confine.Option) (*Function, error) {
	art := setup.Router.Artifact
	if art == nil {
		return nil, fmt.Errorf(`%s: Router needs artifact="<zip>" naming the zip you built from this program`, setup.Router.At)
	}
	if in.BuildArtifact != nil {
		return nil, fmt.Errorf("%s: --build does not build Python artifacts; build the zip yourself, for example with `pip install -t build/package -r requirements.txt`, then zip build/package and your code", art.At)
	}
	runtime := art.Runtime
	if runtime == "" {
		runtime = DefaultPythonRuntime
	}
	gcp := model.Provider == "gcp"
	if !gcp && !pythonRuntimes[runtime] {
		return nil, fmt.Errorf(`%s: runtime "%s" is not a Lambda Python runtime the CLI deploys (python3.11 to python3.15)`, art.At, runtime)
	}
	handler := art.Handler
	if gcp {
		if !pythonRuntimes[runtime] {
			return nil, fmt.Errorf(`%s: runtime "%s" is not a Python runtime the CLI deploys on gcp (python3.11 to python3.15)`, art.At, runtime)
		}
		gcpRuntime, entryPoint, err := gcpSourceSettings(art.At, strings.ReplaceAll(runtime, ".", ""), handler, art.Architecture, "", "python")
		if err != nil {
			return nil, err
		}
		runtime, handler = gcpRuntime, entryPoint
		if art.Handler == "" && setup.EntryModule == "main" && !setup.EntryBindsHandler {
			model.Warnings = append(model.Warnings, fmt.Sprintf(`%s: the default entry point "%s" is not defined in main.py; add handler = router.gcp_handler() or pass handler="function_name"`, art.At, handler))
		}
	} else if handler == "" {
		handler = setup.EntryModule + ".handler"
		if !pyHandler.MatchString(handler) {
			return nil, fmt.Errorf(`%s: the setup file name "%s" cannot name a handler module; pass handler="module.function"`, art.At, setup.EntryModule)
		}
		if !setup.EntryBindsHandler {
			model.Warnings = append(model.Warnings, fmt.Sprintf(`%s: the default handler "%s" is not defined in %s; add handler = router.lambda_handler() or pass handler="module.function"`, art.At, handler, setup.EntryModule+".py"))
		}
	}
	foreign := &Foreign{Name: art.Name, Zip: art.Abs, Root: in.Root, Handler: handler, Architecture: art.Architecture, Runtime: runtime}
	if foreign.Name == "" {
		name, err := foreignNameOf(art.Abs)
		if err != nil {
			return nil, fmt.Errorf("%s: %w; pass function_name=", art.At, err)
		}
		foreign.Name = name
	} else if !foreignName.MatchString(foreign.Name) {
		return nil, fmt.Errorf(`%s: function name "%s" must start with a letter and use up to 64 letters, digits, "_" or "-"`, art.At, foreign.Name)
	}
	abs, err := confine.Within(in.Root, art.Abs)
	if err != nil {
		return nil, fmt.Errorf(`%s: the artifact "%s" must be inside the project: %w`, art.At, art.Raw, err)
	}
	foreign.Zip = abs
	root, err := confine.Open(in.Root, fsOptions...)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	info, err := root.Stat(abs)
	if err != nil || !info.Mode().IsRegular() {
		return nil, fmt.Errorf(`%s: artifact "%s" not found; build the zip first`, art.At, art.Raw)
	}
	check := func() error { return checkPythonZip(root, abs, info.Size(), handler) }
	if gcp {
		check = func() error { return checkGCPSourceZip(root, abs, info.Size(), "main.py") }
	}
	if err := check(); err != nil {
		return nil, fmt.Errorf(`%s: artifact "%s" %w`, art.At, art.Raw, err)
	}
	fn := foreignFunction(model, foreign)
	if rel, err := filepath.Rel(in.Root, abs); err == nil {
		fn.File = filepath.ToSlash(rel)
	}
	fn.Source = SourceRef{File: setup.Router.File, Line: setup.Router.Line, Symbol: fn.Name}
	return fn, nil
}

// checkPythonZip requires a readable, non-empty zip with the handler's module at its top level.
func checkPythonZip(root *confine.Root, path string, size int64, handler string) error {
	module := handler[:strings.LastIndexByte(handler, '.')]
	base := strings.ReplaceAll(module, ".", "/")
	candidates := []string{base + ".py", base + "/__init__.py"}
	return checkZip(root, path, size, func(files []*zip.File) error {
		for _, f := range files {
			for _, want := range candidates {
				if f.Name != want {
					continue
				}
				if f.Mode()&os.ModeSymlink != 0 {
					return fmt.Errorf("holds a handler module entry %s that is a symbolic link", want)
				}
				return nil
			}
		}
		return fmt.Errorf("has no %s or %s entry for the handler module %q", candidates[0], candidates[1], module)
	})
}

// pyNeutral turns what the Python front end read into the setup the shared derivation takes.
func pyNeutral(setup *pyfront.Setup) *foreignSetup {
	out := &foreignSetup{Provider: setup.Router.Provider, Warnings: setup.Warnings, RouterFile: setup.Router.File, RouterLine: setup.Router.Line, NameHint: "name="}
	blobs := map[*pyfront.Blob]*foreignBlob{}
	for _, b := range setup.Blobs {
		nb := &foreignBlob{At: b.At, File: b.File, Line: b.Line, Provider: b.Provider, URI: b.URI, Path: b.Path, Region: b.Region, HasRegion: b.HasRegion}
		blobs[b] = nb
		out.Blobs = append(out.Blobs, nb)
	}
	stores := map[*pyfront.SecretStore]*foreignSecretStore{}
	for _, s := range setup.Secrets {
		ns := &foreignSecretStore{At: s.At, Provider: s.Provider, Service: s.Service, Region: s.Region, KMSKey: s.KMSKey}
		stores[s] = ns
		out.Secrets = append(out.Secrets, ns)
	}
	for _, r := range setup.Routes {
		nr := foreignRoute{At: r.At, Method: r.Method, Path: r.Path, Name: r.Name, Public: r.Public}
		for _, sc := range r.Schedules {
			nr.Schedules = append(nr.Schedules, foreignSchedule{At: sc.At, Expression: sc.Expression, Query: sc.Query})
		}
		for _, e := range r.Events {
			nr.Events = append(nr.Events, foreignEvent{At: e.At, Type: e.Type})
		}
		out.Routes = append(out.Routes, nr)
	}
	for _, u := range setup.Uses {
		out.Uses = append(out.Uses, &foreignBlobUse{Blob: blobs[u.Blob], Accesses: u.Accesses, WidenedAt: u.WidenedAt, WidenedHow: u.WidenedHow})
	}
	for _, u := range setup.SecretUses {
		out.SecretUses = append(out.SecretUses, foreignSecretUse{Store: stores[u.Store], Path: u.Path, At: u.At, Name: u.Name})
	}
	for _, c := range setup.Calls {
		if b, ok := c.Subject.(*pyfront.Blob); ok {
			c.Subject = blobs[b]
		}
		out.Calls = append(out.Calls, c)
	}
	return out
}

var pyHandler = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*(\.[A-Za-z_][A-Za-z0-9_]*)+$`)
