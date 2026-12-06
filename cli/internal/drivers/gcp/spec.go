package gcp

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/elaous/cloudgear/cli/internal/apply"
	"github.com/elaous/cloudgear/cli/internal/jsonx"
)

func text(o jsonx.Object, key string) string {
	s, _ := o.MustGet(key).(jsonx.String)
	return string(s)
}

func number(o jsonx.Object, key string) int {
	n, _ := o.MustGet(key).(jsonx.Number)
	v, _ := strconv.Atoi(string(n))
	return v
}

func object(o jsonx.Object, key string) jsonx.Object {
	v, _ := o.MustGet(key).(jsonx.Object)
	return v
}

func stringMap(o jsonx.Object) map[string]string {
	out := map[string]string{}
	for _, m := range o {
		if s, ok := m.Value.(jsonx.String); ok {
			out[m.Key] = string(s)
		}
	}
	return out
}

func optionsOf(spec jsonx.Object) map[string]string { return stringMap(object(spec, "options")) }

type outputs struct{ o jsonx.Object }

func newOutputs(from jsonx.Object) *outputs {
	return &outputs{o: append(jsonx.Object{}, from...)}
}

func (o *outputs) get(key string) string { return text(o.o, key) }

func (o *outputs) set(key, value string) { o.o = o.o.Set(key, jsonx.String(value)) }

func (o *outputs) delete(key string) {
	kept := make(jsonx.Object, 0, len(o.o))
	for _, m := range o.o {
		if m.Key != key {
			kept = append(kept, m)
		}
	}
	o.o = kept
}

func (o *outputs) len() int { return len(o.o) }

func (o *outputs) object() apply.Outputs { return append(jsonx.Object{}, o.o...) }

func with(base jsonx.Object, pairs ...string) apply.Outputs {
	out := append(jsonx.Object{}, base...)
	for i := 0; i+1 < len(pairs); i += 2 {
		out = out.Set(pairs[i], jsonx.String(pairs[i+1]))
	}
	return out
}

const outputReference = "@output:"

func resolveOutputReferences(env jsonx.Object, dc apply.DriverContext) (map[string]string, error) {
	out := map[string]string{}
	for _, m := range env {
		value, _ := m.Value.(jsonx.String)
		v := string(value)
		if dc == nil || !strings.HasPrefix(v, outputReference) {
			out[m.Key] = v
			continue
		}
		at := strings.LastIndex(v, "#")
		if at < len(outputReference) {
			return nil, fmt.Errorf("%s: %q is not an output reference like @output:<entry>#<output>", m.Key, v)
		}
		entryKey := v[len(outputReference):at]
		field := v[at+1:]
		var found string
		if entry, ok := dc.Entry(entryKey); ok {
			found = text(entry.Outputs, field)
		}
		if found == "" {
			return nil, &missingOutput{entryKey, field, m.Key}
		}
		out[m.Key] = found
	}
	return out, nil
}

type missingOutput struct{ entry, field, key string }

func (e *missingOutput) Error() string {
	return e.entry + " has no " + e.field + " yet, so " + e.key + " cannot be set; apply it first"
}

const envOptionPrefix = "env."

func environmentOptions(options map[string]string) map[string]string {
	out := map[string]string{}
	for key, value := range options {
		if strings.HasPrefix(key, envOptionPrefix) {
			out[key[len(envOptionPrefix):]] = value
		}
	}
	return out
}
