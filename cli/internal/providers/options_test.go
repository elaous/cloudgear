package providers

import (
	"strings"
	"testing"
)

// The TypeScript walks an object's entries, integer-like keys first, so its first complaint can be about one of them.
func TestValidateOptionsWalksIntegerKeysFirst(t *testing.T) {
	err := ValidateOne("@aws.Lambda", []KV{{"tracing", "bad"}, {"1", "x"}}, `@aws.Lambda "f"`)
	if err == nil || !strings.Contains(err.Error(), `unknown option "1"`) {
		t.Fatalf("got %v", err)
	}
}
