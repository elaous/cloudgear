package generate

import (
	"maps"
	"testing"
)

func TestLazilyImportedModulesKeepTheirGrants(t *testing.T) {
	const direct = `import { sa } from "./stores.ts";
export const run = () => sa.get("k");
export default async function real() { return sa.get("k"); }`
	handler := func(body string) string {
		return "export default async function handler() { " + body + " }\n"
	}
	named := handler(`const { run } = await import("./real.ts"); return run();`)
	cases := []struct {
		name  string
		files map[string]string
		want  map[string]bool
	}{
		{"named import", map[string]string{"handler.ts": named, "real.ts": direct}, map[string]bool{"basea": true}},
		{"then", map[string]string{"handler.ts": handler(`return import("./real.ts").then((m) => m.run());`), "real.ts": direct}, map[string]bool{"basea": true}},
		{"require", map[string]string{"handler.ts": handler(`return require("./real.ts").run();`), "real.ts": direct}, map[string]bool{"basea": true}},
		{"module level promise", map[string]string{"handler.ts": `const later = import("./real.ts");` + "\n" + handler(`return (await later).run();`), "real.ts": direct}, map[string]bool{"basea": true}},
		{"property loader", map[string]string{"handler.ts": `const table = { load: () => import("./real.ts") };` + "\n" + handler(`return (await table.load()).run();`), "real.ts": direct}, map[string]bool{"basea": true}},
		{"re-export", map[string]string{"handler.ts": named, "real.ts": `export { run } from "./direct.ts";`, "direct.ts": direct}, map[string]bool{"basea": true}},
		{"star re-export", map[string]string{"handler.ts": named, "real.ts": `export * from "./direct.ts";`, "direct.ts": direct}, map[string]bool{"basea": true}},
		{"imported then exported", map[string]string{"handler.ts": named, "real.ts": `import { run } from "./direct.ts";
export { run };`, "direct.ts": direct}, map[string]bool{"basea": true}},
		{"namespace imported then exported", map[string]string{"handler.ts": handler(`const { ns } = await import("./real.ts"); return ns.run();`), "real.ts": `import * as ns from "./direct.ts";
export { ns };`, "direct.ts": direct}, map[string]bool{"basea": true}},
		{"lazy inside lazy", map[string]string{"handler.ts": named, "real.ts": `export const run = async () => (await import("./direct.ts")).run();`, "direct.ts": direct}, map[string]bool{"basea": true}},
		{"destructured at the top of a module", map[string]string{"handler.ts": `const { run } = await import("./real.ts");
export default async function handler() { return run(); }
`, "real.ts": direct}, map[string]bool{"basea": true}},
		{"required and destructured", map[string]string{"handler.ts": `const { run } = require("./real.ts");
export default async function handler() { return run(); }
`, "real.ts": direct}, map[string]bool{"basea": true}},
		{"store destructured in then", map[string]string{"handler.ts": handler(`return import("./stores.ts").then(({ sa }) => sa.put("k", "v"));`)}, map[string]bool{"basea": true}},
		{"side effect import inside a lazy module", map[string]string{"handler.ts": named, "real.ts": `import "./side.ts";
export const run = () => 1;`, "side.ts": `import { sa } from "./stores.ts";
await sa.get("k");`}, map[string]bool{"basea": true}},
		{"parenthesized specifier", map[string]string{"handler.ts": handler(`return (await import(("./real.ts"))).run();`), "real.ts": direct}, map[string]bool{"basea": true}},
		{"asserted specifier", map[string]string{"handler.ts": handler(`return require("./real.ts" as string).run();`), "real.ts": direct}, map[string]bool{"basea": true}},
		{"parenthesized require", map[string]string{"handler.ts": handler(`return (require)("./real.ts").run();`), "real.ts": direct}, map[string]bool{"basea": true}},
		{"type position", map[string]string{"handler.ts": `export default async function handler(x?: typeof import("./real.ts")) { return x; }`, "real.ts": direct}, map[string]bool{}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			m, err := analyzeFiles(t, c.files)
			if err != nil {
				t.Fatal(err)
			}
			if got := usedResources(m); !maps.Equal(got, c.want) {
				t.Fatalf("resources = %v, want %v", got, c.want)
			}
		})
	}
}

func TestLazilyImportedBusesArePublishedTo(t *testing.T) {
	m, err := analyzeFiles(t, map[string]string{
		"handler.ts": `export default async function handler() { const { bus } = await import("./res.ts"); await bus.publish("x.y", {}); }`,
		"res.ts": `import { EventBus } from "@cloudgear/events";
export const bus = new EventBus("aws");`,
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(m.Functions[0].Publishes) != 1 {
		t.Fatalf("publishes = %v", m.Functions[0].Publishes)
	}
}

func TestRequireAcceptsWhatItDidBefore(t *testing.T) {
	for _, load := range []string{`try { require("optional-dep"); } catch {}`, `require("./d.cjs");`, `require("./d");`} {
		_, err := analyzeFiles(t, map[string]string{
			"d.cjs":      `module.exports = 1;`,
			"d.js":       `module.exports = 1;`,
			"handler.ts": "export default async function handler() { " + load + " }",
		})
		if err != nil {
			t.Errorf("%s: %v", load, err)
		}
	}
}
