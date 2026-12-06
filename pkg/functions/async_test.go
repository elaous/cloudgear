package functions

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
)

func runRaw(r *Router, event string, options ...LambdaOption) (*LambdaResponse, error) {
	return r.LambdaHandler(options...)(context.Background(), json.RawMessage(event))
}

func TestCronValidation(t *testing.T) {
	if got, err := NormalizeCron("  */5  *  * jan MON-FRI "); err != nil || got != "*/5 * * jan MON-FRI" {
		t.Fatalf("%q %v", got, err)
	}
	bad := map[string]string{
		"* * * *":        "expected 5 fields",
		"60 * * * *":     "outside 0-59",
		"* * * * x":      "outside 0-7",
		"5-1 * * * *":    "range",
		"*/0 * * * *":    "step",
		"0 0 30 feb *":   "February never has day 30",
		"0 0 1 13 *":     "outside 1-12",
		"0 0 1 * 1,2,,3": "Invalid cron day-of-week",
	}
	for expression, want := range bad {
		if _, err := NormalizeCron(expression); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%q: %v, want %q", expression, err, want)
		}
	}
}

func TestRegistrationValidatesSchedules(t *testing.T) {
	r := newRouter(t)
	if err := r.URL("POST", "/a", echo, WithSchedule("nope")); err == nil || !strings.Contains(err.Error(), "Invalid cron") {
		t.Fatal(err)
	}
	if err := r.URL("POST", "/b", echo, OnEvent("")); err == nil {
		t.Fatal("empty event type accepted")
	}
}

func TestScheduledEvent(t *testing.T) {
	t.Setenv("CRON_SECRET", "s3")
	r := newRouter(t)
	var seen *Request
	must(t, r.URL("POST", "/job", func(_ context.Context, req *Request) (any, error) { seen = req; return "done", nil },
		WithSchedule("0 * * * *"), WithRequest()))
	res, err := runRaw(r, `{"source":"aws.events","detail-type":"Scheduled Event","time":"t1","resources":["arn:rule"],"cloudgear":{"query":{"a":"1"}}}`)
	if err != nil || res.StatusCode != 200 || res.Body != `"done"` {
		t.Fatalf("%+v %v", res, err)
	}
	if seen.Input["scheduledTime"] != "t1" || seen.Input["rule"] != "arn:rule" || seen.Input["query"].(map[string]any)["a"] != "1" {
		t.Fatalf("%v", seen.Input)
	}
	if seen.HTTP.URL.RawQuery != "a=1" || seen.HTTP.Header.Get("Authorization") != "Bearer s3" || seen.HTTP.Header.Get("User-Agent") != "vercel-cron/1.0" {
		t.Fatalf("%v %v", seen.HTTP.URL, seen.HTTP.Header)
	}
}

func TestAsyncFailureReturnsErrorForRetry(t *testing.T) {
	r := newRouter(t)
	must(t, r.URL("POST", "/job", func(context.Context, *Request) (any, error) { return nil, Fail(400, "bad") }, WithSchedule("0 * * * *")))
	if _, err := runRaw(r, `{"source":"aws.events"}`); err == nil {
		t.Fatal("schedule 4xx not retried")
	}
	r2 := newRouter(t)
	must(t, r2.URL("POST", "/job", func(context.Context, *Request) (any, error) { return nil, Fail(503, "down") }, WithSchedule("0 * * * *")))
	if _, err := runRaw(r2, `{"source":"aws.events"}`); err == nil {
		t.Fatal("schedule 5xx not retried")
	}
	r3 := newRouter(t)
	must(t, r3.URL("POST", "/e", func(context.Context, *Request) (any, error) { return nil, Fail(400, "bad") }, OnEvent("x.y")))
	if _, err := runRaw(r3, `{"source":"app","detail-type":"x.y","detail":{}}`); err != nil {
		t.Fatal("bus 4xx retried")
	}
}

