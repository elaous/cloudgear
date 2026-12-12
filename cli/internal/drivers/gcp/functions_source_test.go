package gcp

import (
	"context"
	"strings"
	"testing"

	"github.com/elaous/cloudgear/cli/internal/config"
	"github.com/elaous/cloudgear/cli/internal/drivers/bundles"
	"github.com/elaous/cloudgear/cli/internal/jsonx"
	"github.com/elaous/cloudgear/cli/internal/plan"
	"github.com/elaous/cloudgear/cli/internal/state"
)

type zipBundles struct{ zip []byte }

func (b zipBundles) ReadBundle(*config.Function) ([]byte, error) { return b.zip, nil }
func (zipBundles) ReadIncluded(*config.Function) ([]bundles.File, error) {
	panic("a source zip has no included files")
}

func sourceEntry(runtime, handler string) plan.DesiredEntry {
	entry := functionEntry("iam", jsonx.Array{})
	spec := entry.Spec.Set("runtime", str(runtime)).Set("archive", jsonx.Bool(true)).Set("handler", str(handler))
	entry.Spec = spec
	entry.Source = &config.Function{PhysicalName: "proj-fn", Handler: handler, Bundle: config.Bundle{Archive: true}}
	return entry
}

func TestSourceFunctionUploadsTheZipAsItIsWithItsRuntimeAndEntryPoint(t *testing.T) {
	fake, driver, _ := functionFake(t, false)
	zipData := []byte("PK-user-built-source-zip")
	driver.fns.Bundles = zipBundles{zip: zipData}
	if _, err := driver.Create(context.Background(), sourceEntry("python313", "api_handler"), noContext{}); err != nil {
		t.Fatal(err)
	}
	if upload := fake.find("PUT upload.example/signed")[0]; string(upload.body) != string(zipData) {
		t.Fatalf("uploaded %q", upload.body)
	}
	body := fake.find("POST cloudfunctions.googleapis.com/v2/projects/proj/locations/europe-west1/functions?functionId")[0].json(t)
	build := body["buildConfig"].(map[string]any)
	if build["runtime"] != "python313" || build["entryPoint"] != "api_handler" {
		t.Fatalf("buildConfig %v", build)
	}
}

func TestNodeFunctionStillBuildsIndexModuleWithHandlerEntryPoint(t *testing.T) {
	fake, driver, _ := functionFake(t, false)
	if _, err := driver.Create(context.Background(), functionEntry("iam", jsonx.Array{}), noContext{}); err != nil {
		t.Fatal(err)
	}
	build := fake.find("POST cloudfunctions.googleapis.com/v2/projects/proj/locations/europe-west1/functions?functionId")[0].json(t)["buildConfig"].(map[string]any)
	if build["runtime"] != "nodejs22" || build["entryPoint"] != "handler" {
		t.Fatalf("buildConfig %v", build)
	}
	if upload := fake.find("PUT upload.example/signed")[0]; !strings.HasPrefix(string(upload.body), "PK") {
		t.Fatalf("a script bundle must be zipped: %q", upload.body)
	}
}

func TestSourceFunctionIsRefusedBeforeAnyCallWhenRuntimeOrEntryPointIsInvalid(t *testing.T) {
	cases := map[string]struct{ runtime, handler, want string }{
		"node runtime":   {"nodejs22", "handler", `runtime "nodejs22" is not a Cloud Functions runtime`},
		"old go":         {"go123", "handler", `runtime "go123"`},
		"lambda runtime": {"provided.al2023", "bootstrap", `runtime "provided.al2023"`},
		"dotted":         {"python313", "main.handler", `entry point "main.handler"`},
		"empty":          {"go127", "", `entry point ""`},
		"leading digit":  {"go127", "1api", `entry point "1api"`},
		"shell":          {"go127", "a;b", `entry point "a;b"`},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			fake, driver, _ := functionFake(t, false)
			_, err := driver.Create(context.Background(), sourceEntry(c.runtime, c.handler), noContext{})
			if err == nil || !strings.Contains(err.Error(), c.want) {
				t.Fatalf("got %v", err)
			}
			current := state.Entry{PhysicalName: "proj-fn", Spec: functionEntry("iam", nil).Spec, Outputs: fromMap("name", fnName, "project", "proj", "region", "europe-west1")}
			if _, err := driver.Update(context.Background(), sourceEntry(c.runtime, c.handler), current, []string{"config"}, noContext{}); err == nil || !strings.Contains(err.Error(), c.want) {
				t.Fatalf("update got %v", err)
			}
			if n := len(fake.sequence()); n != 0 {
				t.Fatalf("%d calls were made", n)
			}
		})
	}
}

func TestSourceFunctionUpdatePatchesAChangedEntryPoint(t *testing.T) {
	fake, driver, _ := functionFake(t, false)
	driver.fns.Bundles = zipBundles{zip: []byte("PK")}
	if _, err := driver.Create(context.Background(), sourceEntry("go127", "handler"), noContext{}); err != nil {
		t.Fatal(err)
	}
	fake.mu.Lock()
	fake.calls = nil
	fake.mu.Unlock()
	fake.respond = router(
		route{"GET cloudfunctions.googleapis.com/v2/" + fnName, fixed(ok(map[string]any{"state": "ACTIVE", "url": "https://new"}))},
		route{"PATCH cloudfunctions.googleapis.com/v2/" + fnName, fixed(ok(map[string]any{"name": "operations/p", "done": true}))},
	)
	current := state.Entry{PhysicalName: "proj-fn", Spec: sourceEntry("go127", "handler").Spec, Outputs: fromMap("name", fnName, "project", "proj", "region", "europe-west1", "service_account", "cg@proj.iam.gserviceaccount.com")}
	if _, err := driver.Update(context.Background(), sourceEntry("go127", "api"), current, []string{"config"}, noContext{}); err != nil {
		t.Fatal(err)
	}
	patch := fake.find("PATCH ")[0]
	if !strings.Contains(patch.url, "buildConfig.entryPoint") || strings.Contains(patch.url, "buildConfig.runtime") {
		t.Fatal(patch.url)
	}
	if build := patch.json(t)["buildConfig"].(map[string]any); build["entryPoint"] != "api" {
		t.Fatalf("buildConfig %v", build)
	}
}
