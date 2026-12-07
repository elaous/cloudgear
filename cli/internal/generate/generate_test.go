package generate

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/elaous/cloudgear/cli/internal/analyze"
)

func TestProjectName(t *testing.T) {
	dir := t.TempDir()
	if got, err := projectName(analyze.NewTypeScript(nil), dir); err != nil || got != filepath.Base(dir) {
		t.Fatalf("no package.json: %q %v", got, err)
	}
	write := func(text string) {
		if err := os.WriteFile(filepath.Join(dir, "package.json"), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write(`{"name": "@scope/My App"}`)
	if got, err := projectName(analyze.NewTypeScript(nil), dir); err != nil || got != "@scope/My App" {
		t.Fatalf("named: %q %v", got, err)
	}
	if got := sanitizeProject("@scope/My App"); got != "scope-my-app" {
		t.Fatalf("sanitize: %q", got)
	}
	write(`{"name": ""}`)
	if got, _ := projectName(analyze.NewTypeScript(nil), dir); got != filepath.Base(dir) {
		t.Fatalf("empty name falls back to the directory: %q", got)
	}
	write(`{"name": 5}`)
	if got, _ := projectName(analyze.NewTypeScript(nil), dir); got != filepath.Base(dir) {
		t.Fatalf("a non-string name falls back to the directory: %q", got)
	}
	write(`{ not json`)
	var u *analyze.Unsupported
	if _, err := projectName(analyze.NewTypeScript(nil), dir); !errors.As(err, &u) {
		t.Fatalf("an unreadable package.json must be declined, got %v", err)
	}
	if got := sanitizeProject(""); got != "app" {
		t.Fatalf("an empty project name is %q", got)
	}
}

func TestSanitizeAndFitName(t *testing.T) {
	if got := sanitizeName("a b/c"); got != "a-b-c" {
		t.Fatalf("%q", got)
	}
	if got := sanitizeName("---"); got != "fn" {
		t.Fatalf("%q", got)
	}
	long := "oracle-" + string(make([]byte, 0))
	for len(long) < 70 {
		long += "x"
	}
	got := fitName(long, 64)
	if len(got) != 64 || got[:55] != long[:55] || got[55] != '-' {
		t.Fatalf("fitName: %q", got)
	}
	if fitName("short", 64) != "short" {
		t.Fatal("a short name is kept")
	}
}
