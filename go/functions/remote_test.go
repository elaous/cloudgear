package functions

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/credentials"
)

type captured struct {
	header http.Header
	body   map[string]any
}

func fakeFunction(t *testing.T, status int, reply string, got *captured) *httptest.Server {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		data, _ := io.ReadAll(r.Body)
		got.header = r.Header.Clone()
		_ = json.Unmarshal(data, &got.body)
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		_, _ = io.WriteString(w, reply)
	}))
	t.Cleanup(server.Close)
	return server
}

var staticCredentials = credentials.NewStaticCredentialsProvider("AKIAEXAMPLE", "secret", "")

func remoteRouter(t *testing.T, endpoints map[string]string, options ...RouterOption) *Router {
	t.Helper()
	all := append([]RouterOption{WithEndpoints(endpoints), WithCredentials(staticCredentials), WithRegion("eu-west-1")}, options...)
	r := newRouter(t, all...)
	must(t, r.URL("POST", "/items/{id}", func(context.Context, *Request) (any, error) { panic("ran locally") }))
	return r
}

func TestRemoteCallSignsAndForwardsInput(t *testing.T) {
	var got captured
	server := fakeFunction(t, 201, `{"ok":true}`, &got)
	r := remoteRouter(t, map[string]string{"POST /items/{id}": server.URL})
	rec := do(r, "POST", "/items/7?q=1", `{"n":2}`, "application/json")
	if rec.Code != 201 || rec.Body.String() != `{"ok":true}` {
		t.Fatalf("%d %v %s", rec.Code, rec.Header(), rec.Body.String())
	}
	if got.header.Get("Content-Type") != InvokeContentType || got.header.Get(RouteHeader) != "POST /items/{id}" {
		t.Fatalf("%v", got.header)
	}
	if !strings.HasPrefix(got.header.Get("Authorization"), "AWS4-HMAC-SHA256 Credential=AKIAEXAMPLE/") || !strings.Contains(got.header.Get("Authorization"), "/eu-west-1/lambda/aws4_request") {
		t.Fatalf("not signed: %q", got.header.Get("Authorization"))
	}
	input := got.body["input"].(map[string]any)
	if input["id"] != "7" || input["q"] != "1" || input["n"] != float64(2) {
		t.Fatalf("%v", got.body)
	}
	if _, has := got.body["request"]; has {
		t.Fatal("request sent without WithRequest")
	}
}

func TestRemoteCallWithoutSigning(t *testing.T) {
	var got captured
	server := fakeFunction(t, 200, `1`, &got)
	r := remoteRouter(t, map[string]string{"POST /items/{id}": server.URL}, WithAuthentication("none"))
	do(r, "POST", "/items/7", "", "")
	if got.header.Get("Authorization") != "" {
		t.Fatal("signed")
	}
}

func TestRemoteCallForwardsPrincipalTokenAndOriginalRequest(t *testing.T) {
	var got captured
	server := fakeFunction(t, 200, `1`, &got)
	auth := func(*http.Request) (*Principal, error) {
		return &Principal{Subject: "u1", Claims: map[string]any{"r": "x"}}, nil
	}
	r := newRouter(t, WithEndpoints(map[string]string{"POST /hook": server.URL}), WithCredentials(staticCredentials), WithRegion("eu-west-1"),
		WithAuthenticator(auth), WithTokenHeader("X-Token"))
	must(t, r.URL("POST", "/hook", echo, WithRequest()))
	req := httptest.NewRequest("POST", "/hook?x=1", strings.NewReader("raw"))
	req.Header.Set("X-Token", "tok")
	req.Header.Set("X-Sig", "abc")
	r.ServeHTTP(httptest.NewRecorder(), req)
	if got.header.Get("X-Token") != "tok" {
		t.Fatalf("%v", got.header)
	}
	context := got.body["context"].(map[string]any)["auth"].(map[string]any)
	if context["subject"] != "u1" {
		t.Fatalf("%v", got.body)
	}
	original := got.body["request"].(map[string]any)
	headers := original["headers"].(map[string]any)
	if original["method"] != "POST" || !strings.HasSuffix(original["url"].(string), "/hook?x=1") || headers["x-sig"] != "abc" {
		t.Fatalf("%v", original)
	}
	if body, _ := base64.StdEncoding.DecodeString(original["body"].(string)); string(body) != "raw" {
		t.Fatalf("%v", original)
	}
}

func TestRemoteFailures(t *testing.T) {
	dead := httptest.NewServer(http.NotFoundHandler())
	dead.Close()
	r := remoteRouter(t, map[string]string{"POST /items/{id}": dead.URL})
	if rec := do(r, "POST", "/items/1", "", ""); rec.Code != 502 || rec.Body.String() != `{"error":"Function unreachable"}` {
		t.Fatalf("%d %s", rec.Code, rec.Body.String())
	}
	r = remoteRouter(t, map[string]string{"GET /other": "http://x"})
	if rec := do(r, "POST", "/items/1", "", ""); rec.Code != 502 || !strings.Contains(rec.Body.String(), `No deployed endpoint for \"POST /items/{id}\"`) {
		t.Fatalf("%d %s", rec.Code, rec.Body.String())
	}
}

