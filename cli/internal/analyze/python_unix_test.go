//go:build unix

package analyze

import (
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

func TestPythonRefusesANonRegularSetupModule(t *testing.T) {
	root := pyProject(t, map[string]string{"setup.py": pyHeader + "import helper\n"}, "setup.py")
	if err := syscall.Mkfifo(filepath.Join(root, "helper.py"), 0o600); err != nil {
		t.Skip(err)
	}
	done := make(chan error, 1)
	go func() {
		_, err := analyzePython(root, Input{})
		done <- err
	}()
	select {
	case err := <-done:
		if err == nil || !strings.Contains(err.Error(), "not a regular file") {
			t.Fatalf("got %v", err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("blocked on a FIFO")
	}
}
