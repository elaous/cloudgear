package aws

import (
	"archive/zip"
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/elaous/cloudgear/cli/internal/bundle"
	"github.com/elaous/cloudgear/cli/internal/config"
)

// IncludedFile is a file a function includes, by its path inside the function's files.
type IncludedFile struct {
	Name string
	Data []byte
}

// FunctionBundle is a function's bundle file and the files it includes, already checked against the config's sha256.
type FunctionBundle struct {
	Index    []byte
	Included []IncludedFile
}

// BundleReader reads a function's bundle. It stands in for the shared bundles helper until that exists.
type BundleReader interface {
	Read(fn *config.Function) (FunctionBundle, error)
}

// fileBundles reads bundles from the paths the config names, relative to its directory.
type fileBundles struct{ configDir string }

func includedPath(filesDir, rel string) (string, error) {
	resolved := filepath.Join(filesDir, rel)
	within, err := filepath.Rel(filesDir, resolved)
	if err != nil || within == "." || within == ".." || strings.HasPrefix(within, ".."+string(filepath.Separator)) || filepath.IsAbs(within) {
		return "", fmt.Errorf("Included file %q is outside the function's files", rel)
	}
	return resolved, nil
}

func (b fileBundles) Read(fn *config.Function) (FunctionBundle, error) {
	var file string
	if filepath.IsAbs(fn.Bundle.Path) {
		file = fn.Bundle.Path
	} else {
		file = filepath.Join(b.configDir, fn.Bundle.Path)
	}
	filesDir := filepath.Join(filepath.Dir(file), bundle.IncludedDir)
	index, err := os.ReadFile(file)
	if err != nil {
		return FunctionBundle{}, err
	}
	var included []IncludedFile
	for _, rel := range fn.Include {
		path, err := includedPath(filesDir, rel)
		if err != nil {
			return FunctionBundle{}, err
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return FunctionBundle{}, err
		}
		included = append(included, IncludedFile{Name: rel, Data: data})
	}
	sum, err := bundle.HashBundle(file, filesDir, fn.Include)
	if err != nil {
		return FunctionBundle{}, err
	}
	if sum != fn.Bundle.SHA256 {
		if fn.Bundle.Archive {
			return FunctionBundle{}, fmt.Errorf("%s does not match the config's sha256; set the config's bundle sha256 to the SHA-256 of the zip (`generate` does not write archive functions)", fn.Bundle.Path)
		}
		return FunctionBundle{}, fmt.Errorf("%s does not match the config's sha256; re-run `cloudgear generate`", fn.Bundle.Path)
	}
	return FunctionBundle{Index: index, Included: included}, nil
}

// codeFor is the zip a function is uploaded as: a finished zip goes up as it is; a script bundle becomes index.mjs
// beside its included files.
func (c *clients) codeFor(fn *config.Function) ([]byte, error) {
	read, err := c.bundles.Read(fn)
	if err != nil {
		return nil, err
	}
	if fn.Bundle.Archive {
		return read.Index, nil
	}
	return zipFiles(append([]IncludedFile{{Name: "index.mjs", Data: read.Index}}, read.Included...))
}

func zipFiles(files []IncludedFile) ([]byte, error) {
	var buf bytes.Buffer
	w := zip.NewWriter(&buf)
	for _, f := range files {
		h := &zip.FileHeader{Name: f.Name, Method: zip.Deflate, Modified: time.Date(1980, 1, 1, 0, 0, 0, 0, time.UTC)}
		h.SetMode(0o644)
		entry, err := w.CreateHeader(h)
		if err != nil {
			return nil, err
		}
		if _, err := entry.Write(f.Data); err != nil {
			return nil, err
		}
	}
	if err := w.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}
