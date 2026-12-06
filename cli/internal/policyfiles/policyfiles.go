// Package policyfiles writes the files an import exports, such as the IAM policies of an imported function's role.
package policyfiles

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

type File struct{ Path, Content string }

// Target is a file to write.
type Target struct{ Path, Content string }

// Plan resolves the files under dir, as a whole: one that would land outside it is an error before anything is written,
// and the same file produced twice (functions sharing a role) is written once.
func Plan(dir string, files []File) ([]Target, error) {
	root, err := filepath.Abs(dir)
	if err != nil {
		return nil, err
	}
	var targets []Target
	index := map[string]int{}
	for _, file := range files {
		target := filepath.Join(root, file.Path)
		if !strings.HasPrefix(target, root+string(filepath.Separator)) {
			return nil, fmt.Errorf(`Refusing to write "%s" outside %s`, file.Path, dir)
		}
		if at, seen := index[target]; seen {
			if targets[at].Content != file.Content {
				return nil, fmt.Errorf("Two different policies would be written to %s", shown(target))
			}
			continue
		}
		index[target] = len(targets)
		targets = append(targets, Target{target, file.Content})
	}
	return targets, nil
}

func shown(path string) string {
	if cwd, err := os.Getwd(); err == nil {
		if rel, err := filepath.Rel(cwd, path); err == nil {
			return rel
		}
	}
	return path
}

// Write writes the files, saying for each whether it is new, changed or the same as what was there. An empty dir writes
// nothing.
func Write(dir string, files []File, log func(string)) error {
	if dir == "" {
		return nil
	}
	if len(files) == 0 {
		log("cloudgear: no policies were exported (only the roles of imported functions and imported buckets have any)")
		return nil
	}
	targets, err := Plan(dir, files)
	if err != nil {
		return err
	}
	for _, t := range targets {
		before, readErr := os.ReadFile(t.Path)
		exists := readErr == nil
		if exists && string(before) == t.Content {
			log(fmt.Sprintf("cloudgear: %s is unchanged", shown(t.Path)))
			continue
		}
		if err := os.MkdirAll(filepath.Dir(t.Path), 0o755); err != nil {
			return err
		}
		if err := os.WriteFile(t.Path, []byte(t.Content), 0o644); err != nil {
			return err
		}
		verb := "wrote"
		if exists {
			verb = "overwrote"
		}
		log(fmt.Sprintf("cloudgear: %s %s", verb, shown(t.Path)))
	}
	return nil
}
