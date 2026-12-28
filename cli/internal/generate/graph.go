package generate

import (
	"fmt"
	"slices"
	"sort"
	"strings"

	"github.com/elaous/cloudgear/cli/internal/analyze"
	"github.com/elaous/cloudgear/cli/internal/graph"
)

// GraphPath is the SVG's path next to the config.
func GraphPath(configPath string) string {
	return strings.TrimSuffix(configPath, ".prototxt") + ".graph.svg"
}

// GraphDataPath is the call counts' path next to the config.
func GraphDataPath(configPath string) string {
	return strings.TrimSuffix(configPath, ".prototxt") + ".graph.json"
}

var callKinds = map[string]graph.Kind{"blob": graph.Blob, "secret": graph.Secret, "table": graph.Table}

func resourceGraph(model *analyze.Model, project string) graph.Graph {
	g := graph.Graph{Title: project + " resource graph"}
	seen := map[string]bool{}
	add := func(kind graph.Kind, name, label, detail string) string {
		name, label, detail = analyze.ShowEnvReferences(name), analyze.ShowEnvReferences(label), analyze.ShowEnvReferences(detail)
		id := string(kind) + ":" + name
		if !seen[id] {
			seen[id] = true
			g.Nodes = append(g.Nodes, graph.Node{ID: id, Kind: kind, Label: label, Detail: detail})
		}
		return id
	}

	for _, fn := range model.Functions {
		id := add(graph.Function, fn.Name, fn.Name, "")
		for _, r := range fn.Routes {
			route := add(graph.Route, r.Method+" "+r.Path, r.Method+" "+r.Path, "")
			g.Edges = append(g.Edges, graph.Edge{From: route, To: id})
		}
		for _, sc := range fn.Schedules {
			query := make([]string, len(sc.Query))
			for i, o := range sc.Query {
				query[i] = o.Key + "=" + o.Value
			}
			detail := strings.Join(query, "&")
			schedule := add(graph.Schedule, fn.Name+" "+sc.Cron+"?"+detail, sc.Cron, detail)
			g.Edges = append(g.Edges, graph.Edge{From: schedule, To: id})
		}
		for _, e := range fn.Events {
			event := add(graph.Event, e.Bus+" "+e.Type+" "+e.Source, e.Type, "bus "+e.Bus)
			g.Edges = append(g.Edges, graph.Edge{From: event, To: id})
		}
	}

	for _, r := range model.Resources {
		add(graph.Blob, r.Name, r.Name, r.Provider)
	}
	for _, t := range model.Tables {
		add(graph.Table, t.Name, t.Name, "")
	}
	for _, b := range model.Buses {
		add(graph.Bus, b.Name, b.Name, "")
	}
	for _, c := range model.Caches {
		add(graph.Cache, c.Name, c.Name, strings.TrimSpace(c.Engine+" "+c.Size))
	}
	for _, m := range model.Mailers {
		add(graph.Mailer, m.Domain, m.Domain, m.Provider)
	}

	for _, fn := range model.Functions {
		edges, _ := usageEdges(fn, add)
		g.Edges = append(g.Edges, edges...)
	}

	for _, c := range model.CDNs {
		id := add(graph.CDN, c.Domain, c.Domain, c.Provider)
		if c.Bucket != "" {
			g.Edges = append(g.Edges, graph.Edge{From: id, To: add(graph.Blob, c.Bucket, c.Bucket, ""), Lines: nonEmpty(c.Path)})
		}
	}
	if api := model.API; api != nil {
		id := add(graph.API, api.Domain, api.Domain, api.Provider)
		for _, fn := range model.Functions {
			for _, r := range fn.Routes {
				g.Edges = append(g.Edges, graph.Edge{From: id, To: string(graph.Route) + ":" + r.Method + " " + r.Path})
			}
		}
	}
	return g
}

func graphData(model *analyze.Model) graph.Data {
	data := graph.Data{Version: graph.DataVersion, Functions: []graph.FunctionData{}}
	ignore := func(kind graph.Kind, name, _, _ string) string { return string(kind) + ":" + name }
	for _, fn := range model.Functions {
		f := graph.FunctionData{Name: fn.Name, Calls: []graph.Call{}}
		for _, c := range fn.Calls {
			f.Calls = append(f.Calls, graph.Call{
				Kind: c.Kind, Resource: analyze.ShowEnvReferences(c.Resource), Operation: c.Operation,
				Count: c.Count, InLoop: c.InLoop, LoopSites: c.LoopSites,
			})
		}
		_, f.Uncounted = usageEdges(fn, ignore)
		// A prebuilt zip handler has no source to read.
		if fn.Foreign != nil && fn.File == fn.Foreign.Zip {
			f.Uncounted = append(f.Uncounted, "every call of the prebuilt zip")
		}
		data.Functions = append(data.Functions, f)
	}
	return data
}

