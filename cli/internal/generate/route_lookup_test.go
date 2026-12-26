package generate

import (
	"strings"
	"testing"
)

func TestRouteLookupRegistersNothing(t *testing.T) {
	text, err := generateFixture(t, "tests/fixtures/router/route-lookup.ts")
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.Count(text, "route {"); got != 3 {
		t.Fatalf("want 3 routes, got %d in:\n%s", got, text)
	}
}