func TestBusEvent(t *testing.T) {
	r := newRouter(t)
	var seen *Request
	must(t, r.URL("POST", "/a", echo, OnEvent("other")))
	must(t, r.URL("POST", "/b", func(_ context.Context, req *Request) (any, error) { seen = req; return nil, nil }, OnEvent("order.created")))
	if _, err := runRaw(r, `{"id":"e1","source":"shop","detail-type":"order.created","time":"t","detail":{"n":1}}`); err != nil {
		t.Fatal(err)
	}
	if seen.Input["n"] != float64(1) || seen.Event == nil || seen.Event.ID != "e1" || seen.Event.Type != "order.created" || seen.Event.Source != "shop" {
		t.Fatalf("%+v %v", seen.Event, seen.Input)
	}
	if _, err := runRaw(r, `{"id":"e2","source":"shop","detail-type":"order.created","detail":[1]}`); err != nil || seen.Input["detail"] == nil {
		t.Fatalf("%v %v", seen.Input, err)
	}
	if _, err := runRaw(r, `{"source":"shop","detail-type":"unknown","detail":{}}`); err == nil {
		t.Fatal("unhandled event type accepted")
	}
}

func TestAsyncRouteSelection(t *testing.T) {
	r := newRouter(t)
	must(t, r.URL("POST", "/a", func(context.Context, *Request) (any, error) { return "a", nil }, WithSchedule("0 * * * *")))
	must(t, r.URL("POST", "/b", func(context.Context, *Request) (any, error) { return "b", nil }, WithSchedule("5 * * * *")))
	if _, err := runRaw(r, `{"source":"aws.events"}`); err == nil || !strings.Contains(err.Error(), "LambdaRoute") {
		t.Fatal(err)
	}
	if res, err := runRaw(r, `{"source":"aws.events"}`, LambdaRoute("POST /b")); err != nil || res.Body != `"b"` {
		t.Fatalf("%+v %v", res, err)
	}
}

func TestUnknownEventsAreRejected(t *testing.T) {
	r := newRouter(t)
	for _, event := range []string{`{}`, `{"source":"other"}`, `[]`} {
		if _, err := runRaw(r, event); err == nil {
			t.Errorf("accepted %s", event)
		}
	}
}

func TestCronUsesJavaScriptWhitespace(t *testing.T) {
	if got, err := NormalizeCron("\uFEFF0\u00A05 * *\u2028*"); err != nil || got != "0 5 * * *" {
		t.Fatalf("%q %v", got, err)
	}
	if _, err := NormalizeCron(""); err == nil || !strings.Contains(err.Error(), "got 1") {
		t.Fatal(err)
	}
}

func TestAsyncEventsTolerateOddFieldTypesAndMatchClassification(t *testing.T) {
	r := newRouter(t)
	var seen *Request
	must(t, r.URL("POST", "/job", func(_ context.Context, req *Request) (any, error) { seen = req; return nil, nil }, WithSchedule("0 * * * *"), WithRequest()))
	if _, err := runRaw(r, `{"source":"aws.events","resources":[null],"cloudgear":{"query":{}}}`); err != nil {
		t.Fatal(err)
	}
	if _, has := seen.Input["rule"]; has || seen.Input["query"] == nil || seen.HTTP.Header.Get("User-Agent") != "vercel-cron/1.0" {
		t.Fatalf("%v %v", seen.Input, seen.HTTP.Header)
	}
	if _, err := runRaw(r, `{"source":"aws.events","detail-type":null}`); err == nil {
		t.Fatal("null detail-type treated as schedule")
	}
	if _, err := runRaw(r, `{"source":"aws.events"}`, LambdaRoute("POST /missing")); err == nil {
		t.Fatal("unknown route accepted")
	}
	r2 := newRouter(t)
	must(t, r2.URL("POST", "/plain", echo))
	if _, err := runRaw(r2, `{"source":"aws.events"}`, LambdaRoute("POST /plain")); err == nil {
		t.Fatal("route without schedule accepted")
	}
}
