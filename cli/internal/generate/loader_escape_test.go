package generate

import (
	"fmt"
	"sort"
	"strings"
	"testing"
)

const escapeReal = reviewStores + `export default async function main() { return sa.get("k"); }
export const run = () => sb.put("k", "v");`

const escapeTypes = `type H = () => Promise<unknown>;
type Route = { load: () => Promise<{ default: H }> };
`

const narrowedGrant = "basea[read]"
const fullGrant = "basea[read] baseb[write]"

func typedTable(use string, extra map[string]string) map[string]string {
	files := map[string]string{
		"handler.ts": `import { respond } from "./routes.ts";` + "\n" + inHandler(`return respond("a");`),
		"routes.ts": escapeTypes + `const routes: Record<string, Route> = { a: { load: () => import("./real.ts") } };
export async function respond(k: string) { ` + use + ` }`,
		"real.ts": escapeReal,
	}
	for name, body := range extra {
		files[name] = body
	}
	return files
}

func TestTypedTablesThatEscapeCountEveryExport(t *testing.T) {
	cases := []struct{ name, use, want string }{
		{"plain", `return (await routes[k].load()).default();`, narrowedGrant},
		{"held entry", `const route = routes[k]; if (!route) return; return (await route.load()).default();`, narrowedGrant},
		{"key below the route", `await (await routes[k].load()).default(); return routes[k][k]();`, fullGrant},
		{"object values", `await (await routes[k].load()).default(); return Object.values(routes);`, fullGrant},
		{"reflect", `await (await routes[k].load()).default(); return Reflect.get(routes[k], k);`, fullGrant},
		{"called by parameter", `const call = async (o: any, p: string) => o[p](); await (await routes[k].load()).default(); return call(routes[k], k);`, fullGrant},
		{"entry returned", `await (await routes[k].load()).default(); return routes[k];`, fullGrant},
	}
	var review []reviewCase
	for _, c := range cases {
		review = append(review, reviewCase{c.name, typedTable(c.use, nil), c.want})
	}
	runReview(t, review)
}

const routedSetup = `import { sb } from "./stores.ts";
import { FunctionRouter } from "@cloudgear/functions";
const router = new FunctionRouter("aws");
router.url("GET", "/h", "./handler.ts", { name: "h" });
`

func TestCallsOnDeclarationsAtLoadTime(t *testing.T) {
	load := inHandler(`const { idle } = await import("./real.ts"); return idle();`)
	const idle = "export const idle = () => 1;\n"
	const cdn = `import { sa, sb } from "./stores.ts";
import { CDN, Cert } from "@cloudgear/cdn";
import { DNS } from "@cloudgear/dns";
const dns = new DNS("aws", "assets.example.com");
const cert = new Cert("aws", dns);
const cdn = new CDN("aws", cert, { bucket: sa });
`
	routed := func(statement string) map[string]string {
		return map[string]string{
			"handler.ts": load,
			"real.ts":    `import "./setup.ts";` + "\n" + idle,
			"setup.ts":   routedSetup + statement,
		}
	}
	runReview(t, []reviewCase{
		{"cdn method", map[string]string{"handler.ts": load, "real.ts": cdn + `export const where = await cdn.url();` + "\n" + idle}, ""},
		{"argument of a cdn method", map[string]string{"handler.ts": load, "real.ts": cdn + `await cdn.fetch(await sb.get("k"));` + "\n" + idle}, "baseb[read]"},
		{"router call in an expression", routed(`export const server = process.env.LOCAL ? router.listen() : undefined;`), ""},
		{"router call as an argument", routed(`console.log(router.listen(), await sb.get("k"));`), "baseb[read]"},
	})
}

