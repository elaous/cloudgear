package tsfront

import (
	"os"
	"path/filepath"
	"testing"
)

const libraryTypes = `export type Res = { status(code: number): Res; json(body: unknown): Res };
export type Box<T> = { value: T };
export interface Req { query: Record<string, string> }
export declare function list(o: { prefix?: string; cursor?: string; limit?: number }): Promise<{ hasMore: boolean; cursor?: string }>;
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
		"node_modules/lib2/package.json":            `{ "name": "lib2", "types": "index.d.ts" }`,
		"node_modules/lib2/index.d.ts": `import type { Base } from "dep";
export type Res = Base & { status(n: number): void };`,
		"types.ts": `export type { Res } from "lib";`,
		"own.ts": `export type Res = { status(code: number): Res };
export async function list(o: { prefix?: string }) { return { cursor: () => o }; }`,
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
		{"generic package type over a primitive", with(`import type { Box } from "lib";
export function f(b: Box<string>) { return b.value; }`), "b.value", true},
		{"generic package type over a project type", with(`import type { Box } from "lib";
class Own { go() { return 1; } }
export function f(b: Box<Own>) { return b.value; }`), "b.value", false},
		{"cloudgear package", with(`import type { Res } from "@cloudgear/fake";
export function f(res: Res) { return res.status(1); }`), "res.status", false},
		{"package that is not installed", map[string]string{"a.ts": `import type { Res } from "missing";
export function f(res: Res) { return res.status(1); }`}, "res.status", false},
		{"runtime global the project does not declare", with(`const o = { error: () => 1 };
export function f(e: unknown) { console.error("failed", e); return o; }`), "console.error", true},
		{"window, which projects extend", with(`export function f() { return window.name; }`), "window.name", false},
		{"runtime global shadowed by the project", with(`const console = { error: () => 1 };
export function f() { return console.error(); }`), "console.error", false},
		{"new runtime object", with(`export function f(u: string) { return new URL(u).pathname; }`), "new URL(u).pathname", true},
		{"local from an unannotated function returning fetch", with(`const o = { status: () => 1 };
async function request(path: string) { return await fetch(path); }
export async function f() { const check = await request("/x"); return check.status; }`), "check.status", true},
		{"unannotated function returning a project value", with(`class Own { status() { return 1; } }
async function request() { return new Own(); }
export async function f() { const check = await request(); return check.status(); }`), "check.status", false},
		{"fetch shadowed by the project", with(`function fetch(p: string) { return { status: () => 1 }; }
export async function f() { const check = await fetch("/x"); return check.status; }`), "check.status", false},
		{"new generic runtime object", with(`class Own { run() { return 1; } }
export async function f() { const r = await new Promise<Own>((res) => res(new Own())); return r.run(); }`), "r.run", false},
		{"package typed by an @types package with a project augmentation", map[string]string{
			"node_modules/expr/package.json":        `{ "name": "expr", "main": "index.js" }`,
			"node_modules/@types/expr/package.json": `{ "name": "@types/expr", "types": "index.d.ts" }`,
			"a.ts": `import type { Req } from "expr";
declare module "expr-core" { interface Req { db: { put(): void } } }
export function f(req: Req) { return req.db; }`}, "req.db", false},
		{"narrowed by a constructor check", with(`import type { Res } from "lib";
class Own { status() { return 1; } }
export function f(res: Res) { if (res.constructor === Own) return res.status(); }`), "res.status", false},
		{"fetch redeclared in a global block", with(`declare global { function fetch(p: string): Promise<{ status(): void }>; }
async function request(path: string) { return await fetch(path); }
export async function f() { const check = await request("/x"); return check.status; }`), "check.status", false},
		{"type parameter named like a package type", with(`import type { Res } from "lib";
export function f<Res>(res: Res) { return (res as any).status; }
export function g<Res>(res: Res) { return res.status; }`), "res.status", false},
		{"element of a parsed JSON value", with(`const o = { id: () => 1 };
export function f(text: string) { const parsed = JSON.parse(text.trim()); if (Array.isArray(parsed)) return parsed[0].id; }`), "parsed[0].id", true},
		{"JSON shadowed by the project", with(`const JSON = { parse: (t: string) => ({ id: () => 1 }) };
export function f(text: string) { const parsed = JSON.parse(text); return parsed.id(); }`), "parsed.id", false},
		{"unknown narrowed to Error", with(`const o = { message: () => 1 };
export function f(err: unknown) { return String((err instanceof Error && err.message) || err); }`), "err.message", true},
		{"caught value narrowed to Error", with(`const o = { message: () => 1 };
export function f() { try { return 1; } catch (err) { if (err instanceof Error) return err.message; } }`), "err.message", true},
		{"unknown also narrowed to a project class", with(`class Own { message() { return 1; } }
export function f(err: unknown) { if (err instanceof Own) return err.message(); if (err instanceof Error) return err.message; }`), "err.message", false},
		{"Error shadowed by the project", with(`class Error { message() { return 1; } }
export function f(err: unknown) { if (err instanceof Error) return err.message(); }`), "err.message", false},
		{"destructured caught value", with(`const o = { message: () => 1 };
export function f() { try { return 1; } catch ({ cause }) { if (cause instanceof Error) return cause.message; } }`), "cause.message", false},
		{"unannotated parameter narrowed to Error", with(`const o = { message: () => 1 };
