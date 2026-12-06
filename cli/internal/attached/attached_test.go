package attached

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/elaous/cloudgear/cli/internal/jsonx"
	"github.com/elaous/cloudgear/cli/internal/state"
)

func TestInsertAddsBlocksToTheMatchingBlock(t *testing.T) {
	lines := strings.Split("cdn {\n  domain: \"a.example.com\"\n}\ncdn {\n  domain: \"b.example.com\"\n}", "\n")
	items := []origin{{id: "media", origin: "media.s3.amazonaws.com", behavior: []behavior{{"/m/*", "cache", "0"}}}}
	out, ok := insert(lines, "cdn", "b.example.com", items)
	if !ok {
		t.Fatal("not inserted")
	}
	text := strings.Join(out, "\n")
	at := strings.Index(text, "b.example.com")
	if !strings.Contains(text[at:], "attached {") || strings.Contains(text[:at], "attached {") {
		t.Fatal(text)
	}
	if _, ok := insert(lines, "cdn", "c.example.com", items); ok {
		t.Fatal("inserted into a missing domain")
	}
}

func TestOriginsOfReadsTheAttachedList(t *testing.T) {
	spec := jsonx.Object{}.Set("attached", jsonx.Array{
		jsonx.Object{}.Set("id", jsonx.String("x")).Set("origin", jsonx.String("o")),
	})
	got := originsOf(spec)
	if len(got) != 1 || got[0].id != "x" || got[0].origin != "o" {
		t.Fatalf("%+v", got)
	}
}

func TestSyncReportsOriginsItCannotPlace(t *testing.T) {
	path := filepath.Join(t.TempDir(), "cloudgear.prototxt")
	if err := os.WriteFile(path, []byte("project: \"p\"\nprovider: \"aws\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	st := &state.State{Entries: []state.Entry{{
		Type: "@aws.CloudFront", Name: "gone.example.com",
		Spec: jsonx.Object{}.Set("attached", jsonx.Array{jsonx.Object{}.Set("id", jsonx.String("x")).Set("origin", jsonx.String("o"))}),
	}}}
	result, err := Sync(path, st)
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Written) != 0 {
		t.Fatal(result)
	}
}
