package plan

import (
	"fmt"
	"sort"
	"strings"

	"github.com/elaous/cloudgear/cli/internal/collate"
	"github.com/elaous/cloudgear/cli/internal/config"
	"github.com/elaous/cloudgear/cli/internal/jsonx"
	"github.com/elaous/cloudgear/cli/internal/state"
)

type Op string

const (
	Create  Op = "create"
	Update  Op = "update"
	Replace Op = "replace"
	Delete  Op = "delete"
	Forget  Op = "forget"
	Noop    Op = "noop"
	Dry     Op = "dry"
)

// Action is one step of a plan.
type Action struct {
	Op      Op
	Key     string
	Kind    string
	Type    string
	Name    string
	Changes []string
	Desired *DesiredEntry
	Current *state.Entry
}

var functionChangeFields = []struct {
	change string
	fields []string
}{
	{"code", []string{"code", "archive", "architecture"}},
	{"config", []string{"runtime", "handler", "memory_mb", "timeout_s", "env", "reserved_concurrency", "options"}},
	{"permissions", []string{"permissions", "secrets", "policies"}},
	{"auth", []string{"auth", "scheduled_only"}},
	{"invokers", []string{"invokers"}},
}

// canonical is canonical in plan.ts: JSON with every object's keys sorted as localeCompare orders them; "undefined" for
// a missing value.
func canonical(v jsonx.Value, present bool) (string, error) {
	if !present {
		return "undefined", nil
	}
	return canonicalValue(v)
}

func canonicalValue(v jsonx.Value) (string, error) {
	switch x := v.(type) {
	case jsonx.Object:
		sorted := append(jsonx.Object{}, x...)
		var failed error
		sort.SliceStable(sorted, func(i, j int) bool {
			if !collate.Supported(sorted[i].Key) || !collate.Supported(sorted[j].Key) {
				failed = &Unsupported{"a key the collation order is not ported for"}
				return false
			}
			return collate.Compare(sorted[i].Key, sorted[j].Key) < 0
		})
		if failed != nil {
			return "", failed
		}
		sorted = jsonx.JSOrder(sorted)
		parts := make([]string, len(sorted))
		for i, mem := range sorted {
			inner, err := canonicalValue(mem.Value)
			if err != nil {
				return "", err
			}
			parts[i] = jsonx.MarshalCompact(jsonx.String(mem.Key)) + ":" + inner
		}
		return "{" + strings.Join(parts, ",") + "}", nil
	case jsonx.Array:
		parts := make([]string, len(x))
		for i, item := range x {
			inner, err := canonicalValue(item)
			if err != nil {
				return "", err
			}
			parts[i] = inner
		}
		return "[" + strings.Join(parts, ",") + "]", nil
	}
	return jsonx.MarshalCompact(v), nil
}

func specChanged(a jsonx.Object, b jsonx.Object, field string) (bool, error) {
	av, aok := a.Get(field)
	bv, bok := b.Get(field)
	x, err := canonical(av, aok)
	if err != nil {
		return false, err
	}
	y, err := canonical(bv, bok)
	if err != nil {
		return false, err
	}
	return x != y, nil
}

func wholeSpecChanged(a, b jsonx.Object) (bool, error) {
	x, err := canonicalValue(a)
	if err != nil {
		return false, err
	}
	y, err := canonicalValue(b)
	if err != nil {
		return false, err
	}
	return x != y, nil
}

func functionChanges(current, desired jsonx.Object) ([]string, error) {
	var out []string
	for _, group := range functionChangeFields {
		for _, field := range group.fields {
			changed, err := specChanged(current, desired, field)
			if err != nil {
				return nil, err
			}
			if changed {
				out = append(out, group.change)
				break
			}
		}
	}
	return out, nil
}

type keyed struct {
	DesiredEntry
	key string
}

// orderByDependencies is a stable topological order: dependencies first, ties keep their original order.
func orderByDependencies(items []keyed) ([]keyed, error) {
	byKey := map[string]*keyed{}
	for i := range items {
		byKey[items[i].key] = &items[i]
	}
	var ordered []keyed
	status := map[string]string{}
	var visit func(item *keyed) error
	visit = func(item *keyed) error {
		switch status[item.key] {
		case "done":
			return nil
		case "visiting":
			return fmt.Errorf("Dependency cycle through %s", item.key)
		}
		status[item.key] = "visiting"
		for _, dep := range item.Deps {
			if target, ok := byKey[dep]; ok {
				if err := visit(target); err != nil {
					return err
				}
			}
		}
		status[item.key] = "done"
		ordered = append(ordered, *item)
		return nil
	}
	for i := range items {
		if err := visit(&items[i]); err != nil {
			return nil, err
		}
	}
	return ordered, nil
}

