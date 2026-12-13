package sitesync

import (
	"context"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"testing"

	"github.com/elaous/cloudgear/cli/internal/site"
)

type memoryTarget struct {
	mu      sync.Mutex
	objects map[string]string
	deleted []string
}

func (m *memoryTarget) Put(_ context.Context, file site.File, body []byte) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.objects[file.Key] = string(body)
	return nil
}

func (m *memoryTarget) DeleteKeys(_ context.Context, keys []string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.deleted = append(m.deleted, keys...)
	for _, k := range keys {
		delete(m.objects, k)
	}
	return nil
}

func writeSite(t *testing.T, root string, files map[string]string) map[string]string {
	t.Helper()
	dir := filepath.Join(root, "dist")
	_ = os.RemoveAll(dir)
	for name, body := range files {
		path := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	listed, err := site.List(dir, site.Rules{}, root)
	if err != nil {
		t.Fatal(err)
	}
	return map[string]string{"site_dir": "dist", "site_files_hash": site.Hash(listed), "site_prune": "true"}
}

func TestSyncUploadsChangesAndPrunes(t *testing.T) {
	root := t.TempDir()
	target := &memoryTarget{objects: map[string]string{}}
	options := writeSite(t, root, map[string]string{"index.html": "<h1>", "a/b.css": "b{}"})
	manifest := Manifest{}
	if err := Sync(context.Background(), target, options, root, manifest); err != nil {
		t.Fatal(err)
	}
	if len(target.objects) != 2 || len(manifest) != 2 {
		t.Fatalf("%v %v", target.objects, manifest)
	}
	options = writeSite(t, root, map[string]string{"index.html": "<h2>"})
	if err := Sync(context.Background(), target, options, root, manifest); err != nil {
		t.Fatal(err)
	}
	if target.objects["index.html"] != "<h2>" || strings.Join(target.deleted, ",") != "a/b.css" || len(manifest) != 1 {
		t.Fatalf("%v %v %v", target.objects, target.deleted, manifest)
	}
}

func TestSyncRefusesAChangedSite(t *testing.T) {
	root := t.TempDir()
	options := writeSite(t, root, map[string]string{"index.html": "x"})
	if err := os.WriteFile(filepath.Join(root, "dist", "index.html"), []byte("y"), 0o644); err != nil {
		t.Fatal(err)
	}
	err := Sync(context.Background(), &memoryTarget{objects: map[string]string{}}, options, root, Manifest{})
	if err == nil || !strings.Contains(err.Error(), "changed since the config was generated") {
		t.Fatalf("got %v", err)
	}
}

func TestManifestRoundTripAndOutput(t *testing.T) {
	m := Manifest{"b": "2", "a": "1"}
	value, present := m.Output(false)
	if !present || value != `{"a":"1","b":"2"}` {
		t.Fatalf("%q", value)
	}
	back, err := ReadManifest(value)
	if err != nil || back["b"] != "2" {
		t.Fatalf("%v %v", back, err)
	}
	if v, present := (Manifest{}).Output(true); !present || v != "" {
		t.Fatal("an emptied manifest must clear the output")
	}
	if _, present := (Manifest{}).Output(false); present {
		t.Fatal("nothing to record")
	}
	if _, err := ReadManifest(`{"a":1}`); err == nil || !strings.Contains(err.Error(), "is damaged") {
		t.Fatalf("got %v", err)
	}
}

func TestInBatchesStopsAfterAFailure(t *testing.T) {
	var mu sync.Mutex
	var ran []int
	err := InBatches([]int{1, 2, 3, 4, 5}, 1, func(n int) error {
		mu.Lock()
		defer mu.Unlock()
		ran = append(ran, n)
		if n == 2 {
			return os.ErrInvalid
		}
		return nil
	})
	sort.Ints(ran)
	if err != os.ErrInvalid || len(ran) != 2 {
		t.Fatalf("%v %v", err, ran)
	}
}

func TestSyncFilesKeepsRemovedKeysUnlessPruning(t *testing.T) {
	root := t.TempDir()
	options := writeSite(t, root, map[string]string{"index.html": "<h1>"})
	files, err := ReadFiles(options, root)
	if err != nil {
		t.Fatal(err)
	}
	target := &memoryTarget{objects: map[string]string{}}
	manifest := Manifest{"old.txt": "x"}
	if err := SyncFiles(context.Background(), target, files, false, manifest); err != nil {
		t.Fatal(err)
	}
	if len(target.deleted) != 0 || manifest["old.txt"] != "x" || manifest["index.html"] != Fingerprint(files[0]) {
		t.Fatalf("%v %v", target.deleted, manifest)
	}
	if err := SyncFiles(context.Background(), target, files, true, manifest); err != nil {
		t.Fatal(err)
	}
	if strings.Join(target.deleted, ",") != "old.txt" || len(manifest) != 1 {
		t.Fatalf("%v %v", target.deleted, manifest)
	}
}

func TestDiscardDeletesManifestAndWantedKeys(t *testing.T) {
	root := t.TempDir()
	options := writeSite(t, root, map[string]string{"a.txt": "a", "b.txt": "b"})
	files, err := ReadFiles(options, root)
	if err != nil {
		t.Fatal(err)
	}
	target := &memoryTarget{objects: map[string]string{"a.txt": "a", "b.txt": "b", "stray": "x"}}
	if err := Discard(context.Background(), target, files, Manifest{"stray": "f"}); err != nil {
		t.Fatal(err)
	}
	if strings.Join(target.deleted, ",") != "a.txt,b.txt,stray" || len(target.objects) != 0 {
		t.Fatalf("%v %v", target.deleted, target.objects)
	}
}
