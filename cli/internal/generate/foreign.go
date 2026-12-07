package generate

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"

	"github.com/elaous/cloudgear/cli/internal/analyze"
	"github.com/elaous/cloudgear/cli/internal/confine"
)

// runtimeOf is the Lambda runtime of a function; a foreign handler is a Go binary on the custom runtime.
func runtimeOf(prof *profile, fn *analyze.Function) string {
	if fn.Foreign != nil {
		return "provided.al2023"
	}
	return prof.runtime
}

// maxZipBytes is the unzipped limit of a function package, which also bounds the zip.
const maxZipBytes = 250 << 20

// copyForeignZip puts the zip in the build directory and returns its path and SHA-256.
func copyForeignZip(foreign *analyze.Foreign, name, buildDir string, fsOptions ...confine.Option) (file, sum string, size int64, err error) {
	data, err := readForeignZip(foreign, fsOptions)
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

// readForeignZip reads the zip, through foreign.Root when it is set.
func readForeignZip(foreign *analyze.Foreign, fsOptions []confine.Option) ([]byte, error) {
	tooLarge := fmt.Errorf("%s is larger than %d MB, the most a function package may hold", foreign.Zip, maxZipBytes>>20)
	if foreign.Root == "" {
		info, err := os.Stat(foreign.Zip)
		if err != nil {
			return nil, err
		}
		if info.Size() > maxZipBytes {
			return nil, tooLarge
		}
		return os.ReadFile(foreign.Zip)
	}
	root, err := confine.Open(foreign.Root, fsOptions...)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	info, err := root.Stat(foreign.Zip)
	if err != nil {
		return nil, err
	}
	if info.Size() > maxZipBytes {
		return nil, tooLarge
	}
	return root.ReadFile(foreign.Zip, maxZipBytes)
}
