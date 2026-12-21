package plan

import (
	"os"
	"strings"
	"testing"

	"github.com/elaous/cloudgear/cli/internal/jsonx"
	"github.com/elaous/cloudgear/cli/internal/state"
)

func TestRouterCDNListsItsOpenFunctions(t *testing.T) {
	raw, err := os.ReadFile("../../../tests/oracle/tests/fixtures/router/edge/cdn-router.ts.prototxt")
	if err != nil {
		t.Fatal(err)
	}
	text := strings.Replace(string(raw), `physical_name: "oracle-items"`, "physical_name: \"oracle-items\"\n  open_url: true", 1)
	entries, err := DesiredEntries(decodeZoneConfig(t, text), state.New("oracle", "aws"))
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if e.Type != "@aws.CloudFront" {
			continue
		}
		open, ok := e.Spec.Get("open_functions")
		if !ok || jsonx.MarshalCompact(open) != `["oracle-items"]` {
			t.Fatalf("open_functions %v in %s", open, jsonx.MarshalCompact(e.Spec))
		}
		return
	}
	t.Fatal("no CloudFront entry")
}
