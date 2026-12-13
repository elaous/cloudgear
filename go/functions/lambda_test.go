package functions

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
)

func invokeEvent(t *testing.T, r *Router, event map[string]any, options ...LambdaOption) *LambdaResponse {
	t.Helper()
	raw, _ := json.Marshal(event)
	res, err := r.LambdaHandler(options...)(context.Background(), raw)
	if err != nil {
		t.Fatal(err)
	}
	return res
}

func httpEvent(method, path, query, body string, headers map[string]string) map[string]any {
	e := map[string]any{
		"rawPath":        path,
		"rawQueryString": query,
		"requestContext": map[string]any{"http": map[string]any{"method": method}},
	}
	if body != "" {
		e["body"] = body
	}
	if headers != nil {
		e["headers"] = headers
	}
	return e
}

func TestLambdaHTTPEvent(t *testing.T) {
	r := newRouter(t)
	must(t, r.URL("POST", "/items/{id}", echo))
	res := invokeEvent(t, r, httpEvent("post", "/items/7", "a=1", `{"id":"b","n":2}`, map[string]string{"Content-Type": "application/json"}))
	if res.StatusCode != 200 || res.Body != `{"a":"1","id":"7","n":2}` || res.Headers["content-type"] != "application/json" {
		t.Fatalf("%+v", res)
	}
	encoded := httpEvent("POST", "/items/7", "", base64.StdEncoding.EncodeToString([]byte("x=1")), map[string]string{"content-type": "application/x-www-form-urlencoded"})
	encoded["isBase64Encoded"] = true
	if res := invokeEvent(t, r, encoded); res.Body != `{"id":"7","x":"1"}` {
		t.Fatal(res.Body)
	}
	if res := invokeEvent(t, r, httpEvent("GET", "/nope", "", "", nil)); res.StatusCode != 404 {
		t.Fatal(res.StatusCode)
	}
	if res := invokeEvent(t, r, httpEvent("POST", "/items/1", "", "{", map[string]string{"content-type": "application/json"})); res.StatusCode != 400 {
		t.Fatal(res.StatusCode)
	}
}

func TestLambdaRejectsOtherEvents(t *testing.T) {
	r := newRouter(t)
	if _, err := r.LambdaHandler()(context.Background(), json.RawMessage(`{"source":"aws.events"}`)); err == nil {
		t.Fatal("accepted")
	}
}

func TestLambdaHeadFallsBackToGetWithoutBody(t *testing.T) {
	r := newRouter(t)
	must(t, r.URL("GET", "/g", echo))
	res := invokeEvent(t, r, httpEvent("HEAD", "/g", "", "", nil))
	if res.StatusCode != 200 || res.Body != "" || res.Headers["content-type"] != "application/json" {
		t.Fatalf("%+v", res)
	}
}

func TestLambdaAuthenticatesBeforeHandlerAndSkipsPublic(t *testing.T) {
	r := newRouter(t, WithAuthenticator(func(req *http.Request) (*Principal, error) {
		switch req.Header.Get("Authorization") {
		case "ok":
			return &Principal{Subject: "u1"}, nil
		case "down":
			return nil, http.ErrAbortHandler
		}
		return nil, nil
	}))
	who := func(_ context.Context, req *Request) (any, error) { return req.Auth, nil }
	must(t, r.URL("GET", "/me", who))
	must(t, r.URL("GET", "/open", who, Public()))
	if res := invokeEvent(t, r, httpEvent("GET", "/me", "", "", nil)); res.StatusCode != 401 || res.Headers["www-authenticate"] != "Bearer" {
		t.Fatalf("%+v", res)
	}
	if res := invokeEvent(t, r, httpEvent("GET", "/me", "", "", map[string]string{"Authorization": "down"})); res.StatusCode != 503 {
		t.Fatalf("%+v", res)
	}
	if res := invokeEvent(t, r, httpEvent("GET", "/me", "", "", map[string]string{"Authorization": "ok"})); !strings.Contains(res.Body, `"Subject":"u1"`) {
		t.Fatalf("%+v", res)
	}
	if res := invokeEvent(t, r, httpEvent("GET", "/open", "", "", nil)); res.StatusCode != 200 {
		t.Fatalf("%+v", res)
	}
}

