package generate

import (
	"fmt"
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

const gandi = `import { DNS } from "@cloudgear/dns";
import { CDN, Cert } from "@cloudgear/cdn";
import { env } from "@cloudgear/core";
import { SecretStore } from "@cloudgear/secrets";
import { sa } from "./stores.ts";
const secrets = new SecretStore("aws");
const app = secrets.path("/app");
`

func TestSkippedCallsKeepTheirConstructorSecrets(t *testing.T) {
	zone := func(before, token string) string {
		return gandi + before + `const zone = new DNS("gandi", "api.example.com", { zone: "example.com", token: ` + token + ` });
export const rec = await zone.get("a", "A");`
	}
	for name, real := range map[string]string{
		"direct": zone("", `app("GANDI_TOKEN")`),
		"held":   zone(`const t = app("GANDI_TOKEN");`+"\n", "t"),
		"behind a cert and cdn": gandi + `const zone = new DNS("gandi", "api.example.com", { zone: "example.com", token: app("GANDI_TOKEN") });
const cert = new Cert("aws", zone);
const cdn = new CDN("aws", cert, { bucket: sa });
export const rec = await cdn.url();`,
	} {
		for how, handler := range map[string]string{
			"static": `import { rec } from "./real.ts";` + "\n" + inHandler(`return rec;`),
			"lazy":   inHandler(`const { rec } = await import("./real.ts"); return rec;`),
		} {
			t.Run(name+" "+how, func(t *testing.T) {
				m, err := analyzeFiles(t, map[string]string{"handler.ts": handler, "real.ts": real})
				if err != nil {
					t.Fatal(err)
				}
				if got := fmt.Sprint(m.Functions[0].Secrets); !strings.Contains(got, "GANDI_TOKEN") {
					t.Fatalf("secrets = %s", got)
				}
			})
		}
	}
}

func TestEnvTaggedDomainsAreInert(t *testing.T) {
	real := gandi + "const d = env`ENV_DOMAIN`;\n" + `const zone = new DNS("gandi", ` + "`web.${d}`" + `, { zone: env` + "`ENV_ZONE`" + ` });
const cert = new Cert("aws", zone);
const cdn = new CDN("aws", cert, { bucket: sa });
export const url = await cdn.url();`
	runReview(t, []reviewCase{
		{"static", map[string]string{"handler.ts": `import { url } from "./real.ts";` + "\n" + inHandler(`return url;`), "real.ts": real}, ""},
		{"lazy", map[string]string{"handler.ts": inHandler(`const { url } = await import("./real.ts"); return url;`), "real.ts": real}, ""},
	})
}

func TestAliasedAndScriptGuards(t *testing.T) {
	for name, statement := range map[string]string{
		"alias":         "const isLambda = !!process.env.AWS_LAMBDA_FUNCTION_NAME;\nif (!isLambda) await router.fetch(\"/s\");",
		"alias else":    "const isLambda = Boolean(process.env.AWS_LAMBDA_FUNCTION_NAME);\nif (isLambda) { idle; } else { await router.fetch(\"/s\"); }",
		"argv":          "import { fileURLToPath } from \"node:url\";\nif (process.argv[1] === fileURLToPath(import.meta.url)) await router.fetch(\"/s\");",
		"argv file url": "if (import.meta.url === `file://${process.argv[1]}`) await router.fetch(\"/s\");",
	} {
		t.Run(name, func(t *testing.T) {
			m, err := analyzeFiles(t, map[string]string{
				"handler.ts": inHandler(`const { idle } = await import("./setup.ts"); return idle;`),
				"setup.ts": `import { FunctionRouter } from "@cloudgear/functions";
const router = new FunctionRouter("aws");
router.url("GET", "/h", "./handler.ts", { name: "h" });
export const idle = 1;
` + statement,
			})
			if err != nil || grants(m) != "" {
				t.Fatalf("error = %v", err)
			}
		})
	}
}

func TestEveryDocumentedEnvFormIsInert(t *testing.T) {
	for name, uri := range map[string]string{
		"concatenation":   "\"s3://web.\" + process.env.ENV_DOMAIN!",
		"held concat":     "\"s3://web.\" + domain",
		"bun":             "`s3://${Bun.env.ENV_DOMAIN}`",
		"import meta":     "`s3://${import.meta.env.ENV_DOMAIN}`",
		"subscript":       "`s3://${process.env[\"ENV_DOMAIN\"]}`",
		"namespaced tag":  "`s3://${core.env`ENV_DOMAIN`}`",
		"default literal": "process.env.URI ?? \"s3://web\"",
	} {
		real := `import { BlobStore } from "@cloudgear/blob";
import { CDN, Cert } from "@cloudgear/cdn";
import { DNS } from "@cloudgear/dns";
import * as core from "@cloudgear/core";
const domain = process.env.ENV_DOMAIN!;
const web = new BlobStore("aws", ` + uri + `);
const dns = new DNS("aws", "assets.example.com");
const cert = new Cert("aws", dns);
const cdn = new CDN("aws", cert, { bucket: web });
export const url = await cdn.url();`
		t.Run(name, func(t *testing.T) {
			m, err := analyzeFiles(t, map[string]string{"handler.ts": inHandler(`const { url } = await import("./real.ts"); return url;`), "real.ts": real})
			if err != nil {
				t.Fatal(err)
			}
			if got := grants(m); got != "" {
				t.Fatalf("grants = %q", got)
			}
		})
	}
}

func TestNegatedAliasGuard(t *testing.T) {
	m, err := analyzeFiles(t, map[string]string{
		"handler.ts": inHandler(`const { idle } = await import("./setup.ts"); return idle;`),
		"setup.ts": `import { FunctionRouter } from "@cloudgear/functions";
const router = new FunctionRouter("aws");
router.url("GET", "/h", "./handler.ts", { name: "h" });
export const idle = 1;
const local = !process.env.AWS_LAMBDA_FUNCTION_NAME;
if (local) await router.fetch("/h");`,
	})
	if err != nil || grants(m) != "" {
		t.Fatalf("error = %v", err)
	}
}

func TestDeeplyNestedSetupsStayInert(t *testing.T) {
	runReview(t, []reviewCase{{"cdn behind cert, dns and env", map[string]string{
		"handler.ts": inHandler(`const { url } = await import("./real.ts"); return url;`),
		"real.ts": `import { sa } from "./stores.ts";
import { CDN, Cert } from "@cloudgear/cdn";
import { DNS } from "@cloudgear/dns";
const base = process.env.ENV_DOMAIN ?? "example.com";
const domain = ` + "`web.${base}`" + `;
const dns = new DNS("aws", domain);
const cert = new Cert("aws", dns);
const cdn = new CDN("aws", cert, { bucket: sa });
export const url = await cdn.url();`,
	}, ""}})
}
