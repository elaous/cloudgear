// Package state reads and writes the state file in the format the TypeScript CLI uses.
package state

import (
	"fmt"
	"os"
	"path/filepath"

	"github.com/elaous/cloudgear/cli/internal/jsonx"
)

type Entry struct {
	Key          string
	Kind         string
	Type         string
	Name         string
	PhysicalName string
	// Imported entries are adopted through `cloudgear import`: never deleted, only forgotten.
	Imported bool
	Spec     jsonx.Object
	Outputs  jsonx.Object
	// Deps is nil when the file has no deps field; deletes run in reverse dependency order.
	Deps []string
	// Extra holds fields this version does not know.
	Extra jsonx.Object
	// Order is the field order read from a file; empty for new entries, which use the canonical order.
	Order []string
}

type State struct {
	Project  string
	Provider string
	Entries  []Entry
	Extra    jsonx.Object
}

func Key(typ, name string) string { return typ + "." + name }

func New(project, provider string) *State { return &State{Project: project, Provider: provider} }

func (s *State) Lookup(key string) (*Entry, bool) {
	for i := range s.Entries {
		if s.Entries[i].Key == key {
			return &s.Entries[i], true
		}
	}
	return nil, false
}

// Put replaces the entry with the same key in place, or appends it.
func (s *State) Put(e Entry) {
	if cur, ok := s.Lookup(e.Key); ok {
		*cur = e
		return
	}
	s.Entries = append(s.Entries, e)
}

func (s *State) Delete(key string) {
	for i := range s.Entries {
		if s.Entries[i].Key == key {
			s.Entries = append(s.Entries[:i], s.Entries[i+1:]...)
			return
		}
	}
}

// Parse mirrors parseState: the version and the owner are checked, nothing else.
func Parse(text, source, project, provider string) (*State, error) {
	v, err := jsonx.Parse(text)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", source, err)
	}
	root, ok := v.(jsonx.Object)
	if !ok {
		return nil, fmt.Errorf("%s: state is not a JSON object", source)
	}
	if ver, _ := root.Get("version"); ver != jsonx.Number("1") {
		return nil, fmt.Errorf("%s: unsupported state version %s", source, jsDisplay(ver))
	}
	st := &State{Project: stringField(root, "project"), Provider: stringField(root, "provider")}
	if st.Project != project || st.Provider != provider {
		return nil, fmt.Errorf("%s belongs to project \"%s\" (%s), config is \"%s\" (%s)", source, st.Project, st.Provider, project, provider)
	}
	entries, _ := root.Get("entries")
	eo, ok := entries.(jsonx.Object)
	if !ok {
		return nil, fmt.Errorf("%s: state has no entries object", source)
	}
	for _, m := range eo {
		obj, ok := m.Value.(jsonx.Object)
		if !ok {
			return nil, fmt.Errorf("%s: entry \"%s\" is not an object", source, m.Key)
		}
		st.Entries = append(st.Entries, entryFrom(m.Key, obj))
	}
	for _, m := range root {
		switch m.Key {
		case "version", "project", "provider", "entries":
		default:
			st.Extra = append(st.Extra, m)
		}
	}
	return st, nil
}

func jsDisplay(v jsonx.Value) string {
	switch x := v.(type) {
	case nil:
		return "undefined"
	case jsonx.String:
		return string(x)
	case jsonx.Number:
		return string(x)
	case jsonx.Bool:
		if x {
			return "true"
		}
		return "false"
	case jsonx.Null:
		return "null"
	}
	return jsonx.Marshal(v)
}

func stringField(o jsonx.Object, key string) string {
	if s, ok := o.MustGet(key).(jsonx.String); ok {
		return string(s)
	}
	return ""
}

