package generate

import (
	"fmt"
	"slices"
	"sort"
	"strings"
	"testing"

	"github.com/elaous/cloudgear/cli/internal/analyze"
)

func grants(m *analyze.Model) string {
	var out []string
	for _, u := range m.Functions[0].Uses {
		accesses := fmt.Sprint(u.Accesses)
		out = append(out, u.Resource+accesses)
	}
	sort.Strings(out)
	if len(m.Functions[0].Publishes) > 0 {
		out = append(out, "publish")
	}
	return strings.Join(slices.Compact(out), " ")
}

const lazyLib = `import { sa, sb } from "./stores.ts";
export { sa, sb };
export const read = () => sa.get("k");
export const write = () => sb.put("k", "v");
export default async function main() { return sa.get("k"); }
export const unused = (x: any) => x.write();
`

func analyzeHandler(t *testing.T, handler string, extra map[string]string) (*analyze.Model, error) {
	t.Helper()
	files := map[string]string{"handler.ts": handler, "lib.ts": lazyLib}
	for k, v := range extra {
		files[k] = v
	}
	return analyzeFiles(t, files)
}

func inHandler(body string) string {
	return "export default async function handler() { " + body + " }\n"
}

func TestLazyLoadsGrantWhatStaticImportsDo(t *testing.T) {
	const named = `import { read } from "./lib.ts";` + "\n"
	const store = `import { sa } from "./lib.ts";` + "\n"
	const space = `import * as lib from "./lib.ts";` + "\n"
	cases := []struct{ name, lazy, static string }{
		{"destructured", inHandler(`const { read } = await import("./lib.ts"); return read();`), named + inHandler(`return read();`)},
		{"renamed", inHandler(`const { read: go } = await import("./lib.ts"); return go();`), named + inHandler(`return read();`)},
		{"required", inHandler(`const { read } = require("./lib.ts"); return read();`), named + inHandler(`return read();`)},
		{"at module level", `const { read } = await import("./lib.ts");` + "\n" + inHandler(`return read();`), named + inHandler(`return read();`)},
		{"member of the load", inHandler(`return (await import("./lib.ts")).read();`), named + inHandler(`return read();`)},
		{"member of require", inHandler(`return require("./lib.ts").read();`), named + inHandler(`return read();`)},
		{"namespace", inHandler(`const lib = await import("./lib.ts"); return lib.read();`), space + inHandler(`return lib.read();`)},
		{"then destructured", inHandler(`return import("./lib.ts").then(({ read }) => read());`), named + inHandler(`return read();`)},
		{"then namespace", inHandler(`return import("./lib.ts").then((lib) => lib.read());`), space + inHandler(`return lib.read();`)},
		{"default", inHandler(`const { default: main } = await import("./lib.ts"); return main();`), `import main from "./lib.ts";` + "\n" + inHandler(`return main();`)},
		{"default member", inHandler(`return (await import("./lib.ts")).default();`), `import main from "./lib.ts";` + "\n" + inHandler(`return main();`)},
		{"store", inHandler(`const { sa } = await import("./lib.ts"); return sa.get("k");`), store + inHandler(`return sa.get("k");`)},
		{"store through a namespace", inHandler(`const lib = await import("./lib.ts"); return lib.sa.get("k");`), space + inHandler(`return lib.sa.get("k");`)},
		{"store of the load", inHandler(`return (await import("./lib.ts")).sa.put("k", "v");`), store + inHandler(`return sa.put("k", "v");`)},
		{"store in then", inHandler(`return import("./lib.ts").then(({ sa }) => sa.delete("k"));`), store + inHandler(`return sa.delete("k");`)},
		{"namespace as a value", inHandler(`const lib = await import("./stores.ts"); return Object.keys(lib);`), `import * as lib from "./stores.ts";` + "\n" + inHandler(`return Object.keys(lib);`)},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			want, err := analyzeHandler(t, c.static, nil)
			if err != nil {
				t.Fatal(err)
			}
			got, err := analyzeHandler(t, c.lazy, nil)
			if err != nil {
				t.Fatal(err)
			}
			if grants(got) != grants(want) || grants(want) == "" {
				t.Fatalf("lazy = %q, static = %q", grants(got), grants(want))
			}
		})
	}
}

