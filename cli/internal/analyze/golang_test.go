package analyze

import (
	"archive/zip"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

const goHeader = `package main

import (
	"strconv"
	"context"
	"os"

	"github.com/elaous/cloudgear/go/blob"
	"github.com/elaous/cloudgear/go/functions"
)

var _ = os.Getenv
var _ = blob.New

var rt, _ = functions.New("aws", functions.WithArtifact("app.zip"))

func init() { _ = rt.URL("GET", "/x", handler) }

`

func goProject(t *testing.T, files map[string]string, withZip bool) (root string) {
	t.Helper()
	root = t.TempDir()
	files["go.mod"] = "module example.com/acme/shop/v2\n\ngo 1.26\n"
	for name, body := range files {
		path := filepath.Join(root, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if withZip {
		writeZip(t, filepath.Join(root, "app.zip"))
	}
	return root
}

func writeZip(t *testing.T, path string) {
	t.Helper()
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	zw := zip.NewWriter(f)
	header := &zip.FileHeader{Name: "bootstrap", Method: zip.Deflate}
	header.SetMode(0o755)
	w, _ := zw.CreateHeader(header)
	_, _ = w.Write([]byte("x"))
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	f.Close()
}

func analyzeGo(root string, in Input) (*Model, error) {
	in.Root, in.Entry = root, filepath.Join(root, "setup.go")
	return NewGo(root).Analyze(in)
}

func TestGoProjectNameIsTheModuleElement(t *testing.T) {
	root := goProject(t, map[string]string{"setup.go": "package main\n"}, false)
	name, err := NewGo(root).ProjectName(root)
	if err != nil || name != "shop" {
		t.Fatalf("%q %v", name, err)
	}
}

func TestGoStoresTrackedThroughAliasesAndShadowing(t *testing.T) {
	root := goProject(t, map[string]string{
		"setup.go": strings.Replace(goHeader, `"os"`, `"os"
	helper "example.com/acme/shop/v2/internal/helper"`, 1) + `func handler(ctx context.Context, req *functions.Request) (any, error) {
	return helper.Read(ctx)
}
`,
		"data.go": `package main

import "github.com/elaous/cloudgear/go/blob"

var data, _ = blob.New("aws", "s3://shop-data", blob.WithPath("/in/"))
`,
		"internal/helper/helper.go": `package helper

import (
	"strconv"
	"context"
	"os"

	"example.com/acme/shop/v2/internal/store"
)

func Read(ctx context.Context) (any, error) {
	_ = os.Getenv("HELPER_VAR")
	return store.Data.Get(ctx, "k")
}
`,
		"internal/store/store.go": `package store

import "github.com/elaous/cloudgear/go/blob"

var Data, _ = blob.New("aws", "s3://shop-data", blob.WithPath("/in/"))
`,
	}, true)
	model, err := analyzeGo(root, Input{})
	if err != nil {
		t.Fatal(err)
	}
	fn := model.Functions[0]
	if len(model.Resources) != 1 || len(fn.Uses) != 1 || fn.Uses[0].Path != "in/" || strings.Join(fn.Uses[0].Accesses, ",") != "read" {
		t.Fatalf("resources %+v uses %+v", model.Resources, fn.Uses)
	}
	use := NewGo("").EnvUse(fn)
	if v, ok := use.Variables["HELPER_VAR"]; !ok || !v.Required || v.Files[0] != "internal/helper/helper.go" {
		t.Fatalf("env: %+v", use)
	}
}

func TestGoUnknownCallsAreUnresolvedNeverAbsent(t *testing.T) {
	root := goProject(t, map[string]string{"setup.go": goHeader + `func handler(ctx context.Context, req *functions.Request) (any, error) {
	ghost()
	return nil, nil
}
`}, true)
	model, err := analyzeGo(root, Input{})
	if err != nil {
		t.Fatal(err)
	}
	use := NewGo("").EnvUse(model.Functions[0])
	if len(use.Unresolved) != 1 || !strings.HasSuffix(use.Unresolved[0], ": ghost (identifier)") {
		t.Fatalf("unresolved: %v", use.Unresolved)
	}
}

func TestGoDeclinesWhatItCannotRead(t *testing.T) {
	cases := map[string]struct{ source, want string }{
		"dot import": {`package main

import . "os"
`, "a dot import of os"},
		"gcp":       {strings.Replace(goHeader, `"aws", functions`, `"gcp", functions`, 1) + "func handler(ctx context.Context, req *functions.Request) (any, error) { return nil, nil }\n", `provider "gcp"`},
		"no router": {"package main\n", "No functions.New(...) found"},
		"router in function": {`package main

import "github.com/elaous/cloudgear/go/functions"

func build() { functions.New("aws") }
`, "assign functions.New(...) to a package-level var"},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			root := goProject(t, map[string]string{"setup.go": c.source}, true)
			_, err := analyzeGo(root, Input{})
			if err == nil || !strings.Contains(err.Error(), c.want) {
				t.Fatalf("error: %v", err)
			}
		})
	}
}

func TestGoBuildHookRunsBeforeTheArtifactIsRead(t *testing.T) {
	root := goProject(t, map[string]string{"setup.go": goHeader + "func handler(ctx context.Context, req *functions.Request) (any, error) { return nil, nil }\n"}, false)
	var got ArtifactBuild
	model, err := analyzeGo(root, Input{BuildArtifact: func(b ArtifactBuild) error {
		got = b
		writeZip(t, b.Zip)
		return nil
	}})
	if err != nil {
		t.Fatal(err)
	}
	if got.Dir != root || got.Zip != filepath.Join(root, "app.zip") || model.Functions[0].Foreign == nil {
		t.Fatalf("build %+v", got)
	}
	if _, err := analyzeGo(root, Input{BuildArtifact: func(ArtifactBuild) error { return os.ErrPermission }}); err == nil || !strings.Contains(err.Error(), `building artifact "app.zip"`) {
		t.Fatalf("error: %v", err)
	}
}

func TestGoRejectsArtifactsOutsideTheProject(t *testing.T) {
	for name, path := range map[string]string{"parent": "../escape.zip", "absolute": "/etc/passwd"} {
		t.Run(name, func(t *testing.T) {
			src := strings.Replace(goHeader, `"app.zip"`, `"`+path+`"`, 1) + "func handler(ctx context.Context, req *functions.Request) (any, error) { return nil, nil }\n"
			root := goProject(t, map[string]string{"setup.go": src}, true)
			_, err := analyzeGo(root, Input{})
			if err == nil || !strings.Contains(err.Error(), "must be inside the project") {
				t.Fatalf("error: %v", err)
			}
		})
	}
}

func TestGoChecksTheZipContents(t *testing.T) {
	src := goHeader + "func handler(ctx context.Context, req *functions.Request) (any, error) { return nil, nil }\n"
	write := func(root string, entries map[string]os.FileMode) {
		f, _ := os.Create(filepath.Join(root, "app.zip"))
		zw := zip.NewWriter(f)
		for name, mode := range entries {
			h := &zip.FileHeader{Name: name}
			h.SetMode(mode)
			w, _ := zw.CreateHeader(h)
			_, _ = w.Write([]byte("x"))
		}
		_ = zw.Close()
		f.Close()
	}
	cases := map[string]struct {
		entries map[string]os.FileMode
		want    string
	}{
		"empty":          {map[string]os.FileMode{}, "empty zip"},
		"no bootstrap":   {map[string]os.FileMode{"main": 0o755}, "no bootstrap entry"},
		"not executable": {map[string]os.FileMode{"bootstrap": 0o644}, "not executable"},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			root := goProject(t, map[string]string{"setup.go": src}, false)
			write(root, c.entries)
			if _, err := analyzeGo(root, Input{}); err == nil || !strings.Contains(err.Error(), c.want) {
				t.Fatalf("error: %v", err)
			}
		})
	}
}

