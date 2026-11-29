package tsfront

import (
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
)

const (
	oracleDir = "../../../../tests/oracle-binder"
	repoRoot  = "../../../.."
)

type truthFile struct {
	Declarations []struct {
		Name       string `json:"name"`
		Kind       string `json:"kind"`
		At         uint32 `json:"at"`
		References []struct {
			File string `json:"file"`
			At   uint32 `json:"at"`
		} `json:"references"`
	} `json:"declarations"`
	Env map[string]struct {
		Variables map[string]struct {
			Required bool     `json:"required"`
			Files    []string `json:"files"`
		} `json:"variables"`
		Dynamic []string `json:"dynamic"`
	} `json:"env"`
	Calls []struct {
		At      uint32 `json:"at"`
		New     bool   `json:"new"`
		Package string `json:"package"`
		File    string `json:"file"`
		Name    string `json:"name"`
		Kind    string `json:"kind"`
		Owner   string `json:"owner"`
	} `json:"calls"`
}

type corpus struct {
	root    string
	project *Project
	files   []*File
	truth   map[string]*truthFile
}

func loadCorpus(t *testing.T) *corpus {
	t.Helper()
	root, err := filepath.Abs(repoRoot)
	if err != nil {
		t.Fatal(err)
	}
	c := &corpus{root: root, project: NewProject(), truth: map[string]*truthFile{}}
	c.project.Root = root
	err = filepath.WalkDir(oracleDir, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(path, ".json") {
			return err
		}
		rel, _ := filepath.Rel(oracleDir, path)
		rel = strings.TrimSuffix(filepath.ToSlash(rel), ".json")
		raw, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		var tf truthFile
		if err := json.Unmarshal(raw, &tf); err != nil {
			return err
		}
		c.truth[rel] = &tf
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for rel := range c.truth {
		names = append(names, rel)
	}
	sort.Strings(names)
	for _, rel := range names {
		f := c.project.Load(filepath.Join(root, rel))
		if f == nil {
			t.Fatalf("cannot load %s", rel)
		}
		c.files = append(c.files, f)
	}
	return c
}

func (c *corpus) rel(path string) string {
	r, _ := filepath.Rel(c.root, path)
	return filepath.ToSlash(r)
}

func TestReferencesMatchTheTypeChecker(t *testing.T) {
	c := loadCorpus(t)
	refs := c.project.References(c.files)
	total, different, missing, extra := 0, 0, 0, 0
	var report []string
	for _, f := range c.files {
		rel := c.rel(f.Path)
		byAt := map[uint32]*Binding{}
		for _, b := range TopLevel(f) {
			byAt[b.Node.Start] = b
		}
		for _, d := range c.truth[rel].Declarations {
			total++
			b := byAt[d.At]
			if b == nil {
				different++
				report = append(report, fmt.Sprintf("%s: declaration %s not found", rel, d.Name))
				continue
			}
			want := map[string]bool{}
			for _, r := range d.References {
				want[fmt.Sprintf("%s:%d", r.File, r.At)] = true
			}
			got := map[string]bool{}
			for _, r := range refs[b] {
				got[fmt.Sprintf("%s:%d", c.rel(r.File), r.At)] = true
			}
			var m, e []string
			for k := range want {
				if !got[k] {
					m = append(m, k)
				}
			}
			for k := range got {
				if !want[k] {
					e = append(e, k)
				}
			}
			if len(m)+len(e) > 0 {
				different++
				missing += len(m)
				extra += len(e)
				report = append(report, fmt.Sprintf("%s: %s missing %v extra %v", rel, d.Name, m, e))
			}
		}
	}
	t.Logf("declarations %d, differing %d, missing references %d, extra %d", total, different, missing, extra)
	for _, line := range report {
		t.Log(line)
	}
	if different > 0 {
		t.Fail()
	}
}

func (c *corpus) callKey(at uint32, isNew bool, id Identity) string {
	return fmt.Sprintf("%d new=%v pkg=%s file=%s name=%s kind=%s owner=%s", at, isNew, id.Package, id.File, id.Name, id.Kind, id.Owner)
}

func TestCallIdentitiesMatchTheTypeChecker(t *testing.T) {
	c := loadCorpus(t)
	total, missing, extra := 0, 0, 0
	byCategory := map[string]int{}
	var report []string
	for _, f := range c.files {
		rel := c.rel(f.Path)
		want := map[string]bool{}
		for _, call := range c.truth[rel].Calls {
			want[c.callKey(call.At, call.New, Identity{Package: call.Package, File: call.File, Name: call.Name, Kind: call.Kind, Owner: call.Owner})] = true
		}
		got := map[string]bool{}
		for _, call := range c.project.Calls(f) {
			got[c.callKey(call.At, call.New, call.Identity)] = true
		}
		total += len(want)
		for k := range want {
			if !got[k] {
				missing++
				category := "other"
				if strings.Contains(k, "kind=MethodSignature") || strings.Contains(k, "kind=PropertySignature") {
					category = "interface member"
				} else if strings.Contains(k, "kind=Parameter") {
					category = "parameter"
				} else if strings.Contains(k, "kind=MethodDeclaration") && !strings.Contains(k, "owner=") {
					category = "object literal method"
				}
				byCategory[category]++
				report = append(report, fmt.Sprintf("%s: missing %s", rel, k))
			}
		}
		for k := range got {
			if !want[k] {
				extra++
				report = append(report, fmt.Sprintf("%s: extra %s", rel, k))
			}
		}
	}
	t.Logf("identified calls %d, missing %d (%v), extra %d", total, missing, byCategory, extra)
	sort.Strings(report)
	for _, line := range report {
		t.Log(line)
	}
	// The one call a syntax-only resolver cannot name: `(await loaders[key]!()).default()` needs the generic
	// type `Record<string, () => Promise<{ default: ... }>>` evaluated.
	const known = 1
	if missing != known || extra != 0 {
		t.Fatalf("expected exactly %d known miss and no extra, got %d missing and %d extra", known, missing, extra)
	}
	if !strings.Contains(strings.Join(report, "\n"), "lazy-script.ts: missing 209") {
		t.Fatal("the known miss changed")
	}
}

func TestEnvUseMatchesTheTypeChecker(t *testing.T) {
	c := loadCorpus(t)
	total, differ, varsTotal := 0, 0, 0
	var report []string
	for _, f := range c.files {
		rel := c.rel(f.Path)
		fns := FunctionLikes(f)
		truth := c.truth[rel].Env
		for name, want := range truth {
			total++
			varsTotal += len(want.Variables)
			node := fns[name]
			if node == nil {
				differ++
				report = append(report, fmt.Sprintf("%s: function %s not found", rel, name))
				continue
			}
			got := c.project.ScanEnvUse(node)
			var diffs []string
			for v, w := range want.Variables {
				g, ok := got.Variables[v]
				if !ok {
					diffs = append(diffs, "missing "+v)
				} else if g.Required != w.Required || strings.Join(g.Files, ",") != strings.Join(w.Files, ",") {
					diffs = append(diffs, fmt.Sprintf("%s: required %v files %v, want required %v files %v", v, g.Required, g.Files, w.Required, w.Files))
				}
			}
			for v := range got.Variables {
				if _, ok := want.Variables[v]; !ok {
					diffs = append(diffs, "extra "+v)
				}
			}
			if strings.Join(got.Dynamic, ",") != strings.Join(want.Dynamic, ",") {
				diffs = append(diffs, fmt.Sprintf("dynamic %v, want %v", got.Dynamic, want.Dynamic))
			}
			if len(diffs) > 0 {
				differ++
				report = append(report, fmt.Sprintf("%s: %s: %s", rel, name, strings.Join(diffs, "; ")))
			}
		}
	}
	t.Logf("functions %d (%d variables), differing %d", total, varsTotal, differ)
	sort.Strings(report)
	for _, line := range report {
		t.Log(line)
	}
	if differ > 0 {
		t.Fail()
	}
}
