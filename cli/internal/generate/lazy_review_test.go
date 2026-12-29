package generate

import "testing"

const reviewStores = `import { sa, sb } from "./stores.ts";` + "\n"
const busSetup = `import { EventBus } from "@cloudgear/events";
export const bus = new EventBus("aws");
`

type reviewCase struct {
	name  string
	files map[string]string
	want  string
}

func runReview(t *testing.T, cases []reviewCase) {
	t.Helper()
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			m, err := analyzeFiles(t, c.files)
			if err != nil {
				t.Fatal(err)
			}
			if got := grants(m); got != c.want {
				t.Fatalf("grants = %q, want %q", got, c.want)
			}
		})
	}
}

// Defaults that are not functions either grant or stay refused.
func TestDefaultValuesAreNeverSilent(t *testing.T) {
	values := map[string]string{
		"object":        `export default { run: () => sa.get("k") };`,
		"satisfies":     `export default { run: () => sa.get("k") } satisfies object;`,
		"instance":      `class Svc { run() { return sa.get("k"); } }` + "\n" + `export default new Svc();`,
		"unnamed class": `export default class { static run() { return sa.get("k"); } }`,
	}
	handlers := map[string]string{
		"member":    inHandler(`return (await import("./real.ts")).default.run();`),
		"then":      inHandler(`return import("./real.ts").then((m) => m.default.run());`),
		"required":  inHandler(`return require("./real.ts").default.run();`),
		"bound":     inHandler(`const { default: d } = await import("./real.ts"); return d.run();`),
		"static":    `import d from "./real.ts";` + "\n" + inHandler(`return d.run();`),
		"passed on": `import d from "./real.ts";` + "\n" + inHandler(`return Object.values(d);`),
	}
	for vn, value := range values {
		for hn, handler := range handlers {
			t.Run(vn+" "+hn, func(t *testing.T) {
				m, err := analyzeFiles(t, map[string]string{"handler.ts": handler, "real.ts": reviewStores + value})
				if err == nil && grants(m) == "" {
					t.Fatal("generated with no grant")
				}
			})
		}
	}
}

func TestLoadTimeSkipsDeclarations(t *testing.T) {
	load := inHandler(`const { idle } = await import("./real.ts"); return idle();`)
	const idle = "export const idle = () => 1;\n"
	runReview(t, []reviewCase{
		{"router chain", map[string]string{"handler.ts": load, "real.ts": `import "./setup.ts";` + "\n" + idle}, ""},
		{"cdn declaration", map[string]string{"handler.ts": load, "real.ts": reviewStores + `import { CDN, Cert } from "@cloudgear/cdn";
import { DNS } from "@cloudgear/dns";
const dns = new DNS("aws", "assets.example.com");
const cert = new Cert("aws", dns);
export const cdn = new CDN("aws", cert, { bucket: sa });
` + idle}, ""},
		{"destructured export", map[string]string{"handler.ts": inHandler(`const { run } = await import("./real.ts"); return run();`), "real.ts": reviewStores + `export const { run } = { run: () => sa.get("k") };`}, "basea[read]"},
		{"arguments in then", map[string]string{"handler.ts": inHandler(`return import("./real.ts").then(function () { return arguments[0].run(); });`), "real.ts": reviewStores + `export const run = () => sa.get("k");`}, "basea[read]"},
		{"json re-export in the fallback", map[string]string{"handler.ts": `const later = import("./real.ts");` + "\n" + inHandler(`return later;`), "data.json": `{}`, "real.ts": reviewStores + `export { default as data } from "./data.json";
export * from "./data.json";
export const run = () => sa.get("k");`}, "basea[read]"},
		{"catch on the load", map[string]string{"handler.ts": inHandler(`const m = await import("./real.ts").catch(() => null); return m?.run();`), "real.ts": reviewStores + `export const run = () => sa.get("k");
export const other = () => sb.put("k", "v");`}, "basea[read]"},
		{"promise all", map[string]string{"handler.ts": inHandler(`const [{ run }, lib] = await Promise.all([import("./real.ts"), import("./two.ts")]); return [run(), lib.go()];`), "real.ts": reviewStores + `export const run = () => sa.get("k");
export const other = () => sb.put("k", "v");`, "two.ts": reviewStores + `export const go = () => sb.get("k");
export const other = () => sa.put("k", "v");`}, "basea[read] baseb[read]"},
	})
}

func TestLoadersNarrowToWhatIsRead(t *testing.T) {
	const real = reviewStores + `export default async function main() { return sa.get("k"); }
export const run = () => sa.put("k", "v");
export const other = () => sb.put("k", "v");`
	const typed = `type H = () => Promise<unknown>;
type Route = { load: () => Promise<{ default: H }> };
`
	const serve = typed + `export async function serve(load: () => Promise<{ default: H }>) { return (await load()).default(); }
`
	const routed = typed + `export const routes: Record<string, Route> = { a: { load: () => import("./real.ts") } };
export async function respond(key: string) { const mod = await routes[key].load(); return mod.default(); }
`
	table := func(use string) map[string]string {
		return map[string]string{"handler.ts": `const table = { a: () => import("./real.ts"), b: { load: () => import("./real.ts") } };` + "\n" + inHandler(use), "real.ts": real}
	}
	runReview(t, []reviewCase{
		{"table destructured", table(`const { run } = await table.a(); return run();`), "basea[write]"},
		{"table member", table(`return (await table.b.load()).run();`), "basea[write]"},
		{"typed parameter", map[string]string{"handler.ts": `import { serve } from "./serve.ts";` + "\n" + inHandler(`return serve(() => import("./real.ts"));`), "serve.ts": serve, "real.ts": real}, "basea[read]"},
		{"typed table", map[string]string{"handler.ts": `import { respond } from "./routes.ts";` + "\n" + inHandler(`return respond("a");`), "routes.ts": routed, "real.ts": real}, "basea[read]"},
		{"typed parameter with a cast", map[string]string{"handler.ts": `import { serve } from "./serve.ts";` + "\n" + inHandler(`return serve(() => import("./real.ts"));`), "serve.ts": typed + `export async function serve(load: () => Promise<{ default: H }>) { return ((await load()) as any).run(); }`, "real.ts": real}, "basea[read write] baseb[write]"},
		{"typed parameter with computed access", map[string]string{"handler.ts": `import { serve } from "./serve.ts";` + "\n" + inHandler(`return serve(() => import("./real.ts"));`), "serve.ts": typed + `export async function serve(load: () => Promise<{ default: H }>) { return (await load())["run" as "default"](); }`, "real.ts": real}, "basea[read write] baseb[write]"},
		{"exported table", map[string]string{"handler.ts": `export const table = { a: () => import("./real.ts") };` + "\n" + inHandler(`return (await table.a()).run();`), "real.ts": real}, "basea[read write] baseb[write]"},
		{"table passed on", table(`return [(await table.a()).run(), Object.values(table)];`), "basea[read write] baseb[write]"},
	})
}
