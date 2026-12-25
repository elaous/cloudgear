package statestore

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/elaous/cloudgear/cli/internal/jsonx"
	"github.com/elaous/cloudgear/cli/internal/state"
)

var ctx = context.Background()

const bucket = "state.example.org"

func testLocation() S3Location { return S3Location{Bucket: bucket, Prefix: "storefront-app/"} }

func stateWith(name string) *state.State {
	st := state.New("p", "aws")
	st.Put(state.Entry{Key: "@aws.S3." + name, Kind: "resource", Type: "@aws.S3", Name: name, PhysicalName: name, Spec: jsonx.Object{}, Outputs: jsonx.Object{}})
	return st
}

type warnings struct{ list []string }

func (w *warnings) add(m string) { w.list = append(w.list, m) }

func newStore(f *fakeS3, cache string, w *warnings) *S3Store {
	return NewS3Store(testLocation(), f, S3Options{CachePath: cache, Warn: w.add, Holder: "me@host"})
}

func TestParseS3Location(t *testing.T) {
	ok := map[string]S3Location{
		"s3://state.example.org/storefront-app/": {Bucket: bucket, Prefix: "storefront-app/"},
		"s3://state.example.org/storefront-app":  {Bucket: bucket, Prefix: "storefront-app/"},
		"s3://state.example.org/a/b/":           {Bucket: bucket, Prefix: "a/b/"},
		"s3://my-bucket":                          {Bucket: "my-bucket"},
		"s3://my-bucket/":                         {Bucket: "my-bucket"},
		"s3://my-bucket/p?region=us-east-1":       {Bucket: "my-bucket", Prefix: "p/", Region: "us-east-1"},
	}
	for in, want := range ok {
		got, err := ParseS3Location(in)
		if err != nil || got != want {
			t.Errorf("%s: %+v %v, want %+v", in, got, err, want)
		}
	}
	bad := map[string]string{
		"s3:///prefix": "no bucket", "s3://": "no bucket", "s3://my-bucket/a/../b": `".."`, "s3://my-bucket/..": `".."`,
		"s3://my-bucket/a//b": "empty", "https://my-bucket/p": "s3:// scheme", "gs://my-bucket/p": "s3:// scheme",
		"my-bucket/p": "s3://<bucket>", "s3://My_Bucket/p": "invalid bucket", "s3://my-bucket/p?colour=red": "unknown option",
		"s3://my-bucket/p?region=": "empty region",
	}
	for in, want := range bad {
		if _, err := ParseS3Location(in); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v, want %q", in, err, want)
		}
	}
}

func TestLoadSave(t *testing.T) {
	f := newFake()
	w := &warnings{}
	s := newStore(f, "", w)
	if err := s.Save(ctx, stateWith("a")); err == nil || !strings.Contains(err.Error(), "not read") {
		t.Fatalf("save before load: %v", err)
	}
	st, version, err := s.Load(ctx, "p", "aws")
	if err != nil || version != "" || len(st.Entries) != 0 {
		t.Fatalf("empty load: %v", err)
	}
	if err := s.Save(ctx, stateWith("a")); err != nil {
		t.Fatal(err)
	}
	if f.objects["storefront-app/state.json"] != state.Serialize(stateWith("a")) {
		t.Fatal("stored text differs")
	}
	if err := s.Save(ctx, stateWith("b")); err != nil {
		t.Fatalf("second save uses the new etag: %v", err)
	}
	other := newStore(f, "", w)
	got, v, err := other.Load(ctx, "p", "aws")
	if err != nil || v == "" || got.Entries[0].Key != "@aws.S3.b" {
		t.Fatalf("reload: %v %+v", err, got)
	}
	if _, _, err := newStore(f, "", w).Load(ctx, "other", "aws"); err == nil || !strings.Contains(err.Error(), "s3://state.example.org/storefront-app/state.json belongs to project") {
		t.Fatalf("project mismatch: %v", err)
	}
}

func TestSaveDetectsConcurrentChange(t *testing.T) {
	f := newFake()
	w := &warnings{}
	a, b := newStore(f, "", w), newStore(f, "", w)
	a.Load(ctx, "p", "aws")
	a.Save(ctx, stateWith("a"))
	b.Load(ctx, "p", "aws")
	a.Save(ctx, stateWith("x"))
	if err := b.Save(ctx, stateWith("y")); err == nil || err.Error() != StateChanged {
		t.Fatalf("got %v", err)
	}
}