func invokePayloadEvent(path string, payload any) map[string]any {
	body, _ := json.Marshal(payload)
	return httpEvent("POST", path, "", string(body), map[string]string{"content-type": InvokeContentType})
}

func TestLambdaInvokeProtocol(t *testing.T) {
	r := newRouter(t)
	must(t, r.URL("POST", "/items/{id}", func(_ context.Context, req *Request) (any, error) {
		return map[string]any{"input": req.Input, "auth": req.Auth, "id": req.Params["id"]}, nil
	}))
	payload := map[string]any{
		"input":   map[string]any{"a": 1},
		"context": map[string]any{"auth": map[string]any{"subject": "u9", "claims": map[string]any{"r": "x"}}},
	}
	untrusted := invokeEvent(t, r, invokePayloadEvent("/items/5", payload))
	if strings.Contains(untrusted.Body, "u9") {
		t.Fatalf("context trusted without TrustContext: %s", untrusted.Body)
	}
	trusted := invokeEvent(t, r, invokePayloadEvent("/items/5", payload), TrustContext())
	if !strings.Contains(trusted.Body, `"Subject":"u9"`) || !strings.Contains(trusted.Body, `"input":{"a":1}`) {
		t.Fatal(trusted.Body)
	}
	if res := invokeEvent(t, r, invokePayloadEvent("/items/5", map[string]any{"context": map[string]any{}})); res.StatusCode != 400 || !strings.Contains(res.Body, "Malformed invoke payload") {
		t.Fatalf("%+v", res)
	}
}

func TestLambdaInvokeOriginalRequest(t *testing.T) {
	r := newRouter(t)
	must(t, r.URL("POST", "/hook/{name}", func(_ context.Context, req *Request) (any, error) {
		return map[string]any{"name": req.Params["name"], "body": string(req.Body), "host": req.HTTP.Host, "sig": req.HTTP.Header.Get("X-Sig")}, nil
	}, WithRequest()))
	payload := map[string]any{
		"input": map[string]any{},
		"request": map[string]any{
			"method":  "POST",
			"url":     "https://app.example.com/hook/stripe?x=1",
			"headers": map[string]string{"x-sig": "abc"},
			"body":    base64.StdEncoding.EncodeToString([]byte("raw")),
		},
	}
	res := invokeEvent(t, r, invokePayloadEvent("/anything", payload), TrustContext())
	if res.Body != `{"body":"raw","host":"app.example.com","name":"stripe","sig":"abc"}` {
		t.Fatal(res.Body)
	}
}

func TestLambdaAuthenticatesBeforeRoutingAndParsing(t *testing.T) {
	r := newRouter(t, WithAuthenticator(func(*http.Request) (*Principal, error) { return nil, nil }))
	must(t, r.URL("POST", "/me", echo))
	must(t, r.URL("GET", "/open", echo, Public()))
	for _, event := range []map[string]any{
		httpEvent("GET", "/nope", "", "", nil),
		httpEvent("POST", "/me", "", "{", map[string]string{"content-type": "application/json"}),
		invokePayloadEvent("/me", "not an object"),
	} {
		if res := invokeEvent(t, r, event); res.StatusCode != 401 {
			t.Fatalf("%+v", res)
		}
	}
	if res := invokeEvent(t, r, httpEvent("GET", "/open", "", "", nil)); res.StatusCode != 200 {
		t.Fatalf("%+v", res)
	}
}