func entryFrom(key string, o jsonx.Object) Entry {
	e := Entry{Key: key, Kind: stringField(o, "kind"), Type: stringField(o, "type"), Name: stringField(o, "name"), PhysicalName: stringField(o, "physical_name")}
	e.Imported = o.MustGet("imported") == jsonx.Bool(true)
	e.Spec, _ = o.MustGet("spec").(jsonx.Object)
	e.Outputs, _ = o.MustGet("outputs").(jsonx.Object)
	if deps, ok := o.MustGet("deps").(jsonx.Array); ok {
		e.Deps = []string{}
		for _, d := range deps {
			if s, ok := d.(jsonx.String); ok {
				e.Deps = append(e.Deps, string(s))
			}
		}
	}
	for _, m := range o {
		e.Order = append(e.Order, m.Key)
		switch m.Key {
		case "kind", "type", "name", "physical_name", "imported", "spec", "outputs", "deps":
		default:
			e.Extra = append(e.Extra, m)
		}
	}
	return e
}

// Serialize renders the state as the TypeScript CLI writes it.
func Serialize(s *State) string {
	entries := jsonx.Object{}
	for _, e := range s.Entries {
		entries = append(entries, jsonx.Member{Key: e.Key, Value: e.object()})
	}
	root := jsonx.Object{
		{Key: "version", Value: jsonx.Number("1")},
		{Key: "project", Value: jsonx.String(s.Project)},
		{Key: "provider", Value: jsonx.String(s.Provider)},
		{Key: "entries", Value: entries},
	}
	root = append(root, s.Extra...)
	return jsonx.Marshal(root) + "\n"
}

// Load returns an empty state when the file does not exist.
func Load(file, project, provider string) (*State, error) {
	text, err := os.ReadFile(file)
	if os.IsNotExist(err) {
		return New(project, provider), nil
	}
	if err != nil {
		return nil, err
	}
	return Parse(string(text), file, project, provider)
}

// WriteFileAtomic writes next to the target and renames over it.
func WriteFileAtomic(file, text string) error {
	if err := os.MkdirAll(filepath.Dir(file), 0o777); err != nil {
		return err
	}
	tmp := file + ".tmp"
	if err := os.WriteFile(tmp, []byte(text), 0o666); err != nil {
		return err
	}
	return os.Rename(tmp, file)
}

func Save(file string, s *State) error { return WriteFileAtomic(file, Serialize(s)) }

func (e Entry) object() jsonx.Object {
	fields := map[string]jsonx.Value{
		"kind":          jsonx.String(e.Kind),
		"type":          jsonx.String(e.Type),
		"name":          jsonx.String(e.Name),
		"physical_name": jsonx.String(e.PhysicalName),
	}
	if e.Imported {
		fields["imported"] = jsonx.Bool(true)
	}
	spec, outputs := e.Spec, e.Outputs
	if spec == nil {
		spec = jsonx.Object{}
	}
	if outputs == nil {
		outputs = jsonx.Object{}
	}
	fields["spec"], fields["outputs"] = spec, outputs
	if e.Deps != nil {
		deps := jsonx.Array{}
		for _, d := range e.Deps {
			deps = append(deps, jsonx.String(d))
		}
		fields["deps"] = deps
	}
	for _, m := range e.Extra {
		fields[m.Key] = m.Value
	}
	order := e.Order
	if len(order) == 0 {
		order = []string{"kind", "type", "name", "physical_name", "imported", "spec", "outputs", "deps"}
	}
	var o jsonx.Object
	written := map[string]bool{}
	emit := func(key string) {
		if v, ok := fields[key]; ok && !written[key] {
			o = append(o, jsonx.Member{Key: key, Value: v})
			written[key] = true
		}
	}
	for _, key := range order {
		emit(key)
	}
	// Fields set after the file was read, such as imported or deps, follow in canonical order.
	for _, key := range []string{"kind", "type", "name", "physical_name", "imported", "spec", "outputs", "deps"} {
		emit(key)
	}
	for _, m := range e.Extra {
		emit(m.Key)
	}
	return o
}