func TestSaveWithSameTextAfterConflictSucceeds(t *testing.T) {
	f := newFake()
	s := newStore(f, "", &warnings{})
	s.Load(ctx, "p", "aws")
	// The write lands but the response is lost; the retry sees a failed precondition.
	f.failPut = func(key string, attempt int) error {
		if key == "storefront-app/state.json" && attempt == 1 {
			f.set(key, state.Serialize(stateWith("a")))
			return ErrPreconditionFailed
		}
		return nil
	}
	if err := s.Save(ctx, stateWith("a")); err != nil {
		t.Fatal(err)
	}
	if s.Version() != f.etags["storefront-app/state.json"] {
		t.Fatal("etag not taken from the stored object")
	}
}

func TestSaveRetriesOneConflict(t *testing.T) {
	f := newFake()
	s := newStore(f, "", &warnings{})
	s.Load(ctx, "p", "aws")
	f.failPut = func(key string, attempt int) error {
		if attempt == 1 {
			return ErrConflict
		}
		return nil
	}
	if err := s.Save(ctx, stateWith("a")); err != nil {
		t.Fatal(err)
	}
	f.failPut = func(string, int) error { return ErrConflict }
	if err := s.Save(ctx, stateWith("b")); err == nil || err.Error() != StateChanged {
		t.Fatalf("persistent conflict: %v", err)
	}
}

func TestSaveAfterRemoteDelete(t *testing.T) {
	f := newFake()
	s := newStore(f, "", &warnings{})
	s.Load(ctx, "p", "aws")
	s.Save(ctx, stateWith("a"))
	delete(f.objects, "storefront-app/state.json")
	delete(f.etags, "storefront-app/state.json")
	if err := s.Save(ctx, stateWith("b")); err == nil || err.Error() != StateDeleted {
		t.Fatalf("got %v", err)
	}
}

func TestErrorHints(t *testing.T) {
	f := newFake()
	s := newStore(f, "", &warnings{})
	f.getErr = func(string) error { return ErrNoSuchBucket }
	if _, _, err := s.Load(ctx, "p", "aws"); err == nil || !strings.Contains(err.Error(), "bucket state.example.org does not exist; cloudgear does not create it") {
		t.Fatalf("no bucket: %v", err)
	}
	f.getErr = func(string) error { return ErrAccessDenied }
	_, _, err := s.Load(ctx, "p", "aws")
	if err == nil || !strings.Contains(err.Error(), "Access denied to s3://state.example.org/storefront-app/state.json") || !errors.Is(err, ErrAccessDenied) {
		t.Fatalf("denied: %v", err)
	}
}

func TestLock(t *testing.T) {
	f := newFake()
	w := &warnings{}
	s := newStore(f, "", w)
	release, err := s.Lock(ctx, LockRequest{Command: "apply"})
	if err != nil {
		t.Fatal(err)
	}
	info := parseLockInfo(f.objects["storefront-app/state.lock"])
	if info == nil || info.Holder != "me@host" || info.Command != "apply" || len(info.ID) != 36 || !strings.HasSuffix(info.Since, "Z") {
		t.Fatalf("lock content: %+v", info)
	}
	_, err = newStore(f, "", w).Lock(ctx, LockRequest{Command: "destroy"})
	if err == nil || !strings.Contains(err.Error(), "state is locked by me@host since") || !strings.Contains(err.Error(), "cloudgear state unlock --force") {
		t.Fatalf("contention: %v", err)
	}
	if err := release(ctx); err != nil {
		t.Fatal(err)
	}
	if _, ok := f.objects["storefront-app/state.lock"]; ok {
		t.Fatal("lock not removed")
	}
	if err := release(ctx); err != nil || len(w.list) != 0 {
		t.Fatalf("second release must do nothing: %v %v", err, w.list)
	}
}

func TestLockSurvivesALostResponse(t *testing.T) {
	f := newFake()
	s := newStore(f, "", &warnings{})
	// The write lands but the client sees a conflict; the stored lock is ours.
	f.failPut = func(key string, attempt int) error {
		if strings.HasSuffix(key, "state.lock") && attempt == 1 {
			f.set(key, (&LockInfo{ID: s.lastLockID, Holder: "me@host", Command: "x", Since: "t", PID: 1}).json())
			return ErrConflict
		}
		return nil
	}
	if _, err := s.Lock(ctx, LockRequest{Command: "x"}); err != nil {
		t.Fatalf("a lock that landed must count: %v", err)
	}
}

