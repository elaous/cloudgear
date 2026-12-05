//go:build !windows

package shellcmd

import (
	"strings"
	"testing"
)

func TestCommandRunsALineThroughTheShell(t *testing.T) {
	out, err := Command(`echo "a b" && echo $((1+2))`).Output()
	if err != nil || strings.TrimSpace(string(out)) != "a b\n3" {
		t.Fatalf("%q %v", out, err)
	}
}
