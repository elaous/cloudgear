package functions

import (
	"context"
	"fmt"
	"net/http"
	"reflect"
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
		_, err := New("aws", WithRateLimit(limit))
		c.Check(t, fmt.Sprint(c), err)
	}
}
