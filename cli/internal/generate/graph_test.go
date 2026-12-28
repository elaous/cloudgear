package generate

import (
	"fmt"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/elaous/cloudgear/cli/internal/analyze"
	"github.com/elaous/cloudgear/cli/internal/analyze/tsfront"
	"github.com/elaous/cloudgear/cli/internal/graph"
)

func edgesFrom(g graph.Graph, from string) []graph.Edge {
	var out []graph.Edge
	for _, e := range g.Edges {
		if e.From == from {
			out = append(out, e)
		}
	}
	return out
}

func TestEveryFrontEndDrawsTheSameCallEdges(t *testing.T) {
	for _, language := range []string{"ts", "go", "py"} {
		t.Run(language, func(t *testing.T) {
			model := loopCallsModel(t, language)
			g := resourceGraph(model, "loops")
			fn := "function:" + model.Functions[0].Name
			if got := edgesFrom(g, "route:POST /sync"); !reflect.DeepEqual(got, []graph.Edge{{From: "route:POST /sync", To: fn}}) {
				t.Errorf("route edges %+v", got)
			}
			want := []graph.Edge{
				{From: fn, To: "blob:crosslang-loops", Lines: []string{"getText ×1, 1 in loop", "list ×1", "put ×2, 1 in loop"}, Style: graph.Looped},
				{From: fn, To: "secret:/crosslang/loops/RETRY_TOKEN", Lines: []string{"get ×1, 1 in loop"}, Style: graph.Looped},
				{From: fn, To: "secret:/crosslang/loops/SYNC_TOKEN", Lines: []string{"get ×1"}, Style: graph.Counted},
			}
			if got := edgesFrom(g, fn); !reflect.DeepEqual(got, want) {
				t.Errorf("got %+v\nwant %+v", got, want)
			}
		})
	}
}

func TestGraphShowsUncountedUseAndTheEdge(t *testing.T) {
	model := &analyze.Model{
		Resources: []*analyze.Resource{{Name: "site", Provider: "aws"}, {Name: "data", Provider: "aws"}},
		Buses:     []*analyze.Bus{{Name: "orders"}},
		Caches:    []*analyze.Cache{{Name: "sessions", Engine: "valkey", Size: "small"}},
		Mailers:   []*analyze.Mailer{{Provider: "aws", Domain: "mail.example.com"}},
		CDNs:      []*analyze.CDN{{Provider: "aws", Domain: "cdn.example.com", Bucket: "site", Path: "public"}},
		API:       &analyze.API{Provider: "aws", Domain: "api.example.com"},
		Functions: []*analyze.Function{
			{
				Name:      "save",
				Routes:    []analyze.Route{{Method: "POST", Path: "/save"}},
				Uses:      []analyze.Use{{Resource: "data", Path: "logs/", Accesses: []string{"write", "read"}}},
				Publishes: []string{"orders"},
				Caches:    []string{"sessions"},
				Mails:     []string{"mail.example.com"},
			},
			{
				Name:      "nightly",
				Schedules: []analyze.Schedule{{Cron: "0 3 * * ? *", Query: []analyze.Option{{Key: "full", Value: "1"}}}},
				Events:    []analyze.EventTrigger{{Bus: "orders", Type: "order.created"}},
			},
		},
	}
	g := resourceGraph(model, "app")

	if got := edgesFrom(g, "function:save"); !reflect.DeepEqual(got, []graph.Edge{
		{From: "function:save", To: "blob:data", Lines: []string{"logs/ read, write"}, Style: graph.Uncounted},
		{From: "function:save", To: "bus:orders", Lines: []string{"publish"}, Style: graph.Uncounted},
		{From: "function:save", To: "cache:sessions", Style: graph.Uncounted},
		{From: "function:save", To: "mailer:mail.example.com", Lines: []string{"send"}, Style: graph.Uncounted},
	}) {
		t.Errorf("save edges %+v", got)
	}
	if got := edgesFrom(g, "schedule:nightly 0 3 * * ? *?full=1"); len(got) != 1 || got[0].To != "function:nightly" {
		t.Errorf("schedule edges %+v", got)
	}
	if got := edgesFrom(g, "event:orders order.created "); len(got) != 1 || got[0].To != "function:nightly" {
		t.Errorf("event edges %+v", got)
	}
	if got := edgesFrom(g, "cdn:cdn.example.com"); !reflect.DeepEqual(got, []graph.Edge{{From: "cdn:cdn.example.com", To: "blob:site", Lines: []string{"public"}}}) {
		t.Errorf("cdn edges %+v", got)
	}
	if got := edgesFrom(g, "api:api.example.com"); !reflect.DeepEqual(got, []graph.Edge{{From: "api:api.example.com", To: "route:POST /save"}}) {
		t.Errorf("api edges %+v", got)
	}
	kinds := map[string]graph.Kind{}
	for _, n := range g.Nodes {
		kinds[n.ID] = n.Kind
	}
	for id, kind := range map[string]graph.Kind{"blob:site": graph.Blob, "cache:sessions": graph.Cache, "mailer:mail.example.com": graph.Mailer, "bus:orders": graph.Bus} {
		if kinds[id] != kind {
			t.Errorf("node %s is %q, want %q", id, kinds[id], kind)
		}
	}
}

