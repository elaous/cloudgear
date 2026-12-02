package plan

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/elaous/cloudgear/cli/internal/jsonx"
	"github.com/elaous/cloudgear/cli/internal/site"
	"github.com/elaous/cloudgear/cli/internal/state"
)

// The fingerprints are what the TypeScript computes.
func TestFingerprintMatchesTheTypeScript(t *testing.T) {
	plain := site.File{Key: "a.txt", SHA256: "abc", ContentType: "text/plain; charset=utf-8"}
	if got := Fingerprint(plain); got != "c559c1245805a247778e04226c4fd593299cb3e456c3fed786a3e902dc9499db" {
		t.Errorf("plain: %s", got)
	}
	plain.CacheControl = "public, max-age=60"
	if got := Fingerprint(plain); got != "1328d23e407c37bd9ec6e399d69bcca7c61ef01a4f065da582bb3b029f58fa77" {
		t.Errorf("cached: %s", got)
	}
}

func TestManifestAndDiff(t *testing.T) {
	if m, err := ReadManifest(""); err != nil || len(m) != 0 {
		t.Fatalf("empty: %v %v", m, err)
	}
	for _, bad := range []string{"nope", "[]", `{"a":1}`, "null"} {
		if _, err := ReadManifest(bad); err == nil {
			t.Errorf("%q was accepted", bad)
		}
	}
	a := site.File{Key: "a", SHA256: "1", ContentType: "x"}
	b := site.File{Key: "b", SHA256: "2", ContentType: "x"}
	manifest, err := ReadManifest(`{"gone":"f","b":"stale","10":"n","2":"m","a":"` + Fingerprint(a) + `"}`)
	if err != nil {
		t.Fatal(err)
	}
	diff := DiffSite([]site.File{a, b}, manifest)
	if len(diff.Added) != 0 || len(diff.Changed) != 1 || diff.Changed[0].Key != "b" {
		t.Errorf("diff %+v", diff)
	}
	// integer-like keys come first, ascending, as JavaScript lists them
	if !reflect.DeepEqual(diff.Removed, []string{"2", "10", "gone"}) {
		t.Errorf("removed %v", diff.Removed)
	}
	if DescribeDiff(diff, false) != "site files: 0 new, 1 changed, 3 no longer in the site (kept)" || DescribeDiff(diff, true) != "site files: 0 new, 1 changed, 3 removed" {
		t.Error("description")
	}
}

func TestWithSiteChanges(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "dist"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "dist", "index.html"), []byte("hi"), 0o644); err != nil {
		t.Fatal(err)
	}
	files, err := site.List(filepath.Join(root, "dist"), site.Rules{}, root)
	if err != nil {
		t.Fatal(err)
	}
	options := jsonx.Object{{Key: "site_dir", Value: jsonx.String("dist")}, {Key: "site_files_hash", Value: jsonx.String(site.Hash(files))}, {Key: "site_files_count", Value: jsonx.String("1")}}
	desired := &DesiredEntry{Type: "@aws.S3", Spec: jsonx.Object{{Key: "options", Value: options}}}
	manifest := `{"index.html":"` + Fingerprint(files[0]) + `"}`
	cases := []struct {
		name    string
		action  Action
		op      Op
		changes []string
	}{
		{"new bucket", Action{Op: Create, Type: "@aws.S3", Desired: desired, Changes: []string{}}, Create, []string{"site files: 1 new, 0 changed, 0 no longer in the site (kept)"}},
		{"uploaded", Action{Op: Noop, Type: "@aws.S3", Desired: desired, Changes: []string{}, Current: &state.Entry{Outputs: jsonx.Object{{Key: SiteManifest, Value: jsonx.String(manifest)}}}}, Noop, []string{}},
		{"changed file", Action{Op: Noop, Type: "@aws.S3", Desired: desired, Changes: []string{}, Current: &state.Entry{Outputs: jsonx.Object{{Key: SiteManifest, Value: jsonx.String(`{"index.html":"old"}`)}}}}, Update, []string{"site files: 0 new, 1 changed, 0 no longer in the site (kept)"}},
		{"imported", Action{Op: Noop, Type: "@aws.S3", Desired: desired, Changes: []string{}, Current: &state.Entry{Imported: true}}, Noop, []string{}},
		{"not a bucket", Action{Op: Create, Type: "@aws.Lambda", Desired: desired, Changes: []string{}}, Create, []string{}},
		{"delete", Action{Op: Delete, Type: "@aws.S3", Changes: []string{}}, Delete, []string{}},
	}
	for _, c := range cases {
		out, err := WithSiteChanges([]Action{c.action}, root)
		if err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		if out[0].Op != c.op || !reflect.DeepEqual(out[0].Changes, c.changes) {
			t.Errorf("%s: %s %v, want %s %v", c.name, out[0].Op, out[0].Changes, c.op, c.changes)
		}
	}
	// a directory that changed after generate is refused
	if err := os.WriteFile(filepath.Join(root, "dist", "new.txt"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := WithSiteChanges([]Action{cases[0].action}, root); err == nil {
		t.Error("a changed directory was accepted")
	}
}

// An empty option is no option, as the TypeScript's parseList treats it.
func TestEmptySiteListOptionsAreAbsent(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "dist"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "dist", "a.txt"), []byte("a"), 0o644); err != nil {
		t.Fatal(err)
	}
	files, _ := site.List(filepath.Join(root, "dist"), site.Rules{}, root)
	options := jsonx.Object{
		{Key: "site_dir", Value: jsonx.String("dist")}, {Key: "site_include", Value: jsonx.String("")}, {Key: "site_exclude", Value: jsonx.String("")},
		{Key: "site_cache_control", Value: jsonx.String("")}, {Key: "site_files_hash", Value: jsonx.String(site.Hash(files))},
	}
	got, err := ReadSiteFiles(options, root)
	if err != nil || len(got) != 1 {
		t.Fatalf("%v %v", got, err)
	}
}
