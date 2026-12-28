package generate

import "testing"

func TestWrappedHandlersGenerate(t *testing.T) {
	web := map[string]string{
		"node_modules/web/package.json": `{"name": "web", "types": "index.d.ts"}`,
		"node_modules/web/index.d.ts": `export type Req = { method: string };
export type Res = { status(code: number): Res; end(): void };
`,
	}
	cases := map[string]map[string]string{
		"request checked before an awaited, loaded handler": {
			"serve.ts": `import type { Req, Res } from "web";
export type Handler = (req: Req, res: Res) => unknown;
export async function serve(load: () => Promise<{ default: Handler }>, req: Req, res: Res) {
  if (req.method !== "POST") return res.status(404).end();
  return await (await load()).default(req, res);
}
export const describe = (method: string) => ({ method });
`,
			"real.ts": `import { sa } from "./stores.ts";
export default async function real() { return sa.get("k"); }
`,
			"handler.ts": `import type { Req, Res } from "web";
import { describe, serve } from "./serve.ts";
export default function handler(req: Req, res: Res) { describe("x"); return serve(() => import("./real.ts"), req, res); }
`,
		},
		"handler behind a literal import": {
			"real.ts": `import { sa, sb } from "./stores.ts";
export default async function real() { return sa.get("k"); }
`,
			"handler.ts": `export default async function handler() {
  const { default: real } = await import("./real.ts");
  return real();
}
`,
		},
		"handler re-exported behind a loader property": {
			"real.ts": `import { sa } from "./stores.ts";
export default async function real() { return sa.get("k"); }
`,
			"barrel.ts": `export { default } from "./real.ts";
`,
			"handler.ts": `const route: { load: () => Promise<{ default: () => unknown }> } = { load: () => import("./barrel.ts") };
export default async function handler() { return (await route.load()).default(); }
`,
		},
		"rows filtered by membership in a constant list": {
			"handler.ts": `import { sa } from "./stores.ts";
const KNOWN = ["a", "b"];
export const tag = (source: string) => ({ source });
export default async function handler() {
  const rows = (await sa.get("k")) as unknown as { source: string; n: number }[];
  return rows.filter((r) => KNOWN.includes(r.source) && Number(r.n) > 1).map((r) => tag(r.source));
}
`,
		},
	}
	for name, files := range cases {
		t.Run(name, func(t *testing.T) {
			for k, v := range web {
				files[k] = v
			}
			m, err := analyzeFiles(t, files)
			if err != nil {
				t.Fatal(err)
			}
			if got := usedResources(m); len(got) != 1 || !got["basea"] {
				t.Fatalf("uses %v, want basea", got)
			}
		})
	}
}
