package tsfront

import (
	"os"
	"path/filepath"
	"testing"
)

const libraryTypes = `export type Res = { status(code: number): Res; json(body: unknown): Res };
export type Box<T> = { value: T };
export interface Req { query: Record<string, string> }
`

func receiverOf(t *testing.T, files map[string]string, access string) (*Project, *Node) {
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
	f := p.Load(filepath.Join(dir, "a.ts"))
	var found *Node
	f.Root.Walk(func(n *Node) bool {
		if found == nil && n.Type == "member_expression" && n.Text() == access {
			found = n.ChildByField("object")
		}
		return found == nil
	})
	if found == nil {
		t.Fatalf("no access %s", access)
	}
	return p, found
}

func TestLibraryTyped(t *testing.T) {
	installed := map[string]string{
		"node_modules/lib/package.json":             `{ "name": "lib", "types": "index.d.ts" }`,
		"node_modules/lib/index.d.ts":               libraryTypes,
		"node_modules/untyped/package.json":         `{ "name": "untyped", "main": "index.js" }`,
		"node_modules/@cloudgear/fake/package.json": `{ "name": "@cloudgear/fake", "types": "index.d.ts" }`,
		"node_modules/@cloudgear/fake/index.d.ts":   libraryTypes,
		"types.ts": `export type { Res } from "lib";`,
		"own.ts":   `export type Res = { status(code: number): Res };`,
	}
	with := func(a string) map[string]string {
		out := map[string]string{"a.ts": a}
		for k, v := range installed {
			out[k] = v
		}
		return out
	}
	cases := []struct {
		name   string
		files  map[string]string
		access string
		want   bool
	}{
		{"parameter of a package type", with(`import type { Res } from "lib";
export function f(res: Res) { return res.status(1); }`), "res.status", true},
		{"variable of a package interface", with(`import type { Req } from "lib";
export function f(r: unknown) { const req: Req = r as Req; return req.query; }`), "req.query", true},
		{"call result with literal arguments", with(`import type { Res } from "lib";
export function f(res: Res) { return res.status(500).json({}); }`), "res.status(500).json", true},
		{"call result with an object argument", with(`import type { Res } from "lib";
export function f(res: Res) { return res.json({ go() {} }).status(1); }`), "res.json({ go() {} }).status", false},
		{"property of a package type", with(`import type { Req } from "lib";
export function f(req: Req) { return req.query.a; }`), "req.query.a", true},
		{"union with undefined", with(`import type { Res } from "lib";
export function f(res: Res | undefined) { return res!.status(1); }`), "res!.status", true},
		{"package without declarations", with(`import type { Res } from "untyped";
export function f(res: Res) { return res.status(1); }`), "res.status", true},
		{"re-exported by a project file", with(`import type { Res } from "./types";
export function f(res: Res) { return res.status(1); }`), "res.status", true},
		{"asserted to a package type", with(`import type { Res } from "lib";
export function f(x: unknown) { return (x as Res).status(1); }`), "(x as Res).status", true},
		{"package value asserted to a project type", with(`import type { Res } from "lib";
import type { Res as Own } from "./own";
export function f(res: Res) { return (res as unknown as Own).status(1); }`), "(res as unknown as Own).status", false},
		{"project type", with(`import type { Res } from "./own";
export function f(res: Res) { return res.status(1); }`), "res.status", false},
		{"generic package type", with(`import type { Box } from "lib";
export function f(b: Box<string>) { return b.value; }`), "b.value", false},
		{"cloudgear package", with(`import type { Res } from "@cloudgear/fake";
export function f(res: Res) { return res.status(1); }`), "res.status", false},
		{"package that is not installed", map[string]string{"a.ts": `import type { Res } from "missing";
export function f(res: Res) { return res.status(1); }`}, "res.status", false},
		{"no annotation", with(`export function f(res) { return res.status(1); }`), "res.status", false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			p, obj := receiverOf(t, c.files, c.access)
			if got := p.LibraryTyped(obj); got != c.want {
				t.Fatalf("LibraryTyped(%s) = %v, want %v", obj.Text(), got, c.want)
			}
		})
	}
}
