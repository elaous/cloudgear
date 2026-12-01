package generate

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/elaous/cloudgear/cli/internal/analyze/tsfront"
	"github.com/elaous/cloudgear/cli/internal/prototxt"
)

// The attached origins of the config on disk are carried over; the .cdn and .warnings files are what the TypeScript wrote.
func TestAttachedOriginsAreCarriedOver(t *testing.T) {
	root, err := filepath.Abs("../../..")
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"prev-same", "prev-other"} {
		t.Run(name, func(t *testing.T) {
			previous, err := os.ReadFile(filepath.Join("testdata/attached", name+".prototxt"))
			if err != nil {
				t.Fatal(err)
			}
			wantCDN, _ := os.ReadFile(filepath.Join("testdata/attached", name+".cdn"))
			wantWarnings, _ := os.ReadFile(filepath.Join("testdata/attached", name+".warnings"))
			dir := t.TempDir()
			configPath := filepath.Join(dir, "cloudgear.prototxt")
			if err := os.WriteFile(configPath, previous, 0o644); err != nil {
				t.Fatal(err)
			}
			p := tsfront.NewProject()
			p.Root = root
			project := "oracle"
			res, err := Generate(p, root, Options{
				Entry:      filepath.Join(root, "tests/fixtures/router/gcpflow/cdn-ok.ts"),
				ConfigPath: configPath,
				BuildDir:   filepath.Join(dir, "build"),
				Project:    &project,
				Bundle: func(name, outDir string, spec BundleSpec) (string, string, error) {
					return filepath.Join(outDir, name, "index.mjs"), "<hash>", nil
				},
			})
			if err != nil {
				t.Fatal(err)
			}
			text := prototxt.Encode(res.Config, Header)
			got := text[strings.Index(text, "\ncdn {")+1:]
			if got != string(wantCDN) {
				t.Errorf("cdn block:\n%s\nwant:\n%s", got, wantCDN)
			}
			if joined := strings.Join(res.Warnings, "\n"); joined != string(wantWarnings) {
				t.Errorf("warnings %q, want %q", joined, wantWarnings)
			}
		})
	}
}
