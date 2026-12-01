package site

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestBuildRunsInDirAndStreamsOutput(t *testing.T) {
	dir := t.TempDir()
	var out bytes.Buffer
	if err := Build("echo hello && touch built && test \"$MARK\" = x", dir, []string{"MARK=x"}, &out); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, "built")); err != nil {
		t.Fatal("the command did not run in the directory")
	}
	if !strings.Contains(out.String(), "hello") {
		t.Fatalf("output not streamed: %q", out.String())
	}
}

func TestBuildFailureNamesExitStatus(t *testing.T) {
	err := Build("exit 3", t.TempDir(), nil, &bytes.Buffer{})
	if err == nil || err.Error() != "site build failed (exit 3): exit 3" {
		t.Fatalf("got %v", err)
	}
}

func TestValidBuildCommand(t *testing.T) {
	for command, want := range map[string]bool{"npm run build": true, "  ": false, "a\nb": false, "": false, strings.Repeat("x", 4097): false, strings.Repeat("x", 4096): true} {
		if got := ValidBuildCommand(command); got != want {
			t.Errorf("ValidBuildCommand(%.20q) = %v", command, got)
		}
	}
}
