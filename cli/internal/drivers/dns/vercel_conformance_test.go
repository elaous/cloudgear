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
	data, err := os.ReadFile("../../../../tests/conformance/dns.json")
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
