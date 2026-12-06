package debug_test

import (
	"encoding/json"
	"math"
	"strings"
	"testing"
	"time"

	"github.com/elaous/cloudgear/pkg/debug"
)

func capture(t *testing.T) *[]string {
	t.Helper()
	var lines []string
	debug.SetSink(func(line string) { lines = append(lines, line) })
	t.Cleanup(func() { debug.SetSink(nil) })
	return &lines
}

func TestIsDebug(t *testing.T) {
	for value, want := range map[string]bool{"1": true, "true": true, "TRUE": true, "Yes": true, "on": true, "": false, "0": false, "false": false, "true\n": false, "2": false} {
		t.Setenv("CG_DEBUG", value)
		if got := debug.IsDebug(); got != want {
			t.Errorf("CG_DEBUG=%q: got %v", value, got)
		}
	}
}

func TestDebugWritesRedactedLines(t *testing.T) {
	lines := capture(t)
	t.Setenv("CG_DEBUG", "off")
	debug.Debug("blob", "get", map[string]any{"key": "a"})
	if len(*lines) != 0 {
		t.Fatal("a line was written while debugging is off")
	}

	t.Setenv("CG_DEBUG", "1")
	debug.Debug("blob", "get", map[string]any{"key": "a<b>", "token": "secret"})
	debug.Debug("blob", "bare", nil)
	debug.Debug("blob", "empty", map[string]any{})
	if len(*lines) != 3 {
		t.Fatalf("got %d lines", len(*lines))
	}
	first := (*lines)[0]
	if !strings.HasPrefix(first, "[cg:debug ") || !strings.HasSuffix(first, `] blob: get {"key":"a<b>","token":"[redacted]"}`) {
		t.Errorf("line: %q", first)
	}
	if _, err := time.Parse("15:04:05.000", first[len("[cg:debug "):len("[cg:debug ")+12]); err != nil {
		t.Errorf("time: %v", err)
	}
	if !strings.HasSuffix((*lines)[1], "] blob: bare") || !strings.HasSuffix((*lines)[2], "] blob: empty") {
		t.Errorf("lines without data: %q", *lines)
	}
}

func TestDebugLazyBuildsDataOnlyWhenOn(t *testing.T) {
	capture(t)
	built := 0
	data := func() map[string]any { built++; return map[string]any{"a": 1} }
	t.Setenv("CG_DEBUG", "")
	debug.DebugLazy("s", "m", data)
	t.Setenv("CG_DEBUG", "true")
	debug.DebugLazy("s", "m", data)
	if built != 1 {
		t.Errorf("built %d times", built)
	}
}

func TestRedactShapes(t *testing.T) {
	if got := debug.Redact([]byte{1, 2, 3}); got != "[3 bytes]" {
		t.Errorf("bytes: %v", got)
	}
	when := time.Date(2026, 1, 2, 3, 4, 5, 6_000_000, time.FixedZone("x", 3600))
	if got := debug.Redact(when); got != "2026-01-02T02:04:05.006Z" {
		t.Errorf("time: %v", got)
	}
	got := debug.Redact(map[string]any{"list": []string{"a", "b"}, "n": 3})
	encoded, _ := json.Marshal(got)
	if string(encoded) != `{"list":["a","b"],"n":3}` {
		t.Errorf("typed slice: %s", encoded)
	}
}

type parseFailure struct{}

func (parseFailure) Error() string { return strings.Repeat("x", 400) }

func TestErrorSummary(t *testing.T) {
	var target map[string]any
	syntax := json.Unmarshal([]byte(`{"password": "hunter2"`), &target)
	if got := debug.ErrorSummary(syntax); got != "SyntaxError: invalid input" {
		t.Errorf("syntax: %q", got)
	}
	if got := debug.ErrorSummary(parseFailure{}); got != "Error: "+strings.Repeat("x", 300) {
		t.Errorf("long: %q", got)
	}
	if got := debug.ErrorSummary(nil); got != "Error: null" {
		t.Errorf("nil: %q", got)
	}
}

type account struct {
	Name   string
	Token  string
	Nested struct{ Password string }
	hidden string
}

func TestRedactWalksStructFields(t *testing.T) {
	a := account{Name: "ann", Token: "t", hidden: "h"}
	a.Nested.Password = "p"
	encoded, _ := json.Marshal(debug.Redact(map[string]any{"user": &a}))
	if string(encoded) != `{"user":{"Name":"ann","Nested":{"Password":"[redacted]"},"Token":"[redacted]"}}` {
		t.Errorf("struct: %s", encoded)
	}
}

func TestDebugPrintsNonFiniteNumbersAsNull(t *testing.T) {
	lines := capture(t)
	t.Setenv("CG_DEBUG", "1")
	debug.Debug("s", "m", map[string]any{"a": math.NaN(), "b": math.Inf(1), "c": 2})
	if len(*lines) != 1 || !strings.HasSuffix((*lines)[0], `{"a":null,"b":null,"c":2}`) {
		t.Errorf("lines: %q", *lines)
	}
}
