package generate

import (
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/elaous/cloudgear/cli/internal/analyze"
	"github.com/elaous/cloudgear/cli/internal/prototxt"
)

func generatePython(t *testing.T, root string) (*Result, error) {
	t.Helper()
	return GenerateWith(analyze.NewPython(root), root, Options{
		Entry:      filepath.Join(root, "setup.py"),
		ConfigPath: filepath.Join(root, "cloudgear.prototxt"),
		BuildDir:   filepath.Join(root, ".cloudgear", "build"),
		Bundle: func(name, outDir string, spec BundleSpec) (string, string, error) {
			return "", "", errors.New("a Python function is never bundled")
		},
	})
}

func TestPythonCrossLanguageFixtures(t *testing.T) {
	cases, err := filepath.Glob(filepath.Join(crosslangDir, "*", "setup.py"))
	if err != nil || len(cases) == 0 {
		t.Fatalf("no fixtures: %v", err)
	}
	for _, setup := range cases {
		dir := filepath.Dir(setup)
		t.Run(filepath.Base(dir), func(t *testing.T) {
			root := t.TempDir()
			copyTree(t, dir, root)
			res, err := generatePython(t, root)
			wantError := filepath.Join(dir, "expected.python.error")
			if _, statErr := os.Stat(wantError); statErr == nil || strings.HasPrefix(filepath.Base(dir), "err-") {
				if err == nil {
					t.Fatal("expected an error")
				}
				compareGolden(t, wantError, err.Error()+"\n")
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			compareGolden(t, filepath.Join(dir, "expected.python.prototxt"), prototxt.Encode(res.Config, Header))
			compareGolden(t, filepath.Join(dir, "expected.python.report"), crosslangReport(res))
		})
	}
}

// The fields below differ between a Go and a Python variant by design and are the only ones the parity test ignores:
//   - function.source.file: the artifact's path (build/app.zip against build/python/app.zip);
//   - function.bundle.sha256: the hash of a different stub zip;
//   - function.runtime: provided.al2023 against the Python runtime;
//   - function.handler and function.source.export: bootstrap against setup.handler;
//   - resource.source: the line of the store declaration, which moves with the language's syntax;
//   - the line, column and file extension of every position in a warning, notice or env file name.
var (
	ignoredLines = regexp.MustCompile(`(?m)^((?:  (?:runtime|handler|source)|    (?:file|export|sha256)): ).*$`)
	positions    = regexp.MustCompile(`\b(\w+)\.(go|py):\d+:\d+`)
	filesField   = regexp.MustCompile(`files=\S+`)
	zipPath      = regexp.MustCompile(`build/(python/)?app\.zip`)
	extensions   = regexp.MustCompile(`\b(setup|hooks|core|billing)\.(go|py)\b`)
	genericExt   = regexp.MustCompile(`\.(go|py)\b`)
)

func normalizeParity(text string) string {
	text = ignoredLines.ReplaceAllString(text, "$1<ignored>")
	text = positions.ReplaceAllString(text, "$1:<line>:<col>")
	text = filesField.ReplaceAllStringFunc(text, func(m string) string { return genericExt.ReplaceAllString(m, "") })
	text = zipPath.ReplaceAllString(text, "<zip>")
	return extensions.ReplaceAllString(text, "$1")
}

// parityCases are the fixtures that hold the same application in Go and in Python.
var parityCases = []string{"blob-only", "loop-calls", "router-basic", "router-secrets", "schedule", "warn-store-value"}

func TestPythonAndGoVariantsGenerateTheSameModel(t *testing.T) {
	for _, name := range parityCases {
		dir := filepath.Join(crosslangDir, name)
		t.Run(name, func(t *testing.T) {
			goRoot, pyRoot := t.TempDir(), t.TempDir()
			copyTree(t, dir, goRoot)
			copyTree(t, dir, pyRoot)
			goRes, err := GenerateWith(analyze.NewGo(goRoot), goRoot, Options{
				Entry:      filepath.Join(goRoot, "setup.go"),
				ConfigPath: filepath.Join(goRoot, "cloudgear.prototxt"),
				BuildDir:   filepath.Join(goRoot, ".cloudgear", "build"),
				Bundle:     func(string, string, BundleSpec) (string, string, error) { return "", "", errors.New("never bundled") },
			})
			if err != nil {
				t.Fatal(err)
			}
			pyRes, err := generatePython(t, pyRoot)
			if err != nil {
				t.Fatal(err)
			}
			want := normalizeParity(prototxt.Encode(goRes.Config, Header) + crosslangReport(goRes))
			got := normalizeParity(prototxt.Encode(pyRes.Config, Header) + crosslangReport(pyRes))
			if want != got {
				t.Fatalf("the Python variant differs from the Go variant:\n--- go\n%s\n--- python\n%s", want, got)
			}
		})
	}
}
