package confine

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestReadsInsideAndRejectsLinksOutside(t *testing.T) {
	root, outside := t.TempDir(), t.TempDir()
	_ = os.WriteFile(filepath.Join(root, "a.txt"), []byte("hi"), 0o644)
	_ = os.WriteFile(filepath.Join(outside, "secret"), []byte("no"), 0o644)
	c, err := Open(root)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	if got, err := c.ReadFile(filepath.Join(root, "a.txt"), 10); err != nil || string(got) != "hi" {
		t.Fatalf("%q %v", got, err)
	}
	if _, err := c.ReadFile(filepath.Join(root, "a.txt"), 1); err == nil || !strings.Contains(err.Error(), "larger than") {
		t.Fatalf("size cap: %v", err)
	}
	if _, err := c.ReadFile(filepath.Join(root, "..", "x"), 10); err == nil {
		t.Fatal("a lexical escape was read")
	}
	if err := os.Symlink(filepath.Join(outside, "secret"), filepath.Join(root, "link")); err != nil {
		t.Skip("symbolic links are not available")
	}
	if _, err := c.ReadFile(filepath.Join(root, "link"), 10); err == nil {
		t.Fatal("an escaping link was read")
	}
}

func TestASwapBetweenCheckAndReadIsRejected(t *testing.T) {
	root, outside := t.TempDir(), t.TempDir()
	file := filepath.Join(root, "main.go")
	_ = os.WriteFile(file, []byte("package main"), 0o644)
	_ = os.WriteFile(filepath.Join(outside, "secret"), []byte("no"), 0o644)
	c, _ := Open(root, WithBeforeRead(func(path string) {
		_ = os.Remove(path)
		_ = os.Symlink(filepath.Join(outside, "secret"), path)
	}))
	defer c.Close()
	if _, err := c.ReadFile(file, 100); err == nil {
		t.Fatal("a file swapped for an escaping link was read")
	}
}

func TestWriteFileAtomic(t *testing.T) {
	root, outside := t.TempDir(), t.TempDir()
	c, _ := Open(root)
	defer c.Close()
	target := filepath.Join(root, "sub", "app.zip")
	if err := c.WriteFileAtomic(target, []byte("one"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := c.WriteFileAtomic(target, []byte("two"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got, _ := os.ReadFile(target); string(got) != "two" {
		t.Fatalf("%q", got)
	}
	if entries, _ := os.ReadDir(filepath.Dir(target)); len(entries) != 1 {
		t.Fatalf("temporary files left: %v", entries)
	}
	if err := c.WriteFileAtomic(filepath.Join(root, "..", "evil"), []byte("x"), 0o644); err == nil {
		t.Fatal("wrote outside the root")
	}
	if err := os.Symlink(outside, filepath.Join(root, "dirlink")); err == nil {
		if err := c.WriteFileAtomic(filepath.Join(root, "dirlink", "app.zip"), []byte("x"), 0o644); err == nil {
			t.Fatal("wrote through a directory link")
		}
		if entries, _ := os.ReadDir(outside); len(entries) != 0 {
			t.Fatalf("outside was written: %v", entries)
		}
	}
	victim := filepath.Join(outside, "victim")
	_ = os.WriteFile(victim, []byte("keep"), 0o644)
	if err := os.Symlink(victim, filepath.Join(root, "app.zip")); err == nil {
		if err := c.WriteFileAtomic(filepath.Join(root, "app.zip"), []byte("x"), 0o644); err == nil {
			t.Fatal("wrote over a symlink target")
		}
		if got, _ := os.ReadFile(victim); string(got) != "keep" {
			t.Fatal("the link target changed")
		}
	}
}

func TestReadDirIsSortedByName(t *testing.T) {
	root := t.TempDir()
	for _, n := range []string{"c", "a", "b", "B", "10", "9"} {
		_ = os.WriteFile(filepath.Join(root, n), nil, 0o644)
	}
	c, _ := Open(root)
	defer c.Close()
	infos, err := c.ReadDir(root)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, i := range infos {
		got = append(got, i.Name())
	}
	if strings.Join(got, ",") != "10,9,B,a,b,c" {
		t.Fatalf("order: %v", got)
	}
}

func TestAnAbsoluteLinkInsideTheRootIsRefusedAndNamed(t *testing.T) {
	root := t.TempDir()
	_ = os.WriteFile(filepath.Join(root, "real.txt"), []byte("x"), 0o644)
	link := filepath.Join(root, "abs.txt")
	if err := os.Symlink(filepath.Join(root, "real.txt"), link); err != nil {
		t.Skip("symbolic links are not available")
	}
	c, _ := Open(root)
	defer c.Close()
	_, err := c.ReadFile(link, 10)
	if err == nil || !strings.Contains(err.Error(), "absolute target") || !strings.Contains(err.Error(), link) {
		t.Fatalf("error: %v", err)
	}
}
