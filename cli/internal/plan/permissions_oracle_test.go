package plan_test

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/elaous/cloudgear/cli/internal/config"
	"github.com/elaous/cloudgear/cli/internal/jsonx"
	"github.com/elaous/cloudgear/cli/internal/permissions"
	"github.com/elaous/cloudgear/cli/internal/plan"
	"github.com/elaous/cloudgear/cli/internal/state"
)

// The permissions text of every recorded plan is the TypeScript's.
func TestPermissionsMatchTheTypeScript(t *testing.T) {
	var dirs []string
	err := filepath.WalkDir(plan.PlanOracle, func(path string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() && d.Name() == "desired.json" {
			dirs = append(dirs, filepath.Dir(path))
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	checked, declined, differs := 0, 0, 0
	for _, dir := range dirs {
		cfg := plan.ReadConfig(t, dir)
		empty := state.New(cfg.Project, cfg.Provider)
		entries, err := plan.DesiredEntries(cfg, empty)
		var unsupported *plan.Unsupported
		if errors.As(err, &unsupported) || err != nil {
			continue
		}
		type scenario struct {
			cfg *config.Config
			st  *state.State
		}
		scenarios := map[string]scenario{"empty": {cfg, empty}, "applied": {cfg, plan.AppliedState(cfg, entries)}}
		files, _ := filepath.Glob(filepath.Join(dir, "*-state.json"))
		for _, f := range files {
			name := strings.TrimSuffix(filepath.Base(f), "-state.json")
			raw, _ := os.ReadFile(f)
			st, err := state.Parse(string(raw), f, cfg.Project, cfg.Provider)
			if err != nil {
				t.Fatalf("%s: %v", f, err)
			}
			target := cfg
			if plan.Removals[name] {
				target = plan.Nothing(cfg)
			}
			scenarios[name] = scenario{target, st}
		}
		for name, sc := range scenarios {
			actions, err := plan.Plan(sc.cfg, sc.st)
			if err != nil {
				continue
			}
			got, err := permissions.Format(actions)
			var cannot *permissions.Unsupported
			if errors.As(err, &cannot) {
				declined++
				continue
			}
			if err != nil {
				t.Errorf("%s %s: %v", dir, name, err)
				differs++
				continue
			}
			raw, err := os.ReadFile(filepath.Join(dir, name+".json"))
			if err != nil {
				t.Fatal(err)
			}
			parsed, err := jsonx.Parse(string(raw))
			if err != nil {
				t.Fatal(err)
			}
			want, _ := parsed.(jsonx.Object).MustGet("permissions").(jsonx.String)
			checked++
			if got != string(want) {
				differs++
				if differs <= 10 {
					t.Errorf("%s %s:\ngot:\n%s\nrecorded:\n%s", dir, name, got, want)
				}
			}
		}
	}
	t.Logf("%d permission texts checked, %d declined, %d differ", checked, declined, differs)
	if checked < 1000 {
		t.Fatalf("only %d checked", checked)
	}
}
