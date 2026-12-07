package functions

import (
	"encoding/base64"
	"encoding/json"
	"net/url"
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
	Request []struct {
		URL     string            `json:"url"`
		Headers map[string]string `json:"headers"`
		Body    string            `json:"body"`
		Base64  string            `json:"base64"`
		Params  map[string]string `json:"params"`
		Query   map[string]any    `json:"query"`
		Cookies map[string]string `json:"cookies"`
		Parsed  json.RawMessage   `json:"parsed"`
		Error   bool              `json:"error"`
	} `json:"request"`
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
	if len(f.Path) == 0 || len(f.Input) == 0 || len(f.Request) == 0 {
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

func TestConformanceRequest(t *testing.T) {
	for _, c := range loadConformance(t).Request {
		headers := map[string]string{}
		for name, value := range c.Headers {
			headers[strings.ToLower(name)] = value
		}
		text := c.Body
		if c.Base64 != "" {
			decoded, err := base64.StdEncoding.DecodeString(c.Base64)
			if err != nil {
				t.Fatal(err)
			}
			text = string(decoded)
		}
		body, present, err := parseBody(text, headers["content-type"])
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
		if c.Parsed == nil && present {
			t.Errorf("body %q: want no parsed body", text)
		}
		if c.Parsed != nil {
			var want any
			if err := json.Unmarshal(c.Parsed, &want); err != nil {
				t.Fatal(err)
			}
			if !present || !reflect.DeepEqual(body, want) {
				t.Errorf("body %q: got %#v, want %#v", text, body, want)
			}
		}
		parsedURL, err := url.Parse(c.URL)
		if err != nil {
			t.Fatal(err)
		}
		if got := queryMap(parseQuery(parsedURL.RawQuery), c.Params); !reflect.DeepEqual(got, c.Query) {
			t.Errorf("%s: query got %#v, want %#v", c.URL, got, c.Query)
		}
		if got := parseCookies(headers["cookie"]); !reflect.DeepEqual(got, c.Cookies) {
			t.Errorf("%s: cookies got %#v, want %#v", c.URL, got, c.Cookies)
		}
	}
}
