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

func TestOpenRouteRules(t *testing.T) {
	cases := map[string]string{
		"no-cdn":   "need a CDN with the router",
		"disagree": "different include, request or response settings",
		"iam":      `must be the literal "none"`,
	}
	for name, want := range cases {
		_, err := generateFixture(t, "tests/fixtures/router/webhook/"+name+".ts")
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: got %v, want %q", name, err, want)
		}
	}
}

func TestOpenRouteSkipsTokenVerification(t *testing.T) {
	text, err := generateFixture(t, "tests/fixtures/router/webhook/jwt.ts")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(text, "open_url: true") {
		t.Fatalf("the open function is not marked:\n%s", text)
	}
}

func TestOpenRouteWarnsAndNamesItsFunction(t *testing.T) {
	root, _ := filepath.Abs("../../..")
	dir := t.TempDir()
	p := tsfront.NewProject()
	p.Root = root
	project := "oracle"
	res, err := Generate(p, root, Options{
		Entry:      filepath.Join(root, "tests/fixtures/router/webhook/cdn-open.ts"),
		ConfigPath: filepath.Join(dir, "cloudgear.prototxt"),
		BuildDir:   filepath.Join(dir, "build"),
		Project:    &project,
		Bundle: func(name, outDir string, spec BundleSpec) (string, string, error) {
			return filepath.Join(outDir, name, "index.mjs"), "<hash>", nil
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(strings.Join(res.Warnings, "\n"), `has authenticated "none"`) {
		t.Fatalf("warnings %q", res.Warnings)
	}
	text := prototxt.Encode(res.Config, Header)
	open := strings.Index(text, "open_url: true")
	function := strings.LastIndex(text[:open], `name: "`)
	if !strings.HasPrefix(text[function:], `name: "hook"`) {
		t.Fatalf("open_url is on %q", text[function:function+30])
	}
}
