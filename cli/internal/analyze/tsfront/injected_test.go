package tsfront

import (
	"os"
	"path/filepath"
	"testing"
)

func TestEnvReadThroughInjectedMembers(t *testing.T) {
	files := map[string]string{
		"ops.ts": `type Fn = (...args: never[]) => unknown;
type Deps<P extends Fn> = { put: P; record: (op: string) => unknown };
function wrap<P extends Fn>(deps: Deps<P>) {
  const put = deps.put;
  const record = deps.record;
  return { put: (...args: Parameters<P>): ReturnType<P> => { record("put"); return Reflect.apply(put, null, args) as ReturnType<P>; } };
}
export { wrap };`,
		"store.ts": `interface QuerySql { query(text: string): Promise<unknown[]>; }
export type { QuerySql };`,
		"quote.ts": `import type { QuerySql } from "./store";
interface Deps { sql: QuerySql | null; quote: () => Promise<number> }
export async function handle({ sql, quote }: Deps) {
  const rows = sql ? await sql.query("select 1") : [];
  return [rows, await quote()];
}`,
		"a.ts": `import { wrap } from "./ops";
import { handle } from "./quote";
async function rawPut(k: string) { return process.env.PUT_BUCKET + k; }
function record(op: string) { return process.env.RECORD_TABLE + op; }
const { put } = wrap({ put: rawPut, record });
const db = { query: async (q: string) => [process.env.DB_URL, q] };
export async function f() { await put("k"); return handle({ sql: db, quote: async () => 1 }); }`,
	}
	use := scanOf(t, files, "a.ts", "f")
	for _, name := range []string{"PUT_BUCKET", "RECORD_TABLE", "DB_URL"} {
		if _, ok := use.Variables[name]; !ok {
			t.Errorf("variables %v, want %s", use.Variables, name)
		}
	}
	if len(use.Unresolved) != 0 {
		t.Errorf("unresolved %v, want none", use.Unresolved)
	}
}

func TestEnvReadThroughGenericTypes(t *testing.T) {
	files := map[string]string{
		"repo.ts": `export interface Repo<T> { load(id: string): T }
export class Users implements Repo<string> { load(id: string) { return process.env.USERS_TABLE + id; } }`,
		"a.ts": `import type { Repo } from "./repo";
export function f(repo: Repo<string>) { return repo.load("1"); }`,
	}
	use := scanOf(t, files, "a.ts", "f")
	if _, ok := use.Variables["USERS_TABLE"]; !ok {
		t.Errorf("variables %v, want USERS_TABLE from the implementation of a generic interface", use.Variables)
	}
}

func TestGenericTypesThatDependOnTheirArgumentsStayUnread(t *testing.T) {
	cases := map[string]string{
		"conditional":  `type Deps<T> = T extends string ? { run: () => void } : { go: () => void };`,
		"intersection": `type Deps<T> = T & { other: () => void };`,
		"mapped":       `type Deps<T> = { [K in keyof T]: T[K] };`,
	}
	for name, decl := range cases {
		t.Run(name, func(t *testing.T) {
			files := map[string]string{
				"a.ts": decl + `
const impl = { run: () => process.env.RUN_VAR };
export function f(deps: Deps<{ run: () => void }>) { return deps.run(); }
export const keep = impl;`,
			}
			use := scanOf(t, files, "a.ts", "f")
			if len(use.Unresolved) == 0 {
				t.Errorf("no unresolved member, want deps.run marked as not followed")
			}
		})
	}
}

