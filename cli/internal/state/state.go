// Package state reads and writes the state file.
package state

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"syscall"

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
	// Order is the root field order read from a file; empty for new states.
	Order []string
}

func Key(typ, name string) string { return typ + "." + name }

func New(project, provider string) *State { return &State{Project: project, Provider: provider} }

// Lookup returns a pointer into the entry list; it is valid until the next Put or Delete.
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
			kept := make([]Entry, 0, len(s.Entries)-1)
			kept = append(kept, s.Entries[:i]...)
			s.Entries = append(kept, s.Entries[i+1:]...)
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
	if ver, _ := root.Get("version"); !isOne(ver) {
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
		st.Order = append(st.Order, m.Key)
		switch m.Key {
		case "version", "project", "provider", "entries":
		default:
			st.Extra = append(st.Extra, m)
		}
	}
	return st, nil
}

func isOne(v jsonx.Value) bool {
	n, ok := v.(jsonx.Number)
	return ok && jsonx.FormatNumber(string(n)) == "1"
}

// jsDisplay mirrors a JavaScript template literal: `${value}`.
func jsDisplay(v jsonx.Value) string {
	switch x := v.(type) {
	case nil:
		return "undefined"
	case jsonx.String:
		return string(x)
	case jsonx.Number:
		return jsonx.FormatNumber(string(x))
	case jsonx.Bool:
		if x {
			return "true"
		}
		return "false"
	case jsonx.Null:
		return "null"
	case jsonx.Array:
		parts := make([]string, len(x))
		for i, e := range x {
			if _, null := e.(jsonx.Null); !null {
				parts[i] = jsDisplay(e)
			}
		}
		return strings.Join(parts, ",")
	}
	return "[object Object]"
}

func stringField(o jsonx.Object, key string) string {
	if s, ok := o.MustGet(key).(jsonx.String); ok {
		return string(s)
	}
	return ""
}

// entryFrom reads the known fields; a field of an unexpected type is kept in Extra so a save writes it back.
func entryFrom(key string, o jsonx.Object) Entry {
	e := Entry{Key: key}
	stray := map[string]bool{}
	text := func(field string, dst *string) {
		switch v := o.MustGet(field).(type) {
		case jsonx.String:
			*dst = string(v)
		case nil:
		default:
			stray[field] = true
		}
	}
	text("kind", &e.Kind)
	text("type", &e.Type)
	text("name", &e.Name)
	text("physical_name", &e.PhysicalName)
	switch v := o.MustGet("imported").(type) {
	case jsonx.Bool:
		e.Imported = bool(v)
		stray["imported"] = !bool(v)
	case nil:
	default:
		stray["imported"] = true
	}
	for _, field := range []string{"spec", "outputs"} {
		dst := &e.Spec
		if field == "outputs" {
			dst = &e.Outputs
		}
		switch v := o.MustGet(field).(type) {
		case jsonx.Object:
			*dst = v
		case nil:
		default:
			stray[field] = true
		}
	}
	switch v := o.MustGet("deps").(type) {
	case jsonx.Array:
		e.Deps = []string{}
		for _, d := range v {
			if s, ok := d.(jsonx.String); ok {
				e.Deps = append(e.Deps, string(s))
			} else {
				stray["deps"] = true
			}
		}
	case nil:
	default:
		stray["deps"] = true
	}
	if stray["deps"] {
		e.Deps = nil
	}
	for _, m := range o {
		e.Order = append(e.Order, m.Key)
		switch m.Key {
		case "kind", "type", "name", "physical_name", "imported", "spec", "outputs", "deps":
			if stray[m.Key] {
				e.Extra = append(e.Extra, m)
			}
		default:
			e.Extra = append(e.Extra, m)
		}
	}
	return e
}

// Serialize renders the state in the on-disk format.
func Serialize(s *State) string {
	entries := jsonx.Object{}
	for _, e := range s.Entries {
		entries = append(entries, jsonx.Member{Key: e.Key, Value: e.object()})
	}
	fields := map[string]jsonx.Value{
		"version":  jsonx.Number("1"),
		"project":  jsonx.String(s.Project),
		"provider": jsonx.String(s.Provider),
		"entries":  entries,
	}
	for _, m := range s.Extra {
		fields[m.Key] = m.Value
	}
	var root jsonx.Object
	written := map[string]bool{}
	emit := func(key string) {
		if v, ok := fields[key]; ok && !written[key] {
			root = append(root, jsonx.Member{Key: key, Value: v})
			written[key] = true
		}
	}
	for _, key := range s.Order {
		emit(key)
	}
	for _, key := range []string{"version", "project", "provider", "entries"} {
		emit(key)
	}
	for _, m := range s.Extra {
		emit(m.Key)
	}
	return jsonx.Marshal(root) + "\n"
}

// Load returns an empty state when the file does not exist.
func Load(file, project, provider string) (*State, error) {
	text, err := os.ReadFile(file)
	if os.IsNotExist(err) || errors.Is(err, syscall.ENOTDIR) {
		return New(project, provider), nil
	}
	if err != nil {
		return nil, err
	}
	return Parse(string(text), file, project, provider)
}

// WriteFileAtomic writes next to the target and renames over it.
// The result is readable by the owner only.
func WriteFileAtomic(file, text string) error { return writeFileAtomic(file, text, 0o600) }

// WriteSharedFileAtomic is WriteFileAtomic for files other users may read.
func WriteSharedFileAtomic(file, text string) error { return writeFileAtomic(file, text, 0o644) }

func writeFileAtomic(file, text string, mode os.FileMode) error {
	if err := os.MkdirAll(filepath.Dir(file), 0o777); err != nil {
		return err
	}
	tmp := file + ".tmp"
	// WriteFile keeps the mode of an existing file.
	if err := os.Remove(tmp); err != nil && !os.IsNotExist(err) {
		return err
	}
	if err := os.WriteFile(tmp, []byte(text), mode); err != nil {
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
		if _, typed := fields[m.Key]; !typed || stray(e, m.Key) {
			fields[m.Key] = m.Value
		}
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

// stray reports whether the entry's typed field is unset, so its raw Extra value stands.
func stray(e Entry, key string) bool {
	switch key {
	case "kind":
		return e.Kind == ""
	case "type":
		return e.Type == ""
	case "name":
		return e.Name == ""
	case "physical_name":
		return e.PhysicalName == ""
	case "imported":
		return !e.Imported
	case "spec":
		return e.Spec == nil
	case "outputs":
		return e.Outputs == nil
	case "deps":
		return e.Deps == nil || len(e.Deps) == 0
	}
	return false
}
