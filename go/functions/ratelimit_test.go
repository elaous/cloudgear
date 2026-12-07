package functions

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestRateLimitNeedsKeyOrTrustProxy(t *testing.T) {
	if _, err := New("aws", WithRateLimit(RateLimit{Limit: 1, Window: time.Second})); err == nil {
		t.Fatal("accepted")
	}
}

func TestRateLimitWindows(t *testing.T) {
	r := newRouter(t, WithRateLimit(RateLimit{Limit: 2, Window: 10 * time.Second, TrustProxy: true}))
	now := time.Unix(1000, 0)
	r.limiter.now = func() time.Time { return now }
	must(t, r.URL("GET", "/", echo))
	get := func(ip string) *httptest.ResponseRecorder {
		req := httptest.NewRequest("GET", "/", nil)
		if ip != "" {
			req.Header.Set("X-Forwarded-For", ip+", 10.0.0.1")
		}
		rec := httptest.NewRecorder()
		r.ServeHTTP(rec, req)
		return rec
	}
	get("1.1.1.1")
	get("1.1.1.1")
	rec := get("1.1.1.1")
	if rec.Code != 429 || rec.Header().Get("retry-after") != "10" || rec.Body.String() != `{"error":"Too many requests"}` {
		t.Fatalf("%d %v %s", rec.Code, rec.Header(), rec.Body.String())
	}
	if get("2.2.2.2").Code != 200 {
		t.Fatal("other client limited")
	}
	now = now.Add(9500 * time.Millisecond)
	if rec := get("1.1.1.1"); rec.Header().Get("retry-after") != "1" {
		t.Fatal(rec.Header())
	}
	now = now.Add(time.Second)
	if get("1.1.1.1").Code != 200 {
		t.Fatal("window did not reset")
	}
	if get("").Code != 200 {
		t.Fatal("unknown client")
	}
}

func TestRateLimitBoundsTrackedClients(t *testing.T) {
	l, _ := newLimiter(RateLimit{Limit: 1, Window: time.Hour, Key: func(r *http.Request) string { return r.URL.Path }})
	for i := 0; i < maxTrackedClients+5; i++ {
		l.check(httptest.NewRequest("GET", "/"+string(rune('a'+i%26))+time.Duration(i).String(), nil))
	}
	if len(l.windows) != maxTrackedClients || l.order.Len() != maxTrackedClients {
		t.Fatal(len(l.windows), l.order.Len())
	}
}