func TestGenericTypesKeepWhatTheyCannotList(t *testing.T) {
	cases := map[string]string{
		"generic base": `interface Base<T> { query(q: string): T }
interface Repo<T> extends Base<T> { name: string }
class Impl { name = "x"; query(q: string) { return process.env.WANT + q; } }
export function f(r: Repo<string>) { return r.query("1"); }`,
		"library base": `interface Repo<T> extends Map<string, T> { name: string }
class Impl { name = "x"; get(k: string) { return process.env.WANT + k; } }
export function f(r: Repo<string>) { return r.get("1"); }`,
		"interface index signature": `interface Bag<T> { [k: string]: T; size: number }
class Impl { size = 1; run() { return process.env.WANT; } }
export function f(b: Bag<() => string>) { return b.run(); }`,
		"class index signature": `class Bag<T> { [k: string]: T; size = 1 }
class Impl { size = 1; run() { return process.env.WANT; } }
export function f(b: Bag<() => string>) { return b.run(); }`,
		"merged interface": `interface Deps<T> { a: T }
interface Deps<T> { run(): void }
class Impl { a = 1; run() { return process.env.WANT; } }
export function f(d: Deps<number>) { return d.run(); }`,
		"assertion in parentheses": `interface Repo<T> { name: T }
class Impl { name = "x"; query() { return process.env.WANT; } }
export function f(r: Repo<string>) { return (r as any).query(); }`,
		"assertion under a non-null assertion": `interface Repo<T> { name: T }
class Impl { name = "x"; query() { return process.env.WANT; } }
export function f(r: Repo<string>) { return (r as any)!.query(); }`,
	}
	for name, src := range cases {
		t.Run(name, func(t *testing.T) {
			use := scanOf(t, map[string]string{"a.ts": src}, "a.ts", "f")
			if _, ok := use.Variables["WANT"]; !ok && len(use.Unresolved) == 0 {
				t.Errorf("neither followed nor marked: variables %v", use.Variables)
			}
		})
	}
}

func TestMembersAKnownTypeCannotListAreMarked(t *testing.T) {
	cases := map[string]map[string]string{
		"augmented generic interface": {
			"repo.ts": `export interface Repo<T> { load(): T }`,
			"aug.ts":  `declare module "./repo" { interface Repo<T> { extra(): string } }`,
			"impl.ts": `export class Impl { load() { return "x"; } extra() { return process.env.WANT; } }`,
			"a.ts": `import type { Repo } from "./repo";
import { Impl } from "./impl";
export const keep = Impl;
export function f(r: Repo<string>) { return r.extra(); }`,
		},
		"ambient merge": {
			"a.ts": `interface Repo<T> { run(): T }
declare interface Repo<T> { extra(): string }
class Impl { run() { return 1; } extra() { return process.env.WANT; } }
export function f(r: Repo<string>) { return r.extra(); }`,
		},
		"base class with an index signature": {
			"a.ts": `class Base { [k: string]: any }
class Repo<T> extends Base { v!: T }
class Impl { v = 1; run() { return process.env.WANT; } }
export function f(r: Repo<number>) { return r.run(); }`,
		},
		"base class merged with an interface": {
			"a.ts": `interface Base { extra(): string }
class Base { a = 1 }
class Repo<T> extends Base { v!: T }
class Impl { a = 1; v = 1; extra() { return process.env.WANT; } }
export function f(r: Repo<number>) { return r.extra(); }`,
		},
		"computed key": {
			"a.ts": `const K = "run";
type D<T> = { a: T; [K]: () => string };
class Impl { a = 1; run() { return process.env.WANT; } }
export function f(d: D<number>) { return d.run(); }`,
		},
		"union alias member": {
			"a.ts": `interface Q { query(): string }
interface P { query(): string; p: number }
type QP = Q | P;
interface Deps { sql: QP }
class Impl { query() { return process.env.WANT; } }
export function f({ sql }: Deps) { return sql.query(); }`,
		},
	}
	for name, files := range cases {
		t.Run(name, func(t *testing.T) {
			use := scanOf(t, files, "a.ts", "f")
			if _, ok := use.Variables["WANT"]; !ok && len(use.Unresolved) == 0 {
				t.Errorf("neither followed nor marked: variables %v", use.Variables)
			}
		})
	}
}

