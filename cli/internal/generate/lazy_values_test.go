package generate

import "testing"

const refused = "refused"

func runOutcomes(t *testing.T, cases []reviewCase) {
	t.Helper()
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			m, err := analyzeFiles(t, c.files)
			got := refused
			if err == nil {
				got = grants(m)
			}
			if got != c.want {
				t.Fatalf("outcome = %q, want %q: %v", got, c.want, err)
			}
		})
	}
}

const mirrorModule = reviewStores + `export class Mirror { run() { return sb.put("k", "v"); } default() { return sb.put("k", "v"); } }
export const mirror: any = async () => new Mirror();
`

const realModule = reviewStores + `export default async function main() { return sa.get("k"); }
export const run = () => sa.get("k");
`

func TestLoadersMixedWithOtherValuesStayRefused(t *testing.T) {
	const imports = `import { mirror } from "./mirror.ts";` + "\n"
	const typed = `type H = () => Promise<unknown>;` + "\n"
	const serve = typed + `export async function serve(load: () => Promise<{ default: H }>) { return (await load()).default(); }` + "\n"
	const useServe = imports + `import { serve } from "./serve.ts";` + "\n"
	const route = typed + `type Route = { load: () => Promise<{ default: H }> };
export const routes: Record<string, Route> = { a: { load: () => import("./real.ts") } };
export async function respond(key: string) { return (await routes[key].load()).default(); }
`
	const useRoute = imports + `import { respond } from "./serve.ts";` + "\n"
	files := func(handler, serve string) map[string]string {
		return map[string]string{"handler.ts": handler, "serve.ts": serve, "real.ts": realModule, "mirror.ts": mirrorModule}
	}
	const mixed = `import { Mirror } from "./mirror.ts";
const drivers = { real: () => import("./real.ts"), mirror: async () => new Mirror() };
const kind = process.env.KIND as "real" | "mirror";
`
	own := func(member string) string {
		return `const table = { a: () => import("./real.ts"), ` + member + " };\n"
	}
	runOutcomes(t, []reviewCase{
		{"table read by a computed key", files(mixed+inHandler(`return (await drivers[kind]()).run();`), ""), refused},
		{"table destructured by a computed key", files(mixed+inHandler(`const { run } = await drivers[kind](); return run();`), ""), refused},
		{"table destructured in two steps", files(mixed+inHandler(`const m = await drivers[kind](); const { run } = m; return run();`), ""), refused},
		{"table taken whole by a pattern", files(mixed+inHandler(`const { ...all } = await drivers[kind](); return all.run();`), ""), refused},
		{"table with a method destructured", files(`import { Mirror } from "./mirror.ts";`+"\n"+own(`async mirror() { return new Mirror(); }`)+inHandler(`const { run } = await table[process.env.KIND as "a"](); return run();`), ""), refused},
		{"table read at the other value", files(mixed+inHandler(`return (await drivers.mirror()).run();`), ""), refused},
		{"table read at the loader", files(mixed+inHandler(`return (await drivers.real()).run();`), ""), "basea[read]"},
		{"table calling its own loader", files(own(`async go() { return { ok: (await this.a()).run() }; }`)+inHandler(`const { ok } = await table.go(); return ok;`), ""), refused},
		{"table running its own load", files(own(`async go() { return (await this.a()).run(); }`)+inHandler(`return table.go();`), ""), "basea[read]"},
		{"table returning its own load", files(own(`async all() { return [await this.a()]; }`)+inHandler(`const [m] = await table.all(); return Object.values(m);`), ""), "basea[read]"},
		{"parameter passed something else elsewhere", files(useServe+`export const other = () => serve(() => import("./real.ts"));`+"\n"+inHandler(`return serve(mirror);`), serve), refused},
		{"parameter with a default", files(useServe+inHandler(`return serve(() => import("./real.ts"));`), imports+typed+`export async function serve(load: () => Promise<{ default: H }> = mirror) { return (await load()).default(); }`), refused},
		{"parameter of a function passed on", files(useServe+`const call = (f: any) => f(mirror);`+"\n"+inHandler(`call(serve); return serve(() => import("./real.ts"));`), serve), refused},
		{"parameter reached by a spread", files(useServe+inHandler(`await serve(...([mirror] as const)); return serve(() => import("./real.ts"));`), serve), refused},
		{"parameter given only loaders", files(useServe+inHandler(`return serve(/* page */ () => import("./real.ts"));`), serve), "basea[read]"},
		{"property held by another object", files(useRoute+`export const other = { load: mirror };`+"\n"+inHandler(`return respond("a");`), route), "basea[read] baseb[write]"},
	})
}

