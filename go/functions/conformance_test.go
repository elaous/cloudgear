package functions

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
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
	Gcp []struct {
		Method      string                     `json:"method"`
		URL         string                     `json:"url"`
		OriginalURL string                     `json:"originalUrl"`
		Headers     map[string]json.RawMessage `json:"headers"`
		RawBody     string                     `json:"rawBody"`
		RawBase64   string                     `json:"rawBase64"`
		Out         struct {
			Method  string            `json:"method"`
			Path    string            `json:"path"`
			Query   string            `json:"query"`
			Headers map[string]string `json:"headers"`
			Body    string            `json:"body"`
			Base64  bool              `json:"isBase64Encoded"`
		} `json:"out"`
	} `json:"gcp"`
	Result []struct {
		Body    json.RawMessage   `json:"body"`
		Status  int               `json:"status"`
		Headers map[string]string `json:"headers"`
		Out     struct {
			Status  int               `json:"status"`
			Headers map[string]string `json:"headers"`
			Body    string            `json:"body"`
		} `json:"out"`
	} `json:"result"`
	Region []struct {
		URL    string  `json:"url"`
		Region *string `json:"region"`
	} `json:"region"`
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
	if len(f.Path) == 0 || len(f.Input) == 0 || len(f.Request) == 0 || len(f.Gcp) == 0 || len(f.Result) == 0 || len(f.Region) == 0 {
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

func TestConformanceGcp(t *testing.T) {
	for _, c := range loadConformance(t).Gcp {
		header := http.Header{}
		for name, raw := range c.Headers {
			var many []string
			if json.Unmarshal(raw, &many) != nil {
				var one string
				_ = json.Unmarshal(raw, &one)
				many = []string{one}
			}
			header[http.CanonicalHeaderKey(name)] = many
		}
		raw := []byte(c.RawBody)
		if c.RawBase64 != "" {
			raw, _ = base64.StdEncoding.DecodeString(c.RawBase64)
		}
		target := c.URL
		if c.OriginalURL != "" {
			target = c.OriginalURL
		}
		req := &http.Request{Method: c.Method, RequestURI: target, Header: header, Body: io.NopCloser(bytes.NewReader(raw))}
		event, err := gcpEvent(req)
		if err != nil {
			t.Errorf("%s: %v", target, err)
			continue
		}
		got := struct {
			Method, Path, Query, Body string
			Headers                   map[string]string
		}{event.RequestContext.HTTP.Method, event.RawPath, event.RawQueryString, event.Body, event.Headers}
		if event.IsBase64Encoded != c.Out.Base64 {
			t.Errorf("%s: base64 flag %v", target, event.IsBase64Encoded)
		}
		if got.Method != c.Out.Method || got.Path != c.Out.Path || got.Query != c.Out.Query || got.Body != c.Out.Body || !reflect.DeepEqual(got.Headers, c.Out.Headers) {
			t.Errorf("%s: got %+v, want %+v", target, got, c.Out)
		}
	}
}

func TestConformanceResult(t *testing.T) {
	for _, c := range loadConformance(t).Result {
		var body any
		if c.Body != nil {
			if err := json.Unmarshal(c.Body, &body); err != nil {
				t.Fatal(err)
			}
		}
		options := []ResponseOption{}
		if c.Status != 0 {
			options = append(options, WithStatus(c.Status))
		}
		for name, value := range c.Headers {
			options = append(options, WithHeader(name, value))
		}
		got := toResult(Respond(body, options...))
		if got.Status != c.Out.Status || got.Body != c.Out.Body || !reflect.DeepEqual(got.Headers, c.Out.Headers) {
			t.Errorf("%s: got %+v, want %+v", c.Body, got, c.Out)
		}
	}
}

func TestConformanceRegion(t *testing.T) {
	for _, c := range loadConformance(t).Region {
		want := ""
		if c.Region != nil {
			want = *c.Region
		}
		if got := regionFromURL(c.URL); got != want {
			t.Errorf("%s: got %q, want %q", c.URL, got, want)
		}
	}
}