func TestLibraryGenericTypesStayUnread(t *testing.T) {
	dir := t.TempDir()
	files := map[string]string{
		"node_modules/runner/package.json": `{"name": "runner", "types": "index.d.ts"}`,
		"node_modules/runner/index.d.ts":   `export interface Runner<H> { run(): Promise<void>; }`,
		"a.ts": `import type { Runner } from "runner";
interface Job { run(): Promise<unknown> }
export interface Mine<H> { run(): H }
export async function f(r: Runner<Job>, m: Mine<Job>) { await r.run(); return m.run(); }`,
	}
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
	typed := map[string]bool{}
	f.Root.Walk(func(n *Node) bool {
		if n.Type == "member_expression" {
			if obj := n.ChildByField("object"); obj != nil && obj.Type == "identifier" {
				typed[obj.Text()] = p.typeOf(obj, 0) != nil
			}
		}
		return true
	})
	if typed["r"] || !typed["m"] {
		t.Errorf("typed %v, want only the project generic m read", typed)
	}
}

func TestNewlyTypedReceiversKeepTheirNotices(t *testing.T) {
	impl := `export class Impl { run() { return process.env.WANT; } }`
	cases := map[string]map[string]string{
		"foreign class through a generic": {
			"bus.ts":   `export class Bus extends EventTarget {}`,
			"mybus.ts": `import { Bus } from "./bus"; export class MyBus extends Bus { dispatchEvent(e: Event) { return Boolean(process.env.WANT); } }`,
			"a.ts": `import type { Bus } from "./bus"; import "./mybus";
interface Deps<T> { bus: Bus; t: T }
export function f(d: Deps<number>) { return d.bus.dispatchEvent(new Event("x")); }`,
		},
		"mapped member of a destructured parameter": {
			"impl.ts": impl,
			"a.ts": `import "./impl";
interface Foo { run(): unknown; n: number }
interface Deps { x: Partial<Foo> }
export function f({ x }: Deps) { return x.run?.(); }`,
		},
		"record through a generic": {
			"impl.ts": impl,
			"a.ts": `import "./impl";
interface Deps<T> { h: Record<string, () => unknown>; t: T }
export function f(d: Deps<number>) { return d.h.run(); }`,
		},
	}
	for name, files := range cases {
		t.Run(name, func(t *testing.T) {
			use := scanOf(t, files, "a.ts", "f")
			if _, ok := use.Variables["WANT"]; !ok && len(use.Unresolved) == 0 {
				t.Errorf("neither followed nor marked: variables %v", use.Variables)
			}
		})
	}
}

func TestMergedGenericBasesAreNotRead(t *testing.T) {
	dir := t.TempDir()
	src := `interface Base<T> { query(q: string): T }
interface Base<T> { query(q: number): T }
interface Repo extends Base<string> { name: string }
export function f(r: Repo) { return r.query("1"); }`
	if err := os.WriteFile(filepath.Join(dir, "a.ts"), []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}
	p := NewProject()
	p.Root = dir
	f := p.Load(filepath.Join(dir, "a.ts"))
	f.Root.Walk(func(n *Node) bool {
		if n.Type == "member_expression" && n.ChildByField("property").Text() == "query" {
			if m := p.MemberNode(n); m != nil {
				t.Errorf("r.query resolved to %q, want it refused", m.Text())
			}
		}
		return true
	})
}

