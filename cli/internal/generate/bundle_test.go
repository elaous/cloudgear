package generate

import (
	"encoding/json"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/elaous/cloudgear/cli/internal/analyze/tsfront"
	"github.com/elaous/cloudgear/cli/internal/bundle"
	"github.com/elaous/cloudgear/cli/internal/prototxt"
)

var bundleSetups = []string{
	"tests/fixtures/router/routes/jwt-audience-list.ts",
	"tests/fixtures/router/secretflow/use-helper.ts",
	"tests/fixtures/router/routes/opt-response-writer.ts",
	"tests/fixtures/router/routes/opt-include-array.ts",
	"tests/fixtures/router/scheduleflow/dec-routed.ts",
	"tests/fixtures/router/envvars/wildcard.ts",
}

func bundleHashes(config prototxt.Message) []string {
	var out []string
	for _, f := range config {
		fn, ok := f.Value.(prototxt.Message)
		if f.Name != "function" || !ok {
			continue
		}
		name, sum := "", ""
		for _, g := range fn {
			switch v := g.Value.(type) {
			case prototxt.String:
				if g.Name == "name" {
					name = string(v)
				}
			case prototxt.Message:
				if g.Name == "bundle" {
					for _, h := range v {
						if s, ok := h.Value.(prototxt.String); ok && h.Name == "sha256" {
							sum = string(s)
						}
					}
				}
			}
		}
		out = append(out, name+":"+sum)
	}
	return out
}

func TestGoBundlerMatchesTheTypeScriptBundleHashes(t *testing.T) {
	bun, err := exec.LookPath("bun")
	if err != nil {
		t.Skip("bun is not installed")
	}
	root, err := filepath.Abs("../../..")
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(bun, append([]string{"scripts/bundle-hashes.ts"}, bundleSetups...)...)
	cmd.Dir = root
	raw, err := cmd.Output()
	if err != nil {
		t.Fatalf("the TypeScript hashes: %v", err)
	}
	want := map[string][]string{}
	if err := json.Unmarshal(raw, &want); err != nil {
		t.Fatalf("%v: %s", err, raw)
	}
	project := "oracle"
	for _, rel := range bundleSetups {
		p := tsfront.NewProject()
		p.Root = root
		dir := t.TempDir()
		res, err := Generate(p, root, Options{
			Entry:      filepath.Join(root, rel),
			ConfigPath: filepath.Join(dir, "cloudgear.prototxt"),
			BuildDir:   filepath.Join(dir, "build"),
			Project:    &project,
			Bundle:     Bundler(bundle.Options{Root: root}),
		})
		if err != nil {
			t.Fatalf("%s: %v", rel, err)
		}
		got := bundleHashes(res.Config)
		if len(got) != len(want[rel]) {
			t.Fatalf("%s: got %v, want %v", rel, got, want[rel])
		}
		for i := range got {
			if got[i] != want[rel][i] {
				t.Errorf("%s: bundle hash %s, the TypeScript wrote %s", rel, got[i], want[rel][i])
			}
		}
	}
}