func TestLazyLoadTimeCode(t *testing.T) {
	const idle = `export const idle = () => 1;` + "\n"
	const stores = `import { sa, sb } from "./stores.ts";` + "\n"
	load := inHandler(`const { idle } = await import("./real.ts"); return idle();`)
	cases := []struct {
		name  string
		files map[string]string
		want  string
	}{
		{"uncalled functions", map[string]string{"real.ts": stores + idle + `export const write = () => sb.put("k", "v");
function helper() { return sa.get("k"); }
export const table = { run: () => sa.get("k"), also() { return sb.get("k"); } };
export class Repo { load() { return sa.get("k"); } }`}, ""},
		{"top level call", map[string]string{"real.ts": stores + idle + `await sa.get("k");`}, "basea[read]"},
		{"top level initializer", map[string]string{"real.ts": stores + idle + `const config = await sa.get("k");`}, "basea[read]"},
		{"top level call of a local function", map[string]string{"real.ts": stores + idle + `function warm() { return sa.get("k"); }
warm();`}, "basea[read]"},
		{"callback run at load", map[string]string{"real.ts": stores + idle + `["k"].map((k) => sa.get(k));`}, "basea[read]"},
		{"class static block", map[string]string{"real.ts": stores + idle + `class Warm { static { sa.get("k"); } }`}, "basea[read]"},
		{"side effect import", map[string]string{"real.ts": `import "./side.ts";` + "\n" + idle, "side.ts": stores + `await sa.get("k");`}, "basea[read]"},
		{"load time of a dependency", map[string]string{"real.ts": `import { n } from "./side.ts";` + "\n" + idle, "side.ts": stores + `await sa.get("k");
export const n = 1;`}, "basea[read]"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			m, err := analyzeHandler(t, load, c.files)
			if err != nil {
				t.Fatal(err)
			}
			if got := grants(m); got != c.want {
				t.Fatalf("grants = %q, want %q", got, c.want)
			}
		})
	}
}

func TestLazyLoadsThatEscape(t *testing.T) {
	const serve = `async function serve(load: () => Promise<any>) { return (await load()).run(); }` + "\n"
	const real = `import { sa } from "./stores.ts";
export const run = () => sa.get("k");
function helper(x: any) { return x.run(); }`
	for name, handler := range map[string]string{
		"loader argument": serve + inHandler(`return serve(() => import("./real.ts"));`),
		"loader table":    `const table = { load: () => import("./real.ts") };` + "\n" + inHandler(`return (await table.load()).run();`),
		"kept promise":    `const later = import("./real.ts");` + "\n" + inHandler(`return (await later).run();`),
		"rest pattern":    inHandler(`const { ...all } = await import("./real.ts"); return all.run();`),
	} {
		t.Run(name, func(t *testing.T) {
			m, err := analyzeHandler(t, handler, map[string]string{"real.ts": real})
			if name == "rest pattern" && err != nil {
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if got := grants(m); got != "basea[read list write delete]" && got != "basea[read]" {
				t.Fatalf("grants = %q", got)
			}
		})
	}
}

func TestLazyModulesWithoutResourcesAreNotTraced(t *testing.T) {
	_, err := analyzeHandler(t, `const later = import("./real.ts");
export const box = { write: () => 1 };
`+inHandler(`return later;`), map[string]string{"real.ts": `export const odd = (x: any) => x.write();`})
	if err != nil {
		t.Fatal(err)
	}
}

func TestDefaultFunctionsQuotedExportsAndNamespacedBuses(t *testing.T) {
	const stores = `import { sa } from "./stores.ts";` + "\n"
	const run = stores + `export const run = () => sa.get("k");`
	const bus = `import { EventBus } from "@cloudgear/events";
export const bus = new EventBus("aws");`
	const quoted = `import { run as r } from "./direct.ts";
export { r as "run" };`
	cases := []struct {
		name, handler, real, want string
	}{
		{"default arrow", `import d from "./real.ts";` + "\n" + inHandler(`return d();`), stores + `export default () => sa.get("k");`, "basea[read]"},
		{"lazy default arrow", inHandler(`return (await import("./real.ts")).default();`), stores + `export default () => sa.get("k");`, "basea[read]"},
		{"unnamed default function", `import d from "./real.ts";` + "\n" + inHandler(`return d();`), stores + `export default async function () { return sa.get("k"); }`, "basea[read]"},
		{"lazy unnamed default function", inHandler(`const { default: d } = await import("./real.ts"); return d();`), stores + `export default async function () { return sa.get("k"); }`, "basea[read]"},
		{"quoted export", `import { run } from "./real.ts";` + "\n" + inHandler(`return run();`), quoted, "basea[read]"},
		{"lazy quoted export", inHandler(`const { run } = await import("./real.ts"); return run();`), quoted, "basea[read]"},
		{"namespaced bus", `import * as r from "./real.ts";` + "\n" + inHandler(`await r.bus.publish("x.y", {});`), bus, "publish"},
		{"lazy namespaced bus", inHandler(`const r = await import("./real.ts"); await r.bus.publish("x.y", {});`), bus, "publish"},
		{"bus of the load", inHandler(`await (await import("./real.ts")).bus.publish("x.y", {});`), bus, "publish"},
		{"bus in then", inHandler(`await import("./real.ts").then((r) => r.bus.publish("x.y", {}));`), bus, "publish"},
		{"namespace re-export", inHandler(`return (await import("./real.ts")).ns.run();`), `export * as ns from "./direct.ts";`, "basea[read]"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			m, err := analyzeFiles(t, map[string]string{"handler.ts": c.handler, "real.ts": c.real, "direct.ts": run})
			if err != nil {
				t.Fatal(err)
			}
			if got := grants(m); got != c.want {
				t.Fatalf("grants = %q, want %q", got, c.want)
			}
		})
	}
}
