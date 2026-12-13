package functions

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/elaous/cloudgear/go/internal/conformance"
)

func TestConformanceCron(t *testing.T) {
	for _, c := range conformance.Load(t, "cron", "normalizeCron")["normalizeCron"] {
		got, err := NormalizeCron(c["in"].(string))
		if c.Check(t, fmt.Sprintf("%q", c["in"]), err) && got != c["out"] {
			t.Errorf("NormalizeCron(%q) = %q, want %q", c["in"], got, c["out"])
		}
	}
}

func TestConformanceRouterRoutes(t *testing.T) {
	handler := func(context.Context, *Request) (any, error) { return nil, nil }
	for _, c := range conformance.Load(t, "router", "routes")["routes"] {
		router, err := New("aws")
		if err != nil {
			t.Fatal(err)
		}
		for _, raw := range c["routes"].([]any) {
			route := raw.(map[string]any)
			var options []RouteOption
			if name, ok := route["name"].(string); ok {
				options = append(options, WithName(name))
			}
			if err = router.URL(route["method"].(string), route["path"].(string), handler, options...); err != nil {
				break
			}
		}
		if !c.Check(t, fmt.Sprint(c["routes"]), err) {
			continue
		}
		want := []string{}
		for _, name := range c["out"].([]any) {
			want = append(want, name.(string))
		}
		if got := router.Routes(); !reflect.DeepEqual(got, want) {
			t.Errorf("%v: got %q, want %q", c["routes"], got, want)
		}
	}
}

func TestConformanceRouterRateLimit(t *testing.T) {
	for _, c := range conformance.Load(t, "router", "rateLimit")["rateLimit"] {
		limit := RateLimit{Limit: int(c["limit"].(float64)), Window: time.Duration(c["windowMs"].(float64)) * time.Millisecond}
		if c["key"] == true {
			limit.Key = func(*http.Request) string { return "client" }
		}
		limit.TrustProxy = c["trustProxy"] == true
		if hops, ok := c["trustedHops"].(float64); ok {
			limit.TrustedHops = intPointer(int(hops))
		}
		_, err := New("aws", WithRateLimit(limit))
		c.Check(t, fmt.Sprint(c), err)
	}
}

func TestConformanceRouterRateLimitClient(t *testing.T) {
	for _, c := range conformance.Load(t, "router", "rateLimitClient")["rateLimitClient"] {
		limit := RateLimit{Limit: 1, Window: time.Minute, TrustProxy: c["trustProxy"] == true}
		if hops, ok := c["trustedHops"].(float64); ok {
			limit.TrustedHops = intPointer(int(hops))
		}
		router, err := New("aws", WithRateLimit(limit))
		if err != nil {
			t.Fatal(err)
		}
		for i, entry := range c["requests"].([]any) {
			req := httptest.NewRequest("GET", "/none", nil)
			req.RemoteAddr = ""
			forwarded := entry
			if object, ok := entry.(map[string]any); ok {
				forwarded = object["xff"]
				peer := object["peer"].(string)
				if strings.Contains(peer, ":") {
					peer = "[" + peer + "]"
				}
				req.RemoteAddr = peer + ":4000"
			}
			if text, ok := forwarded.(string); ok {
				req.Header.Set("X-Forwarded-For", text)
			}
			rec := httptest.NewRecorder()
			router.ServeHTTP(rec, req)
			if want := int(c["out"].([]any)[i].(float64)); rec.Code != want {
				t.Errorf("%v request %d: got %d, want %d", c, i, rec.Code, want)
			}
		}
	}
}

func TestConformanceRouterDispatch(t *testing.T) {
	for _, c := range conformance.Load(t, "router", "dispatch")["dispatch"] {
		router := newRouter(t)
		for _, entry := range c["routes"].([]any) {
			route := entry.(map[string]any)
			must(t, router.URL(route["method"].(string), route["path"].(string), func(context.Context, *Request) (any, error) {
				return map[string]any{"ok": true}, nil
			}))
		}
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, httptest.NewRequest(c["method"].(string), c["path"].(string), nil))
		if want := int(c["status"].(float64)); rec.Code != want {
			t.Errorf("%v: status %d, want %d", c, rec.Code, want)
		}
		wantAllow, _ := c["allow"].(string)
		if got := rec.Header().Get("Allow"); got != wantAllow {
			t.Errorf("%v: allow %q, want %q", c, got, wantAllow)
		}
		if want, ok := c["body"].(string); ok && rec.Body.String() != want {
			t.Errorf("%v: body %q, want %q", c, rec.Body.String(), want)
		}
	}
}

