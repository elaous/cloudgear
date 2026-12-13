package functions

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
)

func newRouter(t *testing.T, options ...RouterOption) *Router {
	t.Helper()
	r, err := New("aws", options...)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func echo(_ context.Context, req *Request) (any, error) { return req.Input, nil }

func do(r *Router, method, target, body, contentType string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, target, strings.NewReader(body))
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	return rec
}

func TestNewRejectsUnknownProvider(t *testing.T) {
	if _, err := New("ibm"); err == nil || !strings.Contains(err.Error(), `Provider must be "aws", "gcp" or "azure"`) {
		t.Fatalf("got %v", err)
	}
}

func TestInputPrecedence(t *testing.T) {
	r := newRouter(t)
	must(t, r.URL("post", "/items/{id}", echo))
	rec := do(r, "POST", "/items/7?id=q&n=1&n=2&only=x", `{"id":"b","only":"b","body":1}`, "application/json")
	want := `{"body":1,"id":"7","n":["1","2"],"only":"x"}`
	if rec.Code != 200 || rec.Body.String() != want {
		t.Fatalf("%d %s", rec.Code, rec.Body.String())
	}
	if rec.Header().Get("content-type") != "application/json" {
		t.Fatalf("content-type %q", rec.Header().Get("content-type"))
	}
}

func TestBodyKinds(t *testing.T) {
	r := newRouter(t)
	must(t, r.URL("POST", "/x", echo))
	if got := do(r, "POST", "/x", "a=1&b=2", "application/x-www-form-urlencoded").Body.String(); got != `{"a":"1","b":"2"}` {
		t.Fatal(got)
	}
	if got := do(r, "POST", "/x", "hello", "text/plain").Body.String(); got != `{"body":"hello"}` {
		t.Fatal(got)
	}
	if got := do(r, "POST", "/x", `[1,2]`, "application/json").Body.String(); got != `{"body":[1,2]}` {
		t.Fatal(got)
	}
	rec := do(r, "POST", "/x", "{", "application/json")
	if rec.Code != 400 || rec.Body.String() != `{"error":"Malformed request body"}` {
		t.Fatalf("%d %s", rec.Code, rec.Body.String())
	}
}

func TestPathMatching(t *testing.T) {
	r := newRouter(t)
	must(t, r.URL("GET", "/a/{name}", func(_ context.Context, req *Request) (any, error) { return req.Params["name"], nil }))
	if got := do(r, "GET", "/a/x%20y/", "", "").Body.String(); got != `"x y"` {
		t.Fatal(got)
	}
	if rec := do(r, "GET", "/a/x/y", "", ""); rec.Code != 404 {
		t.Fatal(rec.Code)
	}
}

func TestNotFoundAndMethodNotAllowed(t *testing.T) {
	r := newRouter(t)
	must(t, r.URL("GET", "/only", echo))
	if rec := do(r, "GET", "/nope", "", ""); rec.Code != 404 || rec.Body.String() != `{"error":"Not found"}` {
		t.Fatalf("%d %s", rec.Code, rec.Body.String())
	}
	if rec := do(r, "DELETE", "/only", "", ""); rec.Code != 405 {
		t.Fatal(rec.Code)
	}
}

func TestAnyMethodYieldsToSpecificRoute(t *testing.T) {
	r := newRouter(t)
	must(t, r.URL("*", "/p", func(context.Context, *Request) (any, error) { return "any", nil }))
	must(t, r.URL("GET", "/p", func(context.Context, *Request) (any, error) { return "get", nil }))
	if got := do(r, "GET", "/p", "", "").Body.String(); got != `"get"` {
		t.Fatal(got)
	}
	if got := do(r, "PUT", "/p", "", "").Body.String(); got != `"any"` {
		t.Fatal(got)
	}
}

