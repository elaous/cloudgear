package state

import (
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"github.com/elaous/cloudgear/cli/internal/jsonx"
)

const planOracle = "../../../tests/oracle-plan"

// The states the planner oracle feeds in must load and save unchanged, so the Go planner starts from the same bytes.
func TestPlanOracleStatesRoundTrip(t *testing.T) {
	count := 0
	err := filepath.WalkDir(planOracle, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(d.Name(), "-state.json") {
			return err
		}
		count++
		raw, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		v, err := jsonx.Parse(string(raw))
		if err != nil {
			t.Errorf("%s: %v", path, err)
			return nil
		}
		root := v.(jsonx.Object)
		project, _ := root.MustGet("project").(jsonx.String)
		provider, _ := root.MustGet("provider").(jsonx.String)
		st, err := Parse(string(raw), path, string(project), string(provider))
		if err != nil {
			t.Errorf("%s: %v", path, err)
			return nil
		}
		if Serialize(st) != string(raw) {
			t.Errorf("%s does not round trip", path)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if count < 500 {
		t.Fatalf("only %d recorded states", count)
	}
}

// The configs the planner rejects are exactly the synthetic ones meant to fail.
func TestPlanOracleErrorCases(t *testing.T) {
	var found []string
	err := filepath.WalkDir(planOracle, func(path string, d fs.DirEntry, err error) error {
		if err == nil && d.Name() == "error.json" {
			rel, _ := filepath.Rel(planOracle, filepath.Dir(path))
			found = append(found, filepath.ToSlash(rel))
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	sort.Strings(found)
	want := []string{
		"synthetic/cdn-undeclared-bucket", "synthetic/cdn-without-certificate", "synthetic/cdn-wrong-certificate-region",
		"synthetic/unknown-env-resource", "synthetic/unknown-event-bus", "synthetic/unknown-permission-resource",
	}
	if strings.Join(found, ",") != strings.Join(want, ",") {
		t.Fatalf("error cases %v, want %v", found, want)
	}
}
