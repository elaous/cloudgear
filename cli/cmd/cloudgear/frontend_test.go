package main

import (
	"testing"

	"github.com/elaous/cloudgear/cli/internal/analyze/tsfront"
)

func TestFrontendForPicksTheLanguageByExtension(t *testing.T) {
	p := tsfront.NewProject()
	for entry, want := range map[string]string{"setup.ts": "typescript", "setup.go": "go", "setup.py": "python"} {
		if got := frontendFor(entry, p).Language(); got != want {
			t.Errorf("%s: %q, want %q", entry, got, want)
		}
	}
}
