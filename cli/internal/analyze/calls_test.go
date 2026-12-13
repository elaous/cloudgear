package analyze

import (
	"fmt"
	"reflect"
	"testing"

	"github.com/elaous/cloudgear/cli/internal/analyze/callgraph"
)

func summarize(calls []StoreCall) []string {
	var out []string
	for _, c := range calls {
		out = append(out, fmt.Sprintf("%s %s %s %d/%d", c.Kind, c.Resource, c.Operation, c.Count, c.InLoop))
	}
	return out
}

func TestGraphPropagatesLoopsThroughCalls(t *testing.T) {
	var g callgraph.Graph
	g.Site("leaf", callgraph.Site{Kind: "blob", Resource: "b", Operation: "get", At: "a:1"}, false)
	g.Site("outer", callgraph.Site{Kind: "blob", Resource: "b", Operation: "get", At: "a:2"}, false)
	g.Site("loose", callgraph.Site{Kind: "blob", Resource: "b", Operation: "get", At: "a:3"}, false)
	g.Edge("root", "outer", false)
	g.Edge("outer", "mid", false)
	g.Edge("mid", "leaf", true)
	g.Edge("root", "loose", false)
	calls := g.Calls()
	if len(calls) != 1 || calls[0].Count != 3 || calls[0].InLoop != 1 || !reflect.DeepEqual(calls[0].LoopSites, []string{"a:1"}) {
		t.Fatalf("%+v", calls)
	}
}

func TestGraphCountsASiteOnceAndKeepsItsLoop(t *testing.T) {
	var g callgraph.Graph
	site := callgraph.Site{Kind: "table", Resource: "t", Operation: "put", At: "a:1"}
	g.Site("f", site, false)
	g.Site("f", site, true)
	calls := g.Calls()
	if calls[0].Count != 1 || calls[0].InLoop != 1 {
		t.Fatalf("%+v", calls)
	}
}

const goCallsHeader = `package main

import (
	"context"

	"github.com/elaous/cloudgear/go/blob"
	"github.com/elaous/cloudgear/go/functions"
)

var rt, _ = functions.New("aws", functions.WithArtifact("app.zip"))

var data, _ = blob.New("aws", "s3://shop-data")

func init() { _ = rt.URL("GET", "/x", handler) }

`

