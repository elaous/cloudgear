package analyze

import (
	"archive/zip"
	"errors"
	"fmt"
	"os"
	"path/filepath"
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
	case "aws":
	case "gcp", "azure":
		return nil, unsupported("a Go function on provider %q; the CLI deploys Go functions on aws only", model.Provider)
	default:
		return nil, fmt.Errorf(`%s: Provider must be "aws", "gcp" or "azure", got %q`, setup.Router.At, model.Provider)
	}
	stores, err := goStores(model, setup)
	if err != nil {
		return nil, err
	}
	fn, err := goFunction(in, model, setup, g.fsOptions)
	if err != nil {
		return nil, err
	}
	if err := goRoutes(model, fn, setup); err != nil {
		return nil, err
	}
	model.Warnings = append(model.Warnings, setup.Warnings...)
	if err := goUses(model, fn, setup, stores); err != nil {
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

func goStores(model *Model, setup *gofront.Setup) (map[*gofront.Blob]*Store, error) {
	out := map[*gofront.Blob]*Store{}
	for _, b := range setup.Blobs {
		d := &BlobDecl{At: b.At, URI: b.URI, StorePath: b.Path, Provider: b.Provider, Region: b.Region, HasRegion: b.HasRegion}
		name, err := d.validate()
		if err != nil {
			return nil, fmt.Errorf("%s: %s", b.At, err)
		}
		if b.HasRegion {
			if err := checkRegion(b.At+": BlobStore", b.Provider, b.Region); err != nil {
				return nil, err
			}
		}
		path, err := normalizeBlobPath(b.Path)
		if err != nil {
			return nil, fmt.Errorf("%s: %s", b.At, err)
		}
		resource, err := model.addResource(b.At, &Resource{Name: name, Provider: b.Provider, Region: b.Region, HasRegion: b.HasRegion, File: b.File, Line: b.Line})
		if err != nil {
			return nil, err
		}
		out[b] = &Store{Resource: resource, Path: path}
	}
	return out, nil
}

func checkRegion(at, provider, region string) error {
	if provider == "gcp" {
		if !gcpRegion.MatchString(region) {
			return fmt.Errorf(`%s: "%s" is not a GCP region such as "us-central1"`, at, region)
		}
	} else if !awsRegion.MatchString(region) {
		return fmt.Errorf(`%s: "%s" is not an AWS region such as "eu-west-1"`, at, region)
	}
	return nil
}

func goFunction(in Input, model *Model, setup *gofront.Setup, fsOptions []confine.Option) (*Function, error) {
	art := setup.Router.Artifact
	if art == nil {
		return nil, fmt.Errorf(`%s: functions.New needs functions.WithArtifact("<zip>") naming the zip you built from this program`, setup.Router.At)
	}
	foreign := &Foreign{Name: art.Name, Zip: art.Abs, Root: in.Root, Handler: "bootstrap", Architecture: art.Architecture}
	if foreign.Name == "" {
		name, err := foreignNameOf(art.Abs)
		if err != nil {
			return nil, fmt.Errorf("%s: %w; pass functions.WithFunctionName", art.At, err)
		}
		foreign.Name = name
	} else if !foreignName.MatchString(foreign.Name) {
		return nil, fmt.Errorf(`%s: function name "%s" must start with a letter and use up to 64 letters, digits, "_" or "-"`, art.At, foreign.Name)
	}
	abs, err := gofront.Within(in.Root, art.Abs)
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
		return nil, fmt.Errorf(`%s: artifact "%s" not found; build the zip first, or run generate with --build`, art.At, art.Raw)
	}
	if err := checkGoZip(root, art.Abs, info.Size()); err != nil {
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

// checkGoZip requires a readable, non-empty zip with an executable bootstrap entry.
func checkGoZip(root *confine.Root, path string, size int64) error {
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
	var total uint64
	for _, f := range zr.File {
		total += f.UncompressedSize64
	}
	if total > maxUnzippedBytes {
		return fmt.Errorf("unpacks to more than %d MB", maxUnzippedBytes>>20)
	}
	for _, f := range zr.File {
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
}

func goRoutes(model *Model, fn *Function, setup *gofront.Setup) error {
	names := map[string]string{}
	var defaultBus *Bus
	for _, r := range setup.Routes {
		key := r.Method + " " + r.Path
		for _, existing := range fn.Routes {
			if existing.Method == r.Method && existing.Path == r.Path {
				return fmt.Errorf(`%s: route "%s" is registered twice`, r.At, key)
			}
		}
		name := r.Name
		if name == "" {
			name = key
		}
		if clash, ok := names[name]; ok {
			return fmt.Errorf(`%s: route name "%s" is already used by %s; pass functions.WithName to tell them apart`, r.At, name, clash)
		}
		names[name] = key
		if _, seen := model.publicOf[key]; !seen {
			model.publicOrder = append(model.publicOrder, key)
		}
		model.publicOf[key] = r.Public
		fn.Routes = append(fn.Routes, Route{r.Method, r.Path, name})
		for _, s := range r.Schedules {
			schedule, err := goSchedule(s)
			if err != nil {
				return err
			}
			addSchedules(fn, []Schedule{schedule})
		}
		for _, e := range r.Events {
			d := &TriggerDecl{At: e.At, Type: e.Type}
			if err := d.validate(); err != nil {
				return err
			}
			if defaultBus == nil {
				defaultBus = &Bus{Name: "default", File: setup.Router.File, Line: setup.Router.Line}
				model.Buses = append(model.Buses, defaultBus)
			}
			addEvents(fn, []EventTrigger{{Bus: "default", Type: e.Type}})
		}
	}
	return nil
}

func goSchedule(s gofront.Schedule) (Schedule, error) {
	d := &ScheduleDecl{Cron: &CronDecl{At: s.At, Text: s.Expression}}
	for _, kv := range s.Query {
		name, value := kv[0], kv[1]
		if name == "" || !queryName.MatchString(name) || !queryValue.MatchString(value) || name == "__proto__" {
			return Schedule{}, fmt.Errorf("%s: query %s=%s may only use letters, digits and _ . : / -", s.At, name, value)
		}
		for _, existing := range d.Query {
			if existing.Key == name {
				return Schedule{}, fmt.Errorf("%s: query %s is given twice", s.At, name)
			}
		}
		d.Query = append(d.Query, Option{name, value})
	}
	return d.validate()
}

func goUses(model *Model, fn *Function, setup *gofront.Setup, stores map[*gofront.Blob]*Store) error {
	for _, u := range setup.Uses {
		store := stores[u.Blob]
		accesses := append([]string{}, u.Accesses...)
		if u.WidenedAt != "" {
			accesses = append([]string{}, allAccess...)
			model.Warnings = append(model.Warnings, fmt.Sprintf(`%s: BlobStore "%s" %s; granting every operation on it`, u.WidenedAt, store.Resource.Name, u.WidenedHow))
		}
		fn.Uses = append(fn.Uses, Use{Resource: store.Resource.Name, Path: store.Path, Accesses: accesses})
	}
	for _, s := range setup.Secrets {
		d := &SecretDecl{At: s.At, Provider: s.Provider, Service: s.Service}
		if d.Service == "" {
			d.Service = "ssm"
		}
		if err := d.checkProvider(); err != nil {
			return err
		}
		if err := d.checkService(); err != nil {
			return err
		}
		if s.Region != "" {
			if err := checkRegion(s.At+": SecretStore", s.Provider, s.Region); err != nil {
				return err
			}
		}
	}
	var bindings []SecretBinding
	for _, u := range setup.SecretUses {
		prefix, _, err := parseSecretPath(u.Path)
		if err != nil {
			return fmt.Errorf("%s: %s", u.At, err)
		}
		if !secretSegment.MatchString(u.Name) {
			return fmt.Errorf(`%s: Invalid secret name "%s": use letters, digits, "_", "." and "-"`, u.At, u.Name)
		}
		service := u.Store.Service
		if service == "" {
			service = "ssm"
		}
		bindings = append(bindings, SecretBinding{Provider: "aws", Service: service, Region: u.Store.Region, KMSKey: u.Store.KMSKey, Path: prefix, Name: u.Name})
	}
	fn.Secrets = uniqueSecrets(bindings)
	return nil
}
