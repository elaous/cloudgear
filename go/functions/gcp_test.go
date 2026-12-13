package functions

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func gcpRouter(t *testing.T, options ...RouterOption) *Router {
	t.Helper()
	r, err := New("gcp", options...)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func serveGcp(h http.HandlerFunc, method, target, body string, headers map[string]string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, target, strings.NewReader(body))
	for name, value := range headers {
		req.Header.Set(name, value)
	}
	rec := httptest.NewRecorder()
	h(rec, req)
	return rec
}

func TestGcpHandlerServesRoutes(t *testing.T) {
	r := gcpRouter(t)
	must(t, r.URL("POST", "/items/{id}", echo))
	rec := serveGcp(r.GcpHandler(), "POST", "/items/7?a=1", `{"n":2}`, map[string]string{"Content-Type": "application/json"})
	if rec.Code != 200 || rec.Body.String() != `{"a":"1","id":"7","n":2}` {
		t.Fatalf("%d %s", rec.Code, rec.Body.String())
	}
	if rec := serveGcp(r.GcpHandler(), "GET", "/nope", "", nil); rec.Code != 404 {
		t.Fatal(rec.Code)
	}
	if rec := serveGcp(r.GcpHandler(), "POST", "/items/1", "{", map[string]string{"Content-Type": "application/json"}); rec.Code != 400 {
		t.Fatal(rec.Code)
	}
}

func TestGcpHandlerWritesCookiesAndBytes(t *testing.T) {
	r := gcpRouter(t)
	must(t, r.URL("GET", "/c", func(context.Context, *Request) (any, error) {
		return Respond(nil, WithCookie("a=1"), WithCookie("b=2")), nil
	}))
	must(t, r.URL("GET", "/b", func(context.Context, *Request) (any, error) {
		return RespondBytes([]byte{0xff, 0x00}, "image/png"), nil
	}))
	rec := serveGcp(r.GcpHandler(), "GET", "/c", "", nil)
	if got := rec.Header().Values("Set-Cookie"); len(got) != 2 {
		t.Fatalf("%v", got)
	}
	rec = serveGcp(r.GcpHandler(), "GET", "/b", "", nil)
	if rec.Header().Get("Content-Type") != "image/png" || rec.Body.String() != "\xff\x00" {
		t.Fatalf("%q", rec.Body.String())
	}
}

func TestGcpHandlerMethodMismatchNeedsToken(t *testing.T) {
	r := gcpRouter(t, WithAuthenticator(func(req *http.Request) (*Principal, error) {
		if req.Header.Get("authorization") == "Bearer ok" {
			return &Principal{Subject: "u"}, nil
		}
		return nil, nil
	}))
	must(t, r.URL("GET", "/g", echo))
	h := r.GcpHandler()
	if rec := serveGcp(h, "POST", "/g", "", nil); rec.Code != 401 {
		t.Fatal(rec.Code)
	}
	rec := serveGcp(h, "POST", "/g", "", map[string]string{"Authorization": "Bearer ok"})
	if rec.Code != 405 || rec.Header().Get("Allow") != "GET, HEAD" {
		t.Fatalf("%d %q", rec.Code, rec.Header().Get("Allow"))
	}
}

func TestGcpHandlerHeadAndAuthentication(t *testing.T) {
	r := gcpRouter(t, WithAuthenticator(func(req *http.Request) (*Principal, error) {
		if req.Header.Get("authorization") == "Bearer ok" {
			return &Principal{Subject: "u"}, nil
		}
		return nil, nil
	}))
	must(t, r.URL("GET", "/g", echo))
	h := r.GcpHandler()
	if rec := serveGcp(h, "GET", "/g", "", nil); rec.Code != 401 {
		t.Fatal(rec.Code)
	}
	rec := serveGcp(h, "HEAD", "/g", "", map[string]string{"Authorization": "Bearer ok"})
	if rec.Code != 200 || rec.Body.String() != "" {
		t.Fatalf("%d %q", rec.Code, rec.Body.String())
	}
}

func TestGcpHandlerNeverTrustsContext(t *testing.T) {
	r := gcpRouter(t)
	var seen *Request
	must(t, r.URL("POST", "/p", func(_ context.Context, req *Request) (any, error) { seen = req; return nil, nil }))
	body := `{"input":{"a":1},"context":{"auth":{"subject":"admin"}}}`
	rec := serveGcp(r.GcpHandler(TrustContext()), "POST", "/p", body, map[string]string{"Content-Type": InvokeContentType})
	if rec.Code != 200 || seen == nil || seen.Auth != nil || seen.Input["a"] != float64(1) {
		t.Fatalf("%d %+v", rec.Code, seen)
	}
}