func TestGoLoopDetection(t *testing.T) {
	cases := map[string]struct {
		body string
		want []string
	}{
		"range body": {`func handler(ctx context.Context, req *functions.Request) (any, error) {
	for _, k := range []string{"a"} {
		data.Delete(ctx, k)
	}
	return nil, nil
}`, []string{"blob shop-data delete 1/1"}},
		"range expression runs once": {`func handler(ctx context.Context, req *functions.Request) (any, error) {
	keys, _ := data.List(ctx, "")
	for range keys {
	}
	return nil, nil
}`, []string{"blob shop-data list 1/0"}},
		"for initializer runs once and condition repeats": {`func handler(ctx context.Context, req *functions.Request) (any, error) {
	for ok, _ := data.Exists(ctx, "a"); ok; ok, _ = data.Exists(ctx, "b") {
	}
	return nil, nil
}`, []string{"blob shop-data exists 2/1"}},
		"callee reached through a loop": {`func handler(ctx context.Context, req *functions.Request) (any, error) {
	for i := 0; i < 2; i++ {
		fetch(ctx)
	}
	fetch(ctx)
	return nil, nil
}

func fetch(ctx context.Context) { data.Get(ctx, "k") }`, []string{"blob shop-data get 1/1"}},
		"func literal inside a loop": {`func handler(ctx context.Context, req *functions.Request) (any, error) {
	for i := 0; i < 2; i++ {
		func() { data.PutText(ctx, "k", "v", "text/plain") }()
	}
	return nil, nil
}`, []string{"blob shop-data put 1/1"}},
		"closure called in a loop": {`func handler(ctx context.Context, req *functions.Request) (any, error) {
	f := func() { data.Get(ctx, "k") }
	for i := 0; i < 3; i++ {
		f()
	}
	return nil, nil
}`, []string{"blob shop-data get 1/1"}},
		"closure called once": {`func handler(ctx context.Context, req *functions.Request) (any, error) {
	f := func() { data.Get(ctx, "k") }
	f()
	return nil, nil
}`, []string{"blob shop-data get 1/0"}},
		"closure declared with var": {`func handler(ctx context.Context, req *functions.Request) (any, error) {
	var f = func() { data.Get(ctx, "k") }
	for range 3 {
		f()
	}
	return nil, nil
}`, []string{"blob shop-data get 1/1"}},
		"recursion": {`func handler(ctx context.Context, req *functions.Request) (any, error) {
	walk(ctx, 3)
	return nil, nil
}

func walk(ctx context.Context, n int) {
	data.Get(ctx, "k")
	if n > 0 {
		walk(ctx, n-1)
	}
}`, []string{"blob shop-data get 1/1"}},
		"backward goto": {`func handler(ctx context.Context, req *functions.Request) (any, error) {
	data.List(ctx, "")
	i := 0
again:
	data.Get(ctx, "k")
	i++
	if i < 3 {
		goto again
	}
	return nil, nil
}`, []string{"blob shop-data get 1/1", "blob shop-data list 1/0"}},
		"helper called inside and outside a loop": {`func handler(ctx context.Context, req *functions.Request) (any, error) {
	fetch(ctx)
	for i := 0; i < 2; i++ {
		fetch(ctx)
	}
	return nil, nil
}

func fetch(ctx context.Context) { data.Get(ctx, "k") }`, []string{"blob shop-data get 1/1"}},
		"package-level literal called in a loop": {`var load = func(ctx context.Context) { data.Get(ctx, "k") }

func handler(ctx context.Context, req *functions.Request) (any, error) {
	for i := 0; i < 2; i++ {
		load(ctx)
	}
	return nil, nil
}`, []string{"blob shop-data get 1/1"}},
		"variable assigned two literals": {`var load func(ctx context.Context)

func init() {
	load = func(ctx context.Context) { data.Get(ctx, "a") }
	load = func(ctx context.Context) { data.Put(ctx, "b", nil, "") }
}

func handler(ctx context.Context, req *functions.Request) (any, error) {
	for i := 0; i < 2; i++ {
		load(ctx)
	}
	return nil, nil
}`, []string{"blob shop-data get 1/1", "blob shop-data put 1/1"}},
		"method value is not a call": {`func handler(ctx context.Context, req *functions.Request) (any, error) {
	get := data.Get
	_ = get
	return nil, nil
}`, nil},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			root := goProject(t, map[string]string{"setup.go": goCallsHeader + c.body}, true)
			model, err := analyzeGo(root, Input{})
			if err != nil {
				t.Fatal(err)
			}
			got := summarize(model.Functions[0].Calls)
			if !reflect.DeepEqual(got, c.want) {
				t.Fatalf("got %q, want %q", got, c.want)
			}
		})
	}
}

const pyCallsHeader = `from cloudgear import BlobStore, functions

router = functions.Router("aws", artifact="app.zip")

data = BlobStore("aws", "s3://shop-data")


`