func TestReleaseLeavesAForeignLockAlone(t *testing.T) {
	f := newFake()
	w := &warnings{}
	s := newStore(f, "", w)
	release, _ := s.Lock(ctx, LockRequest{Command: "apply"})
	f.set("storefront-app/state.lock", (&LockInfo{ID: "other", Holder: "you@box", Command: "apply", Since: "t", PID: 1}).json())
	release(ctx)
	if _, ok := f.objects["storefront-app/state.lock"]; !ok {
		t.Fatal("foreign lock removed")
	}
	if len(w.list) != 1 || !strings.Contains(w.list[0], "is now held by you@box since t (command apply); it was left alone") {
		t.Fatalf("warnings: %v", w.list)
	}
}

func TestReleaseWarnsWhenAlreadyRemoved(t *testing.T) {
	f := newFake()
	w := &warnings{}
	s := newStore(f, "", w)
	release, _ := s.Lock(ctx, LockRequest{Command: "apply"})
	delete(f.objects, "storefront-app/state.lock")
	release(ctx)
	if len(w.list) != 1 || !strings.Contains(w.list[0], "was already removed before this run released it") {
		t.Fatalf("warnings: %v", w.list)
	}
}

func TestForceUnlock(t *testing.T) {
	f := newFake()
	s := newStore(f, "", &warnings{})
	if info, err := s.ForceUnlock(ctx); info != nil || err != nil {
		t.Fatalf("no lock: %v %v", info, err)
	}
	f.set("storefront-app/state.lock", "not json")
	info, err := s.ForceUnlock(ctx)
	if err != nil || info == nil || info.Holder != "unknown" {
		t.Fatalf("unreadable lock: %+v %v", info, err)
	}
	s.Lock(ctx, LockRequest{Command: "apply"})
	info, _ = s.ForceUnlock(ctx)
	if info.Holder != "me@host" {
		t.Fatalf("%+v", info)
	}
}

func TestLockCommandIsTruncated(t *testing.T) {
	f := newFake()
	s := newStore(f, "", &warnings{})
	s.Lock(ctx, LockRequest{Command: strings.Repeat("x", 300)})
	if got := parseLockInfo(f.objects["storefront-app/state.lock"]).Command; len(got) != 200 {
		t.Fatalf("%d", len(got))
	}
	if got := truncateUTF16("a😀b", 2); got != "a�" {
		t.Errorf("surrogate split gives %q", got)
	}
}

func TestEndpoints(t *testing.T) {
	f := newFake()
	s := newStore(f, "", &warnings{})
	if got, err := s.ReadEndpoints(ctx); got != nil || err != nil {
		t.Fatal(got, err)
	}
	text := `{"a":1}`
	s.SaveEndpoints(ctx, &text)
	got, _ := s.ReadEndpoints(ctx)
	if got == nil || *got != text {
		t.Fatal("endpoints not stored")
	}
	s.SaveEndpoints(ctx, nil)
	if got, _ := s.ReadEndpoints(ctx); got != nil {
		t.Fatal("endpoints not removed")
	}
}

func TestMirrorAndMarker(t *testing.T) {
	dir := t.TempDir()
	cache := filepath.Join(dir, "state.json")
	f := newFake()
	s := newStore(f, cache, &warnings{})
	s.Load(ctx, "p", "aws")
	s.Save(ctx, stateWith("a"))
	b, _ := os.ReadFile(cache)
	if string(b) != state.Serialize(stateWith("a")) {
		t.Fatal("cache not mirrored")
	}
	marker := ReadRemoteMarker(dir)
	if marker == nil || marker.Location != "s3://state.example.org/storefront-app/" || marker.SHA256 != sha256Hex(string(b)) || marker.ETag != s.Version() {
		t.Fatalf("marker: %+v", marker)
	}
	if err := (LocalStore{File: cache}).Save(stateWith("z")); err == nil || !strings.Contains(err.Error(), "uses remote state at s3://state.example.org/storefront-app/") {
		t.Fatalf("local store over a remote directory: %v", err)
	}
	os.WriteFile(filepath.Join(dir, MarkerFile), []byte("{"), 0o644)
	if err := (LocalStore{File: cache}).Save(stateWith("z")); err == nil || !strings.Contains(err.Error(), "cannot be read") {
		t.Fatalf("unreadable marker: %v", err)
	}
}

func backups(dir string) []string {
	m, _ := filepath.Glob(filepath.Join(dir, "state.json.pre-remote*"))
	return m
}

