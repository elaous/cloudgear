package apply

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/elaous/cloudgear/cli/internal/jsonx"
	"github.com/elaous/cloudgear/cli/internal/plan"
	"github.com/elaous/cloudgear/cli/internal/state"
)

type fake struct {
	log       []string
	createErr error
	partial   Outputs
	protect   string
}

func (f *fake) Create(_ context.Context, e plan.DesiredEntry, _ DriverContext) (Outputs, error) {
	f.log = append(f.log, "create "+e.Name)
	if f.createErr != nil {
		if f.partial != nil {
			return nil, &PartialError{Cause: f.createErr, Outputs: f.partial}
		}
		return nil, f.createErr
	}
	return Out("id", "id-"+e.Name), nil
}

func (f *fake) Update(_ context.Context, e plan.DesiredEntry, _ state.Entry, _ []string, _ DriverContext) (Outputs, error) {
	f.log = append(f.log, "update "+e.Name)
	return Out("extra", "x"), nil
}

func (f *fake) Delete(_ context.Context, c state.Entry, _ DriverContext) error {
	f.log = append(f.log, "delete "+c.Name)
	return nil
}

func (f *fake) Protect(c state.Entry) string {
	if f.protect != "" && c.Name == "keep" {
		return f.protect
	}
	return ""
}

func desired(name string) *plan.DesiredEntry {
	return &plan.DesiredEntry{Kind: "resource", Type: "@t.Thing", Name: name, PhysicalName: "p-" + name, Spec: jsonx.Object{}.Set("n", jsonx.String(name))}
}

func run(t *testing.T, f *fake, st *state.State, actions []plan.Action) (int, error) {
	t.Helper()
	saves := 0
	err := Run(context.Background(), actions, st, Drivers{"@t.Thing": f}, Options{Save: func(*state.State) error { saves++; return nil }})
	return saves, err
}

func TestCreateUpdateDeleteSaveEachStep(t *testing.T) {
	st := state.New("p", "aws")
	existing := state.Entry{Key: "@t.Thing.old", Type: "@t.Thing", Name: "old", Outputs: Out("id", "old-id")}
	st.Put(existing)
	f := &fake{}
	actions := []plan.Action{
		{Op: plan.Create, Key: "@t.Thing.a", Type: "@t.Thing", Name: "a", Desired: desired("a")},
		{Op: plan.Update, Key: "@t.Thing.old", Type: "@t.Thing", Name: "old", Desired: desired("old"), Current: &existing},
		{Op: plan.Noop, Key: "@t.Thing.n", Type: "@t.Thing", Name: "n"},
	}
	saves, err := run(t, f, st, actions)
	if err != nil || saves != 2 {
		t.Fatalf("saves=%d err=%v", saves, err)
	}
	e, _ := st.Lookup("@t.Thing.old")
	if id := e.Outputs.MustGet("id"); id != jsonx.String("old-id") || e.Outputs.MustGet("extra") != jsonx.String("x") {
		t.Fatalf("outputs not merged: %v", e.Outputs)
	}
	del := []plan.Action{{Op: plan.Delete, Key: "@t.Thing.a", Type: "@t.Thing", Name: "a", Current: &state.Entry{Name: "a"}}}
	if _, err := run(t, f, st, del); err != nil {
		t.Fatal(err)
	}
	if _, ok := st.Lookup("@t.Thing.a"); ok {
		t.Fatal("a was not removed")
	}
}

func TestPartialCreateKeepsIncompleteEntry(t *testing.T) {
	st := state.New("p", "aws")
	f := &fake{createErr: errors.New("boom"), partial: Out("arn", "x")}
	saves, err := run(t, f, st, []plan.Action{{Op: plan.Create, Key: "@t.Thing.a", Type: "@t.Thing", Name: "a", Desired: desired("a")}})
	if err == nil || err.Error() != "boom" || saves != 1 {
		t.Fatalf("saves=%d err=%v", saves, err)
	}
	e, _ := st.Lookup("@t.Thing.a")
	if flag, _ := e.Spec.MustGet("incomplete").(jsonx.Bool); !bool(flag) || e.Outputs.MustGet("arn") != jsonx.String("x") {
		t.Fatalf("entry: %+v", e)
	}
}