func TestStaticImportOfADestructuredExport(t *testing.T) {
	handler := `import { run } from "./real.ts";` + "\n" + inHandler(`return run();`)
	runReview(t, []reviewCase{
		{"object", map[string]string{"handler.ts": handler, "real.ts": reviewStores + `export const { run } = { run: () => sa.get("k") };`}, "basea[read]"},
		{"call", map[string]string{"handler.ts": handler, "real.ts": reviewStores + `const make = () => ({ run: () => sa.get("k") });
export const { run } = make();`}, "basea[read]"},
		{"pattern default", map[string]string{"handler.ts": handler, "real.ts": reviewStores + `export const { run = () => sa.get("k") } = {} as { run?: () => unknown };`}, "basea[read]"},
		{"exported later", map[string]string{"handler.ts": handler, "real.ts": reviewStores + `const [run] = [() => sa.get("k")];
export { run };`}, "basea[read]"},
	})
}

func TestRequiredScriptsThatCannotBeReadWarn(t *testing.T) {
	for name, load := range map[string]string{
		"in the handler": inHandler(`return require("./d.cjs").run();`),
		"at the top":     `const d = require("./d.cjs");` + "\n" + inHandler(`return d.run();`),
	} {
		t.Run(name, func(t *testing.T) {
			m, err := analyzeFiles(t, map[string]string{"handler.ts": `import "./stores.ts";` + "\n" + load, "d.cjs": `module.exports = { run: () => 1 };`})
			if err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(strings.Join(m.Warnings, "\n"), "d.cjs") {
				t.Fatalf("warnings = %q", m.Warnings)
			}
		})
	}
}

func TestWorkChainedOnADeclarationStillCounts(t *testing.T) {
	load := inHandler(`const { idle } = await import("./real.ts"); return idle();`)
	declared := func(bucket, statement string) map[string]string {
		return map[string]string{"handler.ts": load, "real.ts": `import { sa, sb } from "./stores.ts";
import { CDN, Cert } from "@cloudgear/cdn";
import { DNS } from "@cloudgear/dns";
const dns = new DNS("aws", "assets.example.com");
const cert = new Cert("aws", dns);
const cdn = new CDN("aws", cert, { bucket: ` + bucket + ` });
export const idle = () => 1;
` + statement}
	}
	const written = "baseb[write]"
	var cases []reviewCase
	for _, c := range [][2]string{
		{"then", `await cdn.url().then(async () => sb.put("k", "v"));`},
		{"catch", `await cdn.url().catch(async () => { await sb.put("k", "v"); });`},
		{"finally", `await cdn.url().finally(() => sb.put("k", "v"));`},
		{"inside all", `await Promise.all([cdn.url().then(() => sb.put("k", "v"))]);`},
		{"named callback", `const save = () => sb.put("k", "v"); await cdn.url().then(save);`},
		{"callback argument", `await (cdn as any).invalidate(async () => sb.put("k", "v"));`},
		{"function argument", `const save = () => sb.put("k", "v"); await (cdn as any).invalidate(save);`},
		{"constructed argument", `class R { constructor() { sb.put("k", "v"); } } await (cdn as any).invalidate(new R());`},
	} {
		cases = append(cases, reviewCase{c[0], declared("sa", c[1]), written})
	}
	held := declared("sa", `const p = cdn.url(); await p.then(async () => sb.put("k", "v"));`)
	cases = append(cases, reviewCase{"held promise", held, written})
	runReview(t, cases)
	t.Run("through a property", func(t *testing.T) {
		m, err := analyzeFiles(t, declared("sb", `await cdn.options.bucket!.put("k", "v");`))
		if err == nil && !strings.Contains(grants(m), "write") {
			t.Fatalf("grants = %q", grants(m))
		}
	})
}

func TestTypedTablesHandedOutCountEveryExport(t *testing.T) {
	const call = `await (await routes[k].load()).default(); `
	defaulted := func(export string) map[string]string {
		return typedTable(`return (await routes[k].load()).default();`, map[string]string{
			"handler.ts": `import routes, { respond } from "./routes.ts";` + "\n" + inHandler(`await respond("a"); return Object.values(routes);`),
			"routes.ts": escapeTypes + `const routes: Record<string, Route> = { a: { load: () => import("./real.ts") } };
` + export + `
export async function respond(k: string) { ` + call + `}`,
		})
	}
	runReview(t, []reviewCase{
		{"default export", defaulted(`export default routes;`), fullGrant},
		{"default export of an alias", defaulted(`const r = routes; export default r;`), fullGrant},
		{"parenthesized default export", defaulted(`export default (routes);`), fullGrant},
		{"asserted default export", defaulted(`export default routes!;`), fullGrant},
		{"value of the route", typedTable(call+`const r: any = routes[k].valueOf(); return r;`, nil), fullGrant},
		{"value of the route returned", typedTable(call+`return routes[k].valueOf();`, nil), fullGrant},
	})
}

