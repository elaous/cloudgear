package generate

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/elaous/cloudgear/cli/internal/analyze"
	"github.com/elaous/cloudgear/cli/internal/analyze/tsfront"
)

const basesSetup = `import { FunctionRouter } from "@cloudgear/functions";

new FunctionRouter("aws").url("GET", "/h", "./handler.ts", { name: "h" });
`

const basesStores = `import { BlobStore } from "@cloudgear/blob";

export const sa = new BlobStore("aws", "://basea");
export const sb = new BlobStore("aws", "://baseb");
`

func analyzeFiles(t *testing.T, files map[string]string) (*analyze.Model, error) {
	t.Helper()
	repo, err := filepath.Abs("../../..")
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "node_modules"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(repo, "node_modules", "@cloudgear"), filepath.Join(dir, "node_modules", "@cloudgear")); err != nil {
		t.Fatal(err)
	}
	if _, ok := files["setup.ts"]; !ok {
		files["setup.ts"] = basesSetup
	}
	files["stores.ts"] = basesStores
	for name, body := range files {
		path := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if target, ok := strings.CutPrefix(body, "-> "); ok {
			if err := os.Symlink(filepath.Join(dir, target), path); err != nil {
				t.Fatal(err)
			}
			continue
		}
		if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	p := tsfront.NewProject()
	p.Root = dir
	return analyze.NewTypeScript(p).Analyze(analyze.Input{Root: dir, Entry: filepath.Join(dir, "setup.ts"), Env: map[string]string{"ENV_DOMAIN": "example.com"}})
}

func usedResources(m *analyze.Model) map[string]bool {
	out := map[string]bool{}
	for _, u := range m.Functions[0].Uses {
		if len(u.Accesses) > 0 {
			out[u.Resource] = true
		}
	}
	return out
}

// wrongDeclaration names the resource a case reaches only by resolving to the wrong declaration.
var wrongDeclaration = map[string]string{"class injected through a namespace-qualified type": "baseb"}