func TestLoadersCountTheMethodsOfValues(t *testing.T) {
	const page = `class Page { run() { return sa.get("k"); } }` + "\n"
	const serve = `type P = { run: () => unknown };
export async function serve(load: () => Promise<{ default: P }>) { const { run } = (await load()).default; return run(); }
`
	const typed = `import { serve } from "./serve.ts";` + "\n"
	const table = `const table = { a: () => import("./real.ts") };` + "\n"
	values := map[string]string{
		"instance":            page + `export default new Page();`,
		"instance in a const": page + `const s = new Page(); export default s;`,
		"renamed instance":    page + `const s = new Page(); export { s as default };`,
		"assigned instance":   page + `let s: any; s = new Page(); export default s;`,
		"inherited method":    page + `class Home extends Page {}` + "\n" + `export default new Home();`,
		"factory result":      page + `const make = () => new Page(); export default make();`,
		"imported class":      `import { Page } from "./page.ts";` + "\n" + `export default new Page();`,
	}
	for name, value := range values {
		runOutcomes(t, []reviewCase{{name, map[string]string{
			"handler.ts": typed + inHandler(`return serve(() => import("./real.ts"));`), "serve.ts": serve,
			"page.ts": reviewStores + "export " + page, "real.ts": reviewStores + value,
		}, "basea[read]"}})
	}
	named := reviewStores + page + `export const api = new Page();
class Other { go() { return sb.put("k", "v"); } stop() { return sb.delete("k"); } }
export const start = () => new Other().go();`
	runOutcomes(t, []reviewCase{
		{"named instance", map[string]string{"handler.ts": table + inHandler(`const { run } = (await table.a()).api; return run();`), "real.ts": named}, "basea[read]"},
		{"function beside an instance", map[string]string{"handler.ts": table + inHandler(`const m = await table.a(); m.start(); const { run } = m.api; return run();`), "real.ts": named}, "basea[read] baseb[write]"},
	})
}

func TestLazyValuesTakenApartCountTheirMethods(t *testing.T) {
	const svc = reviewStores + `class Svc { run() { return sa.get("k"); } save() { return sb.put("k", "v"); } }
export const api = new Svc();
export const nested = { api };
`
	const constant, renamed = svc + `export default api;`, svc + `export { api as default };`
	const both = "basea[read] baseb[write]"
	real := func(body, real string) map[string]string {
		return map[string]string{"handler.ts": inHandler(body), "real.ts": real}
	}
	runOutcomes(t, []reviewCase{
		{"default const", real(`const { run } = (await import("./real.ts")).default; return run();`, constant), both},
		{"renamed default", real(`const { run } = (await import("./real.ts")).default; return run();`, renamed), both},
		{"bound default", real(`const { default: d } = await import("./real.ts"); const { run } = d; return run();`, constant), both},
		{"default through a namespace", real(`const m = await import("./real.ts"); const { run } = m.default; return run();`, constant), both},
		{"named const", real(`const { api } = await import("./real.ts"); return api["run"]();`, constant), both},
		{"nested value", real(`const { nested } = await import("./real.ts"); const { run } = nested.api; return run();`, constant), both},
		{"member of the default", real(`return (await import("./real.ts")).default.run();`, constant), "basea[read]"},
		{"member through an alias", real(`const d = (await import("./real.ts")).default; return d.run();`, constant), "basea[read]"},
		{"plain member of a default object", map[string]string{"handler.ts": `import d from "./real.ts";` + "\n" + inHandler(`return d.name;`), "real.ts": reviewStores + `export default { files: sa, name: "x" };`}, ""},
	})
}