export function f(err) { if (err instanceof Error) return err.message; }`), "err.message", false},
		{"package function called with plain values", with(`import { list } from "lib";
const own = { cursor: () => 1 };
export async function f(cursor: string | undefined) { const page = await list({ prefix: "x/", cursor, limit: 1000 }); return page.hasMore ? page.cursor : undefined; }`), "page.cursor", true},
		{"package function called with a project value", with(`import { list } from "lib";
const own = { cursor: () => 1 };
export async function f() { const page = await list(own as any); return page.cursor; }`), "page.cursor", false},
		{"package function called with an unannotated value", with(`import { list } from "lib";
export async function f(c) { const page = await list({ cursor: c }); return page.cursor; }`), "page.cursor", false},
		{"project function imported", with(`import { list } from "./own";
export async function f() { const page = await list({ prefix: "x" }); return page.cursor; }`), "page.cursor", false},
		{"local holding a new AbortController", with(`const o = { signal: () => 1 };
export function f() { const controller = new AbortController(); setTimeout(() => controller.abort(), 1); return controller.signal; }`), "controller.signal", true},
		{"AbortController declared by the project", with(`class AbortController { signal() { return 1; } }
export function f() { const controller = new AbortController(); return controller.signal(); }`), "controller.signal", false},
		{"let annotated with a built-in type", with(`const o = { status: () => 1 };
export async function f(u: string) { let r: Response; r = await fetch(u); return r.status; }`), "r.status", true},
		{"built-in type name declared by the project", with(`interface Response { status(): number }
export function f(r: Response) { return r.status(); }`), "r.status", false},
		{"built-in type name declared by a merged namespace", with(`export namespace API { export interface Response { status(): number } }
export namespace API { export function f(r: Response) { return r.status(); } }`), "r.status", false},
		{"built-in type behind an augmented undici", with(`declare module "undici-types" { interface Response { typed(): number } }
const o = { typed: () => 1 };
export async function f(u: string) { let r: Response; r = await fetch(u); return r.typed(); }`), "r.typed", false},
		{"property of a built-in passed to a Set lookup", with(`const o = { status: () => 1 };
const REDIRECT = new Set([301, 302]);
export async function f(u: string) { let r: Response; r = await fetch(u); if (!REDIRECT.has(r.status)) return; return r.status; }`), "r.status", true},
		{"property path passed to a project guard", with(`class Own { go() { return 1; } }
function isOwn(x: unknown): x is Own { return x instanceof Own; }
export function f(r: Response) { if (isOwn(r.body)) return r.body.go(); }`), "r.body.go", false},
		{"computed read of a guarded property", with(`class Own { go() { return 1; } }
function isOwn(x: unknown): x is Own { return x instanceof Own; }
const k = "body";
export function f(r: Response) { if (isOwn(r.body)) return r[k].go(); }`), "r[k].go", false},
		{"numeric and string index of a guarded element", with(`class Own { go() { return 1; } }
function isOwn(x: unknown): x is Own { return x instanceof Own; }
export function f(r: Response) { if (isOwn(r["0"].body)) return r[0].body.go(); }`), "r[0].body.go", false},
		{"guard in an importing file", map[string]string{
			"b.ts": `export const r: Response = new Response();`,
			"a.ts": `import { r as s } from "./b";
class Own { go() { return 1; } }
function isOwn(x: unknown): x is Own { return x instanceof Own; }
export function f() { if (isOwn(s.body)) return s.body.go(); }`}, "s.body.go", false},
		{"no annotation", with(`export function f(res) { return res.status(1); }`), "res.status", false},
		{"call result with a typed primitive argument", with(`import type { Res } from "lib";
export function f(res: Res, code: number) { return res.status(code).json(1); }`), "res.status(code).json", true},
		{"call result with a function argument", with(`import type { Res } from "lib";
export function f(res: Res) { return res.json(() => 1).status(1); }`), "res.json(() => 1).status", false},
		{"narrowed by instanceof", with(`import type { Res } from "lib";
class Own { status() { return 1; } }
export function f(res: Res) { if (res instanceof Own) return res.status(); }`), "res.status", false},
		{"narrowed by a type guard", with(`import type { Res } from "lib";
import type { Res as Own } from "./own";
function isOwn(x: unknown): x is Own { return true; }
export function f(res: Res) { if (isOwn(res)) return res.status(1); }`), "res.status", false},
		{"module augmented by the project", with(`import type { Res } from "lib";
declare module "lib" { interface Req { extra: string } }
export function f(res: Res) { return res.status(1); }`), "res.status", false},
		{"module shimmed by the project", map[string]string{"a.ts": `import type { Res } from "untyped";
export function f(res: Res) { return res.status(1); }`, "shim.d.ts": `declare module "untyped" { export type Res = { status(n: number): void } }`, "node_modules/untyped/package.json": `{ "name": "untyped" }`}, "res.status", false},
		{"global type merged by the project", with(`import type { Res } from "lib";
declare global { namespace Express { interface User { id: string } } }
export function f(res: Res) { return res.status(1); }`), "res.status", false},
		{"narrowed by an inferred type guard", with(`import type { Res } from "lib";
