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
		{"package-typed receiver of a method the project declares", map[string]string{"a.ts": `import type { Res } from "lib";
class S { go() { return process.env.X; } }
export function f(x: Res) { return x.go(); }`, "node_modules/lib/package.json": `{ "name": "lib", "main": "index.js" }`}, nil},
		{"unknown receiver of a method no project code declares", map[string]string{"a.ts": `export function f(x) { return x.map((y) => y); }`}, nil},
		{"missing relative import", map[string]string{"a.ts": `import { g } from "./missing";
export function f() { return g(); }`}, []string{"a.ts:1: ./missing (import)"}},
		{"package import", map[string]string{"a.ts": `import { g } from "left-pad";
export function f() { return g(); }`}, nil},
		{"json import", map[string]string{"a.ts": `import data from "./data.json";
export function f() { return data; }`, "data.json": "{}"}, nil},
		{"globals and locals", map[string]string{"a.ts": `export function f(a: number[]) { const total = a.length; console.log(JSON.stringify(total), Math.max(1, 2), new Map()); return total; }`}, nil},
		{"jsx intrinsic elements", map[string]string{"a.tsx": `export function f() { return <div>x</div>; }`}, nil},
		{"jsx namespaced attribute", map[string]string{"a.tsx": `export function f() { return <svg xlink:href="a">x</svg>; }`}, nil},
		{"module file is followed", map[string]string{"a.ts": `import { g } from "./b.mjs";
export function f() { return g(); }`, "b.mjs": `export const g = () => process.env.X;`}, nil},
		{"existing code file of an unhandled kind", map[string]string{"a.ts": `import { g } from "./b.cjs";
export function f() { return g(); }`, "b.cjs": `module.exports = { g: () => process.env.X };`}, []string{"a.ts:1: ./b.cjs (import)"}},
		{"literal dynamic import that is missing", map[string]string{"a.ts": `export async function f() { return (await import("./missing")).g(); }`}, []string{"a.ts:1: ./missing (dynamic import)"}},
		{"computed dynamic import", map[string]string{"a.ts": `export async function f(n: string) { return (await import(n)).g(); }`}, []string{"a.ts:1: dynamic import (dynamic import)"}},
		{"literal dynamic import that resolves", map[string]string{"a.ts": `export async function f() { return (await import("./b")).g(); }`, "b.ts": `export const g = () => 1;`}, nil},
		{"require of a missing file", map[string]string{"a.ts": `export function f() { return require("./missing"); }`}, []string{"a.ts:1: ./missing (require)"}},
		{"computed require", map[string]string{"a.ts": `export function f(n: string) { return require(n); }`}, []string{"a.ts:1: require (require)"}},
		{"package.json imports alias", map[string]string{"a.ts": `import { g } from "#internal/x";
export function f() { return g(); }`}, []string{"a.ts:1: #internal/x (import)"}},
		{"method held in a field", map[string]string{"a.ts": `class S { v = () => process.env.X; }
export function f(x) { return x.v(); }`}, []string{"a.ts:2: v (member)"}},
		{"method held in an object literal", map[string]string{"a.ts": `const o = { go: () => process.env.X };
export function f(x) { return x.go(); }`}, []string{"a.ts:2: go (member)"}},
		{"computed call", map[string]string{"a.ts": `export function f(x, k: string) { return x[k](); }`}, []string{"a.ts:1: computed call (member)"}},
		{"browser globals", map[string]string{"a.ts": `export function f() { return document.title + window.name + localStorage.length; }`}, nil},
		{"ambient global from a d.ts", map[string]string{"tsconfig.json": `{}`, "g.d.ts": `declare const API: string; declare function track(): void; declare namespace Shared { const x: number }`, "a.ts": `export function f() { track(); return API + Shared.x; }`}, nil},
		{"class expression statics", map[string]string{"a.ts": `const K = class Inner { static x() { return process.env.X; } };
export function f() { return K.x(); }`}, nil},
		{"array literal callbacks", map[string]string{"a.ts": `class S { go() { return process.env.X; } }
export function f() { return [new S()].map((s) => s.go()); }`}, nil},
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

// Across the corpus six places are unresolved: two imports of files that do not exist, a computed dynamic import,
// and three method calls on receivers of unknown type, the same cases the blob analysis declines.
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
		"tests/fixtures/router/blob/arrow-factory.ts:13: write (member)",
		"tests/fixtures/router/blob/destructured.ts:13: remove (member)",
		"tests/fixtures/router/blob/unknown-generic.ts:15: write (member)",
		"tests/fixtures/router/bundle/missing-import.ts:2: ./does-not-exist.generated (import)",
		"tests/fixtures/router/envvars/lazy-computed.ts:4: dynamic import (dynamic import)",
		"tests/fixtures/router/policies/missing-json.ts:9: ./nope.json (import)",
	}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Fatalf("unresolved places:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}
