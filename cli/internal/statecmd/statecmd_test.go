package statecmd

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/elaous/cloudgear/cli/internal/jsonx"
	"github.com/elaous/cloudgear/cli/internal/state"
	"github.com/elaous/cloudgear/cli/internal/statestore"
)

type harness struct {
	t     *testing.T
	api   *statestore.MemoryAPI
	store *statestore.S3Store
	dir   string
	opts  Options
}

func newHarness(t *testing.T) *harness {
	api := statestore.NewMemoryAPI()
	location := statestore.S3Location{Bucket: "bucket", Prefix: "app/"}
	dir := t.TempDir()
	store := statestore.NewS3Store(location, api, statestore.S3Options{CachePath: filepath.Join(dir, "state.json"), Holder: "me@host", Warn: func(string) {}})
	return &harness{t: t, api: api, store: store, dir: dir, opts: Options{WorkDir: dir, StatePath: filepath.Join(dir, "state.json"), Project: "app", Provider: "aws"}}
}

func (h *harness) run(sub string) (string, error) {
	var out bytes.Buffer
	err := Run(context.Background(), sub, h.store, h.opts, &out)
	return out.String(), err
}

func stateText(entries int) string {
	st := state.New("app", "aws")
	for i := 0; i < entries; i++ {
		name := string(rune('a' + i))
		st.Put(state.Entry{Key: state.Key("@aws.S3", name), Kind: "resource", Type: "@aws.S3", Name: name, PhysicalName: name, Spec: jsonx.Object{}, Outputs: jsonx.Object{}})
	}
	return state.Serialize(st)
}

func TestUsageAndNoRemote(t *testing.T) {
	h := newHarness(t)
	if _, err := h.run("nope"); err == nil || !strings.HasPrefix(err.Error(), "Usage: cloudgear state pull | push") {
		t.Fatalf("%v", err)
	}
	var out bytes.Buffer
	if err := Run(context.Background(), "show", nil, h.opts, &out); err == nil || err.Error() != "No remote state is configured; pass --state s3://<bucket>/<prefix> or set CLOUDGEAR_STATE" {
		t.Fatalf("%v", err)
	}
	if err := Run(context.Background(), "nope", nil, h.opts, &out); err == nil || !strings.HasPrefix(err.Error(), "Usage:") {
		t.Fatalf("the usage comes before the missing remote: %v", err)
	}
}

func TestShow(t *testing.T) {
	h := newHarness(t)
	out, err := h.run("show")
	if err != nil || out != "location: s3://bucket/app/\nstate:    none yet\nlocked:   no\n" {
		t.Fatalf("%q %v", out, err)
	}
	etag := h.api.Set("app/state.json", stateText(2))
	h.api.Set("app/state.lock", `{"id":"1","holder":"me@host","command":"apply","since":"2026-01-01T00:00:00.000Z","pid":7}`)
	out, err = h.run("show")
	want := "location: s3://bucket/app/\nentries:  2\nversion:  " + etag + "\nlocked:   yes, by me@host since 2026-01-01T00:00:00.000Z (command apply)\n"
	if err != nil || out != want {
		t.Fatalf("%q %v", out, err)
	}
}

