package generate

import (
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"

	"github.com/elaous/cloudgear/cli/internal/analyze"
)

// runtimeOf is the Lambda runtime of a function; a foreign handler is a Go binary on the custom runtime.
func runtimeOf(prof *profile, fn *analyze.Function) string {
	if fn.Foreign != nil {
		return "provided.al2023"
	}
	return prof.runtime
}

// copyForeignZip puts the zip in the build directory and returns its path and SHA-256.
func copyForeignZip(foreign *analyze.Foreign, name, buildDir string) (file, sum string, size int64, err error) {
	data, err := os.ReadFile(foreign.Zip)
	if err != nil {
		return "", "", 0, err
	}
	dir := filepath.Join(buildDir, name)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", "", 0, err
	}
	file = filepath.Join(dir, "function.zip")
	if err := os.WriteFile(file, data, 0o644); err != nil {
		return "", "", 0, err
	}
	hash := sha256.Sum256(data)
	return file, hex.EncodeToString(hash[:]), int64(len(data)), nil
}