func TestPythonLoopDetection(t *testing.T) {
	cases := map[string]struct {
		body string
		want []string
	}{
		"for body": {`@router.url("GET", "/x", name="x")
def handler(event, context):
    for k in ["a"]:
        data.delete(k)
`, []string{"blob shop-data delete 1/1"}},
		"for iterable runs once": {`@router.url("GET", "/x", name="x")
def handler(event, context):
    for k in data.list(""):
        pass
`, []string{"blob shop-data list 1/0"}},
		"while condition repeats": {`@router.url("GET", "/x", name="x")
def handler(event, context):
    while data.exists("a"):
        pass
`, []string{"blob shop-data exists 1/1"}},
		"comprehension element and first iterable": {`@router.url("GET", "/x", name="x")
def handler(event, context):
    return [data.get(k) for k in data.list("")]
`, []string{"blob shop-data get 1/1", "blob shop-data list 1/0"}},
		"map with a lambda": {`@router.url("GET", "/x", name="x")
def handler(event, context):
    return list(map(lambda k: data.get_json(k), ["a"]))
`, []string{"blob shop-data getJson 1/1"}},
		"map with a named function": {`@router.url("GET", "/x", name="x")
def handler(event, context):
    list(map(fetch, ["a"]))
    fetch("b")


def fetch(k):
    return data.get(k)
`, []string{"blob shop-data get 1/1"}},
		"nested def called in a loop": {`@router.url("GET", "/x", name="x")
def handler(event, context):
    def f():
        data.get("k")

    for _ in range(3):
        f()
`, []string{"blob shop-data get 1/1"}},
		"nested def called once": {`@router.url("GET", "/x", name="x")
def handler(event, context):
    def f():
        data.get("k")

    f()
`, []string{"blob shop-data get 1/0"}},
		"recursion": {`@router.url("GET", "/x", name="x")
def handler(event, context):
    walk(3)


def walk(n):
    data.get("k")
    if n > 0:
        walk(n - 1)
`, []string{"blob shop-data get 1/1"}},
		"sorted key lambda": {`@router.url("GET", "/x", name="x")
def handler(event, context):
    return sorted(["a"], key=lambda k: data.exists(k))
`, []string{"blob shop-data exists 1/1"}},
		"helper called inside and outside a loop": {`@router.url("GET", "/x", name="x")
def handler(event, context):
    fetch("a")
    for _ in range(2):
        fetch("b")


def fetch(k):
    return data.get(k)
`, []string{"blob shop-data get 1/1"}},
		"nested def does not inherit the loop": {`@router.url("GET", "/x", name="x")
def handler(event, context):
    data.put("a", "b")
    for _ in range(1):
        def later():
            data.put("c", "d")
`, []string{"blob shop-data put 2/0"}},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			root := pyProject(t, map[string]string{"setup.py": pyCallsHeader + c.body}, "setup.py")
			model, err := analyzePython(root, Input{})
			if err != nil {
				t.Fatal(err)
			}
			got := summarize(model.Functions[0].Calls)
			if !reflect.DeepEqual(got, c.want) {
				t.Fatalf("got %q, want %q", got, c.want)
			}
		})
	}
}

func TestGraphOrdersLoopSitesNumerically(t *testing.T) {
	var g callgraph.Graph
	for _, at := range []string{"b.go:10:1", "a.go:9:3", "a.go:10:1", "a.go:9:12", "b.go:2:5"} {
		g.Site("f", callgraph.Site{Kind: "blob", Resource: "b", Operation: "get", At: at}, true)
	}
	want := []string{"a.go:9:3", "a.go:9:12", "a.go:10:1", "b.go:2:5", "b.go:10:1"}
	if got := g.Calls()[0].LoopSites; !reflect.DeepEqual(got, want) {
		t.Fatalf("%q", got)
	}
}

func TestGraphFlagsCallCycles(t *testing.T) {
	var g callgraph.Graph
	g.Site("a", callgraph.Site{Kind: "blob", Resource: "b", Operation: "get", At: "x:1"}, false)
	g.Site("c", callgraph.Site{Kind: "blob", Resource: "b", Operation: "put", At: "x:2"}, false)
	g.Site("d", callgraph.Site{Kind: "blob", Resource: "b", Operation: "list", At: "x:3"}, false)
	g.Edge("a", "a", false)
	g.Edge("b", "c", false)
	g.Edge("c", "b", false)
	g.Edge("d", "a", false)
	got := map[string]int{}
	for _, c := range g.Calls() {
		got[c.Operation] = c.InLoop
	}
	if got["get"] != 1 || got["put"] != 1 || got["list"] != 0 {
		t.Fatalf("%v", got)
	}
}
