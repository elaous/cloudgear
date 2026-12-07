// Package apply runs a plan against provider drivers, saving state after each step.
package apply

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/elaous/cloudgear/cli/internal/jsonx"
	"github.com/elaous/cloudgear/cli/internal/plan"
	"github.com/elaous/cloudgear/cli/internal/state"
)

// Outputs are a driver's reported values, in order.
type Outputs = jsonx.Object

// Out builds Outputs from alternating keys and values.
func Out(pairs ...string) Outputs {
	var o Outputs
	for i := 0; i+1 < len(pairs); i += 2 {
		o = o.Set(pairs[i], jsonx.String(pairs[i+1]))
	}
	return o
}

// DriverContext is a driver's view of the state.
type DriverContext interface {
	Entry(key string) (state.Entry, bool)
	// Entries lets a driver see what else uses a shared resource.
	Entries() []state.Entry
}

type Driver interface {
	Create(ctx context.Context, entry plan.DesiredEntry, dc DriverContext) (Outputs, error)
	Update(ctx context.Context, entry plan.DesiredEntry, current state.Entry, changes []string, dc DriverContext) (Outputs, error)
	Delete(ctx context.Context, current state.Entry, dc DriverContext) error
}

// Protector refuses deletes; checked for every delete before any step runs.
type Protector interface {
	Protect(current state.Entry) string
}

// Drivers maps a resource type to its driver.
type Drivers map[string]Driver

// PartialError reports work done before a failure; the next apply updates.
type PartialError struct {
	Cause   error
	Outputs Outputs
}

func (e *PartialError) Error() string { return e.Cause.Error() }
func (e *PartialError) Unwrap() error { return e.Cause }

// ErrInterrupted means the context ended between steps.
var ErrInterrupted = errors.New("Interrupted; the steps that finished are saved")

type Options struct {
	Save  func(*state.State) error
	Log   func(string)
	Debug func(string)
}

// IncompleteSpec marks the attempted spec so the next plan sees it.
func IncompleteSpec(spec, before jsonx.Object) jsonx.Object {
	previous := jsonx.Value(before)
	if before == nil {
		previous = nil
	} else if flag, ok := before.MustGet("incomplete").(jsonx.Bool); ok && bool(flag) {
		previous = before.MustGet("previous")
	}
	out := append(jsonx.Object{}, spec...)
	out = out.Set("incomplete", jsonx.Bool(true))
	if previous != nil {
		out = out.Set("previous", previous)
	}
	return out
}

type view struct{ st *state.State }

func (v view) Entry(key string) (state.Entry, bool) {
	e, ok := v.st.Lookup(key)
	if !ok {
		return state.Entry{}, false
	}
	return *e, true
}
func (v view) Entries() []state.Entry { return append([]state.Entry(nil), v.st.Entries...) }

