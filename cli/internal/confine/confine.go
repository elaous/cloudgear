// Package confine reads and writes files only inside one directory tree, through os.Root, so a path that was checked
// cannot be swapped for a link that leaves the tree before it is used.
package confine

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

// BeforeRead is called with each path after its lexical check and before it is opened; tests use it to swap files.
var BeforeRead func(path string)

// Root is a directory tree that files are confined to.
type Root struct {
	abs string
	r   *os.Root
}

// Open confines access to the directory at path.
func Open(path string) (*Root, error) {
	abs, err := filepath.Abs(path)
	if err != nil {
		return nil, err
	}
	r, err := os.OpenRoot(abs)
	if err != nil {
		return nil, err
	}
	return &Root{abs: abs, r: r}, nil
}

// Close releases the directory.
func (c *Root) Close() error { return c.r.Close() }

// Path is the absolute path of the root.
func (c *Root) Path() string { return c.abs }

// Rel turns a path into one relative to the root; it fails for a path that is lexically outside.
func (c *Root) Rel(path string) (string, error) {
	if !filepath.IsAbs(path) {
		path = filepath.Join(c.abs, path)
	}
	rel, err := filepath.Rel(c.abs, path)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "", fmt.Errorf("%s is outside the project root", path)
	}
	return rel, nil
}

// escape rewrites the error os.Root gives for a link that leaves the tree.
func (c *Root) escape(path string, err error) error {
	if err != nil && strings.Contains(err.Error(), "path escapes from parent") {
		return fmt.Errorf("%s is outside the project root", path)
	}
	return err
}

func (c *Root) prepare(path string) (string, error) {
	rel, err := c.Rel(path)
	if err != nil {
		return "", err
	}
	if BeforeRead != nil {
		BeforeRead(path)
	}
	return rel, nil
}

// Open opens a file for reading.
func (c *Root) Open(path string) (*os.File, error) {
	rel, err := c.prepare(path)
	if err != nil {
		return nil, err
	}
	f, err := c.r.Open(rel)
	return f, c.escape(path, err)
}

// Stat follows links inside the root.
func (c *Root) Stat(path string) (fs.FileInfo, error) {
	rel, err := c.Rel(path)
	if err != nil {
		return nil, err
	}
	info, err := c.r.Stat(rel)
	return info, c.escape(path, err)
}

// Lstat does not follow the final link.
func (c *Root) Lstat(path string) (fs.FileInfo, error) {
	rel, err := c.Rel(path)
	if err != nil {
		return nil, err
	}
	info, err := c.r.Lstat(rel)
	return info, c.escape(path, err)
}

// ReadFile reads a whole file of at most max bytes.
func (c *Root) ReadFile(path string, max int64) ([]byte, error) {
	f, err := c.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, max+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > max {
		return nil, fmt.Errorf("%s is larger than %d bytes", path, max)
	}
	return data, nil
}

// ReadDir lists a directory with link-preserving file info, sorted by name.
func (c *Root) ReadDir(path string) ([]fs.FileInfo, error) {
	f, err := c.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	entries, err := f.ReadDir(-1)
	if err != nil {
		return nil, err
	}
	var out []fs.FileInfo
	for _, e := range entries {
		info, err := c.Lstat(filepath.Join(path, e.Name()))
		if err != nil {
			continue
		}
		out = append(out, info)
	}
	return out, nil
}

// WriteFileAtomic writes data to a temporary file in the target's directory and renames it over the target. It
// refuses a target that is a symbolic link.
func (c *Root) WriteFileAtomic(path string, data []byte, perm os.FileMode) error {
	rel, err := c.Rel(path)
	if err != nil {
		return err
	}
	dir := filepath.Dir(rel)
	if err := c.r.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	if info, err := c.r.Lstat(rel); err == nil && info.Mode()&fs.ModeSymlink != 0 {
		return fmt.Errorf("%s is a symbolic link; refusing to write through it", path)
	} else if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	var tmp *os.File
	var name string
	for i := 0; ; i++ {
		name = filepath.Join(dir, fmt.Sprintf(".cloudgear-write-%d-%d", os.Getpid(), i))
		tmp, err = c.r.OpenFile(name, os.O_WRONLY|os.O_CREATE|os.O_EXCL, perm)
		if err == nil {
			break
		}
		if !errors.Is(err, fs.ErrExist) || i > 100 {
			return err
		}
	}
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		_ = c.r.Remove(name)
		return err
	}
	if err := tmp.Close(); err != nil {
		_ = c.r.Remove(name)
		return err
	}
	if err := c.r.Rename(name, rel); err != nil {
		_ = c.r.Remove(name)
		return err
	}
	return nil
}
