package generate

import (
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/elaous/cloudgear/cli/internal/analyze"
	"github.com/elaous/cloudgear/cli/internal/analyze/tsfront"
)

func loopCallsModel(t *testing.T, language string) *analyze.Model {
	t.Helper()
	repo, err := filepath.Abs("../../..")
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(repo, "tests/fixtures/crosslang/loop-calls")
	root := t.TempDir()
	copyTree(t, dir, root)
	var fe analyze.Frontend
	entry := filepath.Join(root, "setup."+language)
	switch language {
	case "go":
		fe = analyze.NewGo(root)
	case "py":
		fe = analyze.NewPython(root)
	default:
		p := tsfront.NewProject()
		p.Root = repo
		fe, entry, root = analyze.NewTypeScript(p), filepath.Join(dir, "setup.ts"), repo
	}
	model, err := fe.Analyze(analyze.Input{Root: root, Entry: entry})
	if err != nil {
		t.Fatal(err)
	}
	return model
}

func stripSites(calls []analyze.StoreCall) []analyze.StoreCall {
	out := make([]analyze.StoreCall, len(calls))
	for i, c := range calls {
		if len(c.LoopSites) > 0 {
			c.LoopSites = make([]string, len(c.LoopSites))
		} else {
			c.LoopSites = nil
		}
		out[i] = c
	}
	return out
}

func TestEveryFrontEndCountsStoreCallsAndFlagsLoops(t *testing.T) {
	want := []analyze.StoreCall{
		{Kind: "blob", Resource: "crosslang-loops", Operation: "getText", Count: 1, InLoop: 1, LoopSites: make([]string, 1)},
		{Kind: "blob", Resource: "crosslang-loops", Operation: "list", Count: 1},
		{Kind: "blob", Resource: "crosslang-loops", Operation: "put", Count: 2, InLoop: 1, LoopSites: make([]string, 1)},
		{Kind: "secret", Resource: "/crosslang/loops/RETRY_TOKEN", Operation: "get", Count: 1, InLoop: 1, LoopSites: make([]string, 1)},
		{Kind: "secret", Resource: "/crosslang/loops/SYNC_TOKEN", Operation: "get", Count: 1},
	}
	for _, language := range []string{"ts", "go", "py"} {
		t.Run(language, func(t *testing.T) {
			model := loopCallsModel(t, language)
			if len(model.Functions) != 1 {
				t.Fatalf("%d functions", len(model.Functions))
			}
			got := model.Functions[0].Calls
			if !reflect.DeepEqual(stripSites(got), want) {
				t.Fatalf("got %+v\nwant %+v", got, want)
			}
			for _, c := range got {
				for _, at := range c.LoopSites {
					if !strings.Contains(at, "setup."+language) {
						t.Errorf("loop site %q is not in the setup file", at)
					}
				}
			}
		})
	}
}

func TestLoopNoticesNameEachCallInALoop(t *testing.T) {
	fn := &analyze.Function{Name: "app", Calls: []analyze.StoreCall{
		{Kind: "table", Resource: "orders", Operation: "get", Count: 2, InLoop: 1, LoopSites: []string{"a.ts:4:9"}},
		{Kind: "blob", Resource: "files", Operation: "list", Count: 1},
	}}
	got := loopNotices(fn)
	want := []string{`a.ts:4:9: "app": Table "orders" get runs inside a loop`}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("%q", got)
	}
}

