package config

import (
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Every config the TypeScript generator wrote must decode.
func TestDecodeRecordedConfigs(t *testing.T) {
	count := 0
	filepath.WalkDir("../../../tests/oracle", func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(path, ".prototxt") {
			return err
		}
		count++
		raw, _ := os.ReadFile(path)
		if _, err := Decode(string(raw)); err != nil {
			t.Errorf("%s: %v", path, err)
		}
		return nil
	})
	if count < 100 {
		t.Fatalf("only %d goldens", count)
	}
}
