package dns

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strconv"
	"strings"
	"testing"
)

type conformanceCase struct {
	In      string `json:"in"`
	Out     any    `json:"out"`
	Error   string `json:"error"`
	Pattern string `json:"pattern"`
	Host    string `json:"host"`
	Name    string `json:"name"`
	Zone    string `json:"zone"`
	Domain  string `json:"domain"`
}

func loadConformance(t *testing.T) map[string][]conformanceCase {
	t.Helper()
	data, err := os.ReadFile("../../tests/conformance/dns.json")
	if err != nil {
		t.Fatal(err)
	}
	var cases map[string][]conformanceCase
	if err := json.Unmarshal(data, &cases); err != nil {
		t.Fatal(err)
	}
	return cases
}

func check(t *testing.T, name string, c conformanceCase, got string, err error) {
	t.Helper()
	if c.Error != "" {
		if err == nil || !strings.Contains(err.Error(), c.Error) {
			t.Errorf("%s(%q): want error %q, got %q %v", name, c.In+c.Name, c.Error, got, err)
		}
		return
	}
	if err != nil || got != c.Out {
		t.Errorf("%s(%q): want %v, got %q %v", name, c.In+c.Name, c.Out, got, err)
	}
}

func TestConformance(t *testing.T) {
	cases := loadConformance(t)
	for _, key := range []string{"normalizeHostname", "normalizeCertDomain", "normalizeRecordName", "wildcardCovers", "relativeName", "defaultZone"} {
		if len(cases[key]) == 0 {
			t.Fatalf("fixture section %q is missing or empty", key)
		}
	}
	for _, c := range cases["normalizeHostname"] {
		got, err := NormalizeHostname(c.In)
		check(t, "normalizeHostname", c, got, err)
	}
	for _, c := range cases["normalizeCertDomain"] {
		got, err := NormalizeCertDomain(c.In)
		check(t, "normalizeCertDomain", c, got, err)
	}
	for _, c := range cases["normalizeRecordName"] {
		got, err := NormalizeRecordName(c.In)
		check(t, "normalizeRecordName", c, got, err)
	}
	for _, c := range cases["wildcardCovers"] {
		if got := WildcardCovers(c.Pattern, c.Host); got != c.Out {
			t.Errorf("wildcardCovers(%q, %q) = %v", c.Pattern, c.Host, got)
		}
	}
	for _, c := range cases["relativeName"] {
		got, err := RelativeName(c.Name, c.Zone)
		check(t, "relativeName", c, got, err)
	}
	for _, c := range cases["defaultZone"] {
		d, err := New("aws", c.Domain)
		if err != nil || d.Zone != c.Zone {
			t.Errorf("defaultZone(%q) = %v %v, want %q", c.Domain, d, err, c.Zone)
		}
	}
}

type vercelCase struct {
	Name string `json:"name"`
	Op   string `json:"op"`
	Args struct {
		Name   string   `json:"name"`
		Type   string   `json:"type"`
		Values []string `json:"values"`
		TTL    int      `json:"ttl"`
	} `json:"args"`
	Pages [][]map[string]any `json:"pages"`
	Calls [][]any            `json:"calls"`
	Out   *struct {
		Values []string `json:"values"`
		TTL    int      `json:"ttl"`
	} `json:"out"`
	Error string `json:"error"`
}

func TestConformanceVercel(t *testing.T) {
	data, err := os.ReadFile("../../tests/conformance/dns.json")
	if err != nil {
		t.Fatal(err)
	}
	var file struct {
		Vercel []vercelCase `json:"vercel"`
	}
	if err := json.Unmarshal(data, &file); err != nil {
		t.Fatal(err)
	}
	if len(file.Vercel) == 0 {
		t.Fatal("fixture section \"vercel\" is missing or empty")
	}
	for _, c := range file.Vercel {
		var calls [][]any
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			call := []any{r.Method, r.URL.Path}
			if raw, _ := io.ReadAll(r.Body); len(raw) > 0 {
				var body any
				_ = json.Unmarshal(raw, &body)
				call = append(call, body)
			}
			calls = append(calls, call)
			if r.Method != http.MethodGet {
				_, _ = io.WriteString(w, `{"uid":"new"}`)
				return
			}
			index := 0
			if until := r.URL.Query().Get("until"); until != "" {
				index, _ = strconv.Atoi(until)
			}
			var next any
			if index+1 < len(c.Pages) {
				next = index + 1
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"records": c.Pages[index], "pagination": map[string]any{"count": len(c.Pages[index]), "next": next, "prev": nil}})
		}))
		d := &vercelDriver{zone: "example.com", token: "tok", api: server.URL, client: server.Client()}
		ctx := context.Background()
		recordType := RecordType(c.Args.Type)
		var got *Record
		switch c.Op {
		case "upsert":
			err = d.Upsert(ctx, Record{Name: c.Args.Name, Type: recordType, Values: c.Args.Values, TTL: c.Args.TTL})
		case "remove":
			err = d.Remove(ctx, c.Args.Name, recordType)
		default:
			got, err = d.Get(ctx, c.Args.Name, recordType)
		}
		server.Close()
		if c.Error != "" {
			if err == nil || !strings.Contains(err.Error(), c.Error) {
				t.Errorf("%s: want error %q, got %v", c.Name, c.Error, err)
			}
			continue
		}
		if err != nil {
			t.Errorf("%s: %v", c.Name, err)
			continue
		}
		want, _ := json.Marshal(c.Calls)
		have, _ := json.Marshal(calls)
		if string(want) != string(have) {
			t.Errorf("%s: calls %s, want %s", c.Name, have, want)
		}
		if c.Op == "get" {
			if c.Out == nil {
				if got != nil {
					t.Errorf("%s: want nil, got %+v", c.Name, got)
				}
			} else if got == nil || strings.Join(got.Values, ",") != strings.Join(c.Out.Values, ",") || got.TTL != c.Out.TTL {
				t.Errorf("%s: got %+v", c.Name, got)
			}
		}
	}
}
