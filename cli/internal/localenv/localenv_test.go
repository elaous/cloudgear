package localenv

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func write(t *testing.T, text string) string {
	file := filepath.Join(t.TempDir(), "local.env")
	if err := os.WriteFile(file, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
	return file
}

func read(t *testing.T, file string) string {
	data, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func TestCreatesTheFileWithRequiredSetAndOptionalCommented(t *testing.T) {
	file := filepath.Join(t.TempDir(), "sub", "local.env")
	update, err := Apply(file, []string{"A", "B"}, []string{"C"})
	if err != nil {
		t.Fatal(err)
	}
	if !update.Created || !reflect.DeepEqual(update.Added, []string{"A", "B", "C"}) {
		t.Fatalf("%+v", update)
	}
	want := header + "\nA=\nB=\n# C=\n"
	if got := read(t, file); got != want {
		t.Fatalf("%q", got)
	}
	info, _ := os.Stat(file)
	if info.Mode().Perm() != 0o600 {
		t.Fatalf("mode %v", info.Mode())
	}
}

func TestKeepsExistingLinesAndAddsOnlyMissingNames(t *testing.T) {
	file := write(t, "A=1\n# B=\nAB=2\nexport  D = x\n")
	update, _ := Apply(file, []string{"A", "B", "C", "D", "A.B"}, nil)
	if !reflect.DeepEqual(update.Added, []string{"C", "A.B"}) {
		t.Fatalf("%+v", update)
	}
	want := "A=1\n# B=\nAB=2\nexport  D = x\n\n" + header + "\nC=\nA.B=\n"
	if got := read(t, file); got != want {
		t.Fatalf("%q", got)
	}
}

func TestRunningTwiceChangesNothingAndTheHeaderAppearsOnce(t *testing.T) {
	file := write(t, "")
	_, _ = Apply(file, []string{"A"}, nil)
	first := read(t, file)
	update, _ := Apply(file, []string{"A"}, nil)
	if len(update.Added) != 0 || read(t, file) != first {
		t.Fatalf("changed: %+v", update)
	}
	_, _ = Apply(file, []string{"A", "B"}, nil)
	if strings.Count(read(t, file), header) != 1 {
		t.Fatalf("%q", read(t, file))
	}
}

func TestBOMIsKeptAndWindowsLineEndingsFollow(t *testing.T) {
	file := write(t, "\ufeffA=1\r\nB=2")
	update, _ := Apply(file, []string{"A", "C"}, nil)
	if !reflect.DeepEqual(update.Added, []string{"C"}) {
		t.Fatalf("%+v", update)
	}
	want := "\ufeffA=1\r\nB=2\r\n\r\n" + header + "\r\nC=\r\n"
	if got := read(t, file); got != want {
		t.Fatalf("%q", got)
	}
}

func TestInvalidNamesAreSkippedAndADirectoryIsAnError(t *testing.T) {
	file := filepath.Join(t.TempDir(), "local.env")
	update, _ := Apply(file, []string{"OK", "bad name"}, []string{"1x"})
	if !reflect.DeepEqual(update.Skipped, []string{"bad name", "1x"}) || !reflect.DeepEqual(update.Added, []string{"OK"}) {
		t.Fatalf("%+v", update)
	}
	if _, err := Apply(t.TempDir(), []string{"A"}, nil); err == nil {
		t.Fatal("a directory was accepted")
	}
	none := filepath.Join(t.TempDir(), "none.env")
	if _, err := Apply(none, nil, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(none); err == nil {
		t.Fatal("nothing needed but a file was created")
	}
}
