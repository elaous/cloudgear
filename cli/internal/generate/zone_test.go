package generate

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/elaous/cloudgear/cli/internal/analyze/tsfront"
	"github.com/elaous/cloudgear/cli/internal/config"
	"github.com/elaous/cloudgear/cli/internal/plan"
	"github.com/elaous/cloudgear/cli/internal/prototxt"
	"github.com/elaous/cloudgear/cli/internal/state"
)

func generateZoneApp(t *testing.T, source string) (string, error) {
	t.Helper()
	root, err := filepath.Abs("../../..")
	if err != nil {
		t.Fatal(err)
	}
	dir, err := os.MkdirTemp(filepath.Join(root, "cli/internal/generate/testdata"), "tmp-zone-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	entry := filepath.Join(dir, "app.ts")
	if err := os.WriteFile(entry, []byte(source), 0o644); err != nil {
		t.Fatal(err)
	}
	p := tsfront.NewProject()
	p.Root = root
	project := "zone"
	res, err := Generate(p, root, Options{
		Entry: entry, ConfigPath: filepath.Join(dir, "cloudgear.prototxt"), BuildDir: filepath.Join(dir, "build"), Project: &project,
		Bundle: func(name, outDir string, spec BundleSpec) (string, string, error) {
			return filepath.Join(outDir, name, "index.mjs"), "<hash>", nil
		},
	})
	if err != nil {
		return "", err
	}
	return prototxt.Encode(res.Config, Header), nil
}

func TestManagedZoneIsPlannedBeforeItsIdentity(t *testing.T) {
	source, err := os.ReadFile("testdata/zone/app.ts")
	if err != nil {
		t.Fatal(err)
	}
	text, err := generateZoneApp(t, string(source))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(text, "dns_zone {") || !strings.Contains(text, `name: "example.com"`) {
		t.Fatalf("no dns_zone block:\n%s", text)
	}
	cfg, err := config.Decode(text)
	if err != nil {
		t.Fatal(err)
	}
	actions, err := plan.Plan(cfg, state.New("zone", "aws"))
	if err != nil {
		t.Fatal(err)
	}
	formatted := plan.Format(actions)
	zone, ses := strings.Index(formatted, "@aws.Route53Zone"), strings.Index(formatted, "@aws.SES")
	if zone < 0 || ses < 0 || zone > ses {
		t.Fatalf("the zone must be created before the identity:\n%s", formatted)
	}
}

func TestManageZoneIsAwsOnlyAndLiteral(t *testing.T) {
	header := "import { FunctionRouter } from \"@cloudgear/functions\";\nimport { DNS } from \"@cloudgear/dns\";\nimport { Cert } from \"@cloudgear/cdn\";\n"
	footer := "\nexport async function f() { return {}; }\nnew FunctionRouter(\"aws\").url(\"GET\", \"/f\", f);\n"
	for body, want := range map[string]string{
		`const dns = new DNS("gandi", "example.com", { manageZone: true }); new Cert("aws", dns);`: "only supported for the aws DNS provider",
		`const dns = new DNS("aws", "example.com", { manageZone: 1 }); new Cert("aws", dns);`:      "literal true or false",
	} {
		if _, err := generateZoneApp(t, header+body+footer); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: got %v, want %q", body, err, want)
		}
	}
}
