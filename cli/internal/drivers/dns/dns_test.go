package dns

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestGandiDriverUsesRelativePathsAndTreatsMissingAsAbsent(t *testing.T) {
	var seen []string
	var body string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		data, _ := io.ReadAll(r.Body)
		body = string(data)
		seen = append(seen, r.Method+" "+r.URL.Path+" "+r.Header.Get("Authorization"))
		if r.Method == http.MethodGet {
			w.WriteHeader(404)
		}
	}))
	defer server.Close()
	d := &gandiDriver{zone: "example.com", token: "tok", api: server.URL, client: server.Client()}
	ctx := context.Background()
	if err := d.Upsert(ctx, Record{Name: "_acme.www.example.com", Type: CNAME, Values: []string{"t.goog"}, TTL: 60}); err != nil {
		t.Fatal(err)
	}
	if body != `{"rrset_ttl":300,"rrset_values":["t.goog."]}` {
		t.Fatalf("body %s", body)
	}
	if got, err := d.Get(ctx, "example.com", A); got != nil || err != nil {
		t.Fatalf("%v %v", got, err)
	}
	want := []string{"PUT /domains/example.com/records/_acme.www/CNAME Bearer tok", "GET /domains/example.com/records/@/A Bearer tok"}
	if len(seen) != 2 || seen[0] != want[0] || seen[1] != want[1] {
		t.Fatalf("%v", seen)
	}
}

func TestCreateUsesMemoryDriverWhenAsked(t *testing.T) {
	t.Setenv("CLOUDGEAR_DNS_DRIVER", "memory")
	ResetMemory()
	d, err := Create(context.Background(), "gandi", "example.com", Options{})
	if err != nil {
		t.Fatal(err)
	}
	_ = d.Upsert(context.Background(), Record{Name: "x.example.com", Type: A, Values: []string{"1.1.1.1"}})
	if r, _ := d.Get(context.Background(), "x.example.com", A); r == nil || r.Values[0] != "1.1.1.1" {
		t.Fatalf("%+v", r)
	}
}

func TestSameTargetIgnoresCaseSpacesAndTrailingDot(t *testing.T) {
	if !SameTarget(" Foo.Example.com. ", "foo.example.com") || SameTarget("a.example.com", "b.example.com") {
		t.Fatal("SameTarget")
	}
}

func TestGandiBoundsResponseAndHasTimeout(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"rrset_values":["`))
		_, _ = w.Write(bytes.Repeat([]byte("a"), gandiMaxBody+10))
		_, _ = w.Write([]byte(`"],"rrset_ttl":300}`))
	}))
	defer server.Close()
	d := &gandiDriver{zone: "example.com", token: "tok", api: server.URL, client: server.Client()}
	if _, err := d.Get(context.Background(), "www.example.com", A); err == nil {
		t.Fatal("an oversized body must fail to decode")
	}
	made, err := newGandiDriver(context.Background(), "example.com", Options{})
	if err != nil || made.(*gandiDriver).client.Timeout != gandiTimeout {
		t.Fatalf("%v", err)
	}
}