func TestRegisteredHandlersAreNotLoadTimeWork(t *testing.T) {
	load := inHandler(`const { idle } = await import("./real.ts"); return idle();`)
	app := func(statement string) map[string]string {
		return map[string]string{
			"handler.ts": load,
			"real.ts":    `import "./setup.ts";` + "\nexport const idle = () => 1;\n",
			"setup.ts":   routedSetup + "export const wipe = async () => sb.delete(\"k\");\n" + statement,
		}
	}
	m, err := analyzeFiles(t, app(`router.url("DELETE", "/w", wipe);`))
	if err != nil {
		t.Fatal(err)
	}
	if got := grants(m); got != "" {
		t.Fatalf("grants = %q", got)
	}
}

func TestDefaultExportOfAnotherNameKeepsNarrowing(t *testing.T) {
	runReview(t, []reviewCase{{"default function beside the table", typedTable(`return (await routes[k].load()).default();`, map[string]string{
		"routes.ts": escapeTypes + `export default function other() {}
const routes: Record<string, Route> = { a: { load: () => import("./real.ts") } };
export async function respond(k: string) { return (await routes[k].load()).default(); }`,
	}), narrowedGrant}})
}

func TestCallsAroundADeclarationStillCount(t *testing.T) {
	load := inHandler(`const { idle } = await import("./real.ts"); return idle();`)
	declared := func(statement string) map[string]string {
		return map[string]string{"handler.ts": load, "real.ts": `import { sa, sb } from "./stores.ts";
import { CDN, Cert } from "@cloudgear/cdn";
import { DNS } from "@cloudgear/dns";
import { EventBus } from "@cloudgear/events";
const bus = new EventBus("aws");
const dns = new DNS("aws", "assets.example.com");
const cert = new Cert("aws", dns);
const cdn = new CDN("aws", cert, { bucket: sa });
export const idle = () => 1;
` + statement}
	}
	t.Run("publish", func(t *testing.T) {
		m, err := analyzeFiles(t, declared(`await bus.publish("made", { url: await cdn.url() });`))
		if err != nil {
			t.Fatal(err)
		}
		if grants(m) != "publish" {
			t.Fatalf("grants = %q", grants(m))
		}
	})
	var cases []reviewCase
	for _, c := range [][2]string{
		{"store call", `await sb.put("k", await cdn.url());`},
		{"shorthand", `const save = () => sb.put("k", "v"); await (cdn as any).invalidate({ save });`},
		{"member", `const jobs = { save: () => sb.put("k", "v") }; await (cdn as any).invalidate(jobs.save);`},
		{"store method", `await (cdn as any).invalidate(sb.put);`},
		{"class instance", `class S { run() { return sb.put("k", "v"); } } const s = new S(); await (cdn as any).invalidate(s);`},
		{"held object", `const jobs = { save: () => sb.put("k", "v") }; await (cdn as any).invalidate(jobs);`},
	} {
		cases = append(cases, reviewCase{c[0], declared(c[1]), "baseb[write]"})
	}
	store := declared(`await (cdn as any).invalidate(sb);`)
	cases = append(cases, reviewCase{"store itself", store, "baseb[read list write delete]"})
	runReview(t, cases)
}

func TestMissingScriptsDoNotWarn(t *testing.T) {
	m, err := analyzeFiles(t, map[string]string{"handler.ts": inHandler(`return require("./gone.cjs").run();`)})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(strings.Join(m.Warnings, "\n"), "gone.cjs") {
		t.Fatalf("warnings = %q", m.Warnings)
	}
}