func TestLoadersExportedFromAModule(t *testing.T) {
	const table = `const table = { a: () => import("./real.ts") };` + "\n"
	const real = reviewStores + `export const run = () => sa.get("k");`
	hub := func(name, use, hub string) map[string]string {
		return map[string]string{"handler.ts": `import { ` + name + ` } from "./hub.ts";` + "\n" + inHandler(use), "hub.ts": table + hub, "real.ts": real}
	}
	runOutcomes(t, []reviewCase{
		{"module", hub("mod", `return mod.run();`, `export const mod = await table.a();`), "basea[read]"},
		{"module taken apart", hub("mod", `const { run } = mod; return run();`, `export const mod = await table.a();`), "basea[read]"},
		{"let", hub("mod", `return mod.run();`, `export let mod = await table.a();`), "basea[read]"},
		{"pattern", hub("run", `return run();`, `export const { run } = await table.a();`), "basea[read]"},
	})
}

func TestLoadsBesideASpread(t *testing.T) {
	const two = `const two = [Promise.resolve(1), Promise.resolve(2)];` + "\n"
	const real = reviewStores + `export const run = () => sa.get("k");`
	runOutcomes(t, []reviewCase{
		{"spread before", map[string]string{"handler.ts": two + inHandler(`const [a, b, { run }] = await Promise.all([...two, import("./real.ts")]); return run();`), "real.ts": real}, "basea[read]"},
		{"namespace", map[string]string{"handler.ts": two + inHandler(`const [a, b, m] = await Promise.all([...two, import("./real.ts")]); return m.run();`), "real.ts": real}, "basea[read]"},
		{"hole before", map[string]string{"handler.ts": inHandler(`const [a, { run }] = await Promise.all([, import("./real.ts")]); return run();`), "real.ts": real}, "basea[read]"},
	})
}

func TestLazilyReachedSetups(t *testing.T) {
	const load = `const { idle } = await import("./real.ts"); return idle();`
	const real = `import "./setup.ts";
export const idle = () => 1;`
	const functions = `import { FunctionRouter } from "@cloudgear/functions";` + "\n"
	const url = `router.url("GET", "/h", "./handler.ts", { name: "h" });`
	setup := func(setup string) map[string]string {
		return map[string]string{"handler.ts": inHandler(load), "real.ts": real, "setup.ts": functions + setup}
	}
	runOutcomes(t, []reviewCase{
		{"let router", setup(`let router = new FunctionRouter("aws");` + "\n" + url), ""},
		{"var router", setup(`var router = new FunctionRouter("aws");` + "\n" + url), ""},
		{"url in an if", setup(`const router = new FunctionRouter("aws");` + "\n" + `if (true) { ` + url + ` }`), ""},
	})
}

func TestLoaderPropertiesReadByQuotedNames(t *testing.T) {
	const routes = `type H = () => Promise<unknown>;
type Route = { load: () => Promise<{ default: H }> };
export const routes: Record<string, Route> = { a: { load: () => import("./real.ts") } };
export async function respond(key: string) { return (await routes[key].load()).default(); }
`
	for name, use := range map[string]string{
		"subscript":        `return ((await routes.a["load"]()) as any).run();`,
		"quoted pattern":   `const { "load": l } = routes.a; return ((await l()) as any).run();`,
		"computed pattern": `const { ["load"]: l } = routes.a; return ((await l()) as any).run();`,
	} {
		runOutcomes(t, []reviewCase{{name, map[string]string{
			"handler.ts": `import { respond, routes } from "./routes.ts";` + "\n" + inHandler(`await respond("a"); `+use), "routes.ts": routes,
			"real.ts": reviewStores + `export default async function main() { return sa.get("k"); }
export const run = () => sb.put("k", "v");`,
		}, "basea[read] baseb[write]"}})
	}
}
