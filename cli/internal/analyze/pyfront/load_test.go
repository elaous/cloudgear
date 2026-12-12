package pyfront

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestLoadStopsAtTheDeadline(t *testing.T) {
	old := loadTimeout
	loadTimeout = time.Nanosecond
	defer func() { loadTimeout = old }()
	root := t.TempDir()
	entry := filepath.Join(root, "setup.py")
	if err := os.WriteFile(entry, []byte("x = 1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(root, entry); err == nil || !strings.Contains(err.Error(), "took longer") {
		t.Fatalf("got %v", err)
	}
}
