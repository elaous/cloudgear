package generate

import (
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
				{From: fn, To: "secret:/crosslang/loops/SYNC_TOKEN", Lines: []string{"get ×1"}},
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
	if got := edgesFrom(g, "function:getFoo"); !reflect.DeepEqual(got, []graph.Edge{{From: "function:getFoo", To: "blob:myblob", Lines: []string{"getJson ×1"}}}) {
		t.Errorf("getFoo edges %+v", got)
	}
}

func TestGraphPathSitsBesideTheConfig(t *testing.T) {
	if got := GraphPath("/repo/cloudgear.prototxt"); got != "/repo/cloudgear.graph.svg" {
		t.Errorf("got %s", got)
	}
}
