package analyze

import (
	"os"
	"strings"
	"testing"
)

// The access tables are copies of ts/packages/blob/schema.gen.ts; they must not drift.
func TestBlobOperationsMatchThePackage(t *testing.T) {
	raw, err := os.ReadFile("../../../ts/packages/blob/schema.gen.ts")
	if err != nil {
		t.Fatal(err)
	}
	text := string(raw)
	for op, accesses := range blobOperations {
		quoted := make([]string, len(accesses))
		for i, a := range accesses {
			quoted[i] = `"` + a + `"`
		}
		want := op + `: [` + strings.Join(quoted, ",") + `]`
		if !strings.Contains(text, want) {
			t.Errorf("schema.gen.ts has no %s", want)
		}
	}
	if got := strings.Count(text[strings.Index(text, "BLOB_STORE_OPERATIONS"):strings.Index(text, "CORS_RULE_FIELDS")], "\n  "); got != len(blobOperations) {
		t.Errorf("schema.gen.ts lists %d operations, the table %d", got, len(blobOperations))
	}
}
