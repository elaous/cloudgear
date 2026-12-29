package generate

import (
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