func TestDifferingLocalCopyIsBackedUp(t *testing.T) {
	dir := t.TempDir()
	cache := filepath.Join(dir, "state.json")
	os.WriteFile(cache, []byte(state.Serialize(stateWith("local"))), 0o644)
	f := newFake()
	f.set("storefront-app/state.json", state.Serialize(stateWith("remote")))
	w := &warnings{}
	s := newStore(f, cache, w)
	if _, _, err := s.Load(ctx, "p", "aws"); err != nil {
		t.Fatal(err)
	}
	if len(backups(dir)) != 1 || len(w.list) != 1 || !strings.Contains(w.list[0], "differs from the remote state") || !strings.Contains(w.list[0], "kept as state.json.pre-remote-") {
		t.Fatalf("backups %v warnings %v", backups(dir), w.list)
	}
	if b, _ := os.ReadFile(cache); string(b) != state.Serialize(stateWith("remote")) {
		t.Fatal("cache not replaced")
	}
	// A second load finds the mirror intact and stays quiet.
	s2 := newStore(f, cache, w)
	s2.Load(ctx, "p", "aws")
	if len(backups(dir)) != 1 || len(w.list) != 1 {
		t.Fatalf("second load: backups %v warnings %v", backups(dir), w.list)
	}
}

func TestLocalCopyWithTheSameContentIsNotBackedUp(t *testing.T) {
	dir := t.TempDir()
	cache := filepath.Join(dir, "state.json")
	remote := state.Serialize(stateWith("a"))
	os.WriteFile(cache, []byte(strings.ReplaceAll(remote, "\n", "\r\n")), 0o644)
	f := newFake()
	f.set("storefront-app/state.json", remote)
	w := &warnings{}
	newStore(f, cache, w).Load(ctx, "p", "aws")
	if len(backups(dir)) != 0 || len(w.list) != 0 {
		t.Fatalf("backups %v warnings %v", backups(dir), w.list)
	}
}

func TestLocalEntriesWithAnEmptyRemote(t *testing.T) {
	dir := t.TempDir()
	cache := filepath.Join(dir, "state.json")
	os.WriteFile(cache, []byte(state.Serialize(stateWith("a"))), 0o644)
	f := newFake()
	w := &warnings{}
	s := newStore(f, cache, w)
	s.Load(ctx, "p", "aws")
	if s.UnpushedLocalEntries != 1 || len(w.list) != 1 || !strings.Contains(w.list[0], "holds 1 entries but s3://state.example.org/storefront-app/ holds no state") {
		t.Fatalf("%d %v", s.UnpushedLocalEntries, w.list)
	}
	// With the marker present the remote was deleted after a mirror.
	f2 := newFake()
	w2 := &warnings{}
	s2 := newStore(f2, cache, w2)
	writeMarker(dir, RemoteMarker{Location: s2.Describe(), SHA256: sha256Hex(state.Serialize(stateWith("a")))})
	s2.Load(ctx, "p", "aws")
	if len(w2.list) != 1 || !strings.Contains(w2.list[0], "although state.json was mirrored from it") && !strings.Contains(w2.list[0], "was mirrored from it") {
		t.Fatalf("%v", w2.list)
	}
}

