package generate

import (
	"slices"
	"strings"
	"testing"
)

const zoneStores = `import { sa, sb } from "./stores.ts";
import { CDN, Cert } from "@cloudgear/cdn";
import { DNS, registerDnsDriver } from "@cloudgear/dns";
const driver = { get: async () => sb.get("k"), upsert: async () => {}, remove: async () => {} };
const domain = async () => sb.get("k");
`

func TestDeclarationCallsThatRunUserCodeKeepGrants(t *testing.T) {
	declared := map[string]string{
		"driver shorthand": `const zone = new DNS("aws", "b.example.com", { driver });
export const rec = await zone.get("a", "A");`,
		"driver key": `const zone = new DNS("aws", "b.example.com", { driver: driver });
export const rec = await zone.get("a", "A");`,
		"spread options": `const options = { driver };
const zone = new DNS("aws", "b.example.com", { ...options });
export const rec = await zone.get("a", "A");`,
		"held options": `const options = { driver };
const zone = new DNS("aws", "b.example.com", options);
export const rec = await zone.get("a", "A");`,
		"driver behind a cdn": `const zone = new DNS("aws", "b.example.com", { driver });
const cert = new Cert("aws", zone);
const cdn = new CDN("aws", cert, { bucket: sa });
export const rec = await cdn.url();`,
		"registered driver": `registerDnsDriver("aws", () => driver as any);
const zone = new DNS("aws", "b.example.com");
export const rec = await zone.get("a", "A");`,
		"computed domain": `const zone = new DNS("aws", (await domain()) && "b.example.com");
export const rec = await zone.get("a", "A");`,
	}
	var cases []reviewCase
	for name, body := range declared {
		real := zoneStores + body
		want := "baseb[read]"
		if name == "driver behind a cdn" {
			want = "basea[read list write delete] " + want
		}
		cases = append(cases,
			reviewCase{name + " static", map[string]string{"handler.ts": `import { rec } from "./real.ts";` + "\n" + inHandler(`return rec;`), "real.ts": real}, want},
			reviewCase{name + " lazy", map[string]string{"handler.ts": inHandler(`const { rec } = await import("./real.ts"); return rec;`), "real.ts": real}, want},
		)
	}
	// A static import does not run the registration, so only the lazy load sees the driver.
	cases = slices.DeleteFunc(cases, func(c reviewCase) bool { return c.name == "registered driver static" })
	runReview(t, cases)
}

func TestRouterDispatchIsNotSkipped(t *testing.T) {
	setup := `import { FunctionRouter } from "@cloudgear/functions";
import { sb } from "./stores.ts";
export const save = async () => sb.put("k", "v");
const router = new FunctionRouter("aws");
router.url("GET", "/h", "./handler.ts", { name: "h" });
router.url("GET", "/s", save, { name: "s" });
`
	for name, call := range map[string]string{
		"fetch":  `export const out = await router.fetch("/s");`,
		"invoke": `export const out = await router.url("s").invoke();`,
	} {
		t.Run(name, func(t *testing.T) {
			m, err := analyzeFiles(t, map[string]string{
				"handler.ts": `import { out } from "./setup.ts";` + "\n" + inHandler(`return out;`),
				"setup.ts":   setup + call,
			})
			if err == nil || !strings.Contains(err.Error(), "router dispatch") {
				t.Fatalf("error = %v, model = %v", err, m != nil)
			}
		})
	}
}

func TestOnlyInertDeclarationsAreSkipped(t *testing.T) {
	zoned := func(args string) string {
		return `const zone = new DNS("aws", "b.example.com", ` + args + `);
export const rec = await zone.get("a", "A");`
	}
	const reader = `{ get: async () => sb.get("k") }`
	var cases []reviewCase
	for name, body := range map[string]string{
		"token object":     `const token = ` + reader + ";\n" + zoned(`{ token }`),
		"ternary":          zoned(`process.env.L ? { driver } : {}`),
		"fallback":         `const x = process.env.L ? {} : undefined;` + "\n" + zoned(`x ?? { driver }`),
		"member":           `const conf = { dns: { driver } };` + "\n" + zoned(`conf.dns`),
		"made":             `const mk = () => ({ driver });` + "\n" + `const o = mk();` + "\n" + zoned(`o`),
		"awaited property": `const z = await (async () => ` + reader + `)();` + "\n" + zoned(`{ zone: z }`),
	} {
		real := zoneStores + body
		cases = append(cases,
			reviewCase{name + " static", map[string]string{"handler.ts": `import { rec } from "./real.ts";` + "\n" + inHandler(`return rec;`), "real.ts": real}, "baseb[read]"},
			reviewCase{name + " lazy", map[string]string{"handler.ts": inHandler(`const { rec } = await import("./real.ts"); return rec;`), "real.ts": real}, "baseb[read]"},
		)
	}
	runReview(t, cases)
}

func TestDispatchesThatDoNotRunInLambdaAreIgnored(t *testing.T) {
	setup := func(statement string) string {
		return `import { FunctionRouter } from "@cloudgear/functions";
import { sb } from "./stores.ts";
export const save = async () => sb.put("k", "v");
const router = new FunctionRouter("aws");
router.url("GET", "/h", "./handler.ts", { name: "h" });
router.url("GET", "/s", save, { name: "s" });
export const idle = 1;
` + statement
	}
	for name, c := range map[string]struct {
		statement string
		refused   bool
	}{
		"main module":      {`if (import.meta.main) { await router.fetch("/s"); }`, false},
		"outside lambda":   {`if (!process.env.AWS_LAMBDA_FUNCTION_NAME) await router.fetch("/s");`, false},
		"else of lambda":   {`if (process.env.AWS_LAMBDA_FUNCTION_NAME) { idle; } else { await router.fetch("/s"); }`, false},
		"main and more":    {`if (import.meta.main && process.env.L) { await router.fetch("/s"); }`, false},
		"inside lambda":    {`if (process.env.AWS_LAMBDA_FUNCTION_NAME) await router.fetch("/s");`, true},
		"either":           {`if (import.meta.main || process.env.L) await router.fetch("/s");`, true},
		"else of main":     {`if (import.meta.main) { idle; } else { await router.fetch("/s"); }`, true},
		"some other guard": {`if (process.env.L) await router.fetch("/s");`, true},
	} {
		for how, handler := range map[string]string{
			"static": `import { idle } from "./setup.ts";` + "\n" + inHandler(`return idle;`),
			"lazy":   inHandler(`const { idle } = await import("./setup.ts"); return idle;`),
		} {
			t.Run(name+" "+how, func(t *testing.T) {
				m, err := analyzeFiles(t, map[string]string{"handler.ts": handler, "setup.ts": setup(c.statement)})
				// A static import does not run top-level statements.
				refused := c.refused && how == "lazy"
				if refused != (err != nil && strings.Contains(err.Error(), "router dispatch")) || !refused && (err != nil || grants(m) != "") {
					t.Fatalf("error = %v", err)
				}
			})
		}
	}
}
