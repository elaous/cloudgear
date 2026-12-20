package generate

import "testing"

func TestCallsReachImplementationsAndOverrides(t *testing.T) {
	cases := []struct {
		name    string
		handler string
	}{
		{"interface implemented by a class", `import { sa } from "./stores.ts";
interface Reader { read(): unknown }
class Repo implements Reader { read() { return sa.get("k"); } }
function use(r: Reader) { return r.read(); }
export default async function handler() { return use(new Repo()); }
`},
		{"interface matched by a class's shape", `import { sa } from "./stores.ts";
interface Store { configFromEnv(): unknown }
class FileStore { configFromEnv() { return sa.get("k"); } }
interface Deps { store: Store }
export default async function handler() { const { store }: Deps = { store: new FileStore() }; return store.configFromEnv(); }
`},
		{"type literal matched by an object literal", `import { sa } from "./stores.ts";
type Deps = { read(k: string): unknown };
function warm(d: Deps) { return d.read("k"); }
export default async function handler() { return warm({ read: (k: string) => sa.get(k) }); }
`},
		{"method overridden in a subclass", `import { sa } from "./stores.ts";
class A { run(): unknown { return null; } }
class B extends A { run() { return sa.get("k"); } }
function call(x: A) { return x.run(); }
export default async function handler() { return call(new B()); }
`},
		{"abstract method", `import { sa } from "./stores.ts";
abstract class Job { abstract run(): unknown; go() { return this.run(); } }
class Upload extends Job { run() { return sa.get("k"); } }
export default async function handler() { return new Upload().go(); }
`},
		{"interface implemented in another imported file", `import { sa } from "./stores.ts";
import type { Reader } from "./reader.ts";
import { make } from "./impl.ts";
function use(r: Reader) { return r.read(); }
export default async function handler() { void sa; return use(make()); }
`},
		{"class implementing an abstract class", `import { sa } from "./stores.ts";
abstract class Repo { abstract find(): unknown }
class PgRepo implements Repo { find() { return sa.get("k"); } }
function call(x: Repo) { return x.find(); }
export default async function handler() { return call(new PgRepo()); }
`},
		{"interface with optional members and parameter properties", `import { sa } from "./stores.ts";
interface Reader { label?: string; readonly bucket: string; read(): unknown }
class R { constructor(readonly bucket: string) {} read() { return sa.get("k"); } }
function use(r: Reader) { return r.read(); }
export default async function handler() { return use(new R("b")); }
`},
	}
	extra := map[string]string{
		"reader.ts": `export interface Reader { read(): unknown }
`,
		"impl.ts": `import { sb } from "./stores.ts";
import type { Reader } from "./reader.ts";
class Impl implements Reader { read() { return sb.get("k"); } }
export function make(): Reader { return new Impl(); }
`,
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			files := map[string]string{"handler.ts": c.handler}
			for k, v := range extra {
				files[k] = v
			}
			m, err := analyzeFiles(t, files)
			if err != nil {
				t.Fatal(err)
			}
			got := usedResources(m)
			want := "basea"
			if c.name == "interface implemented in another imported file" {
				want = "baseb"
			}
			if !got[want] {
				t.Fatalf("uses %v, want %s", got, want)
			}
		})
	}
}

func TestImplementationsComeFromTheBundleEntry(t *testing.T) {
	files := map[string]string{
		"setup.ts": `import { FunctionRouter } from "@cloudgear/functions";
import { svc } from "./main.ts";

new FunctionRouter("aws").url("GET", "/h", svc.handle, { name: "h" });
`,
		"reader.ts": `export interface Reader { read(): unknown }
`,
		"service.ts": `import type { Reader } from "./reader.ts";
export class Service { constructor(private r: Reader) {} handle() { return this.r.read(); } }
`,
		"s3.ts": `import { sa } from "./stores.ts";
import type { Reader } from "./reader.ts";
export class S3Reader implements Reader { read() { return sa.get("k"); } }
`,
		"main.ts": `import { Service } from "./service.ts";
import { S3Reader } from "./s3.ts";
export const svc = new Service(new S3Reader());
`,
	}
	m, err := analyzeFiles(t, files)
	if err != nil {
		t.Fatal(err)
	}
	if got := usedResources(m); !got["basea"] {
		t.Fatalf("uses %v, want basea from the reader main.ts builds", got)
	}
}

func TestSuperCallsDoNotReachSiblingOverrides(t *testing.T) {
	m, err := analyzeFiles(t, map[string]string{"handler.ts": `import { sa, sb } from "./stores.ts";
class A { run(): unknown { return sa.get("k"); } }
class B extends A { run() { return super.run(); } }
class C extends A { run() { return sb.get("k"); } }
void C;
export default async function handler() { return new B().run(); }
`})
	if err != nil {
		t.Fatal(err)
	}
	if got := usedResources(m); !got["basea"] || got["baseb"] {
		t.Fatalf("uses %v, want basea and not baseb", got)
	}
}

