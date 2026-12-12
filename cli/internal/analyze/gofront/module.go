package gofront

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"golang.org/x/mod/modfile"

	"github.com/elaous/cloudgear/cli/internal/confine"
)

// ErrNoModule says no go.mod was found.
var ErrNoModule = errors.New("go.mod not found")

// Module is a verified go.mod and the go.sum beside it.
type Module struct {
	Path, Dir    string
	GoMod, GoSum []byte
}

// ReadModule reads and checks the go.mod in dir or in the nearest directory above it inside the root. It never looks
// above the root, reads only through it, and fails on a go.mod it cannot parse or whose local `replace` leaves the root.
func ReadModule(c *confine.Root, dir string) (*Module, error) {
	dir, err := filepath.Abs(dir)
	if err != nil {
		return nil, err
	}
	for d := dir; ; d = filepath.Dir(d) {
		file := filepath.Join(d, "go.mod")
		if _, statErr := c.Lstat(file); statErr == nil {
			return readModuleAt(c, d, file)
		}
		if d == c.Path() || filepath.Dir(d) == d {
			return nil, fmt.Errorf("%w in %s", ErrNoModule, dir)
		}
	}
}

func readModuleAt(c *confine.Root, dir, file string) (*Module, error) {
	raw, err := c.ReadFile(file, maxSourceBytes)
	if err != nil {
		return nil, fmt.Errorf("go.mod: %w", err)
	}
	parsed, err := modfile.Parse(file, raw, nil)
	if err != nil {
		return nil, fmt.Errorf("go.mod: %w", err)
	}
	if parsed.Module == nil || parsed.Module.Mod.Path == "" {
		return nil, fmt.Errorf("%s has no module line", file)
	}
	for _, r := range parsed.Replace {
		if r.New.Version != "" {
			continue
		}
		target := r.New.Path
		if !filepath.IsAbs(target) {
			target = filepath.Join(dir, filepath.FromSlash(target))
		}
		line := 0
		if r.Syntax != nil {
			line = r.Syntax.Start.Line
		}
		resolved, err := confine.Within(c.Path(), target)
		if err != nil {
			return nil, fmt.Errorf("go.mod:%d: replace %s => %s leaves the project root: %w", line, r.Old.Path, r.New.Path, err)
		}
		if err := checkTree(c, resolved); err != nil {
			return nil, fmt.Errorf("go.mod:%d: replace %s => %s: %w", line, r.Old.Path, r.New.Path, err)
		}
	}
	if vendor := filepath.Join(dir, "vendor"); exists(c, vendor) {
		if err := checkTree(c, vendor); err != nil {
			return nil, fmt.Errorf("vendor: %w", err)
		}
	}
	m := &Module{Path: parsed.Module.Mod.Path, Dir: dir, GoMod: raw}
	sum, err := c.ReadFile(filepath.Join(dir, "go.sum"), 64<<20)
	switch {
	case err == nil:
		m.GoSum = sum
	case !errors.Is(err, os.ErrNotExist):
		return nil, fmt.Errorf("go.sum: %w", err)
	}
	return m, nil
}

func exists(c *confine.Root, path string) bool {
	_, err := c.Lstat(path)
	return err == nil
}

// maxTreeEntries bounds the walk of a replace target or vendor directory.
const maxTreeEntries = 200000

// checkTree requires the directory to exist and refuses, without following links, any symbolic link in it that is
// absolute, dangling or resolves outside the root, naming the link.
func checkTree(c *confine.Root, dir string) error {
	info, err := c.Lstat(dir)
	if err != nil {
		return fmt.Errorf("the target %s cannot be read: %w", dir, err)
	}
	if !info.IsDir() {
		return fmt.Errorf("the target %s is not a directory", dir)
	}
	entries := 0
	var walk func(string) error
	walk = func(d string) error {
		infos, err := c.ReadDir(d)
		if err != nil {
			return err
		}
		for _, e := range infos {
			if entries++; entries > maxTreeEntries {
				return fmt.Errorf("%s holds more than %d entries", dir, maxTreeEntries)
			}
			path := filepath.Join(d, e.Name())
			switch {
			case e.Mode()&os.ModeSymlink != 0:
				target, err := c.Readlink(path)
				if err != nil {
					return err
				}
				if filepath.IsAbs(target) {
					return fmt.Errorf("%s is a symbolic link with the absolute target %s; use a relative link inside the project", path, target)
				}
				if _, err := c.Stat(path); err != nil {
					return fmt.Errorf("%s is a symbolic link to %s that leaves the project root or does not resolve: %w", path, target, err)
				}
			case e.IsDir():
				if err := walk(path); err != nil {
					return err
				}
			}
		}
		return nil
	}
	return walk(dir)
}

var majorSuffix = regexp.MustCompile(`^v[0-9]+$`)

// ProjectName is the last element of the module path of the go.mod found from dir up to limit, without a
// major-version suffix; "" when there is no go.mod.
func ProjectName(dir, limit string) (string, error) {
	if limit == "" {
		limit = dir
	}
	c, err := confine.Open(limit)
	if err != nil {
		return "", err
	}
	defer c.Close()
	mod, err := ReadModule(c, dir)
	if errors.Is(err, ErrNoModule) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	parts := strings.Split(mod.Path, "/")
	last := parts[len(parts)-1]
	if majorSuffix.MatchString(last) && len(parts) > 1 {
		last = parts[len(parts)-2]
	}
	return last, nil
}