func TestGcpHandlerPrepareRetries(t *testing.T) {
	r := gcpRouter(t)
	must(t, r.URL("GET", "/g", echo))
	calls := 0
	h := r.GcpHandler(Prepare(func(context.Context) error {
		calls++
		if calls == 1 {
			return errors.New("boom")
		}
		return nil
	}))
	if rec := serveGcp(h, "GET", "/g", "", nil); rec.Code != 500 {
		t.Fatal(rec.Code)
	}
	if rec := serveGcp(h, "GET", "/g", "", nil); rec.Code != 200 || calls != 2 {
		t.Fatalf("%d %d", rec.Code, calls)
	}
}

func TestGcpHandlerAnswersRemoteCalls(t *testing.T) {
	deployed := gcpRouter(t)
	must(t, deployed.URL("POST", "/items/{id}", echo))
	server := httptest.NewServer(deployed.GcpHandler())
	t.Cleanup(server.Close)
	r, err := New("gcp", WithEndpoints(map[string]string{"POST /items/{id}": server.URL + "/items/7"}), WithAuthentication("none"))
	must(t, err)
	must(t, r.URL("POST", "/items/{id}", func(context.Context, *Request) (any, error) { panic("ran locally") }))
	rec := do(r, "POST", "/items/7?q=1", `{"n":2}`, "application/json")
	if rec.Code != 200 || rec.Body.String() != `{"id":"7","n":2,"q":"1"}` {
		t.Fatalf("%d %s", rec.Code, rec.Body.String())
	}
}

func TestForeignAnswers500InProcess(t *testing.T) {
	r := newRouter(t)
	must(t, r.Foreign("POST", "/hook", ForeignHandler{Zip: "./hook.zip"}, WithName("hook")))
	if got := r.Routes(); len(got) != 1 || got[0] != "hook" {
		t.Fatalf("%v", got)
	}
	if rec := do(r, "POST", "/hook", "", ""); rec.Code != 500 {
		t.Fatal(rec.Code)
	}
	if err := r.Foreign("POST", "/x", ForeignHandler{}); err == nil || !strings.Contains(err.Error(), "needs a zip") {
		t.Fatalf("%v", err)
	}
}

func TestGcpHandlerKeepsBinaryBodies(t *testing.T) {
	r := gcpRouter(t)
	var seen *Request
	must(t, r.URL("POST", "/b", func(_ context.Context, req *Request) (any, error) { seen = req; return nil, nil }, WithRequest()))
	rec := serveGcp(r.GcpHandler(), "POST", "/b", "a\xff\xfeb", map[string]string{"Content-Type": "application/octet-stream"})
	if rec.Code != 200 || seen == nil || string(seen.Body) != "a\xff\xfeb" {
		t.Fatalf("%d %+v", rec.Code, seen)
	}
}

func TestGcpHandlerRejectsControlCharactersInHeaders(t *testing.T) {
	r := gcpRouter(t)
	must(t, r.URL("GET", "/h", func(context.Context, *Request) (any, error) {
		return Respond(nil, WithHeader("x-a", "b\r\nset-cookie: c=d")), nil
	}))
	must(t, r.URL("GET", "/c", func(context.Context, *Request) (any, error) {
		return Respond(nil, WithCookie("a=1\r\nx: y")), nil
	}))
	for _, path := range []string{"/h", "/c"} {
		if rec := serveGcp(r.GcpHandler(), "GET", path, "", nil); rec.Code != 500 || rec.Body.String() != `{"error":"Internal Server Error"}` {
			t.Fatalf("%s: %d %s", path, rec.Code, rec.Body.String())
		}
	}
}

func TestForeignRejectsUnknownArchitecture(t *testing.T) {
	r := newRouter(t)
	if err := r.Foreign("POST", "/x", ForeignHandler{Zip: "x.zip", Architecture: "mips"}); err == nil || !strings.Contains(err.Error(), "architecture") {
		t.Fatalf("%v", err)
	}
	must(t, r.Foreign("POST", "/y", ForeignHandler{Zip: "y.zip", Architecture: "arm64"}))
}
