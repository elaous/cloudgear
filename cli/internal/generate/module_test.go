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

func TestValuesHandedToModulesKeepTheirGrants(t *testing.T) {
	const svc = `import { sa } from "./stores.ts";
import { run } from "./work.mjs";
class Svc { send() { return sa.get("k"); } }
`
	const send = `export function run(c) { return c.send(); }`
	handled := func(body, module string) map[string]string {
		return map[string]string{"handler.ts": svc + helloHandler + body + " }", "work.mjs": module}
	}
	runReview(t, []reviewCase{
		{"instance", handled(`return run(new Svc());`, send), "basea[read]"},
		{"instance held in a const", handled(`const s = new Svc(); return run(s);`, send), "basea[read]"},
		{"factory", handled(`return run(() => new Svc());`, `export function run(f) { return f().send(); }`), "basea[read]"},
		{"array", handled(`return run([new Svc()]);`, `export function run(c) { return c[0].send(); }`), "basea[read]"},
		{"value returned by the module", handled(`const c = run(new Svc()); return c.send();`, `export const run = (x) => x;`), "basea[read]"},
		{"template method", map[string]string{"handler.ts": `import { sa } from "./stores.ts";
import { Base } from "./work.mjs";
class Job extends Base { load() { return sa.get("k"); } }
` + helloHandler + `return new Job().handle(); }`,
			"work.mjs": `export class Base { handle() { return this.load(); } }`,
		}, "basea[read]"},
		{"registered then used by a lazy table", map[string]string{"handler.ts": `import { sa } from "./stores.ts";
import { register, run } from "./work.mjs";
class Svc { send() { return sa.get("k"); } }
` + helloHandler + `register(new Svc()); return run(); }`,
			"work.mjs": `let held; export const register = (s) => { held = s; }; export const run = () => held.send();`,
		}, "basea[read]"},
		{"class passed in", handled(`return run(Svc);`, `export function run(C) { return new C().send(); }`), "basea[read]"},
		{"assigned to an exported holder", map[string]string{"handler.ts": `import { sa } from "./stores.ts";
import { holder, run } from "./work.mjs";
class Svc { send() { return sa.get("k"); } }
` + helloHandler + `holder.svc = new Svc(); return run(); }`,
			"work.mjs": `export const holder = {}; export const run = () => holder.svc.send();`,
		}, "basea[read]"},
		{"store behind a getter", handled(`return run({ get box() { return sa; } });`, `export function run(c) { return c.box.get("k"); }`), "basea[read list write delete]"},
		{"override of a package class method", map[string]string{
			"node_modules/left/package.json": `{"name":"left","types":"index.d.ts"}`,
			"node_modules/left/index.d.ts":   `export declare class Doc { create(): Promise<unknown>; }`,
			"handler.ts": `import { sa } from "./stores.ts";
import { Doc } from "left";
import { run } from "./work.mjs";
class My extends Doc { create() { return sa.get("k"); } }
` + helloHandler + `return run(new My()); }`,
			"work.mjs": `export function run(d) { return d.create(); }`,
		}, "basea[read]"},
		{"module beside a TypeScript file of the same name", map[string]string{
			"handler.ts": `import { run } from "./work.mjs";` + "\n" + helloHandler + `return run(); }`,
			"work.ts":    `export const run = () => 1;`,
			"work.mjs":   `import { sa } from "./stores.ts";` + "\n" + `export const run = () => sa.get("k");`,
		}, "basea[read]"},
	})
}

func TestUnreadableValuesStayRefused(t *testing.T) {
	cases := map[string]map[string]string{
		"reassigned secret": {"handler.ts": `import { SecretStore } from "@cloudgear/secrets";
import "./stores.ts";
const store = new SecretStore("aws");
const app = store.path("/p");
export const other = { get: () => 1 };
` + helloHandler + `let r: any = app("KEY"); r = JSON.parse("{}"); return r.get(); }`},
		"linked workspace package used as a value": {
			"node_modules/left":          "-> packages/left",
			"packages/left/package.json": `{"name":"left","main":"index.ts"}`,
			"packages/left/index.ts":     `export * from "./impl";`,
			"packages/left/impl.ts":      `export const read = () => 1;`,
			"handler.ts": `import "./stores.ts";
` + helloHandler + `const lib = await import("left"); return { lib }; }`,
		},
	}
	for name, files := range cases {
		t.Run(name, func(t *testing.T) {
			if _, err := analyzeFiles(t, files); err == nil || !strings.Contains(err.Error(), "not supported") {
				t.Fatalf("err = %v", err)
			}
		})
	}
}