func TestRegistrationErrors(t *testing.T) {
	r := newRouter(t)
	must(t, r.URL("GET", "/a", echo))
	cases := []struct {
		method, path, name, want string
	}{
		{"GET", "/a", "", `Route "GET /a" is already registered`},
		{"TRACE", "/b", "", `Unsupported HTTP method "TRACE"`},
		{"GET", "b", "", `Route path "b" must start with "/"`},
		{"GET", "/c", "/c", `must not start with "/"`},
		{"GET", "/d", "https://x", `look like a URL`},
		{"POST", "/a", "GET /a", `Route name "GET /a" is already used`},
	}
	for _, c := range cases {
		var options []RouteOption
		if c.name != "" {
			options = append(options, WithName(c.name))
		}
		if err := r.URL(c.method, c.path, echo, options...); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s %s: got %v, want %q", c.method, c.path, err, c.want)
		}
	}
}

func TestResponsesAndErrors(t *testing.T) {
	r := newRouter(t)
	must(t, r.URL("GET", "/created", func(context.Context, *Request) (any, error) {
		return Respond(map[string]int{"n": 1}, WithStatus(201), WithHeader("X-Id", "9")), nil
	}))
	must(t, r.URL("GET", "/empty", func(context.Context, *Request) (any, error) { return Respond("ignored", WithStatus(204)), nil }))
	must(t, r.URL("GET", "/nil", func(context.Context, *Request) (any, error) { return nil, nil }))
	must(t, r.URL("GET", "/teapot", func(context.Context, *Request) (any, error) { return nil, Fail(418, "short and stout") }))
	must(t, r.URL("GET", "/boom", func(context.Context, *Request) (any, error) { return nil, errors.New("secret detail") }))
	must(t, r.URL("GET", "/panic", func(context.Context, *Request) (any, error) { panic("x") }))

	rec := do(r, "GET", "/created", "", "")
	if rec.Code != 201 || rec.Header().Get("x-id") != "9" || rec.Body.String() != `{"n":1}` {
		t.Fatalf("%d %v %s", rec.Code, rec.Header(), rec.Body.String())
	}
	if rec := do(r, "GET", "/empty", "", ""); rec.Code != 204 || rec.Body.Len() != 0 || rec.Header().Get("content-type") != "" {
		t.Fatalf("%d %q", rec.Code, rec.Body.String())
	}
	if rec := do(r, "GET", "/nil", "", ""); rec.Code != 200 || rec.Body.Len() != 0 {
		t.Fatalf("%d %q", rec.Code, rec.Body.String())
	}
	if rec := do(r, "GET", "/teapot", "", ""); rec.Code != 418 || rec.Body.String() != `{"error":"short and stout"}` {
		t.Fatalf("%d %s", rec.Code, rec.Body.String())
	}
	for _, path := range []string{"/boom", "/panic"} {
		if rec := do(r, "GET", path, "", ""); rec.Code != 500 || rec.Body.String() != `{"error":"Internal Server Error"}` {
			t.Fatalf("%s %d %s", path, rec.Code, rec.Body.String())
		}
	}
}

func TestAuthenticator(t *testing.T) {
	token := func(r *http.Request) (*Principal, error) {
		switch r.Header.Get("Authorization") {
		case "ok":
			return &Principal{Subject: "u1"}, nil
		case "down":
			return nil, errors.New("jwks unreachable")
		}
		return nil, nil
	}
	r := newRouter(t, WithAuthenticator(token))
	who := func(_ context.Context, req *Request) (any, error) { return req.Auth, nil }
	must(t, r.URL("GET", "/me", who))
	must(t, r.URL("GET", "/open", func(context.Context, *Request) (any, error) { return "hi", nil }, Public()))

	call := func(path, auth string) *httptest.ResponseRecorder {
		req := httptest.NewRequest("GET", path, nil)
		if auth != "" {
			req.Header.Set("Authorization", auth)
		}
		rec := httptest.NewRecorder()
		r.ServeHTTP(rec, req)
		return rec
	}
	if rec := call("/me", ""); rec.Code != 401 || rec.Header().Get("www-authenticate") != "Bearer" {
		t.Fatalf("%d %v", rec.Code, rec.Header())
	}
	if rec := call("/me", "down"); rec.Code != 503 || rec.Body.String() != `{"error":"Authentication unavailable"}` {
		t.Fatalf("%d %s", rec.Code, rec.Body.String())
	}
	if rec := call("/me", "ok"); rec.Code != 200 || !strings.Contains(rec.Body.String(), `"Subject":"u1"`) {
		t.Fatalf("%d %s", rec.Code, rec.Body.String())
	}
	if rec := call("/open", ""); rec.Code != 200 {
		t.Fatal(rec.Code)
	}
}

