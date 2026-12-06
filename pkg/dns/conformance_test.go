package dns

import (
	"encoding/json"
	"os"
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
