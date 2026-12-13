// Package bundles reads a function's built code and the files it includes, checking them against the config's sha256.
package bundles

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"unicode/utf16"

	"github.com/elaous/cloudgear/cli/internal/config"
	"github.com/elaous/cloudgear/cli/internal/confine"
)

const (
	IncludedDir  = "files"
	maxFileBytes = 256 << 20
)

type File struct {
	Name string
	Data []byte
}

type Reader struct {
	configDir string
	mu        sync.Mutex
	verified  map[string][]File
}

func NewReader(configDir string) *Reader {
	return &Reader{configDir: configDir, verified: map[string][]File{}}
}

func (r *Reader) ReadBundle(fn *config.Function) ([]byte, error) {
	if filepath.IsAbs(fn.Bundle.Path) {
		return nil, fmt.Errorf("Bundle path %q must be relative to the config directory", fn.Bundle.Path)
	}
	root, err := confine.Open(r.configDir)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	file := filepath.Join(r.configDir, fn.Bundle.Path)
	filesDir := filepath.Join(filepath.Dir(file), IncludedDir)
	index, err := readRegular(root, file)
	if err != nil {
		return nil, err
	}
	files := make([]File, 0, len(fn.Include))
	for _, rel := range fn.Include {
		path, err := includedPath(filesDir, rel)
		if err != nil {
			return nil, err
		}
		data, err := readRegular(root, path)
		if err != nil {
			return nil, err
		}
		files = append(files, File{Name: rel, Data: data})
	}
	if hashContents(index, files) != fn.Bundle.SHA256 {
		if fn.Bundle.Archive {
			return nil, fmt.Errorf("%s does not match the config's sha256; set the config's bundle sha256 to the SHA-256 of the zip (`generate` does not write archive functions)", fn.Bundle.Path)
		}
		return nil, fmt.Errorf("%s does not match the config's sha256; re-run `cloudgear generate`", fn.Bundle.Path)
	}
	r.mu.Lock()
	r.verified[fn.PhysicalName] = files
	r.mu.Unlock()
	return index, nil
}

func (r *Reader) ReadIncluded(fn *config.Function) ([]File, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	files, ok := r.verified[fn.PhysicalName]
	if !ok {
		return nil, fmt.Errorf("%s: its bundle has not been verified yet", fn.PhysicalName)
	}
	return files, nil
}

func readRegular(root *confine.Root, path string) ([]byte, error) {
	info, err := root.Lstat(path)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, fmt.Errorf("%s is not a regular file; links are not followed", path)
	}
	return root.ReadFile(path, maxFileBytes)
}

func includedPath(filesDir, rel string) (string, error) {
	resolved := filepath.Join(filesDir, rel)
	within, err := filepath.Rel(filesDir, resolved)
	if err != nil || within == "." || within == ".." || strings.HasPrefix(within, ".."+string(filepath.Separator)) || filepath.IsAbs(within) {
		return "", fmt.Errorf("Included file %q is outside the function's files", rel)
	}
	return resolved, nil
}

func utf16Less(a, b string) bool {
	x, y := utf16.Encode([]rune(a)), utf16.Encode([]rune(b))
	for i := 0; i < len(x) && i < len(y); i++ {
		if x[i] != y[i] {
			return x[i] < y[i]
		}
	}
	return len(x) < len(y)
}

func hashContents(index []byte, files []File) string {
	h := sha256.New()
	h.Write(index)
	sorted := append([]File{}, files...)
	sort.SliceStable(sorted, func(i, j int) bool { return utf16Less(sorted[i].Name, sorted[j].Name) })
	for _, f := range sorted {
		h.Write([]byte("\x00" + f.Name + "\x00"))
		h.Write(f.Data)
	}
	return hex.EncodeToString(h.Sum(nil))
}