// Run executes the actions in order; ctx is checked only between steps.
func Run(ctx context.Context, actions []plan.Action, st *state.State, drivers Drivers, options Options) error {
	logf := options.Log
	if logf == nil {
		logf = func(string) {}
	}
	debugf := options.Debug
	if debugf == nil {
		debugf = func(string) {}
	}
	skipped := func(op plan.Op) bool { return op == plan.Noop || op == plan.Dry }
	var unsupported []string
	seen := map[string]bool{}
	for _, a := range actions {
		if skipped(a.Op) || a.Op == plan.Forget || drivers[a.Type] != nil || seen[a.Type] {
			continue
		}
		seen[a.Type] = true
		unsupported = append(unsupported, a.Type)
	}
	if len(unsupported) > 0 {
		return fmt.Errorf("Nothing was changed. cloudgear cannot deploy %s yet", strings.Join(unsupported, ", "))
	}
	debugf(fmt.Sprintf("plan actions=%d drivers=%d", len(actions), len(drivers)))
	var refusals []string
	for _, a := range actions {
		if (a.Op != plan.Delete && a.Op != plan.Replace) || a.Current == nil {
			continue
		}
		if p, ok := drivers[a.Type].(Protector); ok {
			if reason := p.Protect(*a.Current); reason != "" {
				refusals = append(refusals, reason)
			}
		}
	}
	if len(refusals) > 0 {
		debugf(fmt.Sprintf("refused by protection count=%d", len(refusals)))
		return fmt.Errorf("Nothing was changed. %s", strings.Join(refusals, "\n"))
	}

	driverCtx := context.WithoutCancel(ctx)
	dc := view{st}
	save := func() error { return options.Save(st) }
	record := func(d plan.DesiredEntry, out Outputs, previous *state.Entry) error {
		merged := Outputs{}
		if previous != nil {
			merged = append(merged, previous.Outputs...)
		}
		for _, m := range out {
			merged = merged.Set(m.Key, m.Value)
		}
		st.Put(state.Entry{Key: state.Key(d.Type, d.Name), Kind: d.Kind, Type: d.Type, Name: d.Name, PhysicalName: d.PhysicalName, Spec: d.Spec, Outputs: merged, Deps: d.Deps})
		return save()
	}
	create := func(a plan.Action) error {
		d := *a.Desired
		out, err := drivers[a.Type].Create(driverCtx, d, dc)
		var partial *PartialError
		if errors.As(err, &partial) {
			st.Put(state.Entry{Key: state.Key(d.Type, d.Name), Kind: d.Kind, Type: d.Type, Name: d.Name, PhysicalName: d.PhysicalName, Spec: IncompleteSpec(d.Spec, nil), Outputs: partial.Outputs, Deps: d.Deps})
			if saveErr := save(); saveErr != nil {
				return saveErr
			}
			return partial.Cause
		}
		if err != nil {
			return err
		}
		return record(d, out, nil)
	}
	forget := func(key string) error {
		st.Delete(key)
		return save()
	}
	execute := func(a plan.Action) error {
		switch a.Op {
		case plan.Create:
			logf("creating " + a.Type + " " + a.Name)
			return create(a)
		case plan.Update:
			logf(fmt.Sprintf("updating %s %s (%s)", a.Type, a.Name, strings.Join(a.Changes, ", ")))
			out, err := drivers[a.Type].Update(driverCtx, *a.Desired, *a.Current, a.Changes, dc)
			var partial *PartialError
			if errors.As(err, &partial) {
				kept := *a.Current
				kept.Spec, kept.Outputs, kept.Deps = IncompleteSpec(a.Desired.Spec, a.Current.Spec), partial.Outputs, a.Desired.Deps
				st.Put(kept)
				if saveErr := save(); saveErr != nil {
					return saveErr
				}
				return partial.Cause
			}
			if err != nil {
				return err
			}
			return record(*a.Desired, out, a.Current)
		case plan.Replace:
			logf("replacing " + a.Type + " " + a.Name)
			if err := drivers[a.Type].Delete(driverCtx, *a.Current, dc); err != nil {
				return err
			}
			if err := forget(a.Key); err != nil {
				return err
			}
			return create(a)
		case plan.Delete:
			logf("deleting " + a.Type + " " + a.Name)
			if err := drivers[a.Type].Delete(driverCtx, *a.Current, dc); err != nil {
				return err
			}
			return forget(a.Key)
		case plan.Forget:
			logf("forgetting " + a.Type + " " + a.Name)
			return forget(a.Key)
		}
		return nil
	}
	for _, a := range actions {
		if ctx.Err() != nil {
			debugf("interrupted before " + a.Type + " " + a.Name)
			return ErrInterrupted
		}
		if skipped(a.Op) {
			debugf(fmt.Sprintf("skip driver=%s action=%s name=%s", a.Type, a.Op, a.Name))
			continue
		}
		started := time.Now()
		err := execute(a)
		outcome := "ok"
		if err != nil {
			outcome = "failed"
		}
		debugf(fmt.Sprintf("step driver=%s action=%s name=%s duration=%s result=%s", a.Type, a.Op, a.Name, time.Since(started).Round(time.Millisecond), outcome))
		if err != nil {
			return err
		}
	}
	return nil
}

// ProvidersNeeded lists, sorted, the providers of changing types.
func ProvidersNeeded(actions []plan.Action, providerOf func(typ string) (string, error)) ([]string, error) {
	set := map[string]bool{}
	for _, a := range actions {
		if a.Op == plan.Noop || a.Op == plan.Dry || a.Op == plan.Forget {
			continue
		}
		p, err := providerOf(a.Type)
		if err != nil {
			return nil, err
		}
		set[p] = true
	}
	var out []string
	for p := range set {
		out = append(out, p)
	}
	sort.Strings(out)
	return out, nil
}
