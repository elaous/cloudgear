package policyfiles

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestPlanRefusesPathsOutsideTheDirectory(t *testing.T) {
	_, err := Plan(t.TempDir(), []File{{Path: "../escape.json", Content: "x"}})
	if err == nil || !strings.Contains(err.Error(), "outside") {
		t.Fatal(err)
	}
}

func TestPlanMergesIdenticalFilesAndRejectsConflicts(t *testing.T) {
	dir := t.TempDir()
	targets, err := Plan(dir, []File{{"a.json", "1"}, {"a.json", "1"}, {"b.json", "2"}})
	if err != nil || len(targets) != 2 {
		t.Fatal(targets, err)
	}
	if _, err := Plan(dir, []File{{"a.json", "1"}, {"a.json", "2"}}); err == nil {
		t.Fatal("expected conflict")
	}
}

func TestWriteReportsNewChangedAndUnchanged(t *testing.T) {
	dir := t.TempDir()
	var log []string
	say := func(m string) { log = append(log, m) }
	files := []File{{"p/role.json", "one"}}
	if err := Write(dir, files, say); err != nil {
		t.Fatal(err)
	}
	if err := Write(dir, files, say); err != nil {
		t.Fatal(err)
	}
	if err := Write(dir, []File{{"p/role.json", "two"}}, say); err != nil {
		t.Fatal(err)
	}
	text := strings.Join(log, "\n")
	for _, want := range []string{"wrote", "is unchanged", "overwrote"} {
		if !strings.Contains(text, want) {
			t.Fatalf("missing %q in %s", want, text)
		}
	}
	got, err := os.ReadFile(filepath.Join(dir, "p", "role.json"))
	if err != nil || string(got) != "two" {
		t.Fatal(string(got), err)
	}
}

func TestPlanRefusesAPlantedSymlinkOutOfTheDirectory(t *testing.T) {
	dir, outside := t.TempDir(), t.TempDir()
	if err := os.Symlink(outside, filepath.Join(dir, "link")); err != nil {
		t.Skip(err)
	}
	if _, err := Plan(dir, []File{{"link/role.json", "x"}}); err == nil {
		t.Fatal("followed the symlink")
	}
	if err := Write(dir, []File{{"link/role.json", "x"}}, func(string) {}); err == nil {
		t.Fatal("wrote through the symlink")
	}
	if _, err := os.Stat(filepath.Join(outside, "role.json")); err == nil {
		t.Fatal("file landed outside")
	}
}

func TestWriteRefusesAFileSymlinkOutOfTheDirectory(t *testing.T) {
	dir, outside := t.TempDir(), t.TempDir()
	if err := os.WriteFile(filepath.Join(outside, "role.json"), []byte("keep"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(outside, "role.json"), filepath.Join(dir, "role.json")); err != nil {
		t.Skip(err)
	}
	if err := Write(dir, []File{{"role.json", "x"}}, func(string) {}); err == nil {
		t.Fatal("wrote through a file symlink")
	}
	got, _ := os.ReadFile(filepath.Join(outside, "role.json"))
	if string(got) != "keep" {
		t.Fatal(string(got))
	}
}

func TestWriteWithoutDirectoryWritesNothing(t *testing.T) {
	if err := Write("", []File{{"a", "b"}}, func(string) { t.Fatal("logged") }); err != nil {
		t.Fatal(err)
	}
}
