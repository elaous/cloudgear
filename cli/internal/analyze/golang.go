package analyze

import (
	"archive/zip"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/elaous/cloudgear/cli/internal/analyze/gofront"
	"github.com/elaous/cloudgear/cli/internal/confine"
	"github.com/elaous/cloudgear/cli/internal/gobuild"
)

// Go is the front end for setup.go. It parses the project's Go packages and never runs them.
type Go struct {
	root      string
	fsOptions []confine.Option
}

// NewGo makes the front end; root bounds where go.mod is searched for. The options configure its confined reads.
func NewGo(root string, fsOptions ...confine.Option) *Go {
	return &Go{root: root, fsOptions: fsOptions}
}

func (*Go) Language() string { return "go" }

func (*Go) Detect(entry string) bool { return filepath.Ext(entry) == ".go" }

func (g *Go) ProjectName(dir string) (string, error) { return gofront.ProjectName(dir, g.root) }

func (*Go) EnvUse(fn *Function) EnvUse {
	use, ok := fn.scan.(gofront.EnvUse)
	if !ok {
		return EnvUse{}
	}
	out := EnvUse{Dynamic: use.Dynamic, Unresolved: use.Unresolved, Variables: make(map[string]EnvVar, len(use.Variables))}
	for name, v := range use.Variables {
		out.Variables[name] = EnvVar{Required: v.Required, Files: v.Files}
	}
	return out
}

func (g *Go) Analyze(in Input) (model *Model, err error) {
	defer func() {
		if r := recover(); r != nil {
			model, err = nil, fmt.Errorf("internal error while analyzing the Go setup: %v", r)
		}
	}()
	model, err = g.analyze(in)
	var u *gofront.Unsupported
	if errors.As(err, &u) {
		return nil, &Unsupported{What: u.What}
	}
	return model, err
}