func TestPush(t *testing.T) {
	h := newHarness(t)
	if _, err := h.run("push"); err == nil || !strings.HasSuffix(err.Error(), "not found; there is no local state to push") {
		t.Fatalf("%v", err)
	}
	if err := os.WriteFile(h.opts.StatePath, []byte(stateText(3)), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(h.dir, "endpoints.json"), []byte(`{"a":"b"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	out, err := h.run("push")
	if err != nil || out != "cloudgear: pushed 3 entries to s3://bucket/app/\ncloudgear: pushed endpoints.json\n" {
		t.Fatalf("%q %v", out, err)
	}
	if text, ok := h.api.Text("app/endpoints.json"); !ok || text != `{"a":"b"}` {
		t.Fatalf("endpoints %q %v", text, ok)
	}
	h2 := &harness{t: t, api: h.api, dir: h.dir, opts: h.opts}
	h2.store = statestore.NewS3Store(statestore.S3Location{Bucket: "bucket", Prefix: "app/"}, h.api, statestore.S3Options{CachePath: filepath.Join(h.dir, "cache.json"), Warn: func(string) {}})
	if _, err := h2.run("push"); err == nil || err.Error() != "s3://bucket/app/ already holds state (3 entries); pass --force to overwrite it" {
		t.Fatalf("%v", err)
	}
	h2.opts.Force = true
	out, err = h2.run("push")
	if err != nil || !strings.HasPrefix(out, "cloudgear: pushed 3 entries to s3://bucket/app/ (replaced the existing remote state)\n") {
		t.Fatalf("%q %v", out, err)
	}
}

func TestPushFromAnUnsavedFileRemovesIt(t *testing.T) {
	h := newHarness(t)
	unsaved := filepath.Join(h.dir, UnsavedPrefix+".123")
	if err := os.WriteFile(unsaved, []byte(stateText(1)), 0o644); err != nil {
		t.Fatal(err)
	}
	h.opts.From = unsaved
	out, err := h.run("push")
	if err != nil || !strings.Contains(out, "pushed 1 entries") || !strings.Contains(out, "removed ") {
		t.Fatalf("%q %v", out, err)
	}
	if _, err := os.Stat(unsaved); err == nil {
		t.Fatal("the unsaved file was kept")
	}
}

func TestPushRefusesAStateOfAnotherProject(t *testing.T) {
	h := newHarness(t)
	h.opts.Project = "other"
	if err := os.WriteFile(h.opts.StatePath, []byte(stateText(1)), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := h.run("push"); err == nil || !strings.Contains(err.Error(), `belongs to project "app" (aws), config is "other" (aws)`) {
		t.Fatalf("%v", err)
	}
}

func TestPull(t *testing.T) {
	h := newHarness(t)
	if _, err := h.run("pull"); err == nil || err.Error() != "No state at s3://bucket/app/state.json" {
		t.Fatalf("%v", err)
	}
	h.api.Set("app/state.json", stateText(2))
	out, err := h.run("pull")
	if err != nil || !strings.Contains(out, "cloudgear: pulled state from s3://bucket/app/ -> ") || !strings.HasSuffix(out, "the remote has no endpoints.json; the local one was removed\n") {
		t.Fatalf("%q %v", out, err)
	}
	if text, _ := os.ReadFile(filepath.Join(h.dir, "state.json")); string(text) != stateText(2) {
		t.Fatalf("state not mirrored: %q", text)
	}
	h.api.Set("app/endpoints.json", `{"x":1}`)
	out, err = h.run("pull")
	if err != nil || !strings.Contains(out, "cloudgear: pulled endpoints -> ") {
		t.Fatalf("%q %v", out, err)
	}
	if text, _ := os.ReadFile(filepath.Join(h.dir, "endpoints.json")); string(text) != `{"x":1}` {
		t.Fatalf("endpoints %q", text)
	}
}

func TestUnlock(t *testing.T) {
	h := newHarness(t)
	out, err := h.run("unlock")
	if err != nil || out != "cloudgear: s3://bucket/app/ is not locked\n" {
		t.Fatalf("%q %v", out, err)
	}
	h.api.Set("app/state.lock", `{"id":"1","holder":"them@host","command":"apply","since":"then","pid":7}`)
	out, err = h.run("unlock")
	if err == nil || !strings.HasPrefix(err.Error(), "Refusing to remove the lock without --force") || out != "cloudgear: lock held by them@host since then (command apply)\n" {
		t.Fatalf("%q %v", out, err)
	}
	h.opts.Force = true
	out, err = h.run("unlock")
	if err != nil || out != "cloudgear: lock held by them@host since then (command apply)\ncloudgear: lock removed\n" {
		t.Fatalf("%q %v", out, err)
	}
	if _, ok := h.api.Text("app/state.lock"); ok {
		t.Fatal("the lock is still there")
	}
}