class Own { status() { return 1; } }
function isOwn(x: unknown) { return x instanceof Own; }
export function f(res: Res) { if (isOwn(res)) return res.status(); }`), "res.status", false},
		{"property path narrowed by instanceof", with(`import type { Req } from "lib";
class Own { go() { return 1; } }
export function f(req: Req) { if (req.query instanceof Own) return req.query.go(); }`), "req.query.go", false},
		{"passed to a project function that is not a guard", with(`import type { Res } from "lib";
function send(r: Res) { return 1; }
export function f(res: Res) { send(res); return res.status(1); }`), "res.status", true},
		{"passed to its own method", with(`import type { Res } from "lib";
export function f(res: Res) { return res.json(res).status(1); }`), "res.json(res).status", true},
		{"unrelated module augmented by the project", with(`import type { Res } from "lib";
declare module "other-pkg" { interface Page { ready(): void } }
export function f(res: Res) { return res.status(1); }`), "res.status", true},
		{"dependency of the package augmented by the project", with(`import type { Res } from "lib2";
declare module "dep" { interface Base { db: { get(): void } } }
export function f(res: Res) { return res.status(1); }`), "res.status", false},
		{"asset module declarations", with(`import type { Res } from "lib";
declare module "*.svg" { const src: string; export default src; }
export function f(res: Res) { return res.status(1); }`), "res.status", true},
		{"window and environment merged by the project", with(`import type { Res } from "lib";
declare global { interface Window { tag?: number } namespace NodeJS { interface ProcessEnv { TOKEN: string } } }
export function f(res: Res) { return res.status(1); }`), "res.status", true},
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

func memberAt(t *testing.T, files map[string]string, access string) *Node {
	t.Helper()
	p, obj := receiverOf(t, files, access)
	return p.MemberNode(obj.Parent)
}

func TestMemberNodeThroughLoopsAndFunctionProperties(t *testing.T) {
	cases := []struct {
		name, src, access, want string
	}{
		{"for-of over an annotated array", `type Route = { regex: RegExp; load: () => Promise<{ default: string }> };
const routes: Route[] = [];
export async function f() { for (const r of routes) return r.regex; }`, "r.regex", "regex: RegExp"},
		{"call of a function-typed property", `type Route = { regex: RegExp; load: () => Promise<{ default: string }> };
const routes: Route[] = [];
export async function f() { for (const r of routes) return (await r.load()).default; }`, "(await r.load()).default", "default: string"},
		{"for await over an array of promises", `type Route = { regex: RegExp };
const routes: Promise<Route>[] = [];
export async function f() { for await (const r of routes) return r.regex; }`, "r.regex", "regex: RegExp"},
		{"local function returning an object or null", `function parse(s: string) { if (!s) return null; if (s === "x") return; return { tier: s, id: s }; }
export function f(xs: string[]) { for (const x of xs) { const p = parse(x); if (!p) continue; return p.tier; } }`, "p.tier", "tier: s"},
		{"record read defaulted to a literal", `interface Totals { count: number; bytes: number }
export function f(keys: string[]) { const byTier: Record<string, Totals> = {}; for (const k of keys) { const totals = byTier[k] || { count: 0, bytes: 0 }; totals.count++; } }`, "totals.count", "count: number"},
		{"default literal with a key the type lacks", `interface Totals { count: number }
export function f(byTier: Record<string, Totals>, k: string) { const totals = byTier[k] || { count: 0, extra: 0 }; return totals.count; }`, "totals.count", ""},
		{"default literal with a non-primitive value", `interface Totals { count: unknown }
export function f(byTier: Record<string, Totals>, k: string) { const totals = byTier[k] || { count: () => 1 }; return totals.count; }`, "totals.count", ""},
		{"record keyed by a union is not read", `interface Totals { count: number }
export function f(byTier: Record<"a" | "b", Totals>) { return byTier["a"].count; }`, "byTier[\"a\"].count", ""},
		{"callback after filter on an asserted array", `declare const raw: unknown;
export function f() { const rows = raw as { source: string; n: number }[]; return rows.filter((r) => r.n > 1).map((r) => r.source); }`, "r.source", "source: string"},
		{"call of a function-typed parameter", `export async function f(load: () => Promise<{ default: string }>) { return (await load()).default; }`, "(await load()).default", "default: string"},
		{"filter testing membership in a string array", `type Row = { source: string };
const KNOWN = ["a", "b"];
export function f(rows: { source: string; n: number }[]) { return rows.filter((r) => KNOWN.includes(r.source)).map((r) => r.n); }`, "r.n", "n: number"},
		{"filter testing membership in an annotated list", `type Kind = "a" | "b";
const KNOWN: readonly Kind[] = [];
export function f(rows: { source: string; n: number }[]) { return rows.filter((r) => KNOWN.indexOf(r.source) >= 0).map((r) => r.n); }`, "r.n", "n: number"},
		{"filter testing membership through a project guard", `class Base { run() { return 1; } }
class Job extends Base { run() { return 2; } }
const KNOWN = { includes: (x: Base): x is Job => x instanceof Job };
export function f(xs: Base[]) { return xs.filter((x) => KNOWN.includes(x)).map((j) => j.run()); }`, "j.run", ""},
		{"data member of one union branch", `interface Item { id: number; tags: string[] }
