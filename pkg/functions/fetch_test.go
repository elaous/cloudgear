package functions

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

func body(t *testing.T, res *http.Response) string {
	t.Helper()
	defer res.Body.Close()
	data, _ := io.ReadAll(res.Body)
	return string(data)
}

func listening(t *testing.T) (*Router, map[string]string) {
	t.Helper()
	t.Setenv("CLOUDGEAR_ENDPOINTS", "")
	t.Setenv("CLOUDGEAR_ENDPOINTS_FILE", "")
	t.Setenv("AWS_LAMBDA_FUNCTION_NAME", "")
	t.Chdir(t.TempDir())
	must(t, writeProjectMarker())
	r := newRouter(t)
	must(t, r.URL("GET", "/items/{id}", func(_ context.Context, req *Request) (any, error) { return req.Input, nil }, WithName("item")))
	must(t, r.URL("POST", "/items", func(_ context.Context, req *Request) (any, error) { return req.Input, nil }, WithName("create")))
	urls, err := r.Listen("127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = r.Close(context.Background()) })
	return r, urls
}

func writeProjectMarker() error {
	return writeFileErr("go.mod", "module x\n")
}

func TestListenFetchAndURLs(t *testing.T) {
	r, urls := listening(t)
	if !strings.HasPrefix(urls["item"], "http://localhost:") || !strings.HasSuffix(urls["item"], "/items/{id}") {
		t.Fatalf("%v", urls)
	}
	res, err := r.Fetch(context.Background(), "item", FetchOptions{Params: map[string]any{"id": "a b"}, Query: map[string]string{"q": "1"}})
	if err != nil {
		t.Fatal(err)
	}
	if got := body(t, res); got != `{"id":"a b","q":"1"}` {
		t.Fatal(got)
	}
	res, err = r.Fetch(context.Background(), "create", FetchOptions{Body: map[string]any{"n": 2}})
	if err != nil || body(t, res) != `{"n":2}` {
		t.Fatal(err)
	}
	res, err = r.FetchPath(context.Background(), "/items/9?x=1", FetchOptions{})
	if err != nil || body(t, res) != `{"id":"9","x":"1"}` {
		t.Fatal(err)
	}
}

func TestFetchErrors(t *testing.T) {
	r, _ := listening(t)
	ctx := context.Background()
	cases := []struct {
		name string
		run  func() error
		want string
	}{
		{"unknown route", func() error { _, err := r.Fetch(ctx, "nope", FetchOptions{}); return err }, `No route named "nope"; known routes: item, create`},
		{"missing param", func() error { _, err := r.Fetch(ctx, "item", FetchOptions{}); return err }, `needs the path parameter "id"`},
		{"extra param", func() error {
			_, err := r.Fetch(ctx, "item", FetchOptions{Params: map[string]any{"id": 1, "z": 2}})
			return err
		}, `has no path parameter "z"`},
		{"dot param", func() error {
			_, err := r.Fetch(ctx, "item", FetchOptions{Params: map[string]any{"id": ".."}})
			return err
		}, `cannot be ".."`},
		{"get body", func() error {
			_, err := r.Fetch(ctx, "item", FetchOptions{Params: map[string]any{"id": 1}, Body: "x"})
			return err
		}, "A GET request cannot have a body"},
		{"host in path", func() error { _, err := r.FetchPath(ctx, "https://evil.com/items", FetchOptions{}); return err }, "the router owns the host"},
		{"protocol-relative", func() error { _, err := r.FetchPath(ctx, "//evil.com/items", FetchOptions{}); return err }, "the router owns the host"},
		{"no route", func() error { _, err := r.FetchPath(ctx, "/zzz", FetchOptions{}); return err }, `No route matches "/zzz"`},
		{"method not allowed", func() error { _, err := r.FetchPath(ctx, "/items/1", FetchOptions{Method: "DELETE"}); return err }, "Method DELETE is not allowed"},
	}
	for _, c := range cases {
		if err := c.run(); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: %v, want %q", c.name, err, c.want)
		}
	}
}

func TestPickRouteAmbiguityNeedsAMethod(t *testing.T) {
	r, _ := listening(t)
	must(t, r.URL("DELETE", "/items", echo, WithName("remove")))
	if _, err := r.FetchPath(context.Background(), "/items", FetchOptions{}); err == nil || !strings.Contains(err.Error(), "pass Method") {
		t.Fatal(err)
	}
}

func TestURLFromEncodes(t *testing.T) {
	r, _ := listening(t)
	u, err := r.URLFrom("item", map[string]any{"id": "a/b c"})
	if err != nil || !strings.HasSuffix(u.String(), "/items/a%2Fb%20c") {
		t.Fatalf("%v %v", u, err)
	}
}