func TestTypeScriptCountsAnAwaitedGenericStoreCall(t *testing.T) {
	repo, err := filepath.Abs("../../..")
	if err != nil {
		t.Fatal(err)
	}
	p := tsfront.NewProject()
	p.Root = repo
	model, err := analyze.NewTypeScript(p).Analyze(analyze.Input{Root: repo, Entry: filepath.Join(repo, "examples/router-app/main.ts")})
	if err != nil {
		t.Fatal(err)
	}
	g := resourceGraph(model, "router-app")
	if got := edgesFrom(g, "function:getFoo"); !reflect.DeepEqual(got, []graph.Edge{{From: "function:getFoo", To: "blob:myblob", Lines: []string{"getJson ×1"}, Style: graph.Counted}}) {
		t.Errorf("getFoo edges %+v", got)
	}
}

func TestGraphShowsEveryUncountedPathOfAStore(t *testing.T) {
	fn := &analyze.Function{Name: "f", Uses: []analyze.Use{
		{Resource: "data", Path: "a/", Accesses: []string{"read"}},
		{Resource: "data", Path: "b/", Accesses: []string{"write"}},
		{Resource: "data", Path: "", Accesses: nil},
	}}
	g := resourceGraph(&analyze.Model{Functions: []*analyze.Function{fn}}, "app")
	if got := edgesFrom(g, "function:f"); !reflect.DeepEqual(got, []graph.Edge{{From: "function:f", To: "blob:data", Lines: []string{"a/ read", "b/ write"}, Style: graph.Uncounted}}) {
		t.Errorf("got %+v", got)
	}
}

func TestGraphMarksAStoreThatIsCalledAndPassedAsAValue(t *testing.T) {
	repo, err := filepath.Abs("../../..")
	if err != nil {
		t.Fatal(err)
	}
	p := tsfront.NewProject()
	p.Root = repo
	model, err := analyze.NewTypeScript(p).Analyze(analyze.Input{Root: repo, Entry: filepath.Join(repo, "tests/fixtures/graph/awaited-generic.ts")})
	if err != nil {
		t.Fatal(err)
	}
	if sites := model.Functions[0].Calls[0].LoopSites; !reflect.DeepEqual(sites, []string{"tests/fixtures/graph/awaited-generic.ts:10:11"}) {
		t.Errorf("loop sites %v, want the receiver's position", sites)
	}
	want := []graph.Edge{{
		From:  "function:sync",
		To:    "blob:graph-awaited",
		Lines: []string{"getJson ×1, 1 in loop", "put ×1", "not counted: logs/ delete, list, read, write"},
		Style: graph.Looped,
	}}
	if got := edgesFrom(resourceGraph(model, "app"), "function:sync"); !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v\nwant %+v", got, want)
	}
}