func TestRemoteSigningNeedsRegion(t *testing.T) {
	t.Setenv("AWS_REGION", "")
	t.Setenv("AWS_DEFAULT_REGION", "")
	var got captured
	server := fakeFunction(t, 200, `1`, &got)
	r := newRouter(t, WithEndpoints(map[string]string{"POST /x": server.URL}), WithCredentials(aws.CredentialsProviderFunc(staticCredentials.Retrieve)))
	must(t, r.URL("POST", "/x", echo))
	if rec := do(r, "POST", "/x", "", ""); rec.Code != 502 {
		t.Fatal(rec.Code)
	}
}

func TestModeFollowsEndpoints(t *testing.T) {
	t.Setenv("CLOUDGEAR_ENDPOINTS", "")
	t.Setenv("CLOUDGEAR_ENDPOINTS_FILE", "")
	t.Chdir(t.TempDir())
	local := newRouter(t)
	if mode, err := local.Mode(); mode != Local || err != nil {
		t.Fatal(mode, err)
	}
	t.Setenv("CLOUDGEAR_ENDPOINTS", `{"GET /a":"http://x"}`)
	remote := newRouter(t)
	if mode, _ := remote.Mode(); mode != Remote {
		t.Fatal(mode)
	}
	forced := newRouter(t, WithMode(Local))
	if mode, _ := forced.Mode(); mode != Local {
		t.Fatal(mode)
	}
}

func TestRemoteRelaysEachSetCookieAndOmitsGetBody(t *testing.T) {
	var got captured
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		data, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(data, &got.body)
		w.Header().Add("Set-Cookie", "a=1; Path=/")
		w.Header().Add("Set-Cookie", "b=2; Path=/")
		_, _ = io.WriteString(w, "ok")
	}))
	t.Cleanup(server.Close)
	r := newRouter(t, WithEndpoints(map[string]string{"GET /c": server.URL}), WithAuthentication("none"))
	must(t, r.URL("GET", "/c", echo, WithRequest()))
	req := httptest.NewRequest("GET", "/c", strings.NewReader("ignored"))
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	if cookies := rec.Header().Values("Set-Cookie"); len(cookies) != 2 || cookies[1] != "b=2; Path=/" {
		t.Fatalf("%v", cookies)
	}
	if _, has := got.body["request"].(map[string]any)["body"]; has {
		t.Fatal("GET body forwarded")
	}
}

func TestResponseCookiesReachHTTPAndLambda(t *testing.T) {
	r := newRouter(t)
	must(t, r.URL("GET", "/c", func(context.Context, *Request) (any, error) {
		return Respond("x", WithCookie("a=1"), WithCookie("b=2")), nil
	}))
	if cookies := do(r, "GET", "/c", "", "").Header().Values("Set-Cookie"); len(cookies) != 2 {
		t.Fatalf("%v", cookies)
	}
	if res := invokeEvent(t, r, httpEvent("GET", "/c", "", "", nil)); len(res.Cookies) != 2 {
		t.Fatalf("%+v", res)
	}
}

func TestTimeoutOptionIsValidatedAndIgnoredWithCustomClient(t *testing.T) {
	for _, bad := range []time.Duration{0, -time.Second} {
		if _, err := New("aws", WithTimeout(bad)); err == nil || !strings.Contains(err.Error(), "positive") {
			t.Fatalf("%v: %v", bad, err)
		}
	}
	if got := newRouter(t).httpClient().Timeout; got != 0 {
		t.Fatalf("no whole-request timeout expected, got %v", got)
	}
	custom := &http.Client{}
	if newRouter(t, WithTimeout(time.Second), WithHTTPClient(custom)).httpClient() != custom {
		t.Fatal("WithHTTPClient must win")
	}
}

func TestTimeoutBoundsHeadersNotBody(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/slow-headers" {
			time.Sleep(300 * time.Millisecond)
		}
		w.Header().Set("Content-Type", "text/plain")
		w.WriteHeader(http.StatusOK)
		w.(http.Flusher).Flush()
		time.Sleep(150 * time.Millisecond)
		_, _ = w.Write([]byte("late"))
	}))
	defer server.Close()
	rt := newRouter(t, WithTimeout(60*time.Millisecond))
	req, _ := http.NewRequest(http.MethodGet, server.URL+"/slow-headers", nil)
	if _, err := rt.do(req, 0); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("headers should time out: %v", err)
	}
	req, _ = http.NewRequest(http.MethodGet, server.URL+"/slow-body", nil)
	res, err := rt.do(req, 0)
	if err != nil {
		t.Fatal(err)
	}
	body, err := io.ReadAll(res.Body)
	_ = res.Body.Close()
	if err != nil || string(body) != "late" {
		t.Fatalf("%q %v", body, err)
	}
	req, _ = http.NewRequest(http.MethodGet, server.URL+"/slow-headers", nil)
	if _, err := rt.do(req, 10*time.Millisecond); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("per-call override: %v", err)
	}
	if _, err := rt.Fetch(context.Background(), "x", FetchOptions{Timeout: -1}); err == nil || !strings.Contains(err.Error(), "negative") {
		t.Fatal(err)
	}
}
