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
		{"script module with declarations", map[string]string{
			"glue.js":   `export { sa } from "./stores.ts";`,
			"glue.d.ts": `export declare const sa: unknown;`,
			"handler.ts": `import "./glue";
` + untypedCall,
		}, true},
		{"script module shadowing a directory index", map[string]string{
			"glue.js":       `export { sa } from "./stores.ts";`,
			"glue/index.ts": `export {};`,
			"handler.ts": `import "./glue";
` + untypedCall,
		}, true},
		{"required subpath import", map[string]string{
			"package.json": `{"name":"app","imports":{"#data":"./stores.ts"}}`,
			"handler.ts": `require("#data");
` + untypedCall,
		}, true},
		{"required self reference", map[string]string{
			"package.json": `{"name":"app","exports":{"./data":"./stores.ts"}}`,
			"handler.ts": `require("app/data");
` + untypedCall,
		}, true},
		{"required module script", map[string]string{
			"glue.mts": `export { sa } from "./stores.ts";`,
			"handler.ts": `require("./glue.mts");
` + untypedCall,
		}, true},
		{"required directory with its own main", map[string]string{
			"glue/package.json": `{"main":"entry.js"}`,
			"glue/entry.js":     `export { sa } from "./stores.ts";`,
			"handler.ts": `require("./glue");
` + untypedCall,
		}, true},
		{"require through the module object", map[string]string{
			"handler.ts": `module.require("./stores.ts");
` + untypedCall,
		}, true},
		{"parenthesized require", map[string]string{
			"handler.ts": `(require)("./stores.ts");
` + untypedCall,
		}, true},
		{"compiled package with script specifiers", map[string]string{
			"node_modules/esm/package.json": `{"name":"esm","types":"index.d.ts"}`,
			"node_modules/esm/index.d.ts":   `export * from "./common.js";`,
			"node_modules/esm/common.js":    `export const x = 1;`,
			"node_modules/esm/common.d.ts":  `export declare const x: number;`,
			"handler.ts": `import "esm";
` + untypedCall,
		}, false},
		{"data file and builtin imports", map[string]string{
			"data.json": `{}`,
			"handler.ts": `import "./data.json";
import "path";
import "node:fs/promises";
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
