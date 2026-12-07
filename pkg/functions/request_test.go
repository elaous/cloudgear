package functions

import (
	"context"
	"encoding/base64"
	"net/http/httptest"
	"reflect"
	"testing"
)

func captureRequest(t *testing.T, r *Router, method, path string) **Request {
	t.Helper()
	var seen *Request
	must(t, r.URL(method, path, func(_ context.Context, req *Request) (any, error) { seen = req; return nil, nil }, WithRequest(), WithSchedule("0 * * * *")))
	return &seen
}

func TestRequestQueryAndCookiesOnRouter(t *testing.T) {
	r := newRouter(t)
	seen := captureRequest(t, r, "GET", "/items/{id}")
	req := httptest.NewRequest("GET", "/items/7?id=1&a=2&a=3", nil)
	req.Header.Add("Cookie", "s=%C3%A9")
	req.Header.Add("Cookie", "t=2")
	r.ServeHTTP(httptest.NewRecorder(), req)
	if want := map[string]any{"id": "7", "a": []any{"2", "3"}}; !reflect.DeepEqual((*seen).Query, want) {
		t.Fatalf("%#v", (*seen).Query)
	}
	if want := map[string]string{"s": "é", "t": "2"}; !reflect.DeepEqual((*seen).Cookies, want) {
		t.Fatalf("%#v", (*seen).Cookies)
	}
}

func TestRequestQueryAndCookiesOnLambda(t *testing.T) {
	r := newRouter(t)
	seen := captureRequest(t, r, "POST", "/items/{id}")
	event := httpEvent("POST", "/items/7", "id=1&a=2", base64.StdEncoding.EncodeToString([]byte(`{"n":1}`)), map[string]string{"content-type": "application/json"})
	event["isBase64Encoded"] = true
	event["cookies"] = []string{"s=%C3%A9", "t=2"}
	invokeEvent(t, r, event)
	if want := map[string]any{"id": "7", "a": "2"}; !reflect.DeepEqual((*seen).Query, want) {
		t.Fatalf("%#v", (*seen).Query)
	}
	if want := map[string]string{"s": "é", "t": "2"}; !reflect.DeepEqual((*seen).Cookies, want) {
		t.Fatalf("%#v", (*seen).Cookies)
	}
	if string((*seen).Body) != `{"n":1}` {
		t.Fatalf("%s", (*seen).Body)
	}
}

func TestRequestQueryAndCookiesOnInvoke(t *testing.T) {
	r := newRouter(t)
	seen := captureRequest(t, r, "POST", "/hook/{name}")
	payload := map[string]any{
		"input": map[string]any{},
		"request": map[string]any{
			"method":  "POST",
			"url":     "https://app.example.com/hook/stripe?name=x&k=v",
			"headers": map[string]string{"cookie": "s=1"},
			"body":    base64.StdEncoding.EncodeToString([]byte("raw")),
		},
	}
	invokeEvent(t, r, invokePayloadEvent("/anything", payload), TrustContext())
	if want := map[string]any{"name": "stripe", "k": "v"}; !reflect.DeepEqual((*seen).Query, want) {
		t.Fatalf("%#v", (*seen).Query)
	}
	if want := map[string]string{"s": "1"}; !reflect.DeepEqual((*seen).Cookies, want) {
		t.Fatalf("%#v", (*seen).Cookies)
	}
}

func TestRequestQueryOnAsyncEvents(t *testing.T) {
	r := newRouter(t)
	seen := captureRequest(t, r, "POST", "/job")
	if _, err := runRaw(r, `{"source":"aws.events","cloudgear":{"query":{"a":"1"}}}`); err != nil {
		t.Fatal(err)
	}
	if want := map[string]any{"a": "1"}; !reflect.DeepEqual((*seen).Query, want) {
		t.Fatalf("%#v", (*seen).Query)
	}
	if (*seen).Cookies == nil {
		t.Fatal("cookies not set")
	}
}