func TestRefusesBeforeChangingAnything(t *testing.T) {
	st := state.New("p", "aws")
	f := &fake{protect: "keep is protected"}
	actions := []plan.Action{
		{Op: plan.Create, Key: "@t.Thing.a", Type: "@t.Thing", Name: "a", Desired: desired("a")},
		{Op: plan.Delete, Key: "@t.Thing.keep", Type: "@t.Thing", Name: "keep", Current: &state.Entry{Name: "keep"}},
	}
	_, err := run(t, f, st, actions)
	if err == nil || !strings.Contains(err.Error(), "Nothing was changed. keep is protected") || len(f.log) != 0 {
		t.Fatalf("err=%v log=%v", err, f.log)
	}
	missing := []plan.Action{{Op: plan.Create, Key: "x", Type: "@u.Other", Name: "x", Desired: desired("x")}}
	if _, err := run(t, f, st, missing); err == nil || !strings.Contains(err.Error(), "cannot deploy @u.Other yet") {
		t.Fatalf("err=%v", err)
	}
}

func TestInterruptedBetweenSteps(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	err := Run(ctx, []plan.Action{{Op: plan.Create, Type: "@t.Thing", Name: "a", Desired: desired("a")}}, state.New("p", "aws"), Drivers{"@t.Thing": &fake{}}, Options{Save: func(*state.State) error { return nil }})
	if !errors.Is(err, ErrInterrupted) {
		t.Fatal(err)
	}
}

func TestIncompleteSpecKeepsFirstPrevious(t *testing.T) {
	before := jsonx.Object{}.Set("v", jsonx.Number("1"))
	first := IncompleteSpec(jsonx.Object{}.Set("v", jsonx.Number("2")), before)
	second := IncompleteSpec(jsonx.Object{}.Set("v", jsonx.Number("3")), first)
	prev, _ := second.MustGet("previous").(jsonx.Object)
	if prev.MustGet("v") != jsonx.Number("1") {
		t.Fatalf("previous: %v", second)
	}
}

func TestDebugHookReportsStepTiming(t *testing.T) {
	var debug, logged []string
	st := &state.State{}
	actions := []plan.Action{
		{Op: plan.Create, Type: "@t.Thing", Name: "a", Key: state.Key("@t.Thing", "a"), Desired: desired("a")},
		{Op: plan.Noop, Type: "@t.Thing", Name: "b"},
	}
	err := Run(context.Background(), actions, st, Drivers{"@t.Thing": &fake{}}, Options{
		Save:  func(*state.State) error { return nil },
		Log:   func(m string) { logged = append(logged, m) },
		Debug: func(m string) { debug = append(debug, m) },
	})
	if err != nil {
		t.Fatal(err)
	}
	joined := strings.Join(debug, "\n")
	for _, want := range []string{"plan actions=2 drivers=1", "step driver=@t.Thing action=create name=a duration=", "result=ok", "skip driver=@t.Thing action=noop name=b"} {
		if !strings.Contains(joined, want) {
			t.Errorf("debug output missing %q:\n%s", want, joined)
		}
	}
	if len(logged) != 1 || logged[0] != "creating @t.Thing a" {
		t.Errorf("Log changed: %v", logged)
	}
}

func TestDebugHookReportsFailure(t *testing.T) {
	var debug []string
	actions := []plan.Action{{Op: plan.Create, Type: "@t.Thing", Name: "a", Desired: desired("a")}}
	err := Run(context.Background(), actions, &state.State{}, Drivers{"@t.Thing": &fake{createErr: errors.New("boom")}}, Options{
		Save:  func(*state.State) error { return nil },
		Debug: func(m string) { debug = append(debug, m) },
	})
	if err == nil || !strings.Contains(strings.Join(debug, "\n"), "result=failed") {
		t.Fatalf("err=%v debug=%v", err, debug)
	}
}