const holdingStores = `import { sa, sb } from "./stores.ts";
import { CDN, Cert } from "@cloudgear/cdn";
import { DNS } from "@cloudgear/dns";
const dns = new DNS("aws", "assets.example.com");
const cert = new Cert("aws", dns);
export const idle = () => 1;
`

func TestHeldDeclarationsKeepGrants(t *testing.T) {
	load := inHandler(`const { idle } = await import("./real.ts"); return idle();`)
	runReview(t, []reviewCase{{"construction handed to a call", map[string]string{"handler.ts": load, "real.ts": holdingStores + `const hold = (x: any) => x;
const c = hold(new CDN("aws", cert, { bucket: sb }));
await c["options"]["bucket"]["put"]("k", "v");`}, "baseb[read list write delete]"}})
}

func TestGrantsDoNotDependOnRouteOrder(t *testing.T) {
	const eager = `router.url("GET", "/a", "./eager.ts", { name: "a" });` + "\n"
	const lazy = `router.url("GET", "/b", "./lazy.ts", { name: "b" });` + "\n"
	of := func(routes string) string {
		m, err := analyzeFiles(t, map[string]string{
			"setup.ts": `import { FunctionRouter } from "@cloudgear/functions";
const router = new FunctionRouter("aws");
` + routes,
			"real.ts": holdingStores + `const cdn = new CDN("aws", cert, { bucket: sa });
const hold = (x: any) => x;
export const where = hold(cdn.url());`,
			"eager.ts": `import { where } from "./real.ts";` + "\n" + inHandler(`return where;`),
			"lazy.ts":  inHandler(`const { idle } = await import("./real.ts"); return idle();`),
		})
		if err != nil {
			t.Fatal(err)
		}
		var out []string
		for _, f := range m.Functions {
			out = append(out, f.Name+" "+fmt.Sprint(f.Uses))
		}
		sort.Strings(out)
		return strings.Join(out, "; ")
	}
	if first, second := of(eager+lazy), of(lazy+eager); first != second {
		t.Fatalf("eager first: %s\nlazy first: %s", first, second)
	}
}

func TestGrantsDoNotDependOnTraceOrderInAFunction(t *testing.T) {
	real := holdingStores + `const cdn = new CDN("aws", cert, { bucket: sa });
const hold = (x: any) => x;
export const p = hold(cdn.url());`
	var cases []reviewCase
	for name, body := range map[string]string{
		"reference first": `const q = p; await import("./real.ts"); return q;`,
		"load first":      `await import("./real.ts"); return p;`,
	} {
		cases = append(cases, reviewCase{name, map[string]string{
			"handler.ts": `import { p } from "./real.ts";` + "\n" + inHandler(body),
			"real.ts":    real,
		}, ""})
	}
	runReview(t, cases)
}

func TestModuleValuesReadDoNotCountDeclarationCalls(t *testing.T) {
	load := inHandler(`const { url } = await import("./real.ts"); return url;`)
	runReview(t, []reviewCase{
		{"router call", map[string]string{
			"handler.ts": inHandler(`const { url } = await import("./setup.ts"); return url;`),
			"setup.ts":   routedSetup + "export const url = `${router.listen().h}/x`;",
		}, ""},
		{"cdn call", map[string]string{"handler.ts": load, "real.ts": holdingStores + `const cdn = new CDN("aws", cert, { bucket: sa });
export const url = await cdn.url();`}, ""},
	})
}

func TestHandedOverValuesDoNotDependOnTraceOrder(t *testing.T) {
	real := holdingStores + `const cdn = new CDN("aws", cert, { bucket: sa });
const svc = { save: () => sb.put("k", "v") };
export const p = (cdn as any).invalidate({ svc });`
	var cases []reviewCase
	for name, body := range map[string]string{
		"reference first": `const q = p; await import("./real.ts"); return q;`,
		"load first":      `await import("./real.ts"); return p;`,
		"static only":     `return p;`,
	} {
		cases = append(cases, reviewCase{name, map[string]string{
			"handler.ts": `import { p } from "./real.ts";` + "\n" + inHandler(body),
			"real.ts":    real,
		}, "baseb[write]"})
	}
	runReview(t, cases)
}
