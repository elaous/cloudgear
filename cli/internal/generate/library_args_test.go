package generate

import "testing"

func TestLibraryResultsOfPrimitiveArgumentsAndMappedTypes(t *testing.T) {
	blob := map[string]string{
		"node_modules/blobby/package.json": `{"name": "blobby", "types": "index.d.ts"}`,
		"node_modules/blobby/index.d.ts": `export interface HeadResult { url: string; size: number; }
export declare function head(pathname: string): Promise<HeadResult>;
`,
	}
	cases := []struct {
		name    string
		handler string
	}{
		{"argument is a project function's string result", `import { head } from "blobby";
import { sa, sb } from "./stores.ts";
export class Links { url() { return sb.get("k"); } }
function pathnameFor(source: string, id: string) {
  const safe = id.replace(/\//g, "-");
  return ` + "`img/${source}/${safe}`" + `;
}
export default async function handler() {
  const pathname = pathnameFor("a", "b");
  const existing = await head(pathname);
  if (existing.url) return sa.get("k");
  return null;
}
`},
		{"argument is an arrow helper's string result", `import { head } from "blobby";
import { sa, sb } from "./stores.ts";
export class Links { url() { return sb.get("k"); } }
const pathFor = (id: string) => ` + "`img/${id}`" + `;
export default async function handler() {
  const existing = await head(pathFor("b"));
  if (existing.url) return sa.get("k");
  return null;
}
`},
		{"argument asserted to a string", `import { head } from "blobby";
import { sa, sb } from "./stores.ts";
export class Links { url() { return sb.get("k"); } }
export default async function handler(q: unknown) {
  const id = q as string;
  const existing = await head(id);
  if (existing.url) return sa.get("k");
  return null;
}
`},
		{"argument is a template string", `import { head } from "blobby";
import { sa, sb } from "./stores.ts";
export class Links { url() { return sb.get("k"); } }
export default async function handler(id: string) {
  const existing = await head(` + "`img/${id}`" + `);
  if (existing.url) return sa.get("k");
  return null;
}
`},
		{"parameter typed with Partial and Pick", `import { sa } from "./stores.ts";
import { sb } from "./stores.ts";
export class Cdn { cdnBaseUrl() { return sb.get("k"); } }
interface Config { cdnBaseUrl: string; bucket: string; }
function base(config: Partial<Pick<Config, "cdnBaseUrl">> | null | undefined) { return config?.cdnBaseUrl ?? ""; }
export default async function handler() { if (base({ cdnBaseUrl: "x" })) return sa.get("k"); return null; }
`},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			files := map[string]string{"handler.ts": c.handler}
			for k, v := range blob {
				files[k] = v
			}
			m, err := analyzeFiles(t, files)
			if err != nil {
				t.Fatal(err)
			}
			if got := usedResources(m); !got["basea"] || got["baseb"] {
				t.Fatalf("uses %v, want basea and not baseb", got)
			}
		})
	}
}
