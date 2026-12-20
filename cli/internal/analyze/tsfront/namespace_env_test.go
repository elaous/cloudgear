package tsfront

import (
	"os"
	"path/filepath"
	"testing"
)

func TestEnvReadThroughANamespaceValue(t *testing.T) {
	files := map[string]string{
		"store.ts": `export function read(k: string) { return process.env.SECRET_PREFIX + k; }
export class Reader { get(k: string) { return process.env.READER_PREFIX + k; } }`,
		"warm.ts": `export interface Deps { store: { read(k: string): string } }
export function warm(deps: Deps) { return deps.store.read("k"); }`,
		"a.ts": `import * as store from "./store";
import { warm } from "./warm";
export function f() { return warm({ store }); }`,
	}
	use := scanOf(t, files, "a.ts", "f")
	for _, name := range []string{"SECRET_PREFIX", "READER_PREFIX"} {
		if _, ok := use.Variables[name]; !ok {
			t.Errorf("variables %v, want %s read through the namespace", use.Variables, name)
		}
	}
}

func TestNamespaceTargetRefusesUntraceableExports(t *testing.T) {
	cases := map[string]string{
		"anonymous default":      `export default (k: string) => k;`,
		"exported namespace":     `export namespace Ops { export function read() { return 1; } }`,
		"destructured const":     `export const { read } = { read: () => 1 };`,
		"class with an accessor": `export class R { get v() { return 1; } }`,
		"export star":            `export * from "./other";`,
	}
	for name, src := range cases {
		t.Run(name, func(t *testing.T) {
			p, b := namespaceBinding(t, src)
			if _, ok := p.NamespaceTarget(b); ok {
				t.Fatal("NamespaceTarget accepted a module it cannot trace in full")
			}
		})
	}
	p, b := namespaceBinding(t, `export function read() { return 1; }
export type T = string;
export class R { go() { return 1; } static make() { return 2; } }`)
	exports, ok := p.NamespaceTarget(b)
	if !ok || len(exports) != 2 {
		t.Fatalf("NamespaceTarget = %d exports, %v; want 2, true", len(exports), ok)
	}
}

func namespaceBinding(t *testing.T, src string) (*Project, *Binding) {
	t.Helper()
	dir := t.TempDir()
	write := func(name, text string) {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("m.ts", src)
	write("other.ts", `export const x = 1;`)
	write("a.ts", `import * as m from "./m";
export const v = [m];`)
	p := NewProject()
	p.Root = dir
	f := p.Load(filepath.Join(dir, "a.ts"))
	b := f.scope.lookup("m")
	if b == nil {
		t.Fatal("no binding for m")
	}
	return p, b
}

func TestEnvReadThroughANamespaceQualifiedType(t *testing.T) {
	files := map[string]string{
		"dep.ts": `export class Dep { v = process.env.DEP_VAR; }`,
		"a.ts": `import * as d from "./dep";
function Inject() { return (_t: unknown, _k: unknown) => {}; }
class Ctl { @Inject() dep!: d.Dep; }
export function f() { return new Ctl(); }`,
	}
	use := scanOf(t, files, "a.ts", "f")
	if _, ok := use.Variables["DEP_VAR"]; !ok {
		t.Errorf("variables %v, want DEP_VAR read through d.Dep", use.Variables)
	}
}

func TestEnvReadThroughAnInterfaceImplementation(t *testing.T) {
	files := map[string]string{
		"impl.ts": `export interface Reader { read(): unknown }
export class Repo implements Reader { read() { return process.env.REPO_VAR; } }`,
		"a.ts": `import { Repo, type Reader } from "./impl";
function use(r: Reader) { return r.read(); }
export function f() { return use(new Repo()); }`,
	}
	use := scanOf(t, files, "a.ts", "f")
	if _, ok := use.Variables["REPO_VAR"]; !ok {
		t.Errorf("variables %v, want REPO_VAR read through Reader.read", use.Variables)
	}
}
