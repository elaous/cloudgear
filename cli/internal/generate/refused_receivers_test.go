package generate

import "testing"

const jobClass = `import { sa } from "./stores.ts";
export class Job { run() { return sa.get("k"); } }
`

const realModule = `import { sa } from "./stores.ts";
export default async function real() { return sa.get("k"); }
`

// Each handler reaches basea: the analyzer must grant it or refuse.
func TestStoreUseIsNeverDropped(t *testing.T) {
	typed := `const load: () => Promise<{ real: () => unknown }> = () => import("./barrel.ts");
export default async function handler() { return (await load()).real(); }
`
	cases := map[string]map[string]string{
		"any narrowed by in": {"handler.ts": `import { Job } from "./job.ts";
function call(x: any) { if ("run" in x) return x.run(); }
export default async function handler() { return call(new Job()); }
`},
		"unknown narrowed by an unrelated in": {"handler.ts": `import { Job } from "./job.ts";
function call(x: any) { const flag = "dry" in x; return x.run(flag); }
export default async function handler() { return call(new Job()); }
`},
		"import then export": {"barrel.ts": `import real from "./real.ts";
export { real };
`, "handler.ts": typed},
		"imported then renamed": {"barrel.ts": `import helper from "./real.ts";
export { helper as real };
`, "handler.ts": typed},
		"namespace exported again": {"barrel.ts": `import * as ns from "./real.ts";
export { ns };
`, "handler.ts": `const load: () => Promise<{ ns: { default: () => unknown } }> = () => import("./barrel.ts");
export default async function handler() { return (await load()).ns.default(); }
`},
		"computed import behind a typed loader": {"handler.ts": `const PATH = "./real.ts";
const load: () => Promise<{ default: () => unknown }> = () => import(PATH);
export default async function handler() { return (await load()).default(); }
`},
		"loader registered at load time": {"reg.ts": `let loader: () => Promise<{ default: () => unknown }>;
export function use(l: () => Promise<{ default: () => unknown }>) { loader = l; }
export async function run() { return (await loader()).default(); }
`, "wire.ts": `import { use } from "./reg.ts";
use(() => import("./real.ts"));
`, "handler.ts": `import "./wire.ts";
import { run } from "./reg.ts";
export default async function handler() { return run(); }
`},
		"return type naming itself": {"handler.ts": `import { sa } from "./stores.ts";
function f(): ReturnType<typeof f> { throw 1; }
export default async function handler() { const r = f(); return r.run(); }
export const o = { run: () => sa.get("k") };
`},
		"promised return type naming itself": {"handler.ts": `import { sa } from "./stores.ts";
async function f(): Promise<ReturnType<typeof f>> { throw 1; }
export default async function handler() { return (await f()).run(); }
export const o = { run: () => sa.get("k") };
`},
		"class method behind an index signature": {"handler.ts": `import { Job } from "./job.ts";
function call(x: Record<string, unknown> & { id?: string }) {
  const f = x.run; if (typeof f === "function") return f();
}
export default async function handler() { return call(new Job() as any); }
`},
		"picked method beside a signature": {"handler.ts": `import { Job } from "./job.ts";
interface Named { run(): unknown; tag: string }
function call(x: Pick<Job, "run"> & Named) { return x.run(); }
export default async function handler() { return call(Object.assign(new Job(), { tag: "t" })); }
`},
	}
	for name, files := range cases {
		t.Run(name, func(t *testing.T) {
			files["job.ts"], files["real.ts"] = jobClass, realModule
			m, err := analyzeFiles(t, files)
			if err == nil && !usedResources(m)["basea"] {
				t.Fatalf("passed without basea: %v", usedResources(m))
			}
		})
	}
}

func TestDataReadFromAnUntypedValueIsAccepted(t *testing.T) {
	m, err := analyzeFiles(t, map[string]string{"handler.ts": `import { sa } from "./stores.ts";
export const box = { value: () => "v" };
function text(raw: unknown) {
  if (raw && typeof raw === "object" && "value" in raw && typeof raw.value === "string") return raw.value;
}
export default async function handler() { box.value(); return text(await sa.get("k")); }
`})
	if err != nil || !usedResources(m)["basea"] {
		t.Fatalf("%v", err)
	}
}
