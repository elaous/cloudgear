package functions

import (
	"encoding/json"
	"os"
	"reflect"
	"strings"
	"testing"
)

type conformanceFixtures struct {
	Path []struct {
		Route  string            `json:"route"`
		URL    *string           `json:"url"`
		Params map[string]string `json:"params"`
		Error  *string           `json:"error"`
	} `json:"path"`
	Input []struct {
		Body   string            `json:"body"`
		Type   string            `json:"type"`
		Query  string            `json:"query"`
		Params map[string]string `json:"params"`
		Out    map[string]any    `json:"out"`
		Error  bool              `json:"error"`
	} `json:"input"`
}

func loadConformance(t *testing.T) conformanceFixtures {
	t.Helper()
	data, err := os.ReadFile("../../tests/conformance/functions.json")
	if err != nil {
		t.Fatal(err)
	}
	var f conformanceFixtures
	if err := json.Unmarshal(data, &f); err != nil {
		t.Fatal(err)
	}
	if len(f.Path) == 0 || len(f.Input) == 0 {
		t.Fatal("fixture sections are missing or empty")
	}
	return f
}

func TestConformancePath(t *testing.T) {
	for _, c := range loadConformance(t).Path {
		compiled, err := compilePath(c.Route)
		if c.URL == nil {
			if err == nil || !strings.Contains(err.Error(), *c.Error) {
				t.Errorf("compilePath(%q): got %v, want error %q", c.Route, err, *c.Error)
			}
			continue
		}
		if err != nil {
			t.Errorf("compilePath(%q): %v", c.Route, err)
			continue
		}
		params, ok, err := compiled.matchPath(*c.URL)
		switch {
		case c.Error != nil:
			if err == nil {
				t.Errorf("%s %s: want error", c.Route, *c.URL)
			}
		case err != nil:
			t.Errorf("%s %s: %v", c.Route, *c.URL, err)
		case c.Params == nil:
			if ok {
				t.Errorf("%s %s: want no match, got %v", c.Route, *c.URL, params)
			}
		case !ok || !reflect.DeepEqual(params, c.Params):
			t.Errorf("%s %s: got %v ok=%v, want %v", c.Route, *c.URL, params, ok, c.Params)
		}
	}
}

func TestConformanceInput(t *testing.T) {
	for _, c := range loadConformance(t).Input {
		body, present, err := parseBody(c.Body, c.Type)
		if c.Error {
			if err == nil {
				t.Errorf("%q: want error", c.Body)
			}
			continue
		}
		if err != nil {
			t.Errorf("%q: %v", c.Body, err)
			continue
		}
		got := buildInput(body, present, parseQuery(c.Query), c.Params)
		if !reflect.DeepEqual(got, c.Out) {
			t.Errorf("body %q query %q: got %#v, want %#v", c.Body, c.Query, got, c.Out)
		}
	}
}
