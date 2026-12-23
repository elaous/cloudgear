package dns

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func vercelServer(t *testing.T, handler http.HandlerFunc) (*vercelDriver, *[]string) {
	t.Helper()
	var urls []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		urls = append(urls, r.Method+" "+r.URL.RequestURI()+" "+r.Header.Get("Authorization"))
		handler(w, r)
	}))
	t.Cleanup(server.Close)
	return &vercelDriver{zone: "example.com", token: "tok", api: server.URL, client: server.Client()}, &urls
}

func TestVercelListsWithPageSizeAndFollowsTheCursor(t *testing.T) {
	d, urls := vercelServer(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("until") == "1700" {
			_, _ = io.WriteString(w, `{"records":[{"id":"r2","name":"www","type":"A","value":"192.0.2.1","ttl":300}],"pagination":{"count":1,"next":null,"prev":1}}`)
			return
		}
		_, _ = io.WriteString(w, `{"records":[],"pagination":{"count":0,"next":1700,"prev":null}}`)
	})
	got, err := d.Get(context.Background(), "www.example.com", A)
	if err != nil || got == nil || got.Values[0] != "192.0.2.1" || got.TTL != 300 {
		t.Fatalf("%+v %v", got, err)
	}
	want := []string{
		"GET /v5/domains/example.com/records?limit=100 Bearer tok",
		"GET /v5/domains/example.com/records?limit=100&until=1700 Bearer tok",
	}
	if strings.Join(*urls, "|") != strings.Join(want, "|") {
		t.Fatalf("%v", *urls)
	}
}

func TestVercelCursorThatDoesNotAdvanceFails(t *testing.T) {
	d, _ := vercelServer(t, func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, `{"records":[],"pagination":{"count":0,"next":5,"prev":null}}`)
	})
	if _, err := d.Get(context.Background(), "a.example.com", A); err == nil || !strings.Contains(err.Error(), "pagination did not advance") {
		t.Fatal(err)
	}
}

func TestVercelTeamScopesCallsByIDThenSlug(t *testing.T) {
	d, urls := vercelServer(t, func(w http.ResponseWriter, _ *http.Request) { _, _ = io.WriteString(w, `{"records":[]}`) })
	t.Setenv("VERCEL_TEAM_SLUG", "acme")
	_, _ = d.Get(context.Background(), "a.example.com", A)
	t.Setenv("VERCEL_TEAM_ID", "team_1")
	_, _ = d.Get(context.Background(), "a.example.com", A)
	want := []string{
		"GET /v5/domains/example.com/records?limit=100&slug=acme Bearer tok",
		"GET /v5/domains/example.com/records?limit=100&teamId=team_1 Bearer tok",
	}
	if strings.Join(*urls, "|") != strings.Join(want, "|") {
		t.Fatalf("%v", *urls)
	}
}

func TestVercelRemoveToleratesAVanishedRecord(t *testing.T) {
	d, urls := vercelServer(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet {
			_, _ = io.WriteString(w, `{"records":[{"id":"r1","name":"www","type":"A","value":"192.0.2.1"}]}`)
			return
		}
		w.WriteHeader(404)
	})
	if err := d.Remove(context.Background(), "www.example.com", A); err != nil {
		t.Fatal(err)
	}
	if last := (*urls)[len(*urls)-1]; last != "DELETE /v2/domains/example.com/records/r1 Bearer tok" {
		t.Fatal(last)
	}
}

func TestVercelErrorsNameTheCallButNotTheTokenOrQuery(t *testing.T) {
	d, _ := vercelServer(t, func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(403)
		_, _ = io.WriteString(w, "forbidden")
	})
	t.Setenv("VERCEL_TEAM_ID", "team_1")
	err := d.Upsert(context.Background(), Record{Name: "a.example.com", Type: A, Values: []string{"192.0.2.1"}})
	if err == nil || err.Error() != "Vercel GET /v5/domains/example.com/records failed: 403 forbidden" {
		t.Fatal(err)
	}
}

func TestVercelBoundsTheResponseAndRefusesRedirects(t *testing.T) {
	d, _ := vercelServer(t, func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write(bytes.Repeat([]byte("a"), vercelMaxBody+10))
	})
	if _, err := d.Get(context.Background(), "a.example.com", A); err == nil || !strings.Contains(err.Error(), "too large") {
		t.Fatal(err)
	}
	made, err := newVercelDriver(context.Background(), "example.com", DriverOptions{})
	client := made.(*vercelDriver).client
	if err != nil || client.Timeout != vercelTimeout || client.CheckRedirect == nil {
		t.Fatalf("%v", err)
	}
	redirect, _ := vercelServer(t, func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "https://elsewhere.invalid/", http.StatusFound)
	})
	redirect.client = made.(*vercelDriver).client
	if _, err := redirect.Get(context.Background(), "a.example.com", A); err == nil || !strings.Contains(err.Error(), "failed: 302") {
		t.Fatal(err)
	}
}

func TestVercelUnexpectedListBodyFails(t *testing.T) {
	d, _ := vercelServer(t, func(w http.ResponseWriter, _ *http.Request) { _, _ = io.WriteString(w, `"nope"`) })
	if _, err := d.Get(context.Background(), "a.example.com", A); err == nil || !strings.Contains(err.Error(), "unexpected response") {
		t.Fatal(err)
	}
}

func TestVercelTokenComesFromTheEnvironmentAndIsRequired(t *testing.T) {
	d, urls := vercelServer(t, func(w http.ResponseWriter, _ *http.Request) { _, _ = io.WriteString(w, `{"records":[]}`) })
	d.token = ""
	t.Setenv("VERCEL_TOKEN", "")
	if _, err := d.Get(context.Background(), "a.example.com", A); err == nil || !strings.Contains(err.Error(), "Vercel credentials missing: set VERCEL_TOKEN") {
		t.Fatal(err)
	}
	t.Setenv("VERCEL_TOKEN", "env-token")
	_, _ = d.Get(context.Background(), "a.example.com", A)
	if !strings.HasSuffix((*urls)[0], "Bearer env-token") {
		t.Fatal(*urls)
	}
}

func TestCreateBuildsTheVercelDriver(t *testing.T) {
	d, err := createDriver(context.Background(), "vercel", "example.com", DriverOptions{Token: "t"})
	if _, ok := d.(*vercelDriver); err != nil || !ok {
		t.Fatalf("%T %v", d, err)
	}
}
