package confine

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// Within reports whether path, with symbolic links resolved, is inside root. For a path that does not exist the
// deepest existing ancestor is resolved and the rest is appended. It returns the path under the unresolved root with
// every link and ".." resolved, which callers MUST use from then on.
func Within(root, path string) (string, error) {
	absRoot, err := filepath.Abs(root)
	if err != nil {
		return "", err
	}
	realRoot := absRoot
	if resolved, err := filepath.EvalSymlinks(absRoot); err == nil {
		realRoot = resolved
	}
	target := path
	if !filepath.IsAbs(target) {
		if target, err = filepath.Abs(target); err != nil {
			return "", err
		}
	}
	var tail []string
	resolved := ""
	for existing := target; ; {
		r, err := filepath.EvalSymlinks(existing)
		if err == nil {
			resolved = r
			break
		}
		if !os.IsNotExist(err) {
			return "", err
		}
		seg := filepath.Base(existing)
		if seg == ".." {
			return "", fmt.Errorf("%s goes through \"..\" after a missing directory", path)
		}
		tail = append([]string{seg}, tail...)
		parent := filepath.Dir(existing)
		if parent == existing {
			return "", fmt.Errorf("%s does not exist", path)
		}
		existing = parent
	}
	resolved = filepath.Join(append([]string{resolved}, tail...)...)
	rel, err := filepath.Rel(realRoot, resolved)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) || filepath.IsAbs(rel) {
		return "", fmt.Errorf("%s is outside the project root", path)
	}
	if err := rootAgrees(absRoot, target); err != nil {
		return "", err
	}
	return filepath.Join(absRoot, rel), nil
}

// rootAgrees makes within refuse what os.Root refuses, such as a link with an absolute target, so the two checks
// give one answer. It stats the deepest existing ancestor of the path as given, links unresolved.
func rootAgrees(root, path string) error {
	c, err := Open(root)
	if err != nil {
		return err
	}
	defer c.Close()
	if _, err := c.Rel(path); err != nil {
		return nil
	}
	for p := path; ; p = filepath.Dir(p) {
		_, err := c.Stat(p)
		if err == nil || !os.IsNotExist(err) {
			return err
		}
		if p == root || filepath.Dir(p) == p {
			return nil
		}
	}
}

// Physical returns the root and the entry with every link in their directories resolved. Everything after loading, and
// any directory a subprocess runs in, MUST use these paths: the module search and the replace targets resolve against the
// physical directory, as the go command does.
func Physical(root, entry string) (realRoot, realEntry string, err error) {
	if realRoot, err = filepath.EvalSymlinks(root); err != nil {
		return "", "", err
	}
	dir, err := filepath.EvalSymlinks(filepath.Dir(entry))
	if err != nil {
		return "", "", err
	}
	if rel, err := filepath.Rel(realRoot, dir); err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "", "", fmt.Errorf("the setup file %s is outside the project root", entry)
	}
	return realRoot, filepath.Join(dir, filepath.Base(entry)), nil
}