func TestTypeScriptLoopDetection(t *testing.T) {
	repo, err := filepath.Abs("../../..")
	if err != nil {
		t.Fatal(err)
	}
	const header = `import { FunctionRouter } from "@cloudgear/functions";
import { BlobStore } from "@cloudgear/blob";
import { Table } from "@cloudgear/table";

const data = new BlobStore("aws", "s3://shop-data");
const orders = new Table("aws", "orders", { partitionKey: "id" });
`
	const footer = `
new FunctionRouter("aws").url("GET", "/x", handler);
`
	cases := map[string]struct {
		body string
		want []string
	}{
		"for-of body and iterable": {`export async function handler() {
  for (const k of await data.list("")) { await data.delete(k); }
}`, []string{"blob shop-data delete 1/1", "blob shop-data list 1/0"}},
		"while condition": {`export async function handler() {
  while (await data.exists("a")) {}
}`, []string{"blob shop-data exists 1/1"}},
		"forEach callback": {`export async function handler() {
  ["a"].forEach(async (k) => { await data.getText(k); });
}`, []string{"blob shop-data getText 1/1"}},
		"map with a named callback": {`async function load(k: string) { return data.getJson(k); }
export async function handler() {
  await Promise.all(["a"].map(load));
  await load("b");
}`, []string{"blob shop-data getJson 1/1"}},
		"table calls": {`export async function handler() {
  await orders.get({ id: "1" });
  for (let i = 0; i < 2; i++) { await orders.put({ id: String(i) }); }
}`, []string{"table orders get 1/0", "table orders put 1/1"}},
		"closure declaration called in a loop": {`export async function handler() {
  async function f() { await data.get("k"); }
  for (let i = 0; i < 3; i++) { await f(); }
}`, []string{"blob shop-data get 1/1"}},
		"arrow constant called in a loop": {`export async function handler() {
  const f = async () => data.get("k");
  while (true) { await f(); }
}`, []string{"blob shop-data get 1/1"}},
		"closure called once": {`export async function handler() {
  async function f() { await data.get("k"); }
  await f();
}`, []string{"blob shop-data get 1/0"}},
		"module initializer read in a loop": {`const cfg = await data.getJson("cfg");
export async function handler() {
  for (let i = 0; i < 2; i++) { void cfg; }
}`, []string{"blob shop-data getJson 1/0"}},
		"module promise awaited in a loop": {`async function init() { return data.getJson("cfg"); }
const cfgP = init();
export async function handler() {
  for (let i = 0; i < 2; i++) { await cfgP; }
}`, []string{"blob shop-data getJson 1/0"}},
		"recursion": {`async function walk(n: number): Promise<void> {
  await data.get("k");
  if (n > 0) await walk(n - 1);
}
export async function handler() { await walk(3); }`, []string{"blob shop-data get 1/1"}},
		"helper called inside and outside a loop": {`async function fetchOne(k: string) { return data.get(k); }
export async function handler() {
  await fetchOne("a");
  for (const k of ["b"]) { await fetchOne(k); }
}`, []string{"blob shop-data get 1/1"}},
		"alias of a store": {`export async function handler() {
  const d = data;
  for (let i = 0; i < 2; i++) { await d.put("k", "v"); }
}`, []string{"blob shop-data put 1/1"}},
		"Array.from and sort callbacks": {`export async function handler() {
  Array.from(["a"], (k) => data.exists(k));
  ["a"].sort((x, y) => { data.delete(x); return 0; });
}`, []string{"blob shop-data delete 1/1", "blob shop-data exists 1/1"}},
		"method value is not a call": {`export async function handler() {
  const read = data.get;
  void read;
}`, nil},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			dir, err := os.MkdirTemp(filepath.Join(repo, "cli/internal/generate/testdata"), "tmp-calls-")
			if err != nil {
				t.Fatal(err)
			}
			defer os.RemoveAll(dir)
			entry := filepath.Join(dir, "app.ts")
			if err := os.WriteFile(entry, []byte(header+c.body+footer), 0o644); err != nil {
				t.Fatal(err)
			}
			p := tsfront.NewProject()
			p.Root = repo
			model, err := analyze.NewTypeScript(p).Analyze(analyze.Input{Root: repo, Entry: entry})
			if err != nil {
				t.Fatal(err)
			}
			var got []string
			for _, call := range model.Functions[0].Calls {
				got = append(got, fmt.Sprintf("%s %s %s %d/%d", call.Kind, call.Resource, call.Operation, call.Count, call.InLoop))
			}
			if !reflect.DeepEqual(got, c.want) {
				t.Fatalf("got %q, want %q", got, c.want)
			}
		})
	}
}

func TestPassingAStoreToAFunctionIsNoticed(t *testing.T) {
	repo, err := filepath.Abs("../../..")
	if err != nil {
		t.Fatal(err)
	}
	dir, err := os.MkdirTemp(filepath.Join(repo, "cli/internal/generate/testdata"), "tmp-calls-")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(dir)
	entry := filepath.Join(dir, "app.ts")
	source := `import { FunctionRouter } from "@cloudgear/functions";
import { BlobStore } from "@cloudgear/blob";

const data = new BlobStore("aws", "s3://shop-data");
async function save(store: BlobStore) { await store.put("k", "v"); }
export async function handler() { await save(data); }
new FunctionRouter("aws").url("GET", "/x", handler);
`
	if err := os.WriteFile(entry, []byte(source), 0o644); err != nil {
		t.Fatal(err)
	}
	p := tsfront.NewProject()
	p.Root = repo
	model, err := analyze.NewTypeScript(p).Analyze(analyze.Input{Root: repo, Entry: entry})
	if err != nil {
		t.Fatal(err)
	}
	if len(model.Notices) != 1 || !strings.Contains(model.Notices[0], "calls made through it are not counted") {
		t.Fatalf("%q", model.Notices)
	}
}