// Plan is plan in src/deploy/plan.ts.
func Plan(cfg *config.Config, st *state.State) ([]Action, error) {
	entries, err := DesiredEntries(cfg, st)
	if err != nil {
		return nil, err
	}
	items := make([]keyed, len(entries))
	for i, e := range entries {
		items[i] = keyed{e, state.Key(e.Type, e.Name)}
	}
	desired, err := orderByDependencies(items)
	if err != nil {
		return nil, err
	}
	desiredKeys := map[string]bool{}
	for _, d := range desired {
		desiredKeys[d.key] = true
	}
	var actions []Action
	churned := map[string]bool{}
	for i := range desired {
		entry := &desired[i]
		current, _ := st.Lookup(entry.key)
		var currentCopy *state.Entry
		if current != nil {
			c := *current
			currentCopy = &c
		}
		base := Action{Key: entry.key, Kind: entry.Kind, Type: entry.Type, Name: entry.Name, Desired: &entry.DesiredEntry, Current: currentCopy}
		switch {
		case entry.Dry:
			base.Op = Dry
		case current == nil:
			base.Op = Create
		case current.Imported:
			base.Op = Noop
		case current.PhysicalName != entry.PhysicalName:
			base.Op, base.Changes = Replace, []string{"physical_name"}
		default:
			var changes []string
			if entry.Kind == "function" {
				if changes, err = functionChanges(current.Spec, entry.Spec); err != nil {
					return nil, err
				}
				if len(changes) == 0 {
					if v, ok := current.Spec.Get("incomplete"); ok && truthy(v) {
						changes = append(changes, "incomplete")
					}
				}
			} else {
				changed, err := wholeSpecChanged(current.Spec, entry.Spec)
				if err != nil {
					return nil, err
				}
				if changed {
					changes = []string{"spec"}
				}
			}
			if entry.Refresh {
				for _, dep := range entry.Deps {
					if churned[dep] {
						changes = append(changes, "dependencies")
						break
					}
				}
			}
			base.Op, base.Changes = Noop, changes
			if len(changes) > 0 {
				base.Op = Update
			}
		}
		if base.Changes == nil {
			base.Changes = []string{}
		}
		actions = append(actions, base)
		if base.Op == Create || base.Op == Replace {
			churned[entry.key] = true
		}
	}

	var removed []removal
	for i := range st.Entries {
		e := st.Entries[i]
		if !desiredKeys[e.Key] {
			removed = append(removed, removal{e.Key, e})
		}
	}
	ordered, err := orderForDeletion(removed)
	if err != nil {
		return nil, err
	}
	for _, r := range ordered {
		op := Delete
		if r.current.Imported {
			op = Forget
		}
		cur := r.current
		actions = append(actions, Action{Op: op, Key: r.key, Kind: r.current.Kind, Type: r.current.Type, Name: r.current.Name, Changes: []string{}, Current: &cur})
	}
	return actions, nil
}

func truthy(v jsonx.Value) bool {
	switch x := v.(type) {
	case jsonx.Bool:
		return bool(x)
	case jsonx.String:
		return x != ""
	case jsonx.Number:
		return jsonx.FormatNumber(string(x)) != "0"
	case jsonx.Null:
		return false
	}
	return true
}

type removal struct {
	key     string
	current state.Entry
}

// orderForDeletion puts dependents first; entries without recorded deps: functions before resources.
func orderForDeletion(items []removal) ([]removal, error) {
	remaining := map[string]bool{}
	order := make([]string, len(items))
	byKey := map[string]removal{}
	for i, item := range items {
		remaining[item.key] = true
		order[i] = item.key
		byKey[item.key] = item
	}
	dependsOn := func(item removal, key string) bool {
		for _, dep := range item.current.Deps {
			if dep == key {
				return true
			}
		}
		return false
	}
	var ordered []removal
	for len(remaining) > 0 {
		var ready []removal
		for _, key := range order {
			if !remaining[key] {
				continue
			}
			item := byKey[key]
			blocked := false
			for _, other := range order {
				if remaining[other] && other != item.key && dependsOn(byKey[other], item.key) {
					blocked = true
					break
				}
			}
			if !blocked {
				ready = append(ready, item)
			}
		}
		sort.SliceStable(ready, func(i, j int) bool {
			a, b := ready[i].current.Kind, ready[j].current.Kind
			return a != b && a == "function"
		})
		if len(ready) == 0 {
			var stuck []string
			for _, key := range order {
				if remaining[key] {
					stuck = append(stuck, key)
				}
			}
			return nil, fmt.Errorf("Dependency cycle among %s", strings.Join(stuck, ", "))
		}
		ordered = append(ordered, ready[0])
		delete(remaining, ready[0].key)
	}
	return ordered, nil
}

var symbols = map[Op]string{Create: "+", Update: "~", Replace: "-/+", Delete: "-", Forget: "~", Noop: " ", Dry: "="}

func padStart3(s string) string {
	for len(s) < 3 {
		s = " " + s
	}
	return s
}

// Format is formatPlan.
func Format(actions []Action) string {
	lines := make([]string, 0, len(actions)+2)
	for _, a := range actions {
		detail := ""
		switch {
		case a.Op == Dry:
			detail = " (dry: assumed to exist, not managed)"
		case a.Op == Forget:
			detail = " (imported: removed from state only)"
		case len(a.Changes) > 0:
			detail = " (" + strings.Join(a.Changes, ", ") + ")"
		}
		lines = append(lines, fmt.Sprintf("  %s %s %s%s", padStart3(symbols[a.Op]), a.Type, a.Name, detail))
	}
	count := func(op Op) int {
		n := 0
		for _, a := range actions {
			if a.Op == op {
				n++
			}
		}
		return n
	}
	lines = append(lines, "", fmt.Sprintf("Plan: %d to create, %d to update, %d to replace, %d to delete, %d to forget.", count(Create), count(Update), count(Replace), count(Delete), count(Forget)))
	return strings.Join(lines, "\n")
}

// HasChanges says whether the plan does anything.
func HasChanges(actions []Action) bool {
	for _, a := range actions {
		if a.Op != Noop && a.Op != Dry {
			return true
		}
	}
	return false
}