func TestLambdaMethodMismatchNeedsToken(t *testing.T) {
	r := newRouter(t, WithAuthenticator(func(req *http.Request) (*Principal, error) {
		if req.Header.Get("x-auth-token") == "good" {
			return &Principal{Subject: "u"}, nil
		}
		return nil, nil
	}))
	must(t, r.URL("GET", "/me", echo))
	if res := invokeEvent(t, r, httpEvent("POST", "/me", "", "", nil)); res.StatusCode != 401 {
		t.Fatalf("%+v", res)
	}
	res := invokeEvent(t, r, httpEvent("POST", "/me", "", "", map[string]string{"x-auth-token": "good"}))
	if res.StatusCode != 405 || res.Headers["allow"] != "GET, HEAD" {
		t.Fatalf("%+v", res)
	}
}

func TestLambdaIgnoresMalformedForwardedFieldsWithoutTrust(t *testing.T) {
	r := newRouter(t)
	must(t, r.URL("POST", "/x", echo))
	res := invokeEvent(t, r, invokePayloadEvent("/x", map[string]any{"input": map[string]any{"a": 1}, "context": "x", "request": 5}))
	if res.StatusCode != 200 || res.Body != `{"a":1}` {
		t.Fatalf("%+v", res)
	}
}

func TestLambdaHeadOnAnyMethodRouteHasNoBody(t *testing.T) {
	r := newRouter(t)
	must(t, r.URL("*", "/any", echo))
	if res := invokeEvent(t, r, httpEvent("HEAD", "/any", "", "", nil)); res.StatusCode != 200 || res.Body != "" {
		t.Fatalf("%+v", res)
	}
}

func TestLambdaTrustedRequestWithEmptyPathRoutesToRoot(t *testing.T) {
	r := newRouter(t)
	must(t, r.URL("POST", "/", func(context.Context, *Request) (any, error) { return "root", nil }))
	payload := map[string]any{"input": map[string]any{}, "request": map[string]any{"method": "POST", "url": "https://app.example.com", "headers": map[string]string{}}}
	if res := invokeEvent(t, r, invokePayloadEvent("/other", payload), TrustContext()); res.Body != `"root"` {
		t.Fatalf("%+v", res)
	}
}

func TestBinaryResponses(t *testing.T) {
	r := newRouter(t)
	must(t, r.URL("GET", "/img", func(context.Context, *Request) (any, error) {
		return RespondBytes([]byte{0, 1, 2, 255}, "image/png"), nil
	}))
	res := invokeEvent(t, r, httpEvent("GET", "/img", "", "", nil))
	decoded, _ := base64.StdEncoding.DecodeString(res.Body)
	if !res.IsBase64 || string(decoded) != "\x00\x01\x02\xff" || res.Headers["content-type"] != "image/png" {
		t.Fatalf("%+v", res)
	}
	rec := do(r, "GET", "/img", "", "")
	if rec.Body.String() != "\x00\x01\x02\xff" || rec.Header().Get("content-type") != "image/png" {
		t.Fatalf("%q %v", rec.Body.String(), rec.Header())
	}
}

func TestPrepareRunsOnceAndRetriesAfterFailure(t *testing.T) {
	r := newRouter(t)
	must(t, r.URL("GET", "/x", echo))
	calls, fail := 0, true
	handler := r.LambdaHandler(Prepare(func(context.Context) error {
		calls++
		if fail {
			return http.ErrAbortHandler
		}
		return nil
	}))
	call := func(event string) *LambdaResponse {
		res, err := handler(context.Background(), json.RawMessage(event))
		if err != nil {
			t.Fatal(err)
		}
		return res
	}
	event, _ := json.Marshal(httpEvent("GET", "/x", "", "", nil))
	if res := call(string(event)); res.StatusCode != 500 || !strings.Contains(res.Body, "Function initialization failed") {
		t.Fatalf("%+v", res)
	}
	fail = false
	if res := call(string(event)); res.StatusCode != 200 {
		t.Fatalf("%+v", res)
	}
	call(string(event))
	if calls != 2 {
		t.Fatalf("prepare ran %d times", calls)
	}
}
