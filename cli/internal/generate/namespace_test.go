package generate

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/elaous/cloudgear/cli/internal/analyze"
	"github.com/elaous/cloudgear/cli/internal/analyze/tsfront"
)

func TestModuleNamespacePassedAsAValue(t *testing.T) {
	repo, err := filepath.Abs("../../..")
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(repo, "tests/fixtures/router/namespace-deps")
	analyzeSetup := func(setup string) (*analyze.Model, error) {
		p := tsfront.NewProject()
		p.Root = repo
		return analyze.NewTypeScript(p).Analyze(analyze.Input{Root: repo, Entry: filepath.Join(dir, setup)})
	}

	model, err := analyzeSetup("setup.ts")
	if err != nil {
		t.Fatal(err)
	}
	if len(model.Functions) != 1 {
		t.Fatalf("%d functions, want 1", len(model.Functions))
	}
	found := false
	for _, u := range model.Functions[0].Uses {
		if u.Resource == "nsbucket" && len(u.Accesses) > 0 {
			found = true
		}
	}
	if !found {
		t.Fatalf("uses %+v, want nsbucket reached through the namespace", model.Functions[0].Uses)
	}

	model, err = analyzeSetup("setup-classes.ts")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"nsinherited", "nsinstance"} {
		found := false
		for _, u := range model.Functions[0].Uses {
			if u.Resource == want && len(u.Accesses) > 0 {
				found = true
			}
		}
		if !found {
			t.Errorf("uses %+v, want %s reached through a class the namespace exports", model.Functions[0].Uses, want)
		}
	}

	if _, err := analyzeSetup("setup-reexport.ts"); err == nil || !strings.Contains(err.Error(), "module namespace used as a value") {
		t.Fatalf("err = %v, want the namespace of a module with export * refused", err)
	}
}