func TestValuesSetElsewhereAreMarked(t *testing.T) {
	cases := map[string]map[string]string{
		"library interface member": {
			"node_modules/neon/package.json": `{"name": "neon", "types": "index.d.ts"}`,
			"node_modules/neon/index.d.ts":   `export interface Client { query(q: string): Promise<unknown[]> }`,
			"fake.ts":                        `export function makeFake() { return { query: async (q: string) => [process.env.WANT, q] }; }`,
			"a.ts": `import type { Client } from "neon";
import "./fake";
interface Deps<T> { client: Client; t: T }
export function f(d: Deps<number>) { return d.client.query("x"); }`,
		},
		"constructor parameter property": {
			"box.ts": `export class Box<T> { constructor(public run: T) {} }
export class Other { run() { return 1; } }`,
			"wire.ts": `import { Box } from "./box";
function rawRun() { return process.env.WANT; }
export function wire() { return new Box(rawRun); }`,
			"a.ts": `import type { Box } from "./box";
import "./wire";
export function f(b: Box<() => string>) { return b.run(); }`,
		},
	}
	for name, files := range cases {
		t.Run(name, func(t *testing.T) {
			use := scanOf(t, files, "a.ts", "f")
			if _, ok := use.Variables["WANT"]; !ok && len(use.Unresolved) == 0 {
				t.Errorf("neither followed nor marked: variables %v", use.Variables)
			}
		})
	}
}

func TestAliasesOfLibraryTypesStayQuiet(t *testing.T) {
	files := map[string]string{
		"a.ts": `type Cache = Map<string, string>;
class Other { get(k: string) { return k; } }
export const keep = new Other();
export function f(c: Cache) { return c.get("k"); }`,
	}
	if use := scanOf(t, files, "a.ts", "f"); len(use.Unresolved) != 0 {
		t.Errorf("unresolved %v, want none for a built-in type's member", use.Unresolved)
	}
}

func TestAmbientMergesAreNotRead(t *testing.T) {
	dir := t.TempDir()
	src := `interface Repo<T> { run(): T }
declare interface Repo<T> { run(x: number): T }
export function f(r: Repo<string>) { return r.run(); }`
	if err := os.WriteFile(filepath.Join(dir, "a.ts"), []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}
	p := NewProject()
	p.Root = dir
	f := p.Load(filepath.Join(dir, "a.ts"))
	f.Root.Walk(func(n *Node) bool {
		if n.Type == "member_expression" && n.ChildByField("property").Text() == "run" {
			if m := p.MemberNode(n); m != nil {
				t.Errorf("r.run resolved to %q, want it refused", m.Text())
			}
		}
		return true
	})
}

func TestLastReviewCasesKeepTheirNotices(t *testing.T) {
	impl := `export class Impl { run() { return process.env.WANT; } }`
	cases := map[string]map[string]string{
		"alias of an ambient interface": {
			"tsconfig.json": `{}`,
			"globals.d.ts":  `interface AppDeps { run(): string | undefined }`,
			"impl.ts":       impl,
			"a.ts": `import "./impl";
type Deps = AppDeps;
export function f({ d }: { d: Deps }) { return d.run(); }`,
		},
		"initialized field set from outside": {
			"box.ts": `export class Svc<T> { t!: T; handler: () => string | undefined = () => "x"; }`,
			"wire.ts": `import { Svc } from "./box";
export function wire(s: Svc<number>) { s.handler = () => process.env.WANT; }`,
			"other.ts": `export const o = { handler: () => 1 };`,
			"a.ts": `import type { Svc } from "./box"; import "./wire"; import "./other";
export function f(s: Svc<number>) { return s.handler(); }`,
		},
	}
	for name, files := range cases {
		t.Run(name, func(t *testing.T) {
			use := scanOf(t, files, "a.ts", "f")
			if _, ok := use.Variables["WANT"]; !ok && len(use.Unresolved) == 0 {
				t.Errorf("neither followed nor marked: variables %v", use.Variables)
			}
		})
	}
}