func TestPull(t *testing.T) {
	dir := t.TempDir()
	f := newFake()
	f.set("storefront-app/state.json", state.Serialize(stateWith("a")))
	f.set("storefront-app/endpoints.json", `{"x":1}`)
	s := newStore(f, "", &warnings{})
	had, err := s.Pull(ctx, dir)
	if err != nil || !had {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(filepath.Join(dir, "endpoints.json")); string(b) != `{"x":1}` {
		t.Fatal("endpoints not pulled")
	}
	if ReadRemoteMarker(dir) == nil {
		t.Fatal("no marker")
	}
	delete(f.objects, "storefront-app/endpoints.json")
	delete(f.etags, "storefront-app/endpoints.json")
	had, _ = newStore(f, "", &warnings{}).Pull(ctx, dir)
	if had {
		t.Fatal("endpoints reported")
	}
	if _, err := os.Stat(filepath.Join(dir, "endpoints.json")); !os.IsNotExist(err) {
		t.Fatal("stale endpoints kept")
	}
	empty := newStore(newFake(), "", &warnings{})
	if _, err := empty.Pull(ctx, dir); err == nil || !strings.Contains(err.Error(), "No state at s3://state.example.org/storefront-app/state.json") {
		t.Fatalf("empty pull: %v", err)
	}
}

func errorsIs(err, target error) bool { return errors.Is(err, target) }

func TestFailedBackupKeepsTheLocalState(t *testing.T) {
	dir := t.TempDir()
	cache := filepath.Join(dir, "state.json")
	local := state.Serialize(stateWith("local"))
	os.WriteFile(cache, []byte(local), 0o644)
	f := newFake()
	f.set("storefront-app/state.json", state.Serialize(stateWith("remote")))
	s := newStore(f, cache, &warnings{})
	s.writeBackup = func(string, string) error { return errors.New("disk full") }
	if _, _, err := s.Load(ctx, "p", "aws"); err == nil || !strings.Contains(err.Error(), "could not be backed up") {
		t.Fatalf("load: %v", err)
	}
	if b, _ := os.ReadFile(cache); string(b) != local {
		t.Fatal("local state was replaced although the backup failed")
	}
	// Pull must not overwrite it either.
	pullDir := t.TempDir()
	os.WriteFile(filepath.Join(pullDir, "state.json"), []byte(local), 0o644)
	p := newStore(f, "", &warnings{})
	p.writeBackup = func(string, string) error { return errors.New("disk full") }
	p.Pull(ctx, pullDir)
	if b, _ := os.ReadFile(filepath.Join(pullDir, "state.json")); string(b) != local {
		t.Fatal("pull replaced the local state")
	}
}

func TestLockIsCompactJSON(t *testing.T) {
	f := newFake()
	s := newStore(f, "", &warnings{})
	s.Lock(ctx, LockRequest{Command: "apply"})
	text := f.objects["storefront-app/state.lock"]
	if strings.Contains(text, "\n") || !strings.HasPrefix(text, `{"id":"`) || !strings.Contains(text, `","holder":"me@host","command":"apply","since":"`) {
		t.Fatalf("%s", text)
	}
}

func TestLockWithMissingFields(t *testing.T) {
	f := newFake()
	f.set("storefront-app/state.lock", `{"id":"x"}`)
	_, err := newStore(f, "", &warnings{}).Lock(ctx, LockRequest{Command: "a"})
	if err == nil || !strings.Contains(err.Error(), "undefined since undefined (command undefined)") {
		t.Fatalf("%v", err)
	}
}

func TestConcurrentReleaseRunsOnce(t *testing.T) {
	f := newFake()
	w := &warnings{}
	s := newStore(f, "", w)
	release, _ := s.Lock(ctx, LockRequest{Command: "a"})
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() { defer wg.Done(); release(ctx) }()
	}
	wg.Wait()
	if len(w.list) != 0 {
		t.Fatalf("a second release ran: %v", w.list)
	}
}

func TestReleaseCanBeRetriedAfterAReadFailure(t *testing.T) {
	f := newFake()
	s := newStore(f, "", &warnings{})
	release, _ := s.Lock(ctx, LockRequest{Command: "a"})
	f.getErr = func(string) error { return errors.New("network down") }
	if err := release(ctx); err == nil {
		t.Fatal("expected the read failure")
	}
	f.getErr = nil
	if err := release(ctx); err != nil {
		t.Fatal(err)
	}
	if _, ok := f.objects["storefront-app/state.lock"]; ok {
		t.Fatal("lock leaked")
	}
}

func TestHintedErrorsAreClean(t *testing.T) {
	f := newFake()
	s := newStore(f, "", &warnings{})
	f.getErr = func(string) error {
		return classifiedFor(ErrNoSuchBucket, "operation error S3: GetObject, NoSuchBucket")
	}
	_, _, err := s.Load(ctx, "p", "aws")
	if err == nil || err.Error() != "The bucket state.example.org does not exist; cloudgear does not create it" {
		t.Fatalf("%v", err)
	}
}

func classifiedFor(sentinel error, text string) error {
	return &classified{sentinel: sentinel, cause: errors.New(text)}
}

func TestQueryParsingLikeURLSearchParams(t *testing.T) {
	if loc, err := ParseS3Location("s3://my-bucket/p?region=us%2Deast-1"); err != nil || loc.Region != "us-east-1" {
		t.Fatalf("%+v %v", loc, err)
	}
	if _, err := ParseS3Location("s3://my-bucket/p?colour=%zz"); err == nil || !strings.Contains(err.Error(), `unknown option "colour"`) {
		t.Fatalf("%v", err)
	}
	if loc, err := ParseS3Location("s3://my-bucket/p?region=a;b"); err != nil || loc.Region != "a;b" {
		t.Fatalf("%+v %v", loc, err)
	}
}