type Result = { ok: true; item: Item } | { ok: false; reason: "full" };
export function f(r: Result) { if (r.ok) return r.item; }`, "r.item", "item: Item"},
		{"union branch member that holds code", `interface Item { run: () => number }
type Result = { ok: true; item: Item } | { ok: false };
export function f(r: Result) { if (r.ok) return r.item; }`, "r.item", ""},
		{"union branches disagreeing on a data member", `type Result = { item: { a: string } } | { item: { b: string } };
export function f(r: Result) { return r.item; }`, "r.item", ""},
		{"element destructured from an awaited array", `type Row = { id: number };
async function list(): Promise<Row[]> { return []; }
export async function f() { const [row] = await list(); return row.id; }`, "row.id", "id: number"},
		{"rest of a destructured array is not an element", `type Row = { id: number };
export function f(rows: Row[]) { const [...rest] = rows; return rest.id; }`, "rest.id", ""},
		{"map after a filter with an explicit predicate", `type Note = { text: string };
export function f(rows: (Note | null)[]) { return rows.filter((c): c is Note => !!c).map((c) => c.text); }`, "c.text", "text: string"},
		{"element found with an explicit predicate", `class Base { run() { return 1; } }
class Job extends Base { run() { return 2; } }
export function f(xs: Base[]) { const j = xs.find((x): x is Job => x instanceof Job); if (!j) return; return j.run(); }`, "j.run", "run() { return 2; }"},
		{"object defaulted to a literal of empty lists", `interface Lists { names: string[] }
interface Context { lists?: Lists }
export function f(c: Context) { const lists = c.lists ?? { names: [] }; return lists.names; }`, "lists.names", "names: string[]"},
		{"property of a literal read by a string key", `const CONFIG = { "a.b": { "limit": 3 } };
export const n = CONFIG["a.b"].limit;`, "CONFIG[\"a.b\"].limit", `"limit": 3`},
		{"element found or else the first", `type Row = { id: string };
export function f(rows: Row[], k: string) { const r = rows.find((x) => x.id === k) || rows[0]; return r.id; }`, "r.id", "id: string"},
		{"picked member typed by a primitive alias", `type Id = number | string;
type Row = { id: Id };
export function f(rows: Pick<Row, "id">[]) { return rows[0].id; }`, "rows[0].id", "id: Id"},
		{"member of one part of an intersection", `interface Row { id: string }
type Full = Row & { items: unknown };
export function f(rows: Pick<Full, "id" | "items">[]) { return rows.map((r) => r.id); }`, "r.id", "id: string"},
		{"member two parts of an intersection declare", `type Both = { id: string } & { id: "a" };
export function f(r: Both) { return r.id; }`, "r.id", ""},
		{"element of a readonly array", `type Row = { field: string };
export function f(rows: readonly Row[]) { return rows.filter((r) => r.field); }`, "r.field", "field: string"},
		{"picked member typed unknown", `type Row = { id: string; items: unknown };
export function f(rows: Pick<Row, "id" | "items">[]) { return rows[0].items; }`, "rows[0].items", "items: unknown"},
		{"element of a flatMap", `type Entry = { items: { source: string }[] };
export function f(es: Entry[]) { for (const c of es.flatMap((e) => e.items)) return c.source; }`, "c.source", "source: string"},
		{"element reduced from a record value read by name", `export function f(groups: Record<string, { count: number }[]>) { return groups.first.reduce((a, c) => a + c.count, 0); }`, "c.count", "count: number"},
		{"accumulator of reduce is not an element", `export function f(rows: { count: number }[]) { return rows.reduce((a, c) => a.count, 0); }`, "a.count", ""},
		{"variable typed by a function's return type", `type Member = { id: string };
function parse(s: string): Member | null { return null; }
export function f() { let m: ReturnType<typeof parse>; m = parse(""); if (m) return m.id; }`, "m.id", "id: string"},
		{"let assigned after starting null", `type Report = { items: string[] };
async function get(): Promise<Report | null> { return null; }
export async function f() { let s = null; try { s = await get(); } catch { s = null; } if (s) return s.items; }`, "s.items", "items: string[]"},
		{"let assigned two shapes", `type A = { id: string }; type B = { id: number };
export function f(a: A, b: B, c: boolean) { let x = null; if (c) x = a; else x = b; return x.id; }`, "x.id", ""},
		{"object member of a union with primitives", `type Id = number | string;
export function f(xs: (Id | { id: Id })[]) { return xs.map((e) => typeof e === "object" ? e.id : e); }`, "e.id", "id: Id"},
		{"element mapped to alternative data literals", `type Ref = { id: string; source?: string };
export function f(xs: (string | Ref)[]) { const refs = xs.map((e) => typeof e === "object" ? { id: String(e.id), source: e.source } : { id: String(e), source: undefined }); return refs.filter((r) => !r.source); }`, "r.source", "source: e.source"},
		{"element mapped to alternative literals holding code", `export function f(xs: string[], c: boolean) { return xs.map((e) => c ? { run: () => 1 } : { run: () => 2 }).map((r) => r.run); }`, "r.run", ""},
		{"element of a list of data literals", `const PAGES = [{ path: "/a" }, { path: "/b" }];
export function f() { return PAGES.map((page) => page.path); }`, "page.path", `path: "/a"`},
		{"element of a list of literals holding code", `const PAGES = [{ run: () => 1 }, { run: () => 2 }];
