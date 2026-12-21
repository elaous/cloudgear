package generate

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/elaous/cloudgear/cli/internal/analyze/tsfront"
	"github.com/elaous/cloudgear/cli/internal/prototxt"
)

func generateFixture(t *testing.T, rel string) (string, error) {
	t.Helper()
	root, err := filepath.Abs("../../..")
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	p := tsfront.NewProject()
	p.Root = root
	project := "oracle"
	res, err := Generate(p, root, Options{
		Entry:      filepath.Join(root, rel),
		ConfigPath: filepath.Join(dir, "cloudgear.prototxt"),
		BuildDir:   filepath.Join(dir, "build"),
		Project:    &project,
		Bundle: func(name, outDir string, spec BundleSpec) (string, string, error) {
			return filepath.Join(outDir, name, "index.mjs"), "<hash>", nil
		},
	})
	if err != nil {
		return "", err
	}
	return prototxt.Encode(res.Config, Header), nil
}

func TestOpenRouteMarksOnlyItsFunction(t *testing.T) {
	text, err := generateFixture(t, "tests/fixtures/router/webhook/cdn-open.ts")
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.Count(text, "open_url: true"); got != 1 {
		t.Fatalf("want one open function, got %d in:\n%s", got, text)
	}
}

func TestOpenRouteNeedsAWS(t *testing.T) {
	_, err := generateFixture(t, "tests/fixtures/router/webhook/gcp-open.ts")
	if err == nil || !strings.Contains(err.Error(), `needs provider "aws"`) {
		t.Fatalf("got %v", err)
	}
}
