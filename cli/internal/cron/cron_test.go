package cron

import (
	"encoding/json"
	"os"
	"strings"
	"testing"
)

// testdata/eventbridge.json is what the TypeScript toEventBridgeCron answered for each expression.
func TestToEventBridgeMatchesTheTypeScript(t *testing.T) {
	raw, err := os.ReadFile("testdata/eventbridge.json")
	if err != nil {
		t.Fatal(err)
	}
	var want map[string]string
	if err := json.Unmarshal(raw, &want); err != nil {
		t.Fatal(err)
	}
	if len(want) < 20 {
		t.Fatalf("only %d cases", len(want))
	}
	for expression, expected := range want {
		got, err := ToEventBridge(expression)
		if strings.HasPrefix(expected, "ERR ") {
			if err == nil || err.Error() != strings.TrimPrefix(expected, "ERR ") {
				t.Errorf("%q: got %q, %v; want error %q", expression, got, err, expected)
			}
			continue
		}
		if err != nil || got != expected {
			t.Errorf("%q: got %q, %v; want %q", expression, got, err, expected)
		}
	}
}
