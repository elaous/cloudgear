package appmap

import (
	"fmt"
	"slices"
	"strings"

	"github.com/elaous/cloudgear/cli/internal/graph"
)

var legend = []graph.LegendItem{
	{Class: "counted", Text: "known from code"},
	{Class: "looped", Text: "code, in a loop"},
	{Class: "trigger", Text: "configuration"},
	{Class: "uncounted", Text: "allowed, no call counted"},
	{Class: "named", Text: "a setting names it"},
}

// rank orders the ways a link is known by what a drawing most needs to show.
var rank = map[Via]int{Configuration: 0, Permission: 1, Setting: 2, Code: 3}

var styles = map[Via]graph.Style{Configuration: graph.Trigger, Permission: graph.Uncounted, Setting: graph.Named, Code: graph.Counted}

func label(r Resource) string {
	switch r.Kind {
	case graph.Bus, graph.Table, graph.Cache, graph.Database, graph.Stream, graph.Instance, graph.Registry:
		return physicalName(r)
	}
	return r.Name
}

// drawing is the graph of the resources keep holds and the links between them.
func drawing(m Map, title, arrow string, keep map[string]bool) graph.Graph {
	g := graph.Graph{Title: title, Legend: legend, ArrowID: arrow}
	for _, r := range m.Resources {
		// As in one app's drawing, certificates and zones stay in the data.
		if r.Kind == graph.Certificate || r.Kind == graph.Zone || keep != nil && !keep[r.ID] {
			continue
		}
		g.Nodes = append(g.Nodes, graph.Node{ID: r.ID, Kind: r.Kind, Label: label(r), Detail: strings.Join(r.Apps, ", "), Shared: len(r.Apps) > 1})
	}
	type pair struct{ from, to string }
	var order []pair
	links := map[pair][]Link{}
	for _, l := range m.Links {
		if keep != nil && !(keep[l.From] && keep[l.To]) {
			continue
		}
		p := pair{l.From, l.To}
		if links[p] == nil {
			order = append(order, p)
		}
		links[p] = append(links[p], l)
	}
	for _, p := range order {
		e := graph.Edge{From: p.from, To: p.to}
		best, loop := Configuration, false
		var known []string
		for _, l := range links[p] {
			if rank[l.Via] > rank[best] {
				best = l.Via
			}
			loop = loop || l.Loop
			title := "known from " + string(l.Via)
			if len(l.Lines) > 0 {
				title += ": " + strings.Join(l.Lines, "; ")
			}
			known = append(known, title)
			for _, line := range l.Lines {
				// A longer label would run under the next column.
				e.Lines = append(e.Lines, shorten(line, 24))
			}
		}
		e.Style, e.Title = styles[best], strings.Join(known, "\n")
		if loop {
			e.Style = graph.Looped
		}
		g.Edges = append(g.Edges, e)
	}
	return g
}

func shorten(s string, limit int) string {
	r := []rune(s)
	if len(r) <= limit {
		return s
	}
	return string(r[:limit-1]) + "…"
}

func Title(m Map) string { return strings.Join(m.Apps, " + ") + " resource graph" }

// SVG draws the whole map.
func SVG(m Map) []byte { return graph.SVG(drawing(m, Title(m), "arrow", nil)) }

// around holds an app's resources and whatever they link to or from.
func around(m Map, app string) map[string]bool {
	own := map[string]bool{}
	for _, r := range m.Resources {
		if slices.Contains(r.Apps, app) {
			own[r.ID] = true
		}
	}
	keep := map[string]bool{}
	for id := range own {
		keep[id] = true
	}
	for _, l := range m.Links {
		if own[l.From] {
			keep[l.To] = true
		}
		if own[l.To] {
			keep[l.From] = true
		}
	}
	return keep
}

var escaper = strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;", `"`, "&quot;", "'", "&#39;")

const page = `<!doctype html>
<html lang="en">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<meta http-equiv="Content-Security-Policy" content="default-src 'none'; style-src 'unsafe-inline'">
<title>%s</title>
<style>
body{margin:0;padding:16px;background:#ffffff;color:#1f2328;font:14px system-ui,-apple-system,sans-serif}
input{margin:0 4px 0 0}
label{margin-right:16px}
.view{display:none;overflow:auto;margin-top:12px}
@media (prefers-color-scheme: dark){body{background:#0d1117;color:#e6edf3}}
%s</style>
</head>
<body>
`

// HTML is one page that shows the whole map or one app with its neighbors.
func HTML(m Map) []byte {
	var css strings.Builder
	for i := 0; i <= len(m.Apps); i++ {
		fmt.Fprintf(&css, "#app%d:checked~#view%d{display:block}\n", i, i)
	}
	var b strings.Builder
	fmt.Fprintf(&b, page, escaper.Replace(Title(m)), css.String())
	names := append([]string{"All apps"}, m.Apps...)
	for i, name := range names {
		checked := ""
		if i == 0 {
			checked = " checked"
		}
		fmt.Fprintf(&b, `<input type="radio" name="app" id="app%d"%s><label for="app%d">%s</label>`+"\n", i, checked, i, escaper.Replace(name))
	}
	for i, name := range names {
		title, keep := Title(m), map[string]bool(nil)
		if i > 0 {
			title, keep = name+" and its neighbors", around(m, name)
		}
		fmt.Fprintf(&b, `<div class="view" id="view%d">`+"\n", i)
		b.Write(graph.SVG(drawing(m, title, fmt.Sprintf("arrow%d", i), keep)))
		b.WriteString("</div>\n")
	}
	if len(m.Notes) > 0 {
		b.WriteString("<ul>\n")
		for _, n := range m.Notes {
			fmt.Fprintf(&b, "<li>%s</li>\n", escaper.Replace(n))
		}
		b.WriteString("</ul>\n")
	}
	b.WriteString("</body>\n</html>\n")
	return []byte(b.String())
}
