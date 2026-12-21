package tsfront

import "testing"

func TestEnvReadThroughInjectedMembers(t *testing.T) {
	files := map[string]string{
		"ops.ts": `type Fn = (...args: never[]) => unknown;
type Deps<P extends Fn> = { put: P; record: (op: string) => unknown };
function wrap<P extends Fn>(deps: Deps<P>) {
  const put = deps.put;
  const record = deps.record;
  return { put: (...args: Parameters<P>): ReturnType<P> => { record("put"); return Reflect.apply(put, null, args) as ReturnType<P>; } };
}
export { wrap };`,
		"store.ts": `interface QuerySql { query(text: string): Promise<unknown[]>; }
export type { QuerySql };`,
		"quote.ts": `import type { QuerySql } from "./store";
interface Deps { sql: QuerySql | null; quote: () => Promise<number> }
export async function handle({ sql, quote }: Deps) {
  const rows = sql ? await sql.query("select 1") : [];
  return [rows, await quote()];
}`,
		"a.ts": `import { wrap } from "./ops";
import { handle } from "./quote";
async function rawPut(k: string) { return process.env.PUT_BUCKET + k; }
function record(op: string) { return process.env.RECORD_TABLE + op; }
const { put } = wrap({ put: rawPut, record });
const db = { query: async (q: string) => [process.env.DB_URL, q] };
export async function f() { await put("k"); return handle({ sql: db, quote: async () => 1 }); }`,
	}
	use := scanOf(t, files, "a.ts", "f")
	for _, name := range []string{"PUT_BUCKET", "RECORD_TABLE", "DB_URL"} {
		if _, ok := use.Variables[name]; !ok {
			t.Errorf("variables %v, want %s", use.Variables, name)
		}
	}
	if len(use.Unresolved) != 0 {
		t.Errorf("unresolved %v, want none", use.Unresolved)
	}
}

func TestEnvReadThroughGenericTypes(t *testing.T) {
	files := map[string]string{
		"repo.ts": `export interface Repo<T> { load(id: string): T }
export class Users implements Repo<string> { load(id: string) { return process.env.USERS_TABLE + id; } }`,
		"a.ts": `import type { Repo } from "./repo";
export function f(repo: Repo<string>) { return repo.load("1"); }`,
	}
	use := scanOf(t, files, "a.ts", "f")
	if _, ok := use.Variables["USERS_TABLE"]; !ok {
		t.Errorf("variables %v, want USERS_TABLE from the implementation of a generic interface", use.Variables)
	}
}

func TestGenericTypesThatDependOnTheirArgumentsStayUnread(t *testing.T) {
	cases := map[string]string{
		"conditional":  `type Deps<T> = T extends string ? { run: () => void } : { go: () => void };`,
		"intersection": `type Deps<T> = T & { other: () => void };`,
		"mapped":       `type Deps<T> = { [K in keyof T]: T[K] };`,
	}
	for name, decl := range cases {
		t.Run(name, func(t *testing.T) {
			files := map[string]string{
				"a.ts": decl + `
const impl = { run: () => process.env.RUN_VAR };
export function f(deps: Deps<{ run: () => void }>) { return deps.run(); }
export const keep = impl;`,
			}
			use := scanOf(t, files, "a.ts", "f")
			if len(use.Unresolved) == 0 {
				t.Errorf("no unresolved member, want deps.run marked as not followed")
			}
		})
	}
}
