package generate

import "testing"

const untypedCall = `export default async function handler() {
  const load = (): any => 1;
  return load().run();
}
export const box = { run: () => 1 };
`

const wrappedByLoader = `export async function serve(load: () => Promise<{ default: () => unknown }>) {
  return await (await load()).default();
}
`

func TestUnknownReceiversWithoutResources(t *testing.T) {
	cases := []struct {
		name    string
		files   map[string]string
		refused bool
	}{
		{"handler that imports no cloudgear package", map[string]string{"handler.ts": untypedCall}, false},
		{"loaded handler that imports no cloudgear package", map[string]string{
			"serve.ts": wrappedByLoader,
			"real.ts":  `export default async function real() { return 1; }`,
			"handler.ts": `import { serve } from "./serve.ts";
export default async function handler() { return serve(() => import("./real.ts")); }
`}, false},
		{"handler that imports a store", map[string]string{"handler.ts": `import { sa } from "./stores.ts";
` + untypedCall}, true},
		{"store behind a literal import", map[string]string{
			"real.ts": `import { sa } from "./stores.ts";
export default async function real() { return sa.get("k"); }`,
			"serve.ts": wrappedByLoader,
			"handler.ts": `import { serve } from "./serve.ts";
export default async function handler() { return serve(() => import("./real.ts")); }
`}, true},
		{"store behind a required module", map[string]string{
			"real.ts":    `export { sa } from "./stores.ts";`,
			"handler.ts": `const real = require("./real.ts");` + "\n" + untypedCall,
		}, true},
		{"computed import", map[string]string{"handler.ts": `const path = "./other.ts";
export const later = () => import(path);
` + untypedCall}, true},
		{"package that re-exports cloudgear", map[string]string{
			"node_modules/@acme/infra/package.json": `{"name":"@acme/infra","types":"index.d.ts"}`,
			"node_modules/@acme/infra/index.d.ts":   `export { BlobStore } from "@cloudgear/blob";`,
			"handler.ts": `import "@acme/infra";
` + untypedCall,
		}, true},
		{"untyped package that depends on cloudgear", map[string]string{
			"node_modules/@acme/infra/package.json": `{"name":"@acme/infra","dependencies":{"@cloudgear/blob":"1"}}`,
			"node_modules/@acme/infra/index.js":     `export { BlobStore } from "@cloudgear/blob";`,
			"handler.ts": `import "@acme/infra";
` + untypedCall,
		}, true},
		{"path alias into cloudgear", map[string]string{
			"tsconfig.json": `{"compilerOptions":{"baseUrl":".","paths":{"@infra/*":["./node_modules/@cloudgear/*"]}}}`,
			"handler.ts": `import "@infra/blob";
` + untypedCall,
		}, true},
		{"aliased cloudgear dependency", map[string]string{
			"node_modules/cg-blob": "-> node_modules/@cloudgear/blob",
			"handler.ts": `import "cg-blob";
` + untypedCall,
		}, true},
		{"relative path into cloudgear", map[string]string{
			"handler.ts": `import "./node_modules/@cloudgear/blob";
` + untypedCall,
		}, true},
		{"unreadable script module", map[string]string{
			"glue.js": `export { BlobStore } from "@cloudgear/blob";`,
			"handler.ts": `import "./glue.js";
` + untypedCall,
		}, true},
		{"handler that imports an unrelated package", map[string]string{
			"node_modules/left/package.json": `{"name":"left","types":"index.d.ts","dependencies":{"other":"1"}}`,
			"node_modules/left/index.d.ts":   `export declare const x: number;`,
			"handler.ts": `import "left";
import "node:fs";
` + untypedCall,
		}, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			_, err := analyzeFiles(t, c.files)
			if refused := err != nil; refused != c.refused {
				t.Fatalf("refused = %v, want %v: %v", refused, c.refused, err)
			}
		})
	}
}
