package generate

import (
	"strings"
	"testing"
)

const helloHandler = "export default async function handler() { "

func TestModuleFilesAreFollowed(t *testing.T) {
	const sender = `export const other = { send: () => 1 };` + "\n"
	runReview(t, []reviewCase{
		{"store used by a module", map[string]string{
			"handler.ts": `import { run } from "./work.mjs";` + "\n" + helloHandler + "return run(); }",
			"work.mjs":   `import { sa } from "./stores.ts";` + "\n" + `export const run = () => sa.get("k");`,
		}, "basea[read]"},
		{"store passed into a module", map[string]string{
			"handler.ts": `import { run } from "./work.mjs";
import { sa } from "./stores.ts";
` + helloHandler + `return run({ load: (k: string) => sa.get(k) }); }`,
			"work.mjs": `export function run(deps) { return deps.load("k"); }`,
		}, "basea[read]"},
		{"untyped receiver named like project code", map[string]string{
			"handler.ts": `import { run } from "./work.mjs";
import "./stores.ts";
` + sender + helloHandler + `return run(null); }`,
			"work.mjs": `export function run(client) { return client.send(); }`,
		}, ""},
		{"value a module returned", map[string]string{
			"handler.ts": `import { make } from "./work.mjs";
import "./stores.ts";
` + sender + helloHandler + `const result = await make(); return result.send; }`,
			"work.mjs": `export const make = async () => ({});`,
		}, ""},
		{"member of an intersection type", map[string]string{
			"handler.ts": `import "./stores.ts";
type Base = { send: string };
type Wide = Base & AsyncIterable<string>;
` + sender + helloHandler + `const read = (x: Wide) => x.send; return read; }`,
		}, ""},
		{"package namespace used as a value", map[string]string{
			"node_modules/left/package.json": `{"name":"left","types":"index.d.ts"}`,
			"node_modules/left/index.d.ts":   `export declare const x: number;`,
			"handler.ts": `import "./stores.ts";
` + helloHandler + `const lib = await import("left"); return { lib }; }`,
		}, ""},
		{"static method of a re-exported package class", map[string]string{
			"node_modules/left/package.json": `{"name":"left","types":"index.d.ts"}`,
			"node_modules/left/index.d.ts":   `export { default as Doc } from "./doc";`,
			"node_modules/left/doc.d.ts":     `export default class Doc { static create(): Promise<Doc>; }`,
			"handler.ts": `import { build } from "./work.mjs";
import "./stores.ts";
` + helloHandler + `return build(); }`,
			"work.mjs": `import { Doc } from "left";
export const build = () => Doc.create();`,
		}, ""},
	})
}

func TestSecretReadNamedLikeProjectCode(t *testing.T) {
	_, err := analyzeFiles(t, map[string]string{"handler.ts": `import { SecretStore } from "@cloudgear/secrets";
import "./stores.ts";
const store = new SecretStore("aws");
const app = store.path("/p");
export const other = { get: () => 1 };
` + helloHandler + `return app("KEY").get(); }`})
	if err != nil {
		t.Fatal(err)
	}
}

func TestModuleThatReachesCloudgearStaysChecked(t *testing.T) {
	_, err := analyzeFiles(t, map[string]string{
		"handler.ts": `import { run } from "./work.mjs";
export const other = { send: () => 1 };
` + helloHandler + `return run(null); }`,
		"work.mjs": `import "./stores.ts";` + "\n" + `export function run(client) { return client.send(); }`,
	})
	if err == nil || !strings.Contains(err.Error(), "receiver whose type cannot be read") {
		t.Fatalf("err = %v", err)
	}
}
