// Package conformance loads the shared fixtures in tests/conformance for the runtime tests.
package conformance

import (
	"encoding/hex"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// Case is one fixture case with its placeholders expanded.
type Case map[string]any

// Load reads a fixture file; every named table must be present and non-empty.
func Load(t testing.TB, name string, tables ...string) map[string][]Case {
	t.Helper()
	_, file, _, _ := runtime.Caller(0)
	data, err := os.ReadFile(filepath.Join(filepath.Dir(file), "..", "..", "..", "tests", "conformance", name+".json"))
	if err != nil {
		t.Fatal(err)
	}
	var raw map[string][]map[string]any
	if err := json.Unmarshal(data, &raw); err != nil {
		t.Fatal(err)
	}
	for _, key := range tables {
		if len(raw[key]) == 0 {
			t.Fatalf("no %s cases in %s.json", key, name)
		}
	}
	out := map[string][]Case{}
	for key, cases := range raw {
		if len(cases) == 0 {
			t.Fatalf("no %s cases", key)
		}
		for _, c := range cases {
			out[key] = append(out[key], Expand(c).(map[string]any))
		}
	}
	return out
}

// Expand resolves the fixture placeholders.
func Expand(value any) any {
	switch v := value.(type) {
	case []any:
		out := make([]any, len(v))
		for i, e := range v {
			out[i] = Expand(e)
		}
		return out
	case map[string]any:
		if len(v) == 1 {
			for key, arg := range v {
				if placeholder, ok := expandPlaceholder(key, arg); ok {
					return placeholder
				}
			}
		}
		out := make(map[string]any, len(v))
		for k, e := range v {
			out[k] = Expand(e)
		}
		return out
	}
	return value
}

func expandPlaceholder(key string, arg any) (any, bool) {
	switch key {
	case "$repeat":
		a := arg.(map[string]any)
		prefix, _ := a["prefix"].(string)
		suffix, _ := a["suffix"].(string)
		return prefix + strings.Repeat(a["unit"].(string), int(a["count"].(float64))) + suffix, true
	case "$list":
		a := arg.(map[string]any)
		out := make([]any, int(a["count"].(float64)))
		for i := range out {
			out[i] = a["unit"]
		}
		return out, true
	case "$hex":
		b, err := hex.DecodeString(arg.(string))
		if err != nil {
			panic(err)
		}
		return b, true
	case "$number":
		switch arg.(string) {
		case "NaN":
			return math.NaN(), true
		case "Infinity":
			return math.Inf(1), true
		case "-Infinity":
			return math.Inf(-1), true
		}
		panic(fmt.Sprintf("unknown $number %v", arg))
	case "$tags":
		out := map[string]any{}
		for i := 0; i < int(arg.(float64)); i++ {
			out[fmt.Sprintf("t%d", i)] = "v"
		}
		return out, true
	}
	return nil, false
}

// ErrorOf returns the expected error substring and whether the case expects one.
func (c Case) ErrorOf() (string, bool) {
	text, ok := c["error"].(string)
	return text, ok
}

// Check reports a mismatch between err and the case; true means success was expected.
func (c Case) Check(t testing.TB, label string, err error) bool {
	t.Helper()
	want, expectsError := c.ErrorOf()
	switch {
	case expectsError && (err == nil || !strings.Contains(err.Error(), want)):
		t.Errorf("%s: want error %q, got %v", label, want, err)
	case !expectsError && err != nil:
		t.Errorf("%s: unexpected error %v", label, err)
	default:
		return !expectsError
	}
	return false
}

// SetEnv sets the variable to a string value, or unsets it for any other value.
func SetEnv(t *testing.T, name string, value any) {
	t.Helper()
	text, ok := value.(string)
	if ok {
		t.Setenv(name, text)
		return
	}
	prior, had := os.LookupEnv(name)
	os.Unsetenv(name)
	t.Cleanup(func() {
		if had {
			os.Setenv(name, prior)
		}
	})
}