func TestURLsRemoteAndNotListening(t *testing.T) {
	t.Setenv("CLOUDGEAR_ENDPOINTS", "")
	t.Setenv("CLOUDGEAR_ENDPOINTS_FILE", "")
	t.Chdir(t.TempDir())
	must(t, writeProjectMarker())
	r := newRouter(t)
	must(t, r.URL("GET", "/a", echo, WithName("a")))
	if _, err := r.URLs(); err == nil || !strings.Contains(err.Error(), "call Listen first") {
		t.Fatal(err)
	}
	remote := newRouter(t, WithEndpoints(map[string]string{"GET /a": "https://f.example/"}))
	must(t, remote.URL("GET", "/a", echo, WithName("a")))
	urls, err := remote.URLs()
	if err != nil || urls["a"] != "https://f.example/a" {
		t.Fatalf("%v %v", urls, err)
	}
	if _, err := newRouter(t, WithMode(Remote)).URLs(); err == nil || !strings.Contains(err.Error(), "Remote mode needs deployed endpoints") {
		t.Fatal(err)
	}
}

func TestAPIDomainAndCDNKinds(t *testing.T) {
	endpoints := func() *Router {
		r := newRouter(t, WithMode(Remote), WithEndpoints(map[string]string{"GET /a": "https://f/"}))
		r.remote.endpoints.API = &EndpointsAPI{Domain: "api.example.com", URL: "https://d1.cloudfront.net"}
		must(t, r.URL("GET", "/a", echo, WithName("a")))
		return r
	}
	r := endpoints()
	resolve, _ := r.resolver()
	if got, _ := resolve(r.routes[0]); got.kind != kindCDN || got.base != "https://api.example.com" {
		t.Fatalf("%+v", got)
	}
	r = endpoints()
	r.certDomain = "cert.example.com"
	resolve, _ = r.resolver()
	if got, _ := resolve(r.routes[0]); got.kind != kindAPI || got.base != "https://cert.example.com" {
		t.Fatalf("%+v", got)
	}
}

func TestFetchPathToFunctionURLUsesInvokeProtocol(t *testing.T) {
	var got captured
	server := fakeFunction(t, 202, `{"done":true}`, &got)
	r := remoteRouter(t, map[string]string{"POST /items/{id}": server.URL})
	res, err := r.FetchPath(context.Background(), "/items/7?q=1", FetchOptions{Method: "POST", Body: `{"n":2}`, Header: http.Header{"Content-Type": {"application/json"}}})
	if err != nil {
		t.Fatal(err)
	}
	if res.StatusCode != 202 || body(t, res) != `{"done":true}` {
		t.Fatal(res.StatusCode)
	}
	input := got.body["input"].(map[string]any)
	if input["id"] != "7" || input["q"] != "1" || input["n"] != float64(2) {
		t.Fatalf("%v", got.body)
	}
}

func TestFetchViaCDNSetsPayloadDigest(t *testing.T) {
	var seen http.Header
	var path string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		seen, path = req.Header.Clone(), req.URL.RequestURI()
		_, _ = io.WriteString(w, "ok")
	}))
	t.Cleanup(server.Close)
	t.Setenv("CLOUDGEAR_ENDPOINTS", "")
	r := newRouter(t)
	must(t, r.URL("POST", "/items/{id}", echo, WithName("item")))
	res, err := r.FetchVia(context.Background(), server.URL+"/", "item", FetchOptions{Params: map[string]any{"id": 3}, Body: "abc"})
	if err != nil || body(t, res) != "ok" {
		t.Fatal(err)
	}
	if path != "/items/3" || seen.Get("X-Amz-Content-Sha256") != "ba7816bf8f01cfea414140de5dae2223b00361a396177a9cb410ff61f20015ad" {
		t.Fatalf("%s %v", path, seen)
	}
	res, err = r.FetchVia(context.Background(), server.URL, "/items/4?z=1", FetchOptions{Method: "POST"})
	if err != nil || path != "/items/4?z=1" || seen.Get("X-Amz-Content-Sha256") == "" {
		t.Fatalf("%v %s", err, path)
	}
	_ = url.Values{}
}

func TestFetchPathNormalizesEncodedDotSegmentsAndEmptyPaths(t *testing.T) {
	r, _ := listening(t)
	must(t, r.URL("GET", "/", echo, WithName("root")))
	res, err := r.FetchPath(context.Background(), "/items/%2e%2e/items/5", FetchOptions{})
	if err != nil || body(t, res) != `{"id":"5"}` {
		t.Fatalf("%v", err)
	}
	if res, err := r.FetchPath(context.Background(), "?a=1", FetchOptions{}); err != nil || body(t, res) != `{"a":"1"}` {
		t.Fatalf("%v", err)
	}
}

func TestListenTwiceFails(t *testing.T) {
	r, _ := listening(t)
	if _, err := r.Listen("127.0.0.1:0"); err == nil || !strings.Contains(err.Error(), "already listening") {
		t.Fatal(err)
	}
}

func TestQueryAcceptsAnyValues(t *testing.T) {
	r, _ := listening(t)
	res, err := r.Fetch(context.Background(), "item", FetchOptions{Params: map[string]any{"id": 1}, Query: map[string]any{"n": 5, "ok": true}})
	if err != nil || body(t, res) != `{"id":"1","n":"5","ok":"true"}` {
		t.Fatalf("%v", err)
	}
}
