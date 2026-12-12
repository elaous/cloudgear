//go:build unix

package analyze

import (
	"os"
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

func TestPythonRefusesNonRegularEntryInitAndPyproject(t *testing.T) {
	for name, tc := range map[string]struct {
		files map[string]string
		fifo  string
	}{
		"entry":     {map[string]string{}, "setup.py"},
		"init":      {map[string]string{"setup.py": pyHeader + "import pkg\n", "pkg/other.py": ""}, "pkg/__init__.py"},
		"pyproject": {map[string]string{"setup.py": pyHeader}, "pyproject.toml"},
	} {
		t.Run(name, func(t *testing.T) {
			root := pyProject(t, tc.files)
			if err := os.MkdirAll(filepath.Dir(filepath.Join(root, tc.fifo)), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := syscall.Mkfifo(filepath.Join(root, tc.fifo), 0o600); err != nil {
				t.Skip(err)
			}
			done := make(chan error, 1)
			go func() {
				if name == "pyproject" {
					_, err := NewPython(root).ProjectName(root)
					done <- err
					return
				}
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
		})
	}
}