func TestConformanceRouterDispatchEntryPoints(t *testing.T) {
	for _, c := range conformance.Load(t, "router", "dispatch")["dispatch"] {
		router := newRouter(t)
		for _, entry := range c["routes"].([]any) {
			route := entry.(map[string]any)
			must(t, router.URL(route["method"].(string), route["path"].(string), func(context.Context, *Request) (any, error) {
				return map[string]any{"ok": true}, nil
			}))
		}
		method, path := c["method"].(string), c["path"].(string)
		wantStatus := int(c["status"].(float64))
		wantAllow, _ := c["allow"].(string)
		wantBody, checkBody := c["body"].(string)

		raw, err := json.Marshal(map[string]any{"rawPath": path, "requestContext": map[string]any{"http": map[string]any{"method": method}}})
		must(t, err)
		lambda, err := router.LambdaHandler()(context.Background(), raw)
		must(t, err)
		if lambda.StatusCode != wantStatus || lambda.Headers["allow"] != wantAllow || (checkBody && lambda.Body != wantBody) {
			t.Errorf("lambda %v: got %d %q %q", c, lambda.StatusCode, lambda.Headers["allow"], lambda.Body)
		}

		rec := httptest.NewRecorder()
		router.GcpHandler()(rec, httptest.NewRequest(method, path, nil))
		if rec.Code != wantStatus || rec.Header().Get("Allow") != wantAllow || (checkBody && rec.Body.String() != wantBody) {
			t.Errorf("gcp %v: got %d %q %q", c, rec.Code, rec.Header().Get("Allow"), rec.Body.String())
		}
	}
}

func TestConformanceRouterMalformedPath(t *testing.T) {
	for _, c := range conformance.Load(t, "router", "malformedPath")["malformedPath"] {
		router := newRouter(t)
		for _, entry := range c["routes"].([]any) {
			route := entry.(map[string]any)
			must(t, router.URL(route["method"].(string), route["path"].(string), func(context.Context, *Request) (any, error) {
				return map[string]any{"ok": true}, nil
			}))
		}
		raw, err := json.Marshal(map[string]any{"rawPath": c["path"], "requestContext": map[string]any{"http": map[string]any{"method": c["method"]}}})
		must(t, err)
		lambda, err := router.LambdaHandler()(context.Background(), raw)
		must(t, err)
		if lambda.StatusCode != 400 {
			t.Errorf("lambda %v: status %d, want 400", c, lambda.StatusCode)
		}
	}
}

func intPointer(value int) *int { return &value }

func bodyLimitRequest(c map[string]any, size int) *http.Request {
	path, _ := c["path"].(string)
	if path == "" {
		path = "/n"
	}
	req := httptest.NewRequest("POST", path, strings.NewReader(strings.Repeat("x", size)))
	req.Header.Set("Content-Type", "text/plain")
	if c["framing"] == "chunked" {
		req.ContentLength = -1
		req.TransferEncoding = []string{"chunked"}
	} else if declared, ok := c["declared"].(float64); ok {
		req.ContentLength = int64(declared)
	}
	return req
}

func TestConformanceRouterBodyLimit(t *testing.T) {
	for _, c := range conformance.Load(t, "router", "bodyLimit")["bodyLimit"] {
		var options []RouterOption
		if c["auth"] == "deny" {
			options = append(options, WithAuthenticator(func(*http.Request) (*Principal, error) { return nil, nil }))
		}
		router := newRouter(t, options...)
		must(t, router.URL("POST", "/n", func(context.Context, *Request) (any, error) { return map[string]any{"ok": true}, nil }))
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, bodyLimitRequest(c, int(c["size"].(float64))))
		if want := int(c["status"].(float64)); rec.Code != want {
			t.Errorf("%v: got %d, want %d", c, rec.Code, want)
		}
	}
}

func TestConformanceRouterBodyLimitRateLimited(t *testing.T) {
	for _, c := range conformance.Load(t, "router", "bodyLimitRateLimited")["bodyLimitRateLimited"] {
		router := newRouter(t, WithRateLimit(RateLimit{Limit: 1, Window: time.Minute, Key: func(*http.Request) string { return "client" }}))
		must(t, router.URL("POST", "/n", func(context.Context, *Request) (any, error) { return map[string]any{"ok": true}, nil }))
		for i, step := range c["sequence"].([]any) {
			step := step.(map[string]any)
			rec := httptest.NewRecorder()
			router.ServeHTTP(rec, bodyLimitRequest(c, int(step["size"].(float64))))
			if want := int(step["status"].(float64)); rec.Code != want {
				t.Errorf("%v step %d: got %d, want %d", c["framing"], i, rec.Code, want)
			}
		}
	}
}

func TestPeerHostFormats(t *testing.T) {
	for given, want := range map[string]string{
		"10.0.0.1:4000":          "10.0.0.1",
		"[::1]:4000":             "::1",
		"[fe80::1%eth0]:4000":    "fe80::1",
		"[::ffff:10.0.0.1]:4000": "10.0.0.1",
		"10.0.0.1":               "10.0.0.1",
		"::1":                    "::1",
		"":                       "",
	} {
		if got := peerHost(given); got != want {
			t.Errorf("%q: got %q, want %q", given, got, want)
		}
	}
}
