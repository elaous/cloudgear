package state

import (
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/elaous/cloudgear/cli/internal/jsonx"
)

const planOracle = "../../../tests/oracle-plan"

// The states the planner oracle feeds in must load and save unchanged, so the Go planner starts from the same bytes.
func TestPlanOracleStatesRoundTrip(t *testing.T) {
	count := 0
	filepath.WalkDir(planOracle, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || d.Name() != "drifted-state.json" {
			return err
		}
		count++
		raw, _ := os.ReadFile(path)
		st, err := Parse(string(raw), path, "oracle", "")
		if err != nil && !strings.Contains(err.Error(), "belongs to project") {
			t.Errorf("%s: %v", path, err)
			return nil
		}
		v, _ := jsonx.Parse(string(raw))
		root := v.(jsonx.Object)
		provider := string(root.MustGet("provider").(jsonx.String))
		st, err = Parse(string(raw), path, "oracle", provider)
		if err != nil {
			t.Errorf("%s: %v", path, err)
			return nil
		}
		if Serialize(st) != string(raw) {
			t.Errorf("%s does not round trip", path)
		}
		return nil
	})
	if count < 100 {
		t.Fatalf("only %d states", count)
	}
}