export function f() { return PAGES.map((page) => page.run); }`, "page.run", ""},
		{"second result of Promise.all", `type A = { id: string }; type B = { label: string };
async function a(): Promise<A[]> { return []; }
async function b(): Promise<B[]> { return []; }
export async function f() { const [x, y] = await Promise.all([a(), b()]); return y.map((r) => r.label); }`, "r.label", "label: string"},
		{"elements kept by a named guard", `type Box = { label: string };
function isBox(s: Box | null): s is Box { return !!s; }
export function f(xs: (Box | null)[]) { return xs.filter(isBox).map((r) => r.label); }`, "r.label", "label: string"},
		{"element found in an annotated array", `type Row = { source: string };
export function f(rows: Row[]) { const r = rows.find((x) => x.source); if (!r) return; return r.source; }`, "r.source", "source: string"},
		{"nullable array defaulted to an empty array", `type Row = { blocked_until: string | null };
export function f(rows: Row[] | null | undefined) { return (rows || []).map((r) => r.blocked_until); }`, "r.blocked_until", "blocked_until: string | null"},
		{"const with quoted keys", `const CONFIG = { "source_health": { "limit": 3 } };
export const n = CONFIG.source_health.limit;`, "CONFIG.source_health", `"source_health": { "limit": 3 }`},
		{"nested quoted key", `const CONFIG = { "source_health": { "limit": 3 } };
export const n = CONFIG.source_health.limit;`, "CONFIG.source_health.limit", `"limit": 3`},
		{"comparator of sort after slice", `interface Deployment { createdAt?: number }
export function f(ds: Deployment[]) { return ds.slice().sort((a, b) => (b.createdAt || 0) - (a.createdAt || 0)); }`, "b.createdAt", "createdAt?: number"},
		{"index parameter of map is not an element", `type Row = { size: number };
export function f(rows: Row[]) { return rows.map((r, i) => i.size); }`, "i.size", ""},
		{"loop over a conditional slice", `type Row = { source: string };
declare const raw: unknown;
export function f(limit: number) { const cold = raw as Row[]; const work = limit ? cold.slice(0, limit) : cold; for (const r of work) return r.source; }`, "r.source", "source: string"},
		{"conditional between different types", `type A = { source: string };
type B = { source: number };
declare const a: A; declare const b: B;
export function f(c: boolean) { const x = c ? a : b; return x.source; }`, "x.source", ""},
		{"map after a filter that narrows with instanceof", `class Base { run() { return 1; } }
class Job extends Base { run() { return 2; } }
export function f(xs: Base[]) { return xs.filter((x) => x instanceof Job).map((j) => j.run()); }`, "j.run", ""},
		{"element found by a guard function", `class Base { run() { return 1; } }
class Job extends Base { run() { return 2; } }
function isJob(x: Base): x is Job { return x instanceof Job; }
export function f(xs: Base[]) { const j = xs.find(isJob); if (!j) return; return j.run(); }`, "j.run", "run() { return 2; }"},
		{"filter with a string method", `type Row = { name: string; size: number };
export function f(rows: Row[]) { return rows.filter((r) => r.name.startsWith("a")).map((r) => r.size); }`, "r.size", "size: number"},
		{"conditional with an asserted null", `class A { run() { return 1; } }
class B { run() { return 2; } }
export function f(c: boolean, b: B) { const v = c ? (null as unknown as A) : b; return v.run(); }`, "v.run", ""},
		{"conditional between a class and an instance", `class Foo { static make() { return 1; } make() { return 2; } }
export function f(c: boolean) { const v = c ? Foo : new Foo(); return v.make(); }`, "v.make", ""},
		{"destructured from an asserted object", `interface Deps { store: { configFromEnv(): number } }
declare const deps: unknown;
export function f() { const { store } = deps as Deps; return store.configFromEnv(); }`, "store.configFromEnv", "configFromEnv(): number"},
		{"renamed while destructuring", `interface Deps { store: { configFromEnv(): number } }
export function f(deps: Deps) { const { store: s } = deps; return s.configFromEnv(); }`, "s.configFromEnv", "configFromEnv(): number"},
		{"filter comparing a narrowing to true", `class Base { run() { return 1; } }
class Job extends Base { run() { return 2; } }
export function f(xs: Base[]) { return xs.filter((x) => (x instanceof Job) === true).map((j) => j.run()); }`, "j.run", ""},
		{"filter through a project function", `class Base { run() { return 1; } }
class Job extends Base { run() { return 2; } }
function isJob(x: Base): x is Job;
function isJob(x: any) { return x?.kind === "job"; }
export function f(xs: Base[]) { return xs.filter((x) => isJob(x)).map((j) => j.run()); }`, "j.run", ""},
		{"filter through a library guard", `type Row = { size: number };
export function f(xs: Row[]) { return xs.filter((x) => Array.isArray(x)).map((r) => r.size); }`, "r.size", ""},
		{"destructured with a Readonly annotation", `interface Store { configFromEnv(): number }
class FileStore { configFromEnv() { return 1; } }
interface Deps { store: Store }
export function f() { const { store }: Readonly<Deps> = { store: new FileStore() }; return store.configFromEnv(); }`, "store.configFromEnv", ""},
		{"destructured with an annotation the analyzer cannot read", `interface Store { configFromEnv(): number }