func TestWithRequestExposesRawBody(t *testing.T) {
	r := newRouter(t)
	must(t, r.URL("POST", "/raw", func(_ context.Context, req *Request) (any, error) {
		return map[string]any{"body": string(req.Body), "method": req.HTTP.Method}, nil
	}, WithRequest()))
	rec := do(r, "POST", "/raw", "a=1", "application/x-www-form-urlencoded")
	if rec.Body.String() != `{"body":"a=1","method":"POST"}` {
		t.Fatal(rec.Body.String())
	}
}

func TestRoutesListsNames(t *testing.T) {
	r := newRouter(t)
	must(t, r.URL("GET", "/a", echo))
	must(t, r.URL("GET", "/b", echo, WithName("bee")))
	if got := strings.Join(r.Routes(), ","); got != "GET /a,bee" {
		t.Fatal(got)
	}
}

func TestLenientParsingAndEdgeCases(t *testing.T) {
	r := newRouter(t)
	must(t, r.URL("POST", "/x", echo))
	must(t, r.URL("GET", "/s/{v}", echo))
	must(t, r.URL("GET", "/bad", func(context.Context, *Request) (any, error) { return Respond("x", WithStatus(42)), nil }))
	must(t, r.URL("GET", "/fail0", func(context.Context, *Request) (any, error) { return nil, Fail(0, "x") }))
	if got := do(r, "POST", "/x?a=1;b=2&c=%zz", "d=1&d=2&e=%zz", "application/x-www-form-urlencoded").Body.String(); got != `{"a":"1;b=2","c":"%zz","d":"2","e":"%zz"}` {
		t.Fatal(got)
	}
	if got := do(r, "POST", "/x", "null", "application/json").Body.String(); got != `{"body":null}` {
		t.Fatal(got)
	}
	if rec := do(r, "GET", "/s/%FF", "", ""); rec.Code != 400 {
		t.Fatal(rec.Code)
	}
	for _, path := range []string{"/bad", "/fail0"} {
		if rec := do(r, "GET", path, "", ""); rec.Code != 500 {
			t.Fatalf("%s %d", path, rec.Code)
		}
	}
}

func writeFileErr(path, content string) error { return os.WriteFile(path, []byte(content), 0o644) }

func TestOversizedBodyAnswers413(t *testing.T) {
	r := newRouter(t)
	must(t, r.URL("POST", "/n", echo))
	if rec := do(r, "POST", "/n", strings.Repeat("x", MaxBodyBytes+1), "text/plain"); rec.Code != 413 {
		t.Fatal(rec.Code)
	}
	if rec := do(r, "POST", "/n", strings.Repeat("x", MaxBodyBytes), "text/plain"); rec.Code != 200 {
		t.Fatal(rec.Code)
	}
}

func TestOversizedBodyAnswers413BeforeAuthentication(t *testing.T) {
	r := newRouter(t, WithAuthenticator(func(*http.Request) (*Principal, error) { return nil, nil }))
	must(t, r.URL("POST", "/n", echo))
	if rec := do(r, "POST", "/n", strings.Repeat("x", MaxBodyBytes+1), "text/plain"); rec.Code != 413 || rec.Body.String() != `{"error":"Payload too large"}` {
		t.Fatal(rec.Code, rec.Body.String())
	}
}

type failingBody struct{}

func (failingBody) Read([]byte) (int, error) { return 0, errors.New("reset") }
func (failingBody) Close() error             { return nil }

func TestChunkedBodyReadFailureAnswers400(t *testing.T) {
	router := newRouter(t)
	must(t, router.URL("POST", "/n", func(context.Context, *Request) (any, error) { return map[string]any{"ok": true}, nil }))
	req := httptest.NewRequest("POST", "/n", nil)
	req.Body, req.ContentLength = failingBody{}, -1
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != 400 {
		t.Fatal(rec.Code)
	}
}
