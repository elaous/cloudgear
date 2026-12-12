package plan

import (
	"os"
	"strings"
	"testing"

	"github.com/elaous/cloudgear/cli/internal/config"
	"github.com/elaous/cloudgear/cli/internal/state"
)

func sourceConfig(fn config.Function) *config.Config {
	fn.Name, fn.PhysicalName = "api", "proj-api"
	return &config.Config{Project: "proj", Provider: "gcp", Authenticated: "iam", Function: []config.Function{fn}}
}

func TestCloudFunctionSourceZipEntryCarriesArchiveAndEntryPoint(t *testing.T) {
	fn := config.Function{Type: "@gcp.CloudFunction", Runtime: "go127", Handler: "api", Bundle: config.Bundle{SHA256: "abc", Archive: true}}
	entries, err := DesiredEntries(sourceConfig(fn), state.New("proj", "gcp"))
	if err != nil {
		t.Fatal(err)
	}
	spec := entries[0].Spec
	if archive, _ := spec.Get("archive"); archive == nil {
		t.Fatal("no archive member")
	}
	if handler, _ := spec.Get("handler"); handler == nil {
		t.Fatal("no handler member")
	}
	if _, ok := spec.Get("architecture"); ok {
		t.Fatal("unexpected architecture member")
	}
}

func TestCloudFunctionRefusesAnArchitecture(t *testing.T) {
	fn := config.Function{Type: "@gcp.CloudFunction", Runtime: "go127", Handler: "api", Architecture: "arm64", Bundle: config.Bundle{SHA256: "abc", Archive: true}}
	if _, err := DesiredEntries(sourceConfig(fn), state.New("proj", "gcp")); err == nil || !strings.Contains(err.Error(), "no architecture option") {
		t.Fatal(err)
	}
}

func TestGeneratedGCPSourceConfigsDecodeAndPlan(t *testing.T) {
	for _, name := range []string{"gcp-go-basic", "gcp-go-default"} {
		data, err := os.ReadFile("../../../tests/fixtures/crosslang/" + name + "/expected.prototxt")
		if err != nil {
			t.Fatal(err)
		}
		cfg, err := config.Decode(string(data))
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if _, err := DesiredEntries(cfg, state.New(cfg.Project, "gcp")); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
	}
}

func TestCloudFunctionSourceZipIsValidatedAtPlanTime(t *testing.T) {
	cases := map[string]struct {
		fn   config.Function
		want string
	}{
		"handler without archive": {config.Function{Type: "@gcp.CloudFunction", Runtime: "nodejs22", Handler: "api", Bundle: config.Bundle{SHA256: "a"}}, "handler only applies to a source zip"},
		"node runtime":            {config.Function{Type: "@gcp.CloudFunction", Runtime: "nodejs22", Handler: "api", Bundle: config.Bundle{SHA256: "a", Archive: true}}, `got "nodejs22"`},
		"old runtime":             {config.Function{Type: "@gcp.CloudFunction", Runtime: "go123", Handler: "api", Bundle: config.Bundle{SHA256: "a", Archive: true}}, `got "go123"`},
		"empty runtime":           {config.Function{Type: "@gcp.CloudFunction", Handler: "api", Bundle: config.Bundle{SHA256: "a", Archive: true}}, "a source zip needs one of the runtimes"},
		"bad entry point":         {config.Function{Type: "@gcp.CloudFunction", Runtime: "go127", Handler: "a.b", Bundle: config.Bundle{SHA256: "a", Archive: true}}, `entry point "a.b"`},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			if _, err := DesiredEntries(sourceConfig(c.fn), state.New("proj", "gcp")); err == nil || !strings.Contains(err.Error(), c.want) {
				t.Fatalf("got %v", err)
			}
		})
	}
}

func TestCloudFunctionScriptBundleIsStillAccepted(t *testing.T) {
	fn := config.Function{Type: "@gcp.CloudFunction", Runtime: "nodejs22", Bundle: config.Bundle{SHA256: "a"}}
	if _, err := DesiredEntries(sourceConfig(fn), state.New("proj", "gcp")); err != nil {
		t.Fatal(err)
	}
}
