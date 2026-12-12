package analyze

import (
	"archive/zip"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writeEntriesZip(t *testing.T, path string, entries ...string) {
	t.Helper()
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	zw := zip.NewWriter(f)
	for _, name := range entries {
		header := &zip.FileHeader{Name: strings.TrimSuffix(name, "@link"), Method: zip.Deflate}
		header.SetMode(0o644)
		if strings.HasSuffix(name, "@link") {
			header.SetMode(os.ModeSymlink | 0o777)
		}
		w, _ := zw.CreateHeader(header)
		_, _ = w.Write([]byte("x"))
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
}

func gcpGoSource(options string) string {
	return strings.Replace(goHeader, `functions.New("aws", functions.WithArtifact("app.zip"))`, `functions.New("gcp", functions.WithArtifact("app.zip"`+options+`))`, 1) +
		"func handler(ctx context.Context, req *functions.Request) (any, error) { return nil, nil }\n"
}

func gcpGoProject(t *testing.T, options string, entries ...string) string {
	t.Helper()
	root := goProject(t, map[string]string{"setup.go": gcpGoSource(options)}, false)
	if entries != nil {
		writeEntriesZip(t, filepath.Join(root, "app.zip"), entries...)
	}
	return root
}

func TestGoOnGCPIsAForeignSourceFunction(t *testing.T) {
	root := gcpGoProject(t, `, functions.WithRuntime("go126"), functions.WithEntryPoint("api")`, "go.mod", "main.go")
	model, err := analyzeGo(root, Input{})
	if err != nil {
		t.Fatal(err)
	}
	fn := model.Functions[0]
	if model.Provider != "gcp" || fn.Foreign == nil || fn.Foreign.Runtime != "go126" || fn.Foreign.Handler != "api" || fn.Foreign.Architecture != "" {
		t.Fatalf("%+v %+v", model.Provider, fn.Foreign)
	}
}

func TestGoOnGCPDefaultsTheRuntimeAndEntryPoint(t *testing.T) {
	model, err := analyzeGo(gcpGoProject(t, "", "go.mod"), Input{})
	if err != nil {
		t.Fatal(err)
	}
	if f := model.Functions[0].Foreign; f.Runtime != "go127" || f.Handler != "handler" {
		t.Fatalf("%+v", f)
	}
}

func TestGoOnGCPRefusals(t *testing.T) {
	cases := map[string]struct {
		options string
		entries []string
		build   bool
		want    string
	}{
		"architecture":   {`, functions.WithArchitecture("arm64")`, []string{"go.mod"}, false, "does not apply to provider gcp"},
		"lambda runtime": {`, functions.WithRuntime("provided.al2023")`, []string{"go.mod"}, false, "is not a Cloud Functions go runtime"},
		"python runtime": {`, functions.WithRuntime("python313")`, []string{"go.mod"}, false, "is not a Cloud Functions go runtime"},
		"old runtime":    {`, functions.WithRuntime("go123")`, []string{"go.mod"}, false, "is not a Cloud Functions go runtime"},
		"entry point":    {`, functions.WithEntryPoint("a-b")`, []string{"go.mod"}, false, "must be an identifier"},
		"no go.mod":      {"", []string{"main.go"}, false, "has no go.mod entry at its top level"},
		"nested go.mod":  {"", []string{"src/go.mod"}, false, "has no go.mod entry at its top level"},
		"go.mod symlink": {"", []string{"go.mod@link"}, false, "not a regular file"},
		"dotdot entry":   {"", []string{"go.mod", "../x"}, false, "not a path inside the zip"},
		"missing":        {"", nil, false, "not found; build the zip first"},
		"build":          {"", []string{"go.mod"}, true, "--build builds a Lambda bootstrap"},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			in := Input{}
			if c.build {
				in.BuildArtifact = func(ArtifactBuild) error { return nil }
			}
			_, err := analyzeGo(gcpGoProject(t, c.options, c.entries...), in)
			if err == nil || !strings.Contains(err.Error(), c.want) {
				t.Fatalf("got %v, want %q", err, c.want)
			}
		})
	}
}

func TestGoRuntimeAndEntryPointNeedProviderGCP(t *testing.T) {
	src := strings.Replace(goHeader, `functions.WithArtifact("app.zip")`, `functions.WithArtifact("app.zip", functions.WithRuntime("go127"))`, 1) + "func handler(ctx context.Context, req *functions.Request) (any, error) { return nil, nil }\n"
	root := goProject(t, map[string]string{"setup.go": src}, true)
	if _, err := analyzeGo(root, Input{}); err == nil || !strings.Contains(err.Error(), "apply to provider gcp only") {
		t.Fatal(err)
	}
}

