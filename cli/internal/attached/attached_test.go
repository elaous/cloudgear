package attached

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/elaous/cloudgear/cli/internal/config"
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

const cdnConfig = "project: \"p\"\nprovider: \"aws\"\ncdn {\n  domain: \"cdn.example.com\"\n  provider: \"aws\"\n  bucket: \"site\"\n  bucket_region: \"eu-west-1\"\n  path: \"\"\n  dns {\n    provider: \"aws\"\n    zone: \"example.com\"\n  }\n}\n"

func cdnState(domain string, ids ...string) *state.State {
	list := jsonx.Array{}
	for _, id := range ids {
		list = append(list, jsonx.Object{}.Set("id", jsonx.String(id)).Set("origin", jsonx.String(`{"Id":"`+id+`"}`)).
			Set("behavior", jsonx.Array{jsonx.Object{}.Set("path_pattern", jsonx.String("/m/*")).Set("behavior", jsonx.String(`{"PathPattern":"/m/*","TargetOriginId":"`+id+`"}`)).Set("position", jsonx.Number("0"))}))
	}
	return &state.State{Entries: []state.Entry{{Type: "@aws.CloudFront", Name: domain, Spec: jsonx.Object{}.Set("attached", list)}}}
}

func TestSyncWritesAttachedBlocksInsideTheCDNBlock(t *testing.T) {
	path := filepath.Join(t.TempDir(), "cloudgear.prototxt")
	if err := os.WriteFile(path, []byte(cdnConfig), 0o600); err != nil {
		t.Fatal(err)
	}
	result, err := Sync(path, cdnState("cdn.example.com", "media"))
	if err != nil || len(result.Written) != 1 || len(result.Problems) != 0 {
		t.Fatal(result, err)
	}
	written, _ := os.ReadFile(path)
	text := string(written)
	if !strings.HasPrefix(text, cdnConfig[:len(cdnConfig)-2]) || !strings.HasSuffix(text, "}\n") || !strings.Contains(text, "  attached {\n    id: \"media\"") {
		t.Fatal(text)
	}
	if info, _ := os.Stat(path); info.Mode().Perm() != 0o600 {
		t.Fatal(info.Mode())
	}
	cfg, err := config.Decode(text)
	if err != nil || len(cfg.CDN) != 1 || len(cfg.CDN[0].Attached) != 1 || cfg.CDN[0].Attached[0].ID != "media" {
		t.Fatalf("%v %+v", err, cfg)
	}
}

func TestSyncDoesNotRewriteAConfigThatListsAttachedOrigins(t *testing.T) {
	path := filepath.Join(t.TempDir(), "cloudgear.prototxt")
	once := cdnConfig
	if err := os.WriteFile(path, []byte(once), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := Sync(path, cdnState("cdn.example.com", "media")); err != nil {
		t.Fatal(err)
	}
	before, _ := os.ReadFile(path)
	result, err := Sync(path, cdnState("cdn.example.com", "media", "extra"))
	if err != nil || len(result.Written) != 0 || len(result.Problems) != 1 || !strings.Contains(result.Problems[0], "extra will be removed by apply") {
		t.Fatal(result, err)
	}
	after, _ := os.ReadFile(path)
	if string(before) != string(after) {
		t.Fatal("config was rewritten")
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

func TestSyncMatchesAnEnvReferenceDomain(t *testing.T) {
	t.Setenv("ATTACHED_TEST_DOMAIN", "example.com")
	text := strings.Replace(cdnConfig, `domain: "cdn.example.com"`, `domain: "cdn.${ATTACHED_TEST_DOMAIN}"`, 1)
	path := filepath.Join(t.TempDir(), "cloudgear.prototxt")
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
	result, err := Sync(path, cdnState("cdn.example.com", "media"))
	if err != nil || len(result.Written) != 1 || len(result.Problems) != 0 {
		t.Fatal(result, err)
	}
	raw, _ := os.ReadFile(path)
	if !strings.Contains(string(raw), `${ATTACHED_TEST_DOMAIN}`) || !strings.Contains(string(raw), "attached {") {
		t.Fatalf("the reference must stay and the origin be written:\n%s", raw)
	}
}
