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

func TestStringAnnotationParsingStopsAtTheDeadline(t *testing.T) {
	root := t.TempDir()
	entry := filepath.Join(root, "setup.py")
	if err := os.WriteFile(entry, []byte("def f(a: \"int\"):\n    pass\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	p, err := Load(root, entry)
	if err != nil {
		t.Fatal(err)
	}
	var str *Node
	p.Entry.Root.Walk(func(n *Node) bool {
		if n.Type == "string" && str == nil {
			str = n
		}
		return true
	})
	p.spend.deadline = time.Now().Add(-time.Second)
	w := &walker{p: p}
	if _, ok := w.parseAnnotationString(str); ok || w.err == nil || !strings.Contains(w.err.Error(), "took longer") {
		t.Fatalf("got %v", w.err)
	}
}
