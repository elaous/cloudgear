package site

import (
	"encoding/json"
	"os"
	"strings"
	"testing"
)

// The recorded matches of Bun.Glob (scripts/oracle-glob.ts) must be reproduced exactly, for the keys a site has: relative
// paths without empty segments.
func TestGlobMatchesBun(t *testing.T) {
	raw, err := os.ReadFile("../../../tests/oracle-glob/cases.json")
	if err != nil {
		t.Fatal(err)
	}
	var cases [][3]any
	if err := json.Unmarshal(raw, &cases); err != nil {
		t.Fatal(err)
	}
	shown := 0
	for _, c := range cases {
		pattern, key, want := c[0].(string), c[1].(string), c[2].(bool)
		if !Supported(pattern) || strings.HasPrefix(key, "/") || strings.Contains(key, "//") {
			continue
		}
		if got := Match(pattern, key); got != want {
			if shown++; shown <= 25 {
				t.Errorf("Match(%q, %q) = %v, Bun says %v", pattern, key, got, want)
			}
		}
	}
	if shown > 25 {
		t.Errorf("%d mismatches in all of %d", shown, len(cases))
	}
}
