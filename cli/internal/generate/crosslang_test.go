package generate

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/elaous/cloudgear/cli/internal/analyze"
	"github.com/elaous/cloudgear/cli/internal/prototxt"
)

const crosslangDir = "../../../tests/fixtures/crosslang"

func copyTree(t *testing.T, from, to string) {
	t.Helper()
	err := filepath.WalkDir(from, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(from, path)
		if d.IsDir() {
			return os.MkdirAll(filepath.Join(to, rel), 0o755)
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		return os.WriteFile(filepath.Join(to, rel), data, 0o644)
	})
	if err != nil {
		t.Fatal(err)
	}
}

func crosslangReport(res *Result) string {
	var b strings.Builder
	b.WriteString("warnings:\n")
	for _, w := range res.Warnings {
		fmt.Fprintf(&b, "- %s\n", w)
	}
	b.WriteString("notices:\n")
	for _, n := range res.Notices {
		fmt.Fprintf(&b, "- %s\n", n)
	}
	b.WriteString("env:\n")
	for _, fn := range res.Env.Functions {
		fmt.Fprintf(&b, "- %s\n", fn.Name)
		for _, v := range fn.Variables {
			fmt.Fprintf(&b, "  %s required=%v provided=%q files=%s\n", v.Name, v.Required, v.Provided, strings.Join(v.Files, ","))
		}
		for _, d := range fn.Dynamic {
			fmt.Fprintf(&b, "  dynamic %s\n", d)
		}
	}
	return b.String()
}

func compareGolden(t *testing.T, path, got string) {
	t.Helper()
	if os.Getenv("UPDATE_GOLDEN") == "1" {
		if os.Getenv("CI") != "" {
			t.Fatal("UPDATE_GOLDEN is not allowed when CI is set")
		}
		if err := os.WriteFile(path, []byte(got), 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("%v (run with UPDATE_GOLDEN=1)", err)
	}
	if string(want) != got {
		t.Fatalf("%s differs:\n--- want\n%s\n--- got\n%s", path, want, got)
	}
}

func TestCrossLanguageFixtures(t *testing.T) {
	cases, err := filepath.Glob(filepath.Join(crosslangDir, "*", "setup.go"))
	if err != nil || len(cases) == 0 {
		t.Fatalf("no fixtures: %v", err)
	}
	for _, setup := range cases {
		dir := filepath.Dir(setup)
		t.Run(filepath.Base(dir), func(t *testing.T) {
			root := t.TempDir()
			copyTree(t, dir, root)
			res, err := GenerateWith(analyze.NewGo(), root, Options{
				Entry:      filepath.Join(root, "setup.go"),
				ConfigPath: filepath.Join(root, "cloudgear.prototxt"),
				BuildDir:   filepath.Join(root, ".cloudgear", "build"),
				Bundle: func(name, outDir string, spec BundleSpec) (string, string, error) {
					return "", "", errors.New("a Go function is never bundled")
				},
			})
			wantError := filepath.Join(dir, "expected.error")
			if _, statErr := os.Stat(wantError); statErr == nil {
				if err == nil {
					t.Fatal("expected an error")
				}
				compareGolden(t, wantError, err.Error()+"\n")
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			compareGolden(t, filepath.Join(dir, "expected.prototxt"), prototxt.Encode(res.Config, Header))
			compareGolden(t, filepath.Join(dir, "expected.report"), crosslangReport(res))
		})
	}
}