func TestGraphShowsSecretsBoundThroughEnv(t *testing.T) {
	fn := &analyze.Function{Name: "charge", Secrets: []analyze.SecretBinding{
		{Path: "/app", Name: "STRIPE_KEY", Env: "STRIPE_KEY"},
		{Path: "/app/shared", All: true},
		{Path: "/app", Name: "READ"},
	}, Calls: []analyze.StoreCall{{Kind: "secret", Resource: "/app/READ", Operation: "get", Count: 1}}}
	got := edgesFrom(resourceGraph(&analyze.Model{Functions: []*analyze.Function{fn}}, "app"), "function:charge")
	want := []graph.Edge{
		{From: "function:charge", To: "secret:/app/READ", Lines: []string{"get ×1"}, Style: graph.Counted},
		{From: "function:charge", To: "secret:/app/STRIPE_KEY", Lines: []string{"env STRIPE_KEY"}, Style: graph.Uncounted},
		{From: "function:charge", To: "secret:/app/shared/*", Style: graph.Uncounted},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v\nwant %+v", got, want)
	}
}

func TestGraphPathSitsBesideTheConfig(t *testing.T) {
	if got := GraphPath("/repo/cloudgear.prototxt"); got != "/repo/cloudgear.graph.svg" {
		t.Errorf("got %s", got)
	}
}

func TestEveryFrontEndWritesTheSameCallCounts(t *testing.T) {
	for _, language := range []string{"ts", "go", "py"} {
		t.Run(language, func(t *testing.T) {
			data := graphData(loopCallsModel(t, language))
			if len(data.Functions) != 1 || len(data.Functions[0].Uncounted) != 0 {
				t.Fatalf("got %+v", data)
			}
			var got []string
			for _, c := range data.Functions[0].Calls {
				got = append(got, fmt.Sprintf("%s %s %s %d %d %d", c.Kind, c.Resource, c.Operation, c.Count, c.InLoop, len(c.LoopSites)))
			}
			want := []string{
				"blob crosslang-loops getText 1 1 1",
				"blob crosslang-loops list 1 0 0",
				"blob crosslang-loops put 2 1 1",
				"secret /crosslang/loops/RETRY_TOKEN get 1 1 1",
				"secret /crosslang/loops/SYNC_TOKEN get 1 0 0",
			}
			if !reflect.DeepEqual(got, want) {
				t.Errorf("got %q\nwant %q", got, want)
			}
		})
	}
}

func TestGraphDataNamesWhatNoCountCovers(t *testing.T) {
	zip := &analyze.Foreign{Zip: "hook.zip"}
	data := graphData(&analyze.Model{Functions: []*analyze.Function{
		{
			Name:      "save",
			Uses:      []analyze.Use{{Resource: "data", Path: "logs/", Accesses: []string{"write"}}},
			Publishes: []string{"orders"},
			Caches:    []string{"sessions"},
			Mails:     []string{"mail.example.com"},
			Tables:    []string{"orders"},
			Secrets: []analyze.SecretBinding{
				{Path: "/app", Name: "STRIPE_KEY", Env: "STRIPE_KEY"},
				{Path: "/app/shared", All: true},
				{Path: "/app", Name: "PASSED"},
			},
		},
		{Name: "hook", File: "hook.zip", Foreign: zip},
		{Name: "app", File: "main.go", Foreign: zip},
	}})
	want := [][]string{
		{"blob data", "bus orders", "mailer mail.example.com", "secret /app/PASSED", "table orders"},
		{"every call of the prebuilt zip"},
		nil,
	}
	for i, f := range data.Functions {
		if len(f.Uncounted)+len(want[i]) > 0 && !reflect.DeepEqual(f.Uncounted, want[i]) {
			t.Errorf("%s: got %q want %q", f.Name, f.Uncounted, want[i])
		}
	}
	if got := GraphDataPath("/repo/cloudgear.prototxt"); got != "/repo/cloudgear.graph.json" {
		t.Errorf("got %s", got)
	}
}
