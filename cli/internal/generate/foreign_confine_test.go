package generate

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/elaous/cloudgear/cli/internal/analyze"
	"github.com/elaous/cloudgear/cli/internal/confine"
)

func TestCopyForeignZipReadsOnlyInsideItsRoot(t *testing.T) {
	root, outside := t.TempDir(), t.TempDir()
	inside := filepath.Join(root, "app.zip")
	if err := os.WriteFile(inside, []byte("zip"), 0o644); err != nil {
		t.Fatal(err)
	}
	secret := filepath.Join(outside, "secret.zip")
	if err := os.WriteFile(secret, []byte("secret"), 0o644); err != nil {
		t.Fatal(err)
	}
	build := t.TempDir()
	file, _, size, err := copyForeignZip(&analyze.Foreign{Zip: inside, Root: root}, "fn", build)
	if err != nil || size != 3 {
		t.Fatalf("%v %d", err, size)
	}
	if got, _ := os.ReadFile(file); string(got) != "zip" {
		t.Fatalf("copied %q", got)
	}
	if _, _, _, err := copyForeignZip(&analyze.Foreign{Zip: secret, Root: root}, "fn2", build); err == nil || !strings.Contains(err.Error(), "outside the project root") {
		t.Fatalf("a zip outside the root was copied: %v", err)
	}
	link := filepath.Join(root, "link.zip")
	if err := os.Symlink(secret, link); err != nil {
		t.Skip("symbolic links are not available")
	}
	if _, _, _, err := copyForeignZip(&analyze.Foreign{Zip: link, Root: root}, "fn3", build); err == nil {
		t.Fatal("a linked zip outside the root was copied")
	}
}

func TestCopyForeignZipRejectsASwapBetweenCheckAndRead(t *testing.T) {
	root, outside := t.TempDir(), t.TempDir()
	inside := filepath.Join(root, "app.zip")
	if err := os.WriteFile(inside, []byte("zip"), 0o644); err != nil {
		t.Fatal(err)
	}
	secret := filepath.Join(outside, "secret.zip")
	if err := os.WriteFile(secret, []byte("secret"), 0o644); err != nil {
		t.Fatal(err)
	}
	swap := confine.WithBeforeRead(func(path string) {
		_ = os.Remove(path)
		_ = os.Symlink(secret, path)
	})
	if _, _, _, err := copyForeignZip(&analyze.Foreign{Zip: inside, Root: root}, "fn", t.TempDir(), swap); err == nil {
		t.Fatal("a zip swapped for an outside link was copied")
	}
}

func TestCopyForeignZipWritesInsideTheRootNotThroughALinkedBuildDirectory(t *testing.T) {
	root, outside := t.TempDir(), t.TempDir()
	zipPath := filepath.Join(root, "app.zip")
	if err := os.WriteFile(zipPath, []byte("zip"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(root, ".cloudgear"), 0o755); err != nil {
		t.Fatal(err)
	}
	build := filepath.Join(root, ".cloudgear", "build")
	if err := os.Symlink(outside, build); err != nil {
		t.Skip("symbolic links are not available")
	}
	if _, _, _, err := copyForeignZip(&analyze.Foreign{Zip: zipPath, Root: root}, "fn", build); err == nil {
		t.Fatal("wrote through a linked build directory")
	}
	if entries, _ := os.ReadDir(outside); len(entries) != 0 {
		t.Fatalf("the outside directory was written: %v", entries)
	}
}

func TestCopyForeignZipWritesAnOrdinaryBuildDirectoryInsideTheRoot(t *testing.T) {
	root := t.TempDir()
	zipPath := filepath.Join(root, "app.zip")
	if err := os.WriteFile(zipPath, []byte("zip"), 0o644); err != nil {
		t.Fatal(err)
	}
	build := filepath.Join(root, ".cloudgear", "build")
	file, _, _, err := copyForeignZip(&analyze.Foreign{Zip: zipPath, Root: root}, "fn", build)
	if err != nil {
		t.Fatal(err)
	}
	if got, _ := os.ReadFile(file); string(got) != "zip" {
		t.Fatalf("copied %q", got)
	}
	elsewhere := filepath.Join(t.TempDir(), "build")
	if _, _, _, err := copyForeignZip(&analyze.Foreign{Zip: zipPath, Root: root}, "fn", elsewhere); err != nil {
		t.Fatalf("a build directory outside the project was refused: %v", err)
	}
}
