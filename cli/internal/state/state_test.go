package state

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

const oracle = "../../../tests/oracle-state"

func read(t *testing.T, name string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(oracle, name))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestRoundTripsTypeScriptState(t *testing.T) {
	for _, name := range []string{"empty", "resources", "function"} {
		text := read(t, name+".json")
		st, err := Parse(text, "state.json", "p", "aws")
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if got := Serialize(st); got != text {
			t.Errorf("%s differs:\n%s", name, got)
		}
	}
}

func TestParseMatchesTypeScript(t *testing.T) {
	results, _ := filepath.Glob(filepath.Join(oracle, "*.result"))
	if len(results) < 10 {
		t.Fatalf("only %d cases", len(results))
	}
	for _, path := range results {
		name := strings.TrimSuffix(filepath.Base(path), ".result")
		t.Run(name, func(t *testing.T) {
			want := strings.TrimSpace(read(t, name+".result"))
			st, err := Parse(read(t, name+".json"), "state.json", "p", "aws")
			if want != "ok" {
				if err == nil || "error: "+err.Error() != want {
					t.Fatalf("got %v, want %s", err, want)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if got := Serialize(st); got != read(t, name+".roundtrip") {
				t.Fatalf("load then save differs from TypeScript:\n%s", got)
			}
		})
	}
}

func TestEntries(t *testing.T) {
	text := read(t, "resources.json")
	st, _ := Parse(text, "state.json", "p", "aws")
	e, ok := st.Lookup("@aws.S3.a")
	if !ok || !e.Imported || e.Deps == nil || len(e.Deps) != 0 {
		t.Fatalf("entry: %+v", e)
	}
	st.Delete("@aws.S3.b")
	if len(st.Entries) != 1 {
		t.Fatal("delete")
	}
}

func TestLoadSaveAtomic(t *testing.T) {
	file := filepath.Join(t.TempDir(), "sub", "state.json")
	st, err := Load(file, "p", "aws")
	if err != nil || len(st.Entries) != 0 {
		t.Fatalf("missing file: %v", err)
	}
	text := read(t, "function.json")
	full, _ := Parse(text, "x", "p", "aws")
	if err := Save(file, full); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(file); string(b) != text {
		t.Fatal("saved bytes differ")
	}
	if _, err := os.Stat(file + ".tmp"); !os.IsNotExist(err) {
		t.Fatal("temp file left behind")
	}
}

func TestFileModes(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Windows has no POSIX modes")
	}
	assertMode := func(file string, want os.FileMode) {
		t.Helper()
		info, err := os.Stat(file)
		if err != nil {
			t.Fatal(err)
		}
		if mode := info.Mode().Perm(); mode != want {
			t.Fatalf("mode %o, want %o", mode, want)
		}
	}
	file := filepath.Join(t.TempDir(), "state.json")
	for _, leftover := range []string{file, file + ".tmp"} {
		if err := os.WriteFile(leftover, []byte("{}"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := Save(file, New("p", "aws")); err != nil {
		t.Fatal(err)
	}
	assertMode(file, 0o600)
	shared := filepath.Join(filepath.Dir(file), "endpoints.json")
	if err := WriteSharedFileAtomic(shared, "{}"); err != nil {
		t.Fatal(err)
	}
	assertMode(shared, 0o644)
}