func TestAugmentedGenericInterfacesAreNotRead(t *testing.T) {
	dir := t.TempDir()
	files := map[string]string{
		"package.json": `{"name": "app"}`,
		"repo.ts":      `export interface Repo<T> { load(): T }`,
		"aug.ts": `import "./repo";
declare module "./repo" { interface Repo<T> { load(x: number): string } }`,
		"a.ts": `import type { Repo } from "./repo";
export function f(r: Repo<string>) { return r.load(1); }`,
	}
	for name, text := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	p := NewProject()
	p.Root = dir
	f := p.Load(filepath.Join(dir, "a.ts"))
	f.Root.Walk(func(n *Node) bool {
		if n.Type == "member_expression" && n.ChildByField("property").Text() == "load" {
			if m := p.MemberNode(n); m != nil {
				t.Errorf("r.load resolved to %q, want it refused", m.Text())
			}
		}
		return true
	})
}

func TestSeventhReviewCasesKeepTheirNotices(t *testing.T) {
	wire := `export function wire() { return { run: () => process.env.WANT, query: async () => [process.env.WANT] }; }`
	cases := map[string]map[string]string{
		"alias of a callable record": {
			"wire.ts": wire,
			"a.ts": `import "./wire";
type Handlers = Record<string, () => string | undefined>;
export function f({ h }: { h: Handlers }) { return h.run(); }`,
		},
		"alias of a library interface": {
			"node_modules/neon/package.json": `{"name": "neon", "types": "index.d.ts"}`,
			"node_modules/neon/index.d.ts":   `export interface Client { query(q: string): Promise<unknown[]> }`,
			"wire.ts":                        wire,
			"a.ts": `import type { Client } from "neon"; import "./wire";
type C = Client;
export function f({ client }: { client: C }) { return client.query("x"); }`,
		},
		"method replaced by assignment": {
			"box.ts": `export class Svc<T> { t!: T; run() { return "x"; } }`,
			"wire.ts": `import { Svc } from "./box";
export function wire(s: Svc<number>) { s.run = () => process.env.WANT ?? ""; }`,
			"a.ts": `import type { Svc } from "./box"; import "./wire";
export function f(s: Svc<number>) { return s.run(); }`,
		},
	}
	for name, files := range cases {
		t.Run(name, func(t *testing.T) {
			use := scanOf(t, files, "a.ts", "f")
			if _, ok := use.Variables["WANT"]; !ok && len(use.Unresolved) == 0 {
				t.Errorf("neither followed nor marked: variables %v", use.Variables)
			}
		})
	}
}

func TestGenericsInNamespacesAreNotRead(t *testing.T) {
	dir := t.TempDir()
	src := `export namespace N { export interface R<T> { load(): T } }
export namespace N { export interface R<T> { load(x: number): string } }
export function f(r: N.R<string>) { return r.load(1); }`
	if err := os.WriteFile(filepath.Join(dir, "a.ts"), []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}
	p := NewProject()
	p.Root = dir
	f := p.Load(filepath.Join(dir, "a.ts"))
	f.Root.Walk(func(n *Node) bool {
		if n.Type == "member_expression" && n.ChildByField("property").Text() == "load" {
			if m := p.MemberNode(n); m != nil {
				t.Errorf("r.load resolved to %q, want it refused", m.Text())
			}
		}
		return true
	})
}

func TestEighthReviewCasesKeepTheirNotices(t *testing.T) {
	cases := map[string]map[string]string{
		"library alias with an inherited member": {
			"node_modules/tf/package.json": `{"name": "tf", "types": "index.d.ts"}`,
			"node_modules/tf/index.d.ts": `export interface Base<T> { query(q: string): T }
export interface Client extends Base<string> {}`,
			"wire.ts": `export function wire() { return { query: async () => [process.env.WANT] }; }`,
			"a.ts": `import type { Client } from "tf"; import "./wire";
type C = Client;
export function f({ c }: { c: C }) { return c.query("x"); }`,
		},
		"method replaced through Object.assign": {
			"box.ts": `export class Svc<T> { t!: T; run(): string | undefined { return "x"; } }`,
			"wire.ts": `import { Svc } from "./box";
export function wire(s: Svc<number>) { Object.assign(s, { run: () => process.env.WANT }); }`,
			"a.ts": `import type { Svc } from "./box"; import "./wire";
export function f(s: Svc<number>) { return s.run(); }`,
		},
		"method replaced through a string key": {
			"box.ts": `export class Svc<T> { t!: T; run(): string | undefined { return "x"; } }`,
			"wire.ts": `import { Svc } from "./box";
export function wire(s: Svc<number>) { s["run"] = () => process.env.WANT; }`,
			"a.ts": `import type { Svc } from "./box"; import "./wire";
export function f(s: Svc<number>) { return s.run(); }`,
		},
	}
	for name, files := range cases {
		t.Run(name, func(t *testing.T) {
			use := scanOf(t, files, "a.ts", "f")
			if _, ok := use.Variables["WANT"]; !ok && len(use.Unresolved) == 0 {
				t.Errorf("neither followed nor marked: variables %v", use.Variables)
			}
		})
	}
}

