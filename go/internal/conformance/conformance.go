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

// Load reads tests/conformance/<name>.json as a map of case tables.
func Load(t testing.TB, name string) map[string][]Case {
	t.Helper()
	_, file, _, _ := runtime.Caller(0)
	data, err := os.ReadFile(filepath.Join(filepath.Dir(file), "..", "..", "..", "tests", "conformance", name+".json"))
	if err != nil {
		t.Fatal(err)
	}
	var tables map[string][]map[string]any
	if err := json.Unmarshal(data, &tables); err != nil {
		t.Fatal(err)
	}
	out := map[string][]Case{}
	for key, cases := range tables {
		if len(cases) == 0 {
			t.Fatalf("no %s cases", key)
		}
		for _, c := range cases {
			out[key] = append(out[key], Expand(c).(map[string]any))
		}
	}
	return out
}

// Expand replaces the $repeat, $list, $hex, $number and $tags placeholders.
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
		suffix, _ := a["suffix"].(string)
		return strings.Repeat(a["unit"].(string), int(a["count"].(float64))) + suffix, true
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

// ErrorOf is the expected error substring, or "" when the case expects success.
func (c Case) ErrorOf() (string, bool) {
	text, ok := c["error"].(string)
	return text, ok
}

// Check fails the test unless err matches the case: a substring of the expected error, or no error.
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
