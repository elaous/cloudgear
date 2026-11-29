package tsfront

import (
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
)

func scanOf(t *testing.T, files map[string]string, entry, fn string) EnvUse {
	t.Helper()
	dir := t.TempDir()
	for name, text := range files {
		path := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	p := NewProject()
	p.Root = dir
	f := p.Load(filepath.Join(dir, entry))
	node := FunctionLikes(f)[fn]
	if node == nil {
		t.Fatalf("no function %s", fn)
	}
	return p.ScanEnvUse(node)
}

func TestUnresolvedMarks(t *testing.T) {
	cases := []struct {
		name  string
		files map[string]string
		want  []string
	}{
		{"unknown identifier", map[string]string{"a.ts": `export function f() { return mystery(); }`}, []string{"a.ts:1: mystery (identifier)"}},
		{"unknown receiver of a method the project declares", map[string]string{"a.ts": `class S { go() { return process.env.X; } }
export function f(x) { return x.go(); }`}, []string{"a.ts:2: go (member)"}},
		{"known receiver", map[string]string{"a.ts": `class S { go() { return process.env.X; } }
export function f(x: S) { return x.go(); }`}, nil},
		{"unknown receiver of a method no project code declares", map[string]string{"a.ts": `export function f(x) { return x.map((y) => y); }`}, nil},
		{"missing relative import", map[string]string{"a.ts": `import { g } from "./missing";
export function f() { return g(); }`}, []string{"a.ts:1: ./missing (import)"}},
		{"package import", map[string]string{"a.ts": `import { g } from "left-pad";
export function f() { return g(); }`}, nil},
		{"json import", map[string]string{"a.ts": `import data from "./data.json";
export function f() { return data; }`, "data.json": "{}"}, nil},
		{"globals and locals", map[string]string{"a.ts": `export function f(a: number[]) { const total = a.length; console.log(JSON.stringify(total), Math.max(1, 2), new Map()); return total; }`}, nil},
		{"jsx intrinsic elements", map[string]string{"a.tsx": `export function f() { return <div>x</div>; }`}, nil},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			entry := "a.ts"
			if _, ok := c.files["a.tsx"]; ok {
				entry = "a.tsx"
			}
			got := scanOf(t, c.files, entry, "f").Unresolved
			if strings.Join(got, "|") != strings.Join(c.want, "|") {
				t.Fatalf("got %v, want %v", got, c.want)
			}
		})
	}
}

// Across the corpus only two places are unresolved, and both are imports of files that do not exist.
func TestUnresolvedInTheCorpus(t *testing.T) {
	c := loadCorpus(t)
	seen := map[string]bool{}
	for _, f := range c.files {
		for _, node := range AllFunctionLikes(f) {
			for _, u := range c.project.ScanEnvUse(node).Unresolved {
				seen[u] = true
			}
		}
	}
	var got []string
	for u := range seen {
		got = append(got, u)
	}
	sort.Strings(got)
	want := []string{
		"tests/fixtures/router/bundle/missing-import.ts:2: ./does-not-exist.generated (import)",
		"tests/fixtures/router/policies/missing-json.ts:9: ./nope.json (import)",
	}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Fatalf("unresolved places:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}