type adder func(kind graph.Kind, name, label, detail string) string

// usageEdges joins a function's calls on one resource into one edge.
// The second result names the per-request accesses that no call count covers.
func usageEdges(fn *analyze.Function, add adder) ([]graph.Edge, []string) {
	type key struct {
		kind graph.Kind
		name string
	}
	var order []key
	edges := map[key]*graph.Edge{}
	edge := func(k key, style graph.Style, line string) {
		e, ok := edges[k]
		if !ok {
			order = append(order, k)
			e = &graph.Edge{From: string(graph.Function) + ":" + fn.Name, To: add(k.kind, k.name, k.name, ""), Style: style}
			edges[k] = e
		}
		e.Style = max(e.Style, style)
		if line != "" {
			e.Lines = append(e.Lines, line)
		}
	}

	var missed []string
	miss := func(k key) {
		missed = append(missed, string(k.kind)+" "+analyze.ShowEnvReferences(k.name))
	}

	counted := map[key]bool{}
	explained := map[string]map[string]bool{}
	for _, c := range fn.Calls {
		kind, ok := callKinds[c.Kind]
		if !ok {
			continue
		}
		k := key{kind, c.Resource}
		counted[k] = true
		if kind == graph.Blob {
			if explained[c.Resource] == nil {
				explained[c.Resource] = map[string]bool{}
			}
			for _, access := range analyze.BlobAccesses(c.Operation) {
				explained[c.Resource][access] = true
			}
		}
		if c.InLoop > 0 {
			edge(k, graph.Looped, fmt.Sprintf("%s ×%d, %d in loop", c.Operation, c.Count, c.InLoop))
		} else {
			edge(k, graph.Counted, fmt.Sprintf("%s ×%d", c.Operation, c.Count))
		}
	}
	for _, u := range fn.Uses {
		unexplained := false
		for _, access := range u.Accesses {
			unexplained = unexplained || !explained[u.Resource][access]
		}
		if !unexplained && counted[key{graph.Blob, u.Resource}] {
			continue
		}
		accesses := append([]string{}, u.Accesses...)
		sort.Strings(accesses)
		line := strings.TrimSpace(u.Path + " " + strings.Join(accesses, ", "))
		if counted[key{graph.Blob, u.Resource}] {
			line = strings.TrimSpace("not counted: " + line)
		}
		miss(key{graph.Blob, u.Resource})
		edge(key{graph.Blob, u.Resource}, graph.Uncounted, line)
	}
	for _, s := range fn.Secrets {
		name, line := s.Path+"/"+s.Name, ""
		if s.All || s.Name == "" {
			name = s.Path + "/*"
		}
		if s.Env != "" {
			line = "env " + s.Env
		}
		if k := (key{graph.Secret, name}); !counted[k] {
			// Env and whole-path bindings load at cold start.
			if s.Env == "" && !s.All {
				miss(k)
			}
			edge(k, graph.Uncounted, line)
		}
	}
	for _, t := range fn.Tables {
		if k := (key{graph.Table, t}); !counted[k] {
			miss(k)
			edge(k, graph.Uncounted, "")
		}
	}
	for _, b := range fn.Publishes {
		miss(key{graph.Bus, b})
		edge(key{graph.Bus, b}, graph.Uncounted, "publish")
	}
	for _, c := range fn.Caches {
		edge(key{graph.Cache, c}, graph.Uncounted, "")
	}
	for _, m := range fn.Mails {
		miss(key{graph.Mailer, m})
		edge(key{graph.Mailer, m}, graph.Uncounted, "send")
	}

	out := make([]graph.Edge, len(order))
	for i, k := range order {
		out[i] = *edges[k]
	}
	slices.Sort(missed)
	return out, slices.Compact(missed)
}

func nonEmpty(s string) []string {
	if s == "" {
		return nil
	}
	return []string{s}
}