func gcpPyProject(t *testing.T, router string, entries ...string) string {
	t.Helper()
	src := strings.Replace(pyHeader, `router = functions.Router("aws", artifact="app.zip")`, router, 1)
	return pyProject(t, map[string]string{"setup.py": src}, entries...)
}

func TestPythonOnGCPIsAForeignSourceFunction(t *testing.T) {
	root := gcpPyProject(t, `router = functions.Router("gcp", artifact="app.zip", runtime="python3.12", handler="api")`, "main.py", "requirements.txt")
	model, err := analyzePython(root, Input{})
	if err != nil {
		t.Fatal(err)
	}
	if f := model.Functions[0].Foreign; f.Runtime != "python312" || f.Handler != "api" || f.Architecture != "" {
		t.Fatalf("%+v", f)
	}
}

func TestPythonOnGCPDefaultsAndWarnsWhenHandlerIsNotBound(t *testing.T) {
	root := gcpPyProject(t, `router = functions.Router("gcp", artifact="app.zip")`, "main.py")
	model, err := analyzePython(root, Input{})
	if err != nil {
		t.Fatal(err)
	}
	if f := model.Functions[0].Foreign; f.Runtime != "python313" || f.Handler != "handler" {
		t.Fatalf("%+v", f)
	}
}

func TestPythonOnGCPRefusals(t *testing.T) {
	cases := map[string]struct {
		router  string
		entries []string
		want    string
	}{
		"architecture": {`router = functions.Router("gcp", artifact="app.zip", architecture="arm64")`, []string{"main.py"}, "does not apply to provider gcp"},
		"old runtime":  {`router = functions.Router("gcp", artifact="app.zip", runtime="python3.9")`, []string{"main.py"}, "is not a Python runtime the CLI deploys on gcp"},
		"dotted":       {`router = functions.Router("gcp", artifact="app.zip", handler="main.handler")`, []string{"main.py"}, "name of the function in main.py"},
		"no main":      {`router = functions.Router("gcp", artifact="app.zip")`, []string{"app/main.py"}, "has no main.py entry at its top level"},
		"main link":    {`router = functions.Router("gcp", artifact="app.zip")`, []string{"main.py@link"}, "not a regular file"},
		"missing":      {`router = functions.Router("gcp", artifact="app.zip")`, nil, "not found; build the zip first"},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			_, err := analyzePython(gcpPyProject(t, c.router, c.entries...), Input{})
			if err == nil || !strings.Contains(err.Error(), c.want) {
				t.Fatalf("got %v, want %q", err, c.want)
			}
		})
	}
}

func TestCheckGCPSourceZipMarker(t *testing.T) {
	cases := map[string]struct {
		entries []string
		want    string
	}{
		"one":       {[]string{"go.mod", "main.go"}, ""},
		"duplicate": {[]string{"go.mod", "main.go", "go.mod"}, "go.mod more than once"},
		"symlink":   {[]string{"go.mod@link"}, "not a regular file"},
		"missing":   {[]string{"sub/go.mod"}, "has no go.mod entry"},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "src.zip")
			writeEntriesZip(t, path, c.entries...)
			zr, err := zip.OpenReader(path)
			if err != nil {
				t.Fatal(err)
			}
			defer zr.Close()
			err = checkMarkerEntry(zr.File, "go.mod")
			if (c.want == "") != (err == nil) || (err != nil && !strings.Contains(err.Error(), c.want)) {
				t.Fatalf("got %v", err)
			}
		})
	}
}

func TestPythonOnGCPWarnsOnlyWhenTheSetupFileIsMainPy(t *testing.T) {
	root := gcpPyProject(t, `router = functions.Router("gcp", artifact="app.zip")`, "main.py")
	model, err := analyzePython(root, Input{})
	if err != nil || len(model.Warnings) != 0 {
		t.Fatalf("%v %v", err, model.Warnings)
	}
	src := strings.Replace(pyHeader, `router = functions.Router("aws", artifact="app.zip")`, `router = functions.Router("gcp", artifact="app.zip")`, 1)
	src = strings.Replace(src, "def handler(", "def other(", 1)
	root = pyProject(t, map[string]string{"main.py": src}, "main.py")
	model, err = analyzePython(root, Input{Entry: filepath.Join(root, "main.py")})
	if err != nil || len(model.Warnings) != 1 || !strings.Contains(model.Warnings[0], "not defined in main.py") {
		t.Fatalf("%v %v", err, model.Warnings)
	}
}
