package generate

import "testing"

func TestCallsReachImplementationsAndOverrides(t *testing.T) {
	cases := []struct {
		name    string
		handler string
	}{
		{"interface implemented by a class", `import { sa } from "./stores.ts";
interface Reader { read(): unknown }
class Repo implements Reader { read() { return sa.get("k"); } }
function use(r: Reader) { return r.read(); }
export default async function handler() { return use(new Repo()); }
`},
		{"interface matched by a class's shape", `import { sa } from "./stores.ts";
interface Store { configFromEnv(): unknown }
class FileStore { configFromEnv() { return sa.get("k"); } }
interface Deps { store: Store }
export default async function handler() { const { store }: Deps = { store: new FileStore() }; return store.configFromEnv(); }
`},
		{"type literal matched by an object literal", `import { sa } from "./stores.ts";
type Deps = { read(k: string): unknown };
function warm(d: Deps) { return d.read("k"); }
export default async function handler() { return warm({ read: (k: string) => sa.get(k) }); }
`},
		{"method overridden in a subclass", `import { sa } from "./stores.ts";
class A { run(): unknown { return null; } }
class B extends A { run() { return sa.get("k"); } }
function call(x: A) { return x.run(); }
export default async function handler() { return call(new B()); }
`},
		{"abstract method", `import { sa } from "./stores.ts";
abstract class Job { abstract run(): unknown; go() { return this.run(); } }
class Upload extends Job { run() { return sa.get("k"); } }
export default async function handler() { return new Upload().go(); }
`},
		{"interface implemented in another imported file", `import { sa } from "./stores.ts";
import type { Reader } from "./reader.ts";
import { make } from "./impl.ts";
function use(r: Reader) { return r.read(); }
export default async function handler() { void sa; return use(make()); }
`},
	}
	extra := map[string]string{
		"reader.ts": `export interface Reader { read(): unknown }
`,
		"impl.ts": `import { sb } from "./stores.ts";
import type { Reader } from "./reader.ts";
class Impl implements Reader { read() { return sb.get("k"); } }
export function make(): Reader { return new Impl(); }
`,
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			files := map[string]string{"handler.ts": c.handler}
			for k, v := range extra {
				files[k] = v
			}
			m, err := analyzeFiles(t, files)
			if err != nil {
				t.Fatal(err)
			}
			got := usedResources(m)
			want := "basea"
			if c.name == "interface implemented in another imported file" {
				want = "baseb"
			}
			if !got[want] {
				t.Fatalf("uses %v, want %s", got, want)
			}
		})
	}
}