func (g *Go) analyze(in Input) (*Model, error) {
	declared, err := gofront.DeclaredArchitecture(in.Root, in.Entry, g.fsOptions...)
	if err != nil {
		return nil, err
	}
	goarch, err := gobuild.GOARCH(declared)
	if err != nil {
		return nil, fmt.Errorf("the declared architecture: %w", err)
	}
	setup, err := readGo(in, goarch, g.fsOptions)
	if err != nil {
		return nil, err
	}
	if art := setup.Router.Artifact; art != nil && art.Architecture != declared {
		if art.Architecture == "" {
			return nil, fmt.Errorf("%s: the architecture %q is declared outside the options of functions.WithArtifact; pass it there", art.At, declared)
		}
		if declared == "" {
			return nil, fmt.Errorf("%s: the architecture %q is not a string literal or a constant of the same file, or it is set outside the setup directory, so the build constraints cannot follow it; give it as a literal in the setup directory", art.At, art.Architecture)
		}
		return nil, fmt.Errorf("%s: the architecture is %q here but %q elsewhere in the setup directory; declare it once", art.At, art.Architecture, declared)
	}
	model := &Model{publicOf: map[string]bool{}, Authenticated: "iam", Provider: setup.Router.Provider}
	switch model.Provider {
	case "aws", "gcp":
	case "azure":
		return nil, unsupported("a Go function on provider %q; the CLI deploys Go functions on aws and gcp only", model.Provider)
	default:
		return nil, fmt.Errorf(`%s: Provider must be "aws", "gcp" or "azure", got %q`, setup.Router.At, model.Provider)
	}
	shared := goNeutral(setup)
	if err := checkGCPForeign(model.Provider, shared); err != nil {
		return nil, err
	}
	stores, err := foreignStores(model, shared)
	if err != nil {
		return nil, err
	}
	fn, err := goFunction(in, model, setup, g.fsOptions)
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

func readGo(in Input, goarch string, fsOptions []confine.Option) (*gofront.Setup, error) {
	project, err := gofront.Load(in.Root, in.Entry, goarch, fsOptions...)
	if err != nil {
		return nil, err
	}
	return project.Read()
}

func goFunction(in Input, model *Model, setup *gofront.Setup, fsOptions []confine.Option) (*Function, error) {
	art := setup.Router.Artifact
	if art == nil {
		return nil, fmt.Errorf(`%s: functions.New needs functions.WithArtifact("<zip>") naming the zip you built from this program`, setup.Router.At)
	}
	foreign := &Foreign{Name: art.Name, Zip: art.Abs, Root: in.Root, Handler: "bootstrap", Architecture: art.Architecture}
	gcp := model.Provider == "gcp"
	if gcp {
		runtime, entryPoint, err := gcpSourceSettings(art.At, art.Runtime, art.EntryPoint, art.Architecture, DefaultGCPGoRuntime, "go")
		if err != nil {
			return nil, err
		}
		foreign.Runtime, foreign.Handler, foreign.Architecture = runtime, entryPoint, ""
		if in.BuildArtifact != nil {
			return nil, fmt.Errorf("%s: --build builds a Lambda bootstrap binary; zip the source of a gcp function (go.mod and your packages) yourself", art.At)
		}
	} else if art.Runtime != "" || art.EntryPoint != "" {
		return nil, fmt.Errorf("%s: functions.WithRuntime and functions.WithEntryPoint apply to provider gcp only", art.At)
	}
	if foreign.Name == "" {
		name, err := foreignNameOf(art.Abs)
		if err != nil {
			return nil, fmt.Errorf("%s: %w; pass functions.WithFunctionName", art.At, err)
		}
		foreign.Name = name
	} else if !foreignName.MatchString(foreign.Name) {
		return nil, fmt.Errorf(`%s: function name "%s" must start with a letter and use up to 64 letters, digits, "_" or "-"`, art.At, foreign.Name)
	}
	abs, err := confine.Within(in.Root, art.Abs)
	if err != nil {
		return nil, fmt.Errorf(`%s: the artifact "%s" must be inside the project: %w`, art.At, art.Raw, err)
	}
	art.Abs = abs
	foreign.Zip = abs
	if in.BuildArtifact != nil {
		rel, err := filepath.Rel(in.Root, art.Abs)
		if err != nil {
			return nil, err
		}
		zip := filepath.Join(setup.Root, rel)
		if inside, err := filepath.Rel(setup.EntryDir, zip); err != nil || inside == ".." || strings.HasPrefix(inside, ".."+string(filepath.Separator)) {
			return nil, fmt.Errorf(`%s: with --build the artifact "%s" must be inside %s, the directory that is built`, art.At, art.Raw, filepath.ToSlash(setup.EntryDir))
		}
		build := ArtifactBuild{Root: setup.Root, Dir: setup.EntryDir, Architecture: art.Architecture, Zip: zip, GoMod: setup.Module.GoMod, GoSum: setup.Module.GoSum}
		if err := in.BuildArtifact(build); err != nil {
			return nil, fmt.Errorf("%s: building artifact %q: %w", art.At, art.Raw, err)
		}
	}
	root, err := confine.Open(in.Root, fsOptions...)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	info, err := root.Stat(art.Abs)
	if err != nil || !info.Mode().IsRegular() {
		if gcp {
			return nil, fmt.Errorf(`%s: artifact "%s" not found; build the zip first`, art.At, art.Raw)
		}
		return nil, fmt.Errorf(`%s: artifact "%s" not found; build the zip first, or run generate with --build`, art.At, art.Raw)
	}
	check := checkGoZip
	if gcp {
		check = checkGCPGoZip
	}
	if err := check(root, art.Abs, info.Size()); err != nil {
		return nil, fmt.Errorf(`%s: artifact "%s" %w`, art.At, art.Raw, err)
	}
	fn := foreignFunction(model, foreign)
	if rel, err := filepath.Rel(in.Root, art.Abs); err == nil {
		fn.File = filepath.ToSlash(rel)
	}
	fn.Source = SourceRef{File: setup.Router.File, Line: setup.Router.Line, Symbol: fn.Name}
	return fn, nil
}

// maxUnzippedBytes is Lambda's limit for an unzipped package.
const maxUnzippedBytes = 250 << 20

// maxZipEntries bounds the entries of a zip the front end reads the directory of.
const maxZipEntries = 100000

// checkZip requires a readable, non-empty zip whose entries stay inside it, and runs entry on the entries.
func checkZip(root *confine.Root, path string, size int64, entry func([]*zip.File) error) error {
	f, err := root.Open(path)
	if err != nil {
		return fmt.Errorf("cannot be read (%v)", err)
	}
	defer f.Close()
	zr, err := zip.NewReader(f, size)
	if err != nil {
		return fmt.Errorf("is not a zip file (%v)", err)
	}
	if len(zr.File) == 0 {
		return errors.New("is an empty zip")
	}
	if len(zr.File) > maxZipEntries {
		return fmt.Errorf("holds more than %d entries", maxZipEntries)
	}
	var total uint64
	for _, f := range zr.File {
		total += f.UncompressedSize64
		if strings.HasPrefix(f.Name, "/") || strings.Contains(f.Name, "\\") || slices.Contains(strings.Split(f.Name, "/"), "..") {
			return fmt.Errorf("holds an entry named %q that is not a path inside the zip", f.Name)
		}
	}
	if total > maxUnzippedBytes {
		return fmt.Errorf("unpacks to more than %d MB", maxUnzippedBytes>>20)
	}
	return entry(zr.File)
}

// checkGoZip requires a readable, non-empty zip with an executable bootstrap entry.
func checkGoZip(root *confine.Root, path string, size int64) error {
	return checkZip(root, path, size, func(files []*zip.File) error {
		for _, f := range files {
			if f.Name == "bootstrap" {
				if f.Mode()&os.ModeSymlink != 0 {
					return errors.New("holds a bootstrap entry that is a symbolic link")
				}
				if f.Mode()&0o111 == 0 {
					return errors.New("holds a bootstrap entry that is not executable")
				}
				return nil
			}
		}
		return errors.New("has no bootstrap entry at its top level")
	})
}

// checkGCPGoZip requires a source zip with go.mod at its top level.
func checkGCPGoZip(root *confine.Root, path string, size int64) error {
	return checkGCPSourceZip(root, path, size, "go.mod")
}

// goNeutral turns what the Go front end read into the setup the shared derivation takes.
func goNeutral(setup *gofront.Setup) *foreignSetup {
	out := &foreignSetup{Provider: setup.Router.Provider, Warnings: setup.Warnings, RouterFile: setup.Router.File, RouterLine: setup.Router.Line, NameHint: "functions.WithName"}
	blobs := map[*gofront.Blob]*foreignBlob{}
	for _, b := range setup.Blobs {
		nb := &foreignBlob{At: b.At, File: b.File, Line: b.Line, Provider: b.Provider, URI: b.URI, Path: b.Path, Region: b.Region, HasRegion: b.HasRegion}
		blobs[b] = nb
		out.Blobs = append(out.Blobs, nb)
	}
	stores := map[*gofront.SecretStore]*foreignSecretStore{}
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
		if b, ok := c.Subject.(*gofront.Blob); ok {
			c.Subject = blobs[b]
		}
		out.Calls = append(out.Calls, c)
	}
	return out
}