class FileStore { configFromEnv() { return 1; } }
interface Deps { store: Store }
export function f() { const { store }: NonNullable<Deps> = { store: new FileStore() }; return store.configFromEnv(); }`, "store.configFromEnv", ""},
		{"member followed by a spread", `class A { run() { return 1; } }
declare const other: { store: A };
const deps = { store: { run: () => 2 }, ...other };
export function f() { return deps.store.run(); }`, "deps.store.run", ""},
		{"filter narrowing through a const in a block", `class Base { run() { return 1; } }
class Job extends Base { run() { return 2; } }
export function f(xs: Base[]) { return xs.filter((x) => { const ok = x instanceof Job; return ok; }).map((j) => j.run()); }`, "j.run", ""},
		{"filter narrowing with typeof", `interface Sized { length: number }
export function f(xs: Sized[]) { return xs.filter((x) => typeof x === "string").map((s) => s.length); }`, "s.length", ""},
		{"method followed by a spread", `interface R { run(): number }
declare const other: R;
const o = { run() { return 1; }, ...other };
export function f() { return o.run(); }`, "o.run", ""},
		{"union of a project type and Buffer", `interface Out { contentType: string; buf: Uint8Array }
interface Proxy { transform(): Promise<Out | Buffer> }
export async function f(proxy: Proxy) { const out = await proxy.transform(); return (!Buffer.isBuffer(out) && out.contentType) || "x"; }`, "out.contentType", "contentType: string"},
		{"union read where it may be a Buffer", `interface Out { toString(): string }
declare const raw: Out | Buffer;
export function f() { const out: Out | Buffer = raw; if (Buffer.isBuffer(out)) return out.toString(); }`, "out.toString", ""},
		{"union read after an or", `interface Out { contentType: string }
declare const raw: Out | Buffer;
export function f() { const out: Out | Buffer = raw; return !Buffer.isBuffer(out) || out.contentType; }`, "out.contentType", ""},
		{"overloaded method return", `interface A { contentType: string }
interface B { contentType: string }
interface Proxy { transform(x: string): Promise<A | Buffer>; transform(x: number): Promise<B | Buffer> }
export async function f(proxy: Proxy) { const out = await proxy.transform(1); return !Buffer.isBuffer(out) && out.contentType; }`, "out.contentType", ""},
		{"union outside the Buffer check", `interface Out { contentType: string }
interface Proxy { transform(): Promise<Out | Buffer> }
export async function f(proxy: Proxy) { const out = await proxy.transform(); return out.contentType; }`, "out.contentType", ""},
		{"union of two project types", `interface A { contentType: string }
interface B { contentType: number }
export function f(out: A | B) { return out.contentType; }`, "out.contentType", ""},
		{"discriminant of a union alias", `type Plan = { kind: "origin"; url: string } | { kind: "shed"; reason: string } | { kind: "skip" };
declare function plan(): Promise<Plan>;
export async function f() { const p = await plan(); return p.kind; }`, "p.kind", `kind: "origin"`},
		{"member of one union alternative", `type Plan = { kind: "origin"; url: string } | { kind: "shed"; reason: string };
declare const p: Plan;
export function f() { if (p.kind === "origin") return p.url; }`, "p.url", "url: string"},
		{"union member holding code", `type Plan = { kind: "a"; run(): void } | { kind: "b"; run(): number };
declare const p: Plan;
export function f() { return p.run(); }`, "p.run", ""},
		{"union alternative that is an interface", `interface Impl { url(): string }
interface Svc extends Impl { kind: "b" }
type Plan = { kind: "a"; url: string } | Svc;
declare const p: Plan;
export function f() { return p.url; }`, "p.url", ""},
		{"union member typed by a project type", `type Inner = { go(): void };
type Plan = { kind: "a"; inner: Inner } | { kind: "b" };
declare const p: Plan;
export function f() { return p.inner; }`, "p.inner", ""},
		{"optional parameter defaulted to an empty object", `interface Opts { method?: string }
export function f(options?: Opts) { const opts = options || {}; return opts.method; }`, "opts.method", "method?: string"},
		{"default that is an asserted object", `interface A { a?: string }
interface B { b?: string }
export function f(x?: A) { const o = x || ({} as B); return o.b; }`, "o.b", ""},
		{"for-in is not typed by its object", `const keys: { k: () => void }[] = [];
export function f() { for (const k in keys) return k.k; }`, "k.k", ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			m := memberAt(t, map[string]string{"a.ts": c.src}, c.access)
			got := ""
			if m != nil {
				got = m.Text()
			}
			if got != c.want {
				t.Fatalf("MemberNode(%s) = %q, want %q", c.access, got, c.want)
			}
		})
	}
}

func TestLibraryMembers(t *testing.T) {
	cases := []struct {
		name   string
		files  map[string]string
		access string
		want   bool
	}{
		{"optional record property of a project interface", map[string]string{"a.ts": `interface Req { headers?: Record<string, string | undefined> }
const o = { authorization: () => 1 };
export function f(req: Req) { return req.headers?.authorization; }`}, "req.headers?.authorization", true},
		{"string parameter", map[string]string{"a.ts": `export function f(s: string) { return s.startsWith("a"); }`}, "s.startsWith", true},
		{"array of a project class", map[string]string{"a.ts": `class Own { push() { return 1; } }