func TestResultsAndClassBasesAreNeverHalfRead(t *testing.T) {
	cases := []struct {
		name  string
		files map[string]string
		// want are the resources the handler reaches; empty means the analyzer must refuse.
		want []string
	}{
		{"overloaded function through a namespace", map[string]string{
			"lib.ts": `import { sa, sb } from "./stores.ts";
export class A { run() { return sa.get("k"); } }
export class B { run() { return sb.get("k"); } }
export function make(k: "a"): A;
export function make(k: "b"): B;
export function make(k: string) { return (k === "a" ? new A() : new B()) as A; }
`,
			"handler.ts": `import * as lib from "./lib.ts";
export default async function handler() { return lib.make("b").run(); }
`}, nil},
		{"type parameter named like a project class", map[string]string{
			"lib.ts": `import { sa } from "./stores.ts";
export class Item { run() { return sa.get("k"); } }
export function pick<Item>(x: Item): Item { return x; }
`,
			"handler.ts": `import * as lib from "./lib.ts";
import { sb } from "./stores.ts";
class Other { run() { return sb.get("k"); } }
export default async function handler() { return lib.pick(new Other()).run(); }
`}, nil},
		{"generator result", map[string]string{
			"lib.ts": `import { sa } from "./stores.ts";
export class Cursor { next() { return sa.get("k"); } }
export function* items() { return new Cursor(); }
`,
			"handler.ts": `import * as lib from "./lib.ts";
export default async function handler() { return lib.items().next(); }
`}, nil},
		{"package base typed with export =", map[string]string{
			"node_modules/emitter/package.json": `{"name": "emitter", "types": "index.d.ts"}`,
			"node_modules/emitter/index.d.ts": `declare class EventEmitter { emit(name: string): boolean; }
export = EventEmitter;
`,
			"handler.ts": `import EventEmitter from "emitter";
import { sa } from "./stores.ts";
class Bus extends EventEmitter {}
export default async function handler() { new Bus(); return sa.get("k"); }
`}, []string{"basea"}},
		{"package base built by a call", map[string]string{
			"node_modules/effectish/package.json": `{"name": "effectish", "types": "index.d.ts"}`,
			"node_modules/effectish/index.d.ts": `export declare const Data: { TaggedError(tag: string): new () => Error };
`,
			"handler.ts": `import { Data } from "effectish";
import { sa } from "./stores.ts";
class NotFound extends Data.TaggedError("NotFound") {}
export default async function handler() { new NotFound(); return sa.get("k"); }
`}, []string{"basea"}},
		{"base read through a project namespace", map[string]string{
			"base.ts": `import { sa } from "./stores.ts";
export class Base { constructor() { void sa.get("k"); } }
`,
			"handler.ts": `import * as m from "./base.ts";
class Child extends m.Base {}
export default async function handler() { return new Child(); }
`}, []string{"basea"}},
		{"base held in a constant", map[string]string{
			"handler.ts": `import { sa } from "./stores.ts";
const Base = class { constructor() { void sa.get("k"); } };
class Child extends Base {}
export default async function handler() { return new Child(); }
`}, []string{"basea"}},
		{"class expression with a project base", map[string]string{
			"handler.ts": `import { sa } from "./stores.ts";
class Base { constructor() { void sa.get("k"); } }
const Child = class extends Base {};
export default async function handler() { return new Child(); }
`}, []string{"basea"}},
		{"package mixin over a project base", map[string]string{
			"node_modules/mixins/package.json": `{"name": "mixins", "types": "index.d.ts"}`,
			"node_modules/mixins/index.d.ts": `export declare function Mixin<T>(base: T): T;
`,
			"handler.ts": `import { Mixin } from "mixins";
import { sa } from "./stores.ts";
class Base { constructor() { void sa.get("k"); } }
class Child extends Mixin(Base) {}
export default async function handler() { return new Child(); }
`}, []string{"basea"}},
		{"base from a workspace package", map[string]string{
			"packages/db/package.json": `{"name": "@acme/db", "main": "index.ts"}`,
			"packages/db/index.ts": `import { sa } from "../../stores.ts";
export class Repo { constructor() { void sa.get("k"); } }
`,
			"node_modules/@acme/db": "-> packages/db",
			"handler.ts": `import { Repo } from "@acme/db";
class Users extends Repo {}
export default async function handler() { return new Users(); }
`}, []string{"basea"}},
		{"generic function whose type parameter shadows nothing", map[string]string{
			"lib.ts": `import { sa } from "./stores.ts";
export class Client { get() { return sa.get("k"); } }
export async function connect<T extends object>(opts: T): Promise<Client> { void opts; return new Client(); }
`,
			"handler.ts": `import { connect } from "./lib.ts";
export default async function handler() { const c = await connect({}); return c.get(); }
`}, []string{"basea"}},
		{"package class re-exported by a project file", map[string]string{
			"node_modules/emitter/package.json": `{"name": "emitter", "types": "index.d.ts"}`,
			"node_modules/emitter/index.d.ts": `export declare class EventEmitter { emit(name: string): boolean; }
`,
			"lib.ts": `export { EventEmitter } from "emitter";
`,
			"star.ts": `export * from "emitter";
`,
			"handler.ts": `import { EventEmitter } from "./lib.ts";
import * as lib from "./lib.ts";
import { EventEmitter as Starred } from "./star.ts";
import { sa } from "./stores.ts";
class Bus extends EventEmitter {}
class Hub extends lib.EventEmitter {}
class Tap extends Starred {}
export default async function handler() { new Bus(); new Hub(); new Tap(); return sa.get("k"); }
`}, []string{"basea"}},
		{"extends inside a decorator", map[string]string{
			"handler.ts": `import { sa, sb } from "./stores.ts";
class A { constructor() { void sa.get("k"); } }
class B { constructor() { void sb.get("k"); } }
function dec(_c: unknown) { return (_t: unknown) => {}; }
@dec(class extends A {})
class Child extends B {}
export default async function handler() { return new Child(); }
`}, []string{"baseb"}},
		{"shorthand project value in a package mixin", map[string]string{
			"node_modules/mixins/package.json": `{"name": "mixins", "types": "index.d.ts"}`,
			"node_modules/mixins/index.d.ts": `export declare function Make(o: object): new () => object;
`,
			"handler.ts": `import { Make } from "mixins";
import { sa } from "./stores.ts";
function init() { return sa.get("k"); }
class Child extends Make({ init }) {}
export default async function handler() { return new Child(); }
`}, []string{"basea"}},
		{"instanceof a class whose base cannot be read", map[string]string{
			"handler.ts": `import { sa } from "./stores.ts";
function Coded<T extends new (...a: any[]) => Error>(B: T) { return class extends B { code = 1; }; }
export class AppError extends Coded(Error) {}
export default async function handler() {
  try { return await sa.get("k"); } catch (e) { if (e instanceof AppError) return null; throw e; }
}
`}, []string{"basea"}},
		{"class expression passed to a call", map[string]string{
			"handler.ts": `import { sa } from "./stores.ts";
class Base { constructor() { void sa.get("k"); } }
function register<T>(c: T) { return c; }
export default async function handler() { const Child = register(class extends Base {}); return new Child(); }
`}, []string{"basea"}},
		{"class expression built in place", map[string]string{
			"handler.ts": `import { sa } from "./stores.ts";
class Base { constructor() { void sa.get("k"); } }
export default async function handler() { return new (class extends Base {})(); }
`}, []string{"basea"}},
		{"base held in a let", map[string]string{
			"handler.ts": `import { sa, sb } from "./stores.ts";
let Base = class { constructor() { void sa.get("k"); } };
Base = class { constructor() { void sb.get("k"); } };
class Child extends Base {}
export default async function handler() { return new Child(); }
`}, nil},
		{"app class behind a barrel that also re-exports a package", map[string]string{
			"node_modules/emitter/package.json": `{"name": "emitter", "types": "index.d.ts"}`,
			"node_modules/emitter/index.d.ts": `export declare class EventEmitter { emit(name: string): boolean; }
`,
			"models/db.ts": `export * from "emitter";
`,
			"models/repo.ts": `import { sa } from "../stores.ts";
export class Repo { constructor() { void sa.get("k"); } }
`,
			"models/index.ts": `export * from "./db.ts";
export * from "./repo.ts";
`,
			"handler.ts": `import { Repo } from "./models/index.ts";
import * as models from "./models/index.ts";
class UserRepo extends Repo {}
class TeamRepo extends models.Repo {}
export default async function handler() { new TeamRepo(); return new UserRepo(); }
`}, []string{"basea"}},
		{"class type parameter named like a project class", map[string]string{
			"lib.ts": `import { sa, sb } from "./stores.ts";
export class Client { get() { return sa.get("k"); } }
export class Other { get() { return sb.get("k"); } }
export class Box<Client extends { get(): unknown }> { constructor(private c: Client) {} open(): Client { return this.c; } }
`,
			"handler.ts": `import { Box, Other } from "./lib.ts";
export default async function handler() { return new Box(new Other()).open().get(); }
`}, nil},
		{"method type parameter named like a project class", map[string]string{
			"lib.ts": `import { sa, sb } from "./stores.ts";
export class Client { get() { return sa.get("k"); } }
export class Other { get() { return sb.get("k"); } }
export class Box { open<Client extends { get(): unknown }>(c: Client): Client { return c; } }
`,
			"handler.ts": `import { Box, Other } from "./lib.ts";
export default async function handler() { return new Box().open(new Other()).get(); }
`}, nil},
		{"mixin whose base is a parameter", map[string]string{
			"handler.ts": `import { sa } from "./stores.ts";
type Constructor = new (...args: any[]) => {};
function Timestamped<TBase extends Constructor>(Base: TBase) { return class extends Base { ts = Date.now(); }; }
class User { constructor() { void sa.get("k"); } }
const TimestampedUser = Timestamped(User);
export default async function handler() { return new TimestampedUser(); }
`}, []string{"basea"}},
		{"base held in a constant alias", map[string]string{
			"node_modules/emitter/package.json": `{"name": "emitter", "types": "index.d.ts"}`,
			"node_modules/emitter/index.d.ts": `export declare class EventEmitter { emit(name: string): boolean; }
`,
			"handler.ts": `import { EventEmitter } from "emitter";
import { sb } from "./stores.ts";
const Emitter = EventEmitter;
class Bus extends Emitter {}
class A { constructor() { void sb.get("k"); } }
export default async function handler() { new Bus(); const Base = A; const C = class extends Base {}; return new C(); }
`}, []string{"baseb"}},
		{"instanceof in parentheses", map[string]string{
			"handler.ts": `import { sa } from "./stores.ts";
function Coded<T extends new (...a: any[]) => Error>(B: T) { return class extends B { code = 1; }; }
export class AppError extends Coded(Error) {}
export default async function handler() {
  try { return await sa.get("k"); } catch (e) { if (e instanceof (AppError)) return null; throw e; }
}
`}, []string{"basea"}},
		{"barrels that re-export each other", map[string]string{
			"node_modules/emitter/package.json": `{"name": "emitter", "types": "index.d.ts"}`,
			"node_modules/emitter/index.d.ts": `export declare class EventEmitter { emit(name: string): boolean; }
`,
			"models/db.ts": `export * from "emitter";
`,
			"models/m0.ts": "export * from \"./index.ts\";\nexport class M0 {}\n",
			"models/m1.ts": "export * from \"./index.ts\";\nexport class M1 {}\n",
			"models/m2.ts": "export * from \"./index.ts\";\nexport class M2 {}\n",
			"models/m3.ts": "export * from \"./index.ts\";\nexport class M3 {}\n",
			"models/m4.ts": "export * from \"./index.ts\";\nexport class M4 {}\n",
			"models/m5.ts": "export * from \"./index.ts\";\nexport class M5 {}\n",
			"models/index.ts": `export * from "./db.ts";
export * from "./m0.ts";
export * from "./m1.ts";
export * from "./m2.ts";
export * from "./m3.ts";
export * from "./m4.ts";
export * from "./m5.ts";
`,
			"handler.ts": `import { EventEmitter } from "./models/index.ts";
import { sa } from "./stores.ts";
class Bus extends EventEmitter {}
export default async function handler() { new Bus(); return sa.get("k"); }
`}, []string{"basea"}},
		{"class with an unreadable base named only as a type", map[string]string{
			"handler.ts": `import { sa } from "./stores.ts";
const bases = [Error];
export class AppError extends bases[0] { code = 1; }
function isAppError(e: unknown): e is AppError { return typeof e === "object"; }
function report(e: AppError) { return e.code; }
export default async function handler() {
  try { return await sa.get("k"); } catch (e) { if (isAppError(e)) report(e); return (e as AppError).code; }
}
`}, []string{"basea"}},
		{"unreadable base of a class a container may build", map[string]string{
			"handler.ts": `import { sa } from "./stores.ts";
const bases = [Error];
export class Dep extends bases[0] {}
function Injectable() { return (_c: unknown) => {}; }
@Injectable()
class Service { constructor(private d: Dep) {} }
export default async function handler() { void Service; return sa.get("k"); }
`}, nil},
		{"handbook mixin written inline", map[string]string{
			"handler.ts": `import { sa } from "./stores.ts";
type Constructor = new (...args: any[]) => {};
function Timestamped<TBase extends Constructor>(Base: TBase) { return class extends Base { ts = Date.now(); }; }
class User { constructor() { void sa.get("k"); } }
class Admin extends Timestamped(User) {}
export default async function handler() { return new Admin(); }
`}, []string{"basea"}},
		{"static block", map[string]string{
			"handler.ts": `import { sa } from "./stores.ts";
class Cfg { static { void sa.get("k"); } }
export default async function handler() { return Cfg; }
`}, []string{"basea"}},
		{"library generic over a value asserted to a project class", map[string]string{
			"node_modules/registry/package.json": `{"name": "registry", "types": "index.d.ts"}`,
			"node_modules/registry/index.d.ts": `export declare function resolve(k: string): unknown;
export declare function wrap<T>(x: T): T;
`,
			"handler.ts": `import { resolve, wrap } from "registry";
import { sa } from "./stores.ts";
class Svc { run() { return sa.get("k"); } }
const svc = resolve("svc") as Svc;
export default async function handler() { return wrap(svc).run(); }
`}, nil},
		{"unreadable base injected into a class decorated before export", map[string]string{
			"handler.ts": `import { sa } from "./stores.ts";
const bases = [class { constructor() { void sa.get("k"); } }];
export class Dep extends bases[0] {}
function Injectable() { return (_c: unknown) => {}; }
@Injectable()
export class Service { constructor(private d: Dep) {} }
export default async function handler() { return Service; }
`}, nil},
		{"unreadable base injected through a decorated parameter", map[string]string{
			"handler.ts": `import { sa } from "./stores.ts";
const bases = [class { constructor() { void sa.get("k"); } }];
export class Dep extends bases[0] {}
function Inject() { return (_t: unknown, _k: unknown, _i: number) => {}; }
export class Service { constructor(@Inject() private d: Dep) {} }
export default async function handler() { return Service; }
`}, nil},
		{"class constant tested with instanceof", map[string]string{
			"handler.ts": `import { sa } from "./stores.ts";
const Cfg = class { static x = sa.get("k"); };
export default async function handler(e: unknown) { return e instanceof Cfg; }
`}, []string{"basea"}},
		{"class with Symbol.hasInstance tested with instanceof", map[string]string{
			"handler.ts": `import { sa } from "./stores.ts";
class Probe { static [Symbol.hasInstance](_v: unknown) { void sa.get("k"); return false; } }
export default async function handler(e: unknown) { return e instanceof Probe; }
`}, []string{"basea"}},
		{"interface method through a Readonly type", map[string]string{
			"handler.ts": `import { sa } from "./stores.ts";
interface Store { configFromEnv(): unknown }
class FileStore implements Store { configFromEnv() { return sa.get("k"); } }
interface Deps { store: Store }
function run(deps: Readonly<Deps>) { return deps.store.configFromEnv(); }
export default async function handler() { return run({ store: new FileStore() }); }
`}, nil},
		{"undecorated constructor parameter beside a decorated one", map[string]string{
			"handler.ts": `import { sa } from "./stores.ts";
const bases = [class { constructor() { void sa.get("k"); } }];
export class Dep extends bases[0] {}
export class Other {}
function Inject() { return (_t: unknown, _k: unknown, _i: number) => {}; }
export class Service { constructor(@Inject() private o: Other, private d: Dep) {} }
export default async function handler() { return Service; }
`}, nil},
		{"class injected into a decorated field", map[string]string{
			"handler.ts": `import { sa } from "./stores.ts";
export class Dep { constructor() { void sa.get("k"); } }
function Inject() { return (_t: unknown, _k: unknown) => {}; }
export class Ctl { @Inject() dep!: Dep; }
export default async function handler() { return new Ctl(); }
`}, []string{"basea"}},
		{"class injected through a decorated setter", map[string]string{
			"handler.ts": `import { sa } from "./stores.ts";
export class Dep { constructor() { void sa.get("k"); } }
function Inject() { return (_t: unknown, _k: unknown, _d: unknown) => {}; }
export class Ctl { @Inject() set dep(_d: Dep) {} }
export default async function handler() { return new Ctl(); }
`}, []string{"basea"}},
		{"static method named by a symbol constant", map[string]string{
			"handler.ts": `import { sa } from "./stores.ts";
const hi = Symbol.hasInstance;
class Probe { static [hi](_v: unknown) { void sa.get("k"); return false; } }
export default async function handler(e: unknown) { return e instanceof Probe; }
`}, []string{"basea"}},
		{"Omit of a route input that drops a path parameter", map[string]string{
			"setup.ts": `import { FunctionRouter } from "@cloudgear/functions";
import { item } from "./handler.ts";

new FunctionRouter("aws").url("GET", "/items/{id}", item);
`,
			"handler.ts": `interface In { id: string; name: string }
export function item(input: Omit<In, "id">) { return input; }
`}, nil},
		{"class injected through a namespace-qualified type", map[string]string{
			"dep.ts": `import { sa } from "./stores.ts";
export class Dep { constructor() { void sa.get("k"); } }
`,
			"handler.ts": `import * as d from "./dep.ts";
import { sb } from "./stores.ts";
export class Dep { constructor() { void sb.get("k"); } }
function Inject() { return (_t: unknown, _k: unknown) => {}; }
export class Ctl { @Inject() dep!: d.Dep; }
export default async function handler() { return new Ctl(); }
`}, []string{"basea"}},
		{"package type in a decorated field", map[string]string{
			"node_modules/web/package.json": `{"name": "web", "types": "index.d.ts"}`,
			"node_modules/web/index.d.ts": `export interface Request { url: string }
`,
			"handler.ts": `import * as web from "web";
import { sa } from "./stores.ts";
function Inject() { return (_t: unknown, _k: unknown) => {}; }
export class Ctl { @Inject() req!: web.Request; }
export default async function handler() { new Ctl(); return sa.get("k"); }
`}, []string{"basea"}},
		{"class injected through a decorated getter", map[string]string{
			"handler.ts": `import { sa } from "./stores.ts";
export class Dep { constructor() { void sa.get("k"); } }
function Inject() { return (_t: unknown, _k: unknown, _d: unknown) => {}; }
export class Ctl { private d?: Dep; @Inject() get dep(): Dep { return this.d!; } set dep(v: Dep) { this.d = v; } }
export default async function handler() { return new Ctl(); }
`}, []string{"basea"}},
		{"instance Symbol.hasInstance", map[string]string{
			"handler.ts": `import { sa } from "./stores.ts";
class Checker { [Symbol.hasInstance](_v: unknown) { void sa.get("k"); return false; } }
const checker = new Checker();
export default async function handler(e: unknown) { return e instanceof checker; }
`}, []string{"basea"}},
		{"namespace types that hold no code in decorated positions", map[string]string{
			"types.ts": `export interface Config { url: string }
export type Opts = { retries: number };
export enum Mode { A, B }
`,
			"handler.ts": `import * as t from "./types.ts";
import { sa } from "./stores.ts";
function Inject(_k?: string) { return (_t: unknown, _p: unknown, _i?: number) => {}; }
function Injectable() { return (_c: unknown) => {}; }
@Injectable()
export class Ctl {
  @Inject() opts!: t.Opts;
  constructor(@Inject("CFG") private cfg: t.Config, @Inject("M") private m: t.Mode) {}
}
export default async function handler() { new Ctl({ url: "" }, 0); return sa.get("k"); }
`}, []string{"basea"}},
		{"class in a local namespace injected into a field", map[string]string{
			"handler.ts": `import { sa } from "./stores.ts";
namespace N { export class Dep { constructor() { void sa.get("k"); } } }
function Inject() { return (_t: unknown, _k: unknown) => {}; }
export class Ctl { @Inject() dep!: N.Dep; }
export default async function handler() { return new Ctl(); }
`}, []string{"basea"}},
		{"three-part global type in a decorated parameter", map[string]string{
			"handler.ts": `import { sa } from "./stores.ts";
function Inject(_k: string) { return (_t: unknown, _p: unknown, _i: number) => {}; }
function Injectable() { return (_c: unknown) => {}; }
@Injectable()
export class Ctl { constructor(@Inject("F") private file: Express.Multer.File) {} }
export default async function handler() { new Ctl({} as never); return sa.get("k"); }
`}, []string{"basea"}},
		{"namespace member reached through export =", map[string]string{
			"mod.ts": `import { sa, sb } from "./stores.ts";
class Dep { constructor() { void sa.get("k"); } }
namespace Api { export class Dep { constructor() { void sb.get("k"); } } }
void Dep;
export = Api;
`,
			"handler.ts": `import M = require("./mod.ts");
function Inject() { return (_t: unknown, _k: unknown) => {}; }
export class Ctl { @Inject() dep!: M.Dep; }
export default async function handler() { return new Ctl(); }
`}, nil},
		{"named import of an app namespace in a decorated parameter", map[string]string{
			"ns.ts": `export namespace Api { export interface Cfg { url: string } }
`,
			"handler.ts": `import { Api } from "./ns.ts";
import { sa } from "./stores.ts";
function Inject(_k: string) { return (_t: unknown, _p: unknown, _i: number) => {}; }
function Injectable() { return (_c: unknown) => {}; }
@Injectable()
export class Ctl { constructor(@Inject("C") private c: Api.Cfg) {} }
export default async function handler() { new Ctl({ url: "" }); return sa.get("k"); }
`}, []string{"basea"}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			m, err := analyzeFiles(t, c.files)
			if len(c.want) == 0 {
				if err == nil {
					t.Fatalf("uses %v, want the analyzer to refuse", usedResources(m))
				}
				if !strings.Contains(err.Error(), "not supported") {
					t.Fatalf("err = %v, want a refusal", err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			got := usedResources(m)
			for _, w := range c.want {
				if !got[w] {
					t.Errorf("uses %v, want %s", got, w)
				}
			}
			if w := wrongDeclaration[c.name]; got[w] {
				t.Errorf("uses %v, want no %s from a wrong declaration", got, w)
			}
		})
	}
}