func TestCallsOnValuesOfAKnownClass(t *testing.T) {
	cases := []struct {
		name, handler string
		want, not     string
	}{
		{"this calls reach only subclasses", `import { sa, sb } from "./stores.ts";
class CreateUser { execute() { return this.validate(); } validate() { return sa.get("k"); } }
class DeleteUser { execute() { return this.validate(); } validate() { return sb.get("k"); } }
void DeleteUser;
export default async function handler() { return new CreateUser().execute(); }
`, "basea", "baseb"},
		{"value asserted to an interface", `import { sa } from "./stores.ts";
interface Reader { read(): unknown }
class Repo { read() { return sa.get("k"); } }
export default async function handler() { const r = new Repo() as unknown as Reader; return r.read(); }
`, "basea", ""},
		{"class with a library base and an interface it shares with that base", `import { EventEmitter } from "emitter";
import { sa } from "./stores.ts";
interface Bus { emit(name: string): boolean; flush(): unknown }
class AppBus extends EventEmitter { flush() { return sa.get("k"); } }
function use(b: Bus) { return b.flush(); }
export default async function handler() { return use(new AppBus() as unknown as Bus); }
`, "basea", ""},
		{"function property typed with an alias", `import { sa } from "./stores.ts";
type Runner = () => unknown;
interface Deps { run: Runner }
class Impl { run() { return sa.get("k"); } }
function use(d: Deps) { return d.run(); }
export default async function handler() { return use(new Impl()); }
`, "basea", ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			m, err := analyzeFiles(t, map[string]string{
				"handler.ts":                        c.handler,
				"node_modules/emitter/package.json": `{"name": "emitter", "types": "index.d.ts"}`,
				"node_modules/emitter/index.d.ts": `export declare class EventEmitter { emit(name: string): boolean; }
`,
			})
			if err != nil {
				t.Fatal(err)
			}
			got := usedResources(m)
			if !got[c.want] || (c.not != "" && got[c.not]) {
				t.Fatalf("uses %v, want %s and not %q", got, c.want, c.not)
			}
		})
	}
}

func TestDataMembersAreNotExpanded(t *testing.T) {
	m, err := analyzeFiles(t, map[string]string{
		"handler.ts": `import { BlobStore } from "@cloudgear/blob";
import { sa, sb } from "./stores.ts";
interface User { name: string }
interface Ctx { user: User }
interface Cfg { bucket: BlobStore }
function greet(c: Ctx) { return c.user.name; }
const a: Cfg = { bucket: sa };
export const other = { bucket: sb };
export function parse(raw: any) { return { user: raw.parse() }; }
function f(c: Cfg) { return c.bucket.get("k"); }
export default async function handler() { greet({ user: { name: "x" } }); return f(a); }
`,
		"parser.ts": `export class Parser { parse() { return 1; } }
`,
	})
	if err != nil {
		t.Fatal(err)
	}
	if got := usedResources(m); !got["basea"] || got["baseb"] {
		t.Fatalf("uses %v, want basea and not baseb", got)
	}
}

func TestMethodsPassedAsValuesReachImplementations(t *testing.T) {
	cases := map[string]string{
		"callback": `import { sa } from "./stores.ts";
interface Svc { flush(): unknown }
class S implements Svc { flush() { return sa.get("k"); } }
function later(f: () => unknown) { return f(); }
function use(s: Svc) { return later(s.flush); }
export default async function handler() { return use(new S()); }
`,
		"bound override": `import { sa } from "./stores.ts";
class A { go(): unknown { return null; } start() { return [1].map(this.go.bind(this)); } }
class B extends A { go() { return sa.get("k"); } }
export default async function handler() { return new B().start(); }
`,
		"member copied by a spread": `import { sa } from "./stores.ts";
interface Svc { run(): unknown; name(): unknown }
const base = { run() { return sa.get("k"); } };
const all: Svc[] = [{ ...base, name: () => 1 }];
export default async function handler() { return all.map((s) => s.run()); }
`,
	}
	for name, handler := range cases {
		t.Run(name, func(t *testing.T) {
			m, err := analyzeFiles(t, map[string]string{"handler.ts": handler})
			if err != nil {
				t.Fatal(err)
			}
			if got := usedResources(m); !got["basea"] {
				t.Fatalf("uses %v, want basea", got)
			}
		})
	}
}