export function f(xs: Own[]) { return xs.push(new Own()); }`}, "xs.push", true},
		{"map of a project class", map[string]string{"a.ts": `class Own { get() { return 1; } }
export function f(m: Map<string, Own>) { return m.get("a"); }`}, "m.get", true},
		{"project type", map[string]string{"a.ts": `class Own { get() { return 1; } }
export function f(o: Own | undefined) { return o!.get(); }`}, "o!.get", false},
		{"record shadowed by the project", map[string]string{"a.ts": `type Record<K extends string, V> = { [k in K]: V } & { go(): void };
export function f(r: Record<string, number>) { return r.go(); }`}, "r.go", false},
		{"local from a project function returning a library alias", map[string]string{
			"node_modules/neon/package.json": `{ "name": "neon", "types": "index.d.ts" }`,
			"node_modules/neon/index.d.ts":   `export type Fn<A extends boolean, B extends boolean> = { query(s: string): Promise<unknown> };`,
			"a.ts": `import type { Fn } from "neon";
type Sql = Fn<false, false>;
const o = { query: () => 1 };
function getSql(): Sql | null { return null; }
export async function f() { const client = getSql(); if (!client) return; return client.query("x"); }`}, "client.query", true},
		{"parameter typed by a library alias from another project file", map[string]string{
			"node_modules/neon/package.json": `{ "name": "neon", "types": "index.d.ts" }`,
			"node_modules/neon/index.d.ts":   `export type Fn<A extends boolean, B extends boolean> = { query(s: string): Promise<unknown> };`,
			"db.ts": `import type { Fn } from "neon";
export type Sql = Fn<false, false>;`,
			"a.ts": `import type { Sql } from "./db.ts";
const o = { query: () => 1 };
export async function f(sql: Sql | null) { if (!sql) return; return sql.query("x"); }`}, "sql.query", true},
		{"parameter typed by a project alias of a project type", map[string]string{
			"db.ts": `export type Sql = { query(s: string): number };`,
			"a.ts": `import type { Sql } from "./db.ts";
export function f(sql: Sql | null) { if (!sql) return; return sql.query("x"); }`}, "sql.query", false},
		{"awaited library call", map[string]string{
			"node_modules/neon/package.json": `{ "name": "neon", "types": "index.d.ts" }`,
			"node_modules/neon/index.d.ts":   `export type Conn = { query(s: string): void }; export type Pool = { connect(): Promise<Conn> };`,
			"a.ts": `import type { Pool } from "neon";
const o = { query: () => 1 };
export async function f(pool: Pool) { const client = await pool.connect(); return client.query("x"); }`}, "client.query", true},
		{"library generic over a project type", map[string]string{
			"node_modules/neon/package.json": `{ "name": "neon", "types": "index.d.ts" }`,
			"node_modules/neon/index.d.ts":   `export type Box<T> = { query(): T };`,
			"a.ts": `import type { Box } from "neon";
class Own { query() { return 1; } }
export function f(b: Box<Own>) { return b.query(); }`}, "b.query", false},
		{"field narrowed through this", map[string]string{
			"node_modules/neon/package.json": `{ "name": "neon", "types": "index.d.ts" }`,
			"node_modules/neon/index.d.ts":   `export type Pool = { backup(): void };`,
			"a.ts": `import type { Pool } from "neon";
class MyPool { backup() { return 1; } }
export class Job { pool: Pool | undefined; run() { if (this.pool instanceof MyPool) return this.pool.backup(); } }`}, "this.pool.backup", false},
		{"awaited union holding a project promise", map[string]string{"a.ts": `class Own { run() { return 1; } }
export async function f(p: Promise<Own> | undefined) { const r = await p!; return r.run(); }`}, "r.run", false},
		{"library parameter passed to an awaited call that cannot be read", map[string]string{
			"node_modules/web/package.json": `{ "name": "web", "types": "index.d.ts" }`,
			"node_modules/web/index.d.ts":   `export type Req = { method: string };`,
			"a.ts": `import type { Req } from "web";
const o = { method: "GET" };
export async function f(load: () => Promise<{ default: (req: Req) => unknown }>, req: Req) {
  if (req.method !== "POST") return;
  return await (await load()).default(req);
}`}, "req.method", true},
		{"library parameter passed to a call that may guard it", map[string]string{
			"node_modules/web/package.json": `{ "name": "web", "types": "index.d.ts" }`,
			"node_modules/web/index.d.ts":   `export type Req = { method: string };`,
			"a.ts": `import type { Req } from "web";
export function f(load: any, req: Req) {
  if (load().check(req)) return req.method;
}`}, "req.method", false},
		{"library property defaulted to an empty object", map[string]string{
			"node_modules/web/package.json": `{ "name": "web", "types": "index.d.ts" }`,
			"node_modules/web/index.d.ts":   `export type Req = { body: any };`,
			"a.ts": `import type { Req } from "web";
export function f(req: Req) { const body = req.body || {}; return body.email; }`}, "body.email", true},
		{"library property defaulted to a project object", map[string]string{
			"node_modules/web/package.json": `{ "name": "web", "types": "index.d.ts" }`,
			"node_modules/web/index.d.ts":   `export type Req = { body: any };`,
			"a.ts": `import type { Req } from "web";
