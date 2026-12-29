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