func TestReadsOfLooselyTypedMembersStayInTheirHandler(t *testing.T) {
	m, err := analyzeFiles(t, map[string]string{"handler.ts": `import { sa, sb } from "./stores.ts";
interface Res { status: number; body: unknown }
function send(r: Res) { return JSON.stringify(r.body); }
export async function other() { return send({ status: 200, body: await sb.get("z") }); }
export default async function handler() { return send({ status: 200, body: await sa.get("k") }); }
`})
	if err != nil {
		t.Fatal(err)
	}
	if got := usedResources(m); !got["basea"] || got["baseb"] {
		t.Fatalf("uses %v, want basea and not baseb", got)
	}
}

func TestFunctionMembersReadFromARegistry(t *testing.T) {
	registry := map[string]string{
		"jobs.ts": `export interface Job { run: (() => unknown) | undefined; Make: new () => unknown }
export const jobs: Job[] = [];
`,
		"impl.ts": `import { sa } from "./stores.ts";
import { jobs } from "./jobs.ts";
function go() { return sa.get("k"); }
class G { constructor() { void sa.get("k"); } }
jobs.push({ run: go, Make: G });
`,
	}
	cases := map[string]string{
		"call": `import "./impl.ts";
import { jobs } from "./jobs.ts";
export default async function handler() { return jobs.map((j) => j.run?.call(j)); }
`,
		"value called later": `import "./impl.ts";
import { jobs } from "./jobs.ts";
export default async function handler() { return jobs.map((j) => { const f = j.run; return f?.(); }); }
`,
		"constructor": `import "./impl.ts";
import { jobs } from "./jobs.ts";
export default async function handler() { return jobs.map((j) => new j.Make()); }
`,
	}
	for name, handler := range cases {
		t.Run(name, func(t *testing.T) {
			files := map[string]string{"handler.ts": handler}
			for k, v := range registry {
				files[k] = v
			}
			m, err := analyzeFiles(t, files)
			if err != nil {
				t.Fatal(err)
			}
			if got := usedResources(m); !got["basea"] {
				t.Fatalf("uses %v, want basea", got)
			}
		})
	}
}

func TestErrorSubclassesAreNotSubclassesOfEverything(t *testing.T) {
	m, err := analyzeFiles(t, map[string]string{"handler.ts": `import { sa, sb } from "./stores.ts";
export class AppError extends Error { run() { return sb.get("x"); } }
class A { run() { return sa.get("k"); } go() { return this.run(); } }
export default async function handler() { if (Math.random() > 2) throw new AppError("x"); return new A().go(); }
`})
	if err != nil {
		t.Fatal(err)
	}
	if got := usedResources(m); !got["basea"] || got["baseb"] {
		t.Fatalf("uses %v, want basea and not baseb", got)
	}
}

func TestTypeofAndMixedUnionDataMembersStayInTheirHandler(t *testing.T) {
	m, err := analyzeFiles(t, map[string]string{"handler.ts": `import { sa, sb } from "./stores.ts";
interface Deps { store: typeof sa; body: unknown | (() => unknown) }
function f(d: Deps) { void d.body; return d.store.get("k"); }
export function other() { return f({ store: sb, body: sb.get("z") }); }
export default async function handler() { return f({ store: sa, body: 1 }); }
`})
	if err != nil {
		t.Fatal(err)
	}
	if got := usedResources(m); !got["basea"] || got["baseb"] {
		t.Fatalf("uses %v, want basea and not baseb", got)
	}
}

func TestMaybeFunctionMembersReadByValueReachClassMethods(t *testing.T) {
	cases := map[string]string{
		"typeof a wrapped const": `import { sa } from "./stores.ts";
function wrap<F>(f: F): F { return f; }
const load = wrap(async (k: string) => k);
interface R { load: typeof load }
class Impl implements R { load(k: string) { return sa.get(k); } }
function use(r: R) { const g = r.load; return g("k"); }
export default async function handler() { return use(new Impl()); }
`,
		"value or thunk": `import { sa } from "./stores.ts";
interface R { value: string | (() => unknown) }
class Impl implements R { value() { return sa.get("k"); } }
function use(r: R) { const v = r.value; return typeof v === "function" ? v() : v; }
export default async function handler() { return use(new Impl()); }
`,
	}
	for name, handler := range cases {
		t.Run(name, func(t *testing.T) {
			m, err := analyzeFiles(t, map[string]string{"handler.ts": handler})
			if err != nil {
				t.Fatal(err)
			}
			if got := usedResources(m); !got["basea"] {
				t.Fatalf("uses %v, want basea", got)
			}
		})
	}
}

func TestCircularTypeofDoesNotCrash(t *testing.T) {
	_, err := analyzeFiles(t, map[string]string{"handler.ts": `import { sa } from "./stores.ts";
type T = typeof a;
const a: T = () => sa.get("k");
interface R { load: T }
function use(r: R) { const g = r.load; return g(); }
export default async function handler() { return use({ load: a }); }
`})
	_ = err
}
