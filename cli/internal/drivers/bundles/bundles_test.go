package bundles

import (
	"archive/zip"
	"bytes"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/elaous/cloudgear/cli/internal/bundle"
	"github.com/elaous/cloudgear/cli/internal/config"
)

func setup(t *testing.T) (string, *config.Function) {
	t.Helper()
	dir := t.TempDir()
	out := filepath.Join(dir, ".cloudgear", "fn")
	if err := os.MkdirAll(filepath.Join(out, IncludedDir, "views"), 0o755); err != nil {
		t.Fatal(err)
	}
	must := func(err error) {
		if err != nil {
			t.Fatal(err)
		}
	}
	must(os.WriteFile(filepath.Join(out, "index.mjs"), []byte("export const handler = 1"), 0o644))
	must(os.WriteFile(filepath.Join(out, IncludedDir, "views", "a.html"), []byte("<a>"), 0o644))
	must(os.WriteFile(filepath.Join(out, IncludedDir, "b.txt"), []byte("b"), 0o644))
	sum, err := bundle.HashBundle(filepath.Join(out, "index.mjs"), filepath.Join(out, IncludedDir), []string{"views/a.html", "b.txt"})
	must(err)
	return dir, &config.Function{PhysicalName: "fn", Include: []string{"views/a.html", "b.txt"}, Bundle: config.Bundle{Path: ".cloudgear/fn/index.mjs", SHA256: sum}}
}

func TestReadBundleVerifiesHashAndKeepsIncludedFiles(t *testing.T) {
	dir, fn := setup(t)
	r := NewReader(dir)
	if _, err := r.ReadIncluded(fn); err == nil || !strings.Contains(err.Error(), "has not been verified yet") {
		t.Fatalf("got %v", err)
	}
	index, err := r.ReadBundle(fn)
	if err != nil || string(index) != "export const handler = 1" {
		t.Fatalf("%q %v", index, err)
	}
	files, err := r.ReadIncluded(fn)
	if err != nil || len(files) != 2 || files[0].Name != "views/a.html" || string(files[1].Data) != "b" {
		t.Fatalf("%v %v", files, err)
	}
}

func TestReadBundleRejectsChangedContent(t *testing.T) {
	dir, fn := setup(t)
	if err := os.WriteFile(filepath.Join(dir, ".cloudgear", "fn", IncludedDir, "b.txt"), []byte("changed"), 0o644); err != nil {
		t.Fatal(err)
	}
	_, err := NewReader(dir).ReadBundle(fn)
	if err == nil || err.Error() != ".cloudgear/fn/index.mjs does not match the config's sha256; re-run `cloudgear generate`" {
		t.Fatalf("got %v", err)
	}
	fn.Bundle.Archive = true
	_, err = NewReader(dir).ReadBundle(fn)
	if err == nil || !strings.Contains(err.Error(), "set the config's bundle sha256 to the SHA-256 of the zip") {
		t.Fatalf("got %v", err)
	}
}

func TestReadBundleRejectsEscapingInclude(t *testing.T) {
	dir, fn := setup(t)
	fn.Include = []string{"../index.mjs"}
	_, err := NewReader(dir).ReadBundle(fn)
	if err == nil || !strings.Contains(err.Error(), "is outside the function's files") {
		t.Fatalf("got %v", err)
	}
}

func TestReadBundleRefusesAbsoluteBundlePath(t *testing.T) {
	dir, fn := setup(t)
	fn.Bundle.Path = filepath.Join(dir, fn.Bundle.Path)
	_, err := NewReader(dir).ReadBundle(fn)
	if err == nil || !strings.Contains(err.Error(), "must be relative") {
		t.Fatalf("got %v", err)
	}
}

func TestReadBundleRefusesLinkedFiles(t *testing.T) {
	for _, target := range []string{"index.mjs", filepath.Join(IncludedDir, "b.txt")} {
		dir, fn := setup(t)
		path := filepath.Join(dir, ".cloudgear", "fn", target)
		outside := filepath.Join(t.TempDir(), "secret")
		if err := os.WriteFile(outside, []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.Remove(path); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(outside, path); err != nil {
			t.Skip("symlinks unavailable")
		}
		if _, err := NewReader(dir).ReadBundle(fn); err == nil {
			t.Fatalf("a link at %s must be refused", target)
		}
	}
}

func TestReadBundleRefusesBundleOutsideConfigDir(t *testing.T) {
	dir, fn := setup(t)
	fn.Bundle.Path = "../elsewhere/index.mjs"
	if _, err := NewReader(dir).ReadBundle(fn); err == nil || !strings.Contains(err.Error(), "outside") {
		t.Fatalf("got %v", err)
	}
}

func TestZipIsDeterministicAndReadable(t *testing.T) {
	files := []File{{"index.mjs", []byte("code")}, {"package.json", []byte("{}")}}
	a, err := Zip(files)
	if err != nil {
		t.Fatal(err)
	}
	b, _ := Zip(files)
	if !bytes.Equal(a, b) {
		t.Fatal("zip is not deterministic")
	}
	zr, err := zip.NewReader(bytes.NewReader(a), int64(len(a)))
	if err != nil || len(zr.File) != 2 {
		t.Fatalf("%v", err)
	}
	rc, _ := zr.File[0].Open()
	data, _ := io.ReadAll(rc)
	if zr.File[0].Name != "index.mjs" || string(data) != "code" || zr.File[0].Modified.Year() != 1980 {
		t.Fatalf("%s %q %v", zr.File[0].Name, data, zr.File[0].Modified)
	}
}

func TestHashContentsOrdersIncludedFilesByUTF16LikeHashBundle(t *testing.T) {
	dir := t.TempDir()
	files := t.TempDir()
	names := []string{"\U0001F600.txt", "Ａ.txt", "b.txt"}
	var contents []File
	for _, name := range names {
		if err := os.WriteFile(filepath.Join(files, name), []byte(name), 0o644); err != nil {
			t.Fatal(err)
		}
		contents = append(contents, File{Name: name, Data: []byte(name)})
	}
	index := filepath.Join(dir, "index.mjs")
	if err := os.WriteFile(index, []byte("main"), 0o644); err != nil {
		t.Fatal(err)
	}
	want, err := bundle.HashBundle(index, files, names)
	if err != nil {
		t.Fatal(err)
	}
	if got := hashContents([]byte("main"), contents); got != want {
		t.Fatalf("got %s want %s", got, want)
	}
}