export function f(req: Req) { const body = req.body || { email: () => 1 }; return body.email(); }`}, "body.email", false},
		{"alias of a record", map[string]string{"a.ts": `type Query = Record<string, string | undefined>;
const o = { limit: () => 1 };
export function f(q: Query) { return q.limit; }`}, "q.limit", true},
		{"alias of a project type", map[string]string{"a.ts": `class Own { limit() { return 1; } }
type Query = Own;
export function f(q: Query) { return q.limit(); }`}, "q.limit", false},
		{"response of an injected fetch", map[string]string{"a.ts": `const o = { ok: () => 1 };
interface Input { url: string; fetchImpl?: typeof fetch }
export async function f({ url, fetchImpl = fetch }: Input) { const res = await fetchImpl(url); return res.ok; }`}, "res.ok", true},
		{"response of an injected fetch with a project default", map[string]string{"a.ts": `const o = { ok: () => 1 };
const fake = async (u: string) => o;
interface Input { fetchImpl?: typeof fetch }
export async function f({ fetchImpl = fake }: Input) { const res = await fetchImpl("x"); return res.ok; }`}, "res.ok", false},
		{"library property or an empty object", map[string]string{
			"node_modules/web/package.json": `{ "name": "web", "types": "index.d.ts" }`,
			"node_modules/web/index.d.ts":   `export type Req = { body: any };`,
			"a.ts": `import type { Req } from "web";
export function f(req: Req) { const body = req.body && typeof req.body === "object" ? req.body : {}; return body.email; }`}, "body.email", true},
		{"result of an arrow returning a record alias", map[string]string{"a.ts": `type Json = Record<string, unknown>;
const o = { type: () => 1 };
const obj = (v: unknown): Json => (v && typeof v === "object" ? (v as Json) : {});
export function f(raw: unknown) { const r = obj(raw); return r.type; }`}, "r.type", true},
		{"return type of a function that returns a library alias", map[string]string{
			"node_modules/neon/package.json": `{ "name": "neon", "types": "index.d.ts" }`,
			"node_modules/neon/index.d.ts":   `export type Fn<A extends boolean, B extends boolean> = { query(s: string): Promise<unknown> };`,
			"db.ts": `import type { Fn } from "neon";
export type Sql = Fn<false, false>;
export function getSql(): Sql | null { return null; }`,
			"a.ts": `import { getSql } from "./db.ts";
const o = { query: () => 1 };
export function f(client: ReturnType<typeof getSql>) { if (client) return client.query("x"); }`}, "client.query", true},
		{"global array merged by the project", map[string]string{"a.ts": `declare global { interface Array<T> { go(): void } }
export function f(xs: number[]) { return xs.go(); }`}, "xs.go", false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			p, obj := receiverOf(t, c.files, c.access)
			if got := p.LibraryMembers(obj); got != c.want {
				t.Fatalf("LibraryMembers(%s) = %v, want %v", obj.Text(), got, c.want)
			}
		})
	}
}

func TestIndexedMember(t *testing.T) {
	cases := []struct {
		name, src string
		want      bool
	}{
		{"unknown index signature", `interface Row { id: string; [k: string]: unknown }
export function f(row: Row) { return row.title; }`, true},
		{"declared member", `interface Row { title: () => string; [k: string]: unknown }
export function f(row: Row) { return row.title; }`, false},
		{"index of functions", `interface Row { [k: string]: () => void }
export function f(row: Row) { return row.title; }`, false},
		{"inherited members", `class Own { title() { return 1; } }
interface Row extends Own { [k: string]: unknown }
export function f(row: Row) { return row.title; }`, false},
	}
	cases = append(cases, []struct {
		name, src string
		want      bool
	}{
		{"record intersected with a literal", `type Row = Record<string, unknown> & { done?: boolean };
export function f(row: Row) { return row.title; }`, true},
		{"element of an optional list in an inline intersection", `type Row = Record<string, unknown> & { done?: boolean };
export function f(s: Row & { items?: Row[] }) { for (const row of s.items ?? []) return row.title; }`, true},
		{"intersection with a part declaring it", `class Own { title() { return 1; } }
export function f(row: Record<string, unknown> & Own) { return row.title; }`, false},
		{"record of functions intersected", `export function f(row: Record<string, () => void> & { done?: boolean }) { return row.title; }`, false},
	}...)
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			p, obj := receiverOf(t, map[string]string{"a.ts": c.src}, "row.title")
			if got := p.IndexedMember(obj.Parent); got != c.want {
				t.Fatalf("IndexedMember = %v, want %v", got, c.want)
			}
		})
	}
}

func TestPresenceChecked(t *testing.T) {
	cases := []struct {
		name, src string
		want      bool
	}{
		{"tested key of an unknown", `export function f(x: unknown) { if (x && typeof x === "object" && "url" in x) return x.url; }`, true},
		{"another key tested", `export function f(x: unknown) { if (x && typeof x === "object" && "id" in x) return x.url; }`, false},
		{"any", `export function f(x: any) { if ("url" in x) return x.url; }`, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			p, obj := receiverOf(t, map[string]string{"a.ts": c.src}, "x.url")
			if got := p.PresenceChecked(obj.Parent); got != c.want {
				t.Fatalf("PresenceChecked = %v, want %v", got, c.want)
			}
		})
	}
}
