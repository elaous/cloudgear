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

// runtimeOf is the Lambda runtime of a function; a foreign handler runs the runtime it declares, and is a Go binary on
// the custom runtime when it declares none.
func runtimeOf(prof *profile, fn *analyze.Function) string {
	if fn.Foreign != nil {
		if fn.Foreign.Runtime != "" {
			return fn.Foreign.Runtime
		}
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
	file = filepath.Join(dir, "function.zip")
	if foreign.Root == "" {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return "", "", 0, err
		}
		if err := os.WriteFile(file, data, 0o644); err != nil {
			return "", "", 0, err
		}
	} else if err := writeConfined(foreign.Root, buildDir, file, data, fsOptions); err != nil {
		return "", "", 0, err
	}
	hash := sha256.Sum256(data)
	return file, hex.EncodeToString(hash[:]), int64(len(data)), nil
}

// writeConfined writes file through the project root when the build directory is inside it, so a linked build
// directory cannot lead outside. A build directory elsewhere was chosen by the user with --config; it is confined to
// itself.
func writeConfined(projectRoot, buildDir, file string, data []byte, fsOptions []confine.Option) error {
	root, err := confine.Open(projectRoot, fsOptions...)
	if err != nil {
		return err
	}
	if _, err := root.Rel(buildDir); err != nil {
		root.Close()
		if err := os.MkdirAll(buildDir, 0o755); err != nil {
			return err
		}
		if root, err = confine.Open(buildDir, fsOptions...); err != nil {
			return err
		}
	}
	defer root.Close()
	return root.WriteFileAtomic(file, data, 0o644)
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