func TestCallableLibraryInterfacesStayQuiet(t *testing.T) {
	files := map[string]string{
		"node_modules/neon/package.json": `{"name": "neon", "types": "index.d.ts"}`,
		"node_modules/neon/index.d.ts": `export interface Sql { (strings: TemplateStringsArray): Promise<unknown[]>; query(q: string): Promise<unknown[]>; unsafe(q: string): unknown }
export interface Pool { query(q: string): Promise<unknown[]>; end(): Promise<void> }`,
		"fake.ts": `export const fake = { query: async (q: string) => [q] };`,
		"a.ts": `import type { Sql, Pool } from "neon"; import "./fake";
type S = Sql;
type P = Pool;
export function f({ sql, pool }: { sql: S; pool: P }) { return [sql.query("x"), pool.query("y")]; }`,
	}
	if use := scanOf(t, files, "a.ts", "f"); len(use.Unresolved) != 0 {
		t.Errorf("unresolved %v, want none: no app value has every member these interfaces require", use.Unresolved)
	}
}

func TestOrdinaryWritesDoNotMarkMethods(t *testing.T) {
	files := map[string]string{
		"store.ts": `export class Store { get(k: string) { return k; } put(k: string) { return k; } }`,
		"util.ts": `export const merge = (a: object, b: object) => Object.assign({}, a, b);
export function fill(n: number) { const a = []; const m: Record<string, number> = {}; for (let i = 0; i < n; i++) { a[i] = i; m[String(i)] = i; } return [a, m]; }`,
		"a.ts": `import { Store } from "./store"; import { merge, fill } from "./util";
export function f(s: Store) { merge({}, {}); fill(1); return [s.get("a"), s.put("b")]; }`,
	}
	if use := scanOf(t, files, "a.ts", "f"); len(use.Unresolved) != 0 {
		t.Errorf("unresolved %v, want none", use.Unresolved)
	}
}

func TestCallableLibraryWrappersAreMarked(t *testing.T) {
	files := map[string]string{
		"node_modules/lib/package.json": `{"name": "lib", "types": "index.d.ts"}`,
		"node_modules/lib/index.d.ts":   `export interface Sql { (s: TemplateStringsArray): Promise<unknown[]>; query(q: string): Promise<unknown[]> }`,
		"wire.ts": `import type { Sql } from "lib";
export const other = 1;
export function counted(inner: Sql): Sql {
  return Object.assign((s: TemplateStringsArray) => inner(s), { query: async (q: string) => { console.log(process.env.WANT); return inner.query(q); } });
}`,
		"a.ts": `import type { Sql } from "lib"; import { other } from "./wire";
type S = Sql; export const make = other;
export function f({ s }: { s: S }) { return s.query("x"); }`,
	}
	use := scanOf(t, files, "a.ts", "f")
	if _, ok := use.Variables["WANT"]; !ok && len(use.Unresolved) == 0 {
		t.Errorf("neither followed nor marked: variables %v", use.Variables)
	}
}
