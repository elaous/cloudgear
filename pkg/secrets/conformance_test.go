package secrets

import (
	"encoding/json"
	"os"
	"strings"
	"testing"
)

type fixtureCase struct {
	In     string `json:"in"`
	Out    string `json:"out"`
	Prefix string `json:"prefix"`
	All    bool   `json:"all"`
	Error  string `json:"error"`
}

func expectError(t *testing.T, c fixtureCase, err error) bool {
	t.Helper()
	if c.Error == "" {
		if err != nil {
			t.Fatalf("%q: unexpected error %v", c.In, err)
		}
		return false
	}
	if err == nil || !strings.Contains(err.Error(), c.Error) {
		t.Fatalf("%q: want error %q, got %v", c.In, c.Error, err)
	}
	return true
}

func TestConformance(t *testing.T) {
	data, err := os.ReadFile("../../tests/conformance/secrets.json")
	if err != nil {
		t.Fatal(err)
	}
	var cases map[string][]fixtureCase
	if err := json.Unmarshal(data, &cases); err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"parsePath", "secretName", "envName"} {
		if len(cases[key]) == 0 {
			t.Fatalf("fixture section %q is missing or empty", key)
		}
	}
	for _, c := range cases["parsePath"] {
		prefix, all, err := ParsePath(c.In)
		if !expectError(t, c, err) && (prefix != c.Prefix || all != c.All) {
			t.Errorf("parsePath(%q) = %q %v", c.In, prefix, all)
		}
	}
	for _, c := range cases["secretName"] {
		t.Run("name "+c.In, func(t *testing.T) { expectError(t, c, CheckName(c.In)) })
	}
	for _, c := range cases["envName"] {
		t.Run("env "+c.In, func(t *testing.T) { expectError(t, c, CheckEnvName(c.In)) })
	}
}
