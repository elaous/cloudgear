package plan

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/elaous/cloudgear/cli/internal/config"
	"github.com/elaous/cloudgear/cli/internal/jsonx"
	"github.com/elaous/cloudgear/cli/internal/state"
)

const (
	planOracle   = "../../../tests/oracle-plan"
	configOracle = "../../../tests/oracle"
)

var removals = map[string]bool{"emptied": true, "emptied-imported": true, "emptied-without-deps": true}

func readConfig(t *testing.T, dir string) *config.Config {
	rel, _ := filepath.Rel(planOracle, dir)
	path := filepath.Join(configOracle, rel+".prototxt")
	if strings.HasPrefix(rel, "synthetic"+string(filepath.Separator)) {
		path = filepath.Join(dir, "config.prototxt")
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("%s: %v", dir, err)
	}
	cfg, err := config.Decode(strings.ReplaceAll(string(raw), "<hash>", strings.Repeat("0", 64)))
	if err != nil {
		t.Fatalf("%s: %v", path, err)
	}
	return cfg
}

func readFile(path string) (string, bool) {
	raw, err := os.ReadFile(path)
	return string(raw), err == nil
}

// summaryText is what the recorder wrote for a plan: the actions and the formatted text.
func summaryText(actions []Action) string {
	list := jsonx.Array{}
	for _, a := range actions {
		changes := jsonx.Array{}
		for _, c := range a.Changes {
			changes = append(changes, jsonx.String(c))
		}
		list = append(list, jsonx.Object{
			{Key: "op", Value: jsonx.String(string(a.Op))}, {Key: "key", Value: jsonx.String(a.Key)}, {Key: "kind", Value: jsonx.String(a.Kind)},
			{Key: "changes", Value: changes},
		})
	}
	return jsonx.Marshal(jsonx.Object{{Key: "actions", Value: list}, {Key: "text", Value: jsonx.String(Format(actions))}}) + "\n"
}

func desiredText(entries []DesiredEntry) string {
	list := jsonx.Array{}
	for _, e := range entries {
		deps := jsonx.Array{}
		for _, d := range e.Deps {
			deps = append(deps, jsonx.String(d))
		}
		o := jsonx.Object{
			{Key: "kind", Value: jsonx.String(e.Kind)}, {Key: "type", Value: jsonx.String(e.Type)}, {Key: "name", Value: jsonx.String(e.Name)},
			{Key: "physical_name", Value: jsonx.String(e.PhysicalName)}, {Key: "dry", Value: jsonx.Bool(e.Dry)}, {Key: "spec", Value: e.Spec},
		}
		// The TypeScript writes refresh before deps for functions and after it for everything else.
		if e.Kind == "function" {
			if e.Refresh {
				o = append(o, jsonx.Member{Key: "refresh", Value: jsonx.Bool(true)})
			}
			o = append(o, jsonx.Member{Key: "deps", Value: deps})
		} else {
			o = append(o, jsonx.Member{Key: "deps", Value: deps})
			if e.Refresh {
				o = append(o, jsonx.Member{Key: "refresh", Value: jsonx.Bool(true)})
			}
		}
		list = append(list, o)
	}
	return jsonx.Marshal(list) + "\n"
}

// appliedState is the state a successful apply of the config leaves behind.
func appliedState(cfg *config.Config, desired []DesiredEntry) *state.State {
	st := state.New(cfg.Project, cfg.Provider)
	for _, e := range desired {
		if e.Dry {
			continue
		}
		deps := e.Deps
		if deps == nil {
			deps = []string{}
		}
		st.Put(state.Entry{
			Key: state.Key(e.Type, e.Name), Kind: e.Kind, Type: e.Type, Name: e.Name, PhysicalName: e.PhysicalName,
			Spec: e.Spec, Outputs: jsonx.Object{{Key: "id", Value: jsonx.String(e.Name + "-id")}}, Deps: deps,
		})
	}
	return st
}

func nothing(cfg *config.Config) *config.Config {
	empty := *cfg
	empty.Resource, empty.Function, empty.Certificate, empty.CDN, empty.API = nil, nil, nil, nil, nil
	return &empty
}