func TestGoRequiresPackageMainAndABuildableArtifactPath(t *testing.T) {
	handler := "func handler(ctx context.Context, req *functions.Request) (any, error) { return nil, nil }\n"
	root := goProject(t, map[string]string{"setup.go": strings.Replace(goHeader, "package main", "package app", 1) + handler}, true)
	if _, err := analyzeGo(root, Input{}); err == nil || !strings.Contains(err.Error(), "package main") {
		t.Fatalf("error: %v", err)
	}
	root = goProject(t, map[string]string{"cmd/api/setup.go": strings.Replace(goHeader, `"app.zip"`, `"../../app.zip"`, 1) + handler}, true)
	in := Input{Root: root, Entry: filepath.Join(root, "cmd/api/setup.go"), BuildArtifact: func(ArtifactBuild) error { t.Fatal("built outside the directory"); return nil }}
	if _, err := NewGo(root).Analyze(in); err == nil || !strings.Contains(err.Error(), "with --build") {
		t.Fatalf("error: %v", err)
	}
}

func TestGoDoesNotFollowSymlinksOutOfTheProject(t *testing.T) {
	outside := t.TempDir()
	if err := os.WriteFile(filepath.Join(outside, "evil.go"), []byte("package evil\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	root := goProject(t, map[string]string{"setup.go": strings.Replace(goHeader, `"os"`, `"os"
	"example.com/acme/shop/v2/internal/evil"`, 1) + "var _ = evil.X\nfunc handler(ctx context.Context, req *functions.Request) (any, error) { return nil, nil }\n"}, true)
	if err := os.MkdirAll(filepath.Join(root, "internal"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(root, "internal", "evil")); err != nil {
		t.Skip("symbolic links are not available")
	}
	if _, err := analyzeGo(root, Input{}); err == nil || !strings.Contains(err.Error(), "outside the project root") {
		t.Fatalf("error: %v", err)
	}
	// A linked source file is refused too.
	root = goProject(t, map[string]string{"setup.go": goHeader + "func handler(ctx context.Context, req *functions.Request) (any, error) { return nil, nil }\n"}, true)
	if err := os.Symlink(filepath.Join(outside, "evil.go"), filepath.Join(root, "evil.go")); err != nil {
		t.Skip("symbolic links are not available")
	}
	if _, err := analyzeGo(root, Input{}); err == nil || !strings.Contains(err.Error(), "outside the project root") {
		t.Fatalf("error: %v", err)
	}
}

func TestGoCapsSourceSizeAndFoldDepth(t *testing.T) {
	handler := "func handler(ctx context.Context, req *functions.Request) (any, error) { return nil, nil }\n"
	root := goProject(t, map[string]string{"setup.go": goHeader + handler + "// " + strings.Repeat("x", 3<<20) + "\n"}, true)
	if _, err := analyzeGo(root, Input{}); err == nil || !strings.Contains(err.Error(), "larger than") {
		t.Fatalf("error: %v", err)
	}
	deep := strings.Repeat("(", 300) + `"/x"` + strings.Repeat(")", 300)
	src := strings.Replace(goHeader, `rt.URL("GET", "/x"`, `rt.URL("GET", `+deep, 1) + handler
	root = goProject(t, map[string]string{"setup.go": strings.Replace(src, `, handler) }`, `, handler) }`, 1)}, true)
	if _, err := analyzeGo(root, Input{}); err == nil || !strings.Contains(err.Error(), "levels deep") {
		t.Fatalf("error: %v", err)
	}
}

func TestGoBuildConstraintsFollowTheDeclaredArchitecture(t *testing.T) {
	handler := "func handler(ctx context.Context, req *functions.Request) (any, error) { return nil, nil }\n"
	files := map[string]string{
		"setup.go": strings.Replace(goHeader, `"app.zip"`, `"app.zip", functions.WithArchitecture("arm64")`, 1) + handler,
		"arm.go":   "//go:build arm64\n\npackage main\n\nvar _ = os.Getenv(\"ARM_ONLY\")\n",
		"amd.go":   "//go:build amd64\n\npackage main\n\nvar _ = os.Getenv(\"AMD_ONLY\")\n",
	}
	files["arm.go"] = strings.Replace(files["arm.go"], "package main\n", "package main\n\nimport \"os\"\n", 1)
	files["amd.go"] = strings.Replace(files["amd.go"], "package main\n", "package main\n\nimport \"os\"\n", 1)
	root := goProject(t, files, true)
	model, err := analyzeGo(root, Input{})
	if err != nil {
		t.Fatal(err)
	}
	use := NewGo("").EnvUse(model.Functions[0])
	if _, ok := use.Variables["ARM_ONLY"]; !ok {
		t.Fatalf("env: %+v", use.Variables)
	}
	if _, ok := use.Variables["AMD_ONLY"]; ok {
		t.Fatalf("an amd64 file was read for arm64: %+v", use.Variables)
	}
}

func TestGoRejectsSymlinkedAncestorsAndNeverCreatesDirectoriesOutside(t *testing.T) {
	outside := t.TempDir()
	handler := "func handler(ctx context.Context, req *functions.Request) (any, error) { return nil, nil }\n"
	src := strings.Replace(goHeader, `"app.zip"`, `"link/new/app.zip"`, 1) + handler
	root := goProject(t, map[string]string{"setup.go": src}, false)
	if err := os.Symlink(outside, filepath.Join(root, "link")); err != nil {
		t.Skip("symbolic links are not available")
	}
	built := false
	_, err := analyzeGo(root, Input{BuildArtifact: func(ArtifactBuild) error { built = true; return nil }})
	if err == nil || !strings.Contains(err.Error(), "outside the project root") || built {
		t.Fatalf("error: %v, built: %v", err, built)
	}
	if entries, _ := os.ReadDir(outside); len(entries) != 0 {
		t.Fatalf("something was created outside the root: %v", entries)
	}
}

func TestGoUsesOnlyTheCleanedArtifactPath(t *testing.T) {
	outside := t.TempDir()
	root := goProject(t, map[string]string{}, false)
	if err := os.Symlink(outside, filepath.Join(root, "link")); err != nil {
		t.Skip("symbolic links are not available")
	}
	// The path is cleaned once, and only the cleaned path is used from then on.
	src := strings.Replace(goHeader, `"app.zip"`, `"`+root+`/link/../app.zip"`, 1) + "func handler(ctx context.Context, req *functions.Request) (any, error) { return nil, nil }\n"
	if err := os.WriteFile(filepath.Join(root, "setup.go"), []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}
	writeZip(t, filepath.Join(root, "app.zip"))
	model, err := analyzeGo(root, Input{})
	if err != nil {
		t.Fatal(err)
	}
	if zip := model.Functions[0].Foreign.Zip; zip != filepath.Join(root, "app.zip") {
		t.Fatalf("the function reads %s", zip)
	}
}

func TestGoBoundsConstantFolding(t *testing.T) {
	var b strings.Builder
	b.WriteString("const c1 = \"xxxxxxxxxxxxxxxx\"\n")
	for i := 2; i <= 40; i++ {
		b.WriteString("const c" + strconv.Itoa(i) + " = c" + strconv.Itoa(i-1) + " + c" + strconv.Itoa(i-1) + "\n")
	}
	src := strings.Replace(goHeader, `rt.URL("GET", "/x"`, `rt.URL("GET", c40`, 1) + b.String() + "func handler(ctx context.Context, req *functions.Request) (any, error) { return nil, nil }\n"
	root := goProject(t, map[string]string{"setup.go": src}, true)
	if _, err := analyzeGo(root, Input{}); err == nil || !(strings.Contains(err.Error(), "too complex to fold") || strings.Contains(err.Error(), "once folded")) {
		t.Fatalf("error: %v", err)
	}
}

func TestGoReportsImplicitEnvironmentAndExternalReferences(t *testing.T) {
	src := strings.Replace(goHeader, `"os"`, `"os"
	"time"
	"github.com/acme/ext"`, 1) + `type Callback func()

type holder struct{ hooks []Callback }

var h = holder{}

func handler(ctx context.Context, req *functions.Request) (any, error) {
	_, _ = os.UserHomeDir()
	_, _ = time.LoadLocation("UTC")
	f := ext.Do
	_ = f
	ext.T{}.Run()
	h.hooks[0]()
	return nil, nil
}
`
	root := goProject(t, map[string]string{"setup.go": src}, true)
	model, err := analyzeGo(root, Input{})
	if err != nil {
		t.Fatal(err)
	}
	use := NewGo("").EnvUse(model.Functions[0])
	joined := strings.Join(use.Dynamic, "\n") + "\n" + strings.Join(use.Unresolved, "\n")
	for _, want := range []string{"os.UserHomeDir", "time.LoadLocation", "ext.Do (external reference)", "ext.T (external reference)", "hooks (function field)"} {
		if !strings.Contains(joined, want) {
			t.Errorf("missing %q in:\n%s", want, joined)
		}
	}
}

func TestGoZipLimits(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "big.zip")
	f, _ := os.Create(path)
	zw := zip.NewWriter(f)
	h := &zip.FileHeader{Name: "bootstrap", Method: zip.Store, UncompressedSize64: 300 << 20, CompressedSize64: 1}
	h.SetMode(0o755)
	w, _ := zw.CreateRaw(h)
	_, _ = w.Write([]byte("x"))
	_ = zw.Close()
	f.Close()
	if err := checkGoZip(path); err == nil || !strings.Contains(err.Error(), "unpacks to more than") {
		t.Fatalf("error: %v", err)
	}
	link := filepath.Join(dir, "link.zip")
	f, _ = os.Create(link)
	zw = zip.NewWriter(f)
	h = &zip.FileHeader{Name: "bootstrap"}
	h.SetMode(os.ModeSymlink | 0o755)
	w, _ = zw.CreateHeader(h)
	_, _ = w.Write([]byte("/etc/passwd"))
	_ = zw.Close()
	f.Close()
	if err := checkGoZip(link); err == nil || !strings.Contains(err.Error(), "symbolic link") {
		t.Fatalf("error: %v", err)
	}
}

func TestGoArm64OnlyProjectIsReadUnderArm64(t *testing.T) {
	files := map[string]string{
		"setup.go": strings.Replace(goHeader, `"app.zip"`, `"app.zip", functions.WithArchitecture("arm64")`, 1),
		"arm.go":   "//go:build arm64\n\npackage main\n\nimport (\n\t\"context\"\n\n\t\"github.com/elaous/cloudgear/go/functions\"\n)\n\nfunc handler(ctx context.Context, req *functions.Request) (any, error) { return nil, nil }\n",
	}
	root := goProject(t, files, true)
	model, err := analyzeGo(root, Input{})
	if err != nil {
		t.Fatal(err)
	}
	if model.Functions[0].Foreign.Architecture != "arm64" {
		t.Fatalf("function: %+v", model.Functions[0].Foreign)
	}
}