func TestPlannerMatchesTheTypeScript(t *testing.T) {
	var dirs []string
	err := filepath.WalkDir(planOracle, func(path string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() && (d.Name() == "desired.json" || d.Name() == "error.json") {
			dirs = append(dirs, filepath.Dir(path))
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(dirs) < 300 {
		t.Fatalf("only %d recorded configs", len(dirs))
	}
	checked, declined, differs := 0, 0, 0
	report := func(dir, format string, args ...any) {
		differs++
		if differs <= 15 {
			t.Errorf("%s: "+format, append([]any{dir}, args...)...)
		}
	}
	for _, dir := range dirs {
		cfg := readConfig(t, dir)
		empty := state.New(cfg.Project, cfg.Provider)
		wantError, hasError := readFile(filepath.Join(dir, "error.json"))
		entries, err := DesiredEntries(cfg, empty)
		var unsupported *Unsupported
		if errors.As(err, &unsupported) {
			declined++
			t.Logf("declined: %s: %s", dir, unsupported.What)
			continue
		}
		if hasError {
			want := strings.TrimSpace(wantError)
			got := jsonx.Marshal(jsonx.Object{{Key: "error", Value: jsonx.String(errString(err))}})
			if err == nil || got != want {
				report(dir, "error %q, recorded %s", errString(err), want)
			}
			checked++
			continue
		}
		if err != nil {
			report(dir, "unexpected error: %v", err)
			continue
		}
		if want, _ := readFile(filepath.Join(dir, "desired.json")); desiredText(entries) != want {
			report(dir, "desired entries differ")
			continue
		}
		plans := map[string]struct {
			cfg *config.Config
			st  *state.State
		}{"empty": {cfg, empty}, "applied": {cfg, appliedState(cfg, entries)}}
		files, _ := filepath.Glob(filepath.Join(dir, "*-state.json"))
		for _, f := range files {
			name := strings.TrimSuffix(filepath.Base(f), "-state.json")
			raw, _ := os.ReadFile(f)
			st, err := state.Parse(string(raw), f, cfg.Project, cfg.Provider)
			if err != nil {
				t.Fatalf("%s: %v", f, err)
			}
			target := cfg
			if removals[name] {
				target = nothing(cfg)
			}
			plans[name] = struct {
				cfg *config.Config
				st  *state.State
			}{target, st}
		}
		failed := false
		for name, p := range plans {
			actions, err := Plan(p.cfg, p.st)
			if errors.As(err, &unsupported) {
				declined++
				continue
			}
			if err != nil {
				report(dir, "%s: unexpected error: %v", name, err)
				failed = true
				continue
			}
			want, _ := readFile(filepath.Join(dir, name+".json"))
			want = withoutPermissions(want)
			if got := summaryText(actions); got != want {
				report(dir, "plan %s differs: %s", name, firstDifference(got, want))
				failed = true
			}
		}
		if !failed {
			checked++
		}
	}
	t.Logf("%d configs checked, %d declined, %d differ", checked, declined, differs)
	if differs > 0 {
		t.Fatalf("%d differences", differs)
	}
	if checked < 250 {
		t.Fatalf("only %d configs checked", checked)
	}
}

func errString(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}

func firstDifference(got, want string) string {
	g, w := strings.Split(got, "\n"), strings.Split(want, "\n")
	for i := 0; i < len(g) || i < len(w); i++ {
		var a, b string
		if i < len(g) {
			a = g[i]
		}
		if i < len(w) {
			b = w[i]
		}
		if a != b {
			return fmt.Sprintf("line %d: got %q, recorded %q", i+1, a, b)
		}
	}
	return "equal"
}

func TestGlobMatchesLikeTheTypeScript(t *testing.T) {
	for _, c := range []struct {
		glob, text string
		want       bool
	}{
		{"/a?b", "/axb", false}, {"/a?b", "/a.b", true}, {"/a*", "/a/b/c", true}, {"/a*", "/a\nb", false},
		{"/api/*", "/api/x", true}, {"/a.b", "/axb", false}, {"/a+b", "/a+b", true}, {"*", "", true}, {"/x*y", "/xy", true},
	} {
		if got := globMatches(c.glob, c.text); got != c.want {
			t.Errorf("globMatches(%q, %q) = %v, want %v", c.glob, c.text, got, c.want)
		}
	}
}

// withoutPermissions drops the permissions text the recorder adds; the permissions package checks it.
func withoutPermissions(recorded string) string {
	parsed, err := jsonx.Parse(recorded)
	root, ok := parsed.(jsonx.Object)
	if err != nil || !ok {
		return recorded
	}
	var kept jsonx.Object
	for _, m := range root {
		if m.Key != "permissions" {
			kept = append(kept, m)
		}
	}
	return jsonx.Marshal(kept) + "\n"
}
