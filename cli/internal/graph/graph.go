// Package graph draws a project's resource graph as an SVG.
package graph

import (
	"fmt"
	"math"
	"sort"
	"strings"
)

type Kind string

const (
	API      Kind = "api"
	CDN      Kind = "cdn"
	Route    Kind = "route"
	Schedule Kind = "schedule"
	Event    Kind = "event"
	Function Kind = "function"
	Blob     Kind = "blob"
	Secret   Kind = "secret"
	Table    Kind = "table"
	Bus      Kind = "bus"
	Cache    Kind = "cache"
	Mailer   Kind = "mailer"

	Database    Kind = "database"
	Registry    Kind = "registry"
	Stream      Kind = "stream"
	Instance    Kind = "instance"
	Certificate Kind = "certificate"
	Zone        Kind = "zone"
	Other       Kind = "resource"
)

// column places each kind left to right, from the edge to the resources.
var column = map[Kind]int{
	API:      0,
	CDN:      0,
	Route:    1,
	Schedule: 1,
	Event:    1,
	Function: 2,
	Blob:     3,
	Secret:   3,
	Table:    3,
	Bus:      3,
	Cache:    3,
	Mailer:   3,

	Database:    3,
	Registry:    3,
	Stream:      3,
	Instance:    3,
	Certificate: 3,
	Zone:        3,
	Other:       3,
}

type Node struct {
	ID     string
	Kind   Kind
	Label  string
	Detail string
	// Shared marks a resource several apps use.
	Shared bool
}

type Style int

// Styles rank by what an edge most needs to show: a loop outranks an uncounted access.
const (
	// Trigger marks routing, schedules, events and serving.
	Trigger Style = iota
	Counted
	// Uncounted marks access the analyzer could not fully count.
	Uncounted
	// Looped marks calls with at least one site inside a loop.
	Looped
	// Named marks a setting that names the other side.
	Named
)

type Edge struct {
	From, To string
	Lines    []string
	Style    Style
	// Title is the edge's tooltip.
	Title string
}

type Graph struct {
	Title string
	Nodes []Node
	Edges []Edge
	// Legend replaces the default legend.
	Legend []LegendItem
	// ArrowID names the arrow marker; empty means "arrow".
	ArrowID string
}

const (
	margin     = 24
	titleSpace = 40
	nodeWidth  = 220
	nodeHeight = 44
	rowGap     = 20
	columnGap  = 170
	lineHeight = 14
	labelGap   = 2
	charWidth  = 6.6
	labelChars = 30
)

type placed struct {
	Node
	x, y float64
}

// SVG lays the graph out in columns and draws it.
func SVG(g Graph) []byte {
	nodes, width, height := layout(g)
	byID := make(map[string]*placed, len(nodes))
	for i := range nodes {
		byID[nodes[i].ID] = &nodes[i]
	}
	height += legendHeight
	legend := g.Legend
	if legend == nil {
		legend = legendItems
	}
	width = max(width, 2*margin+legendWidth(legend))
	arrow := g.ArrowID
	if arrow == "" {
		arrow = "arrow"
	}

	var b strings.Builder
	fmt.Fprintf(&b, `<svg xmlns="http://www.w3.org/2000/svg" width="%d" height="%d" viewBox="0 0 %d %d" font-family="system-ui, -apple-system, sans-serif" font-size="12">`+"\n", width, height, width, height)
	b.WriteString(strings.Replace(style, `id="arrow"`, `id="`+arrow+`"`, 1))
	fmt.Fprintf(&b, `<rect class="bg" width="%d" height="%d"/>`+"\n", width, height)
	fmt.Fprintf(&b, `<text class="title" x="%d" y="%d">%s</text>`+"\n", margin, margin+14, escape(g.Title))

	for _, e := range g.Edges {
		from, to := byID[e.From], byID[e.To]
		if from == nil || to == nil {
			continue
		}
		drawEdge(&b, e, from, to, arrow)
	}
	for _, n := range nodes {
		drawNode(&b, n)
	}
	drawLegend(&b, height-legendHeight, legend)
	b.WriteString("</svg>\n")
	return []byte(b.String())
}

// layout keeps node order within a column and orders later columns by their neighbors' rows.
func layout(g Graph) ([]placed, int, int) {
	columns := map[int][]Node{}
	for _, n := range g.Nodes {
		c := column[n.Kind]
		columns[c] = append(columns[c], n)
	}
	used := make([]int, 0, len(columns))
	for c := range columns {
		used = append(used, c)
	}
	sort.Ints(used)

	row := map[string]float64{}
	for _, c := range used {
		list := columns[c]
		if c >= column[Function] {
			orderByNeighbors(list, g.Edges, row, false)
		}
		for i, n := range list {
			row[n.ID] = float64(i)
		}
	}
	for i := len(used) - 1; i >= 0; i-- {
		c := used[i]
		if c >= column[Route] {
			continue
		}
		list := columns[c]
		orderByNeighbors(list, g.Edges, row, true)
		for j, n := range list {
			row[n.ID] = float64(j)
		}
	}

	out := make([]placed, 0, len(g.Nodes))
	rows := 0
	for i, c := range used {
		list := columns[c]
		rows = max(rows, len(list))
		for j, n := range list {
			out = append(out, placed{Node: n, x: float64(margin + i*(nodeWidth+columnGap)), y: float64(margin + titleSpace + j*(nodeHeight+rowGap))})
		}
	}
	width := 2*margin + max(1, len(used))*nodeWidth + max(0, len(used)-1)*columnGap
	width = max(width, sameColumnRight(g, out)+margin)
	height := margin + titleSpace + rows*(nodeHeight+rowGap)
	return out, width, height
}

// sameColumnRight is how far the edges within a column and their labels reach.
func sameColumnRight(g Graph, nodes []placed) int {
	xs := make(map[string]float64, len(nodes))
	for _, n := range nodes {
		xs[n.ID] = n.x
	}
	right := 0.0
	for _, e := range g.Edges {
		from, ok := xs[e.From]
		to, found := xs[e.To]
		if ok && found && from == to {
			reach := float64(columnGap) / 2
			if len(e.Lines) > 0 {
				reach = max(reach, labelGap+labelWidth(e.Lines))
			}
			right = max(right, from+nodeWidth+reach)
		}
	}
	return int(math.Ceil(right))
}

func labelWidth(lines []string) float64 {
	longest := 0
	for _, l := range lines {
		longest = max(longest, len([]rune(l)))
	}
	return float64(longest)*charWidth + 8
}

// orderByNeighbors sorts nodes by the mean row of what they connect to; stable for ties.
func orderByNeighbors(list []Node, edges []Edge, row map[string]float64, outgoing bool) {
	mean := make(map[string]float64, len(list))
	for _, n := range list {
		sum, count := 0.0, 0
		for _, e := range edges {
			self, other := e.To, e.From
			if outgoing {
				self, other = e.From, e.To
			}
			if r, ok := row[other]; ok && self == n.ID {
				sum += r
				count++
			}
		}
		if count == 0 {
			mean[n.ID] = float64(len(edges) + len(list))
		} else {
			mean[n.ID] = sum / float64(count)
		}
	}
	sort.SliceStable(list, func(i, j int) bool { return mean[list[i].ID] < mean[list[j].ID] })
}

func drawNode(b *strings.Builder, n placed) {
	class := string(n.Kind)
	if n.Shared {
		class += " shared"
	}
	fmt.Fprintf(b, `<g class="node %s"><title>%s</title>`, class, escape(titleOf(n.Node)))
	fmt.Fprintf(b, `<rect x="%s" y="%s" width="%d" height="%d" rx="6"/>`, num(n.x), num(n.y), nodeWidth, nodeHeight)
	fmt.Fprintf(b, `<text class="kind" x="%s" y="%s">%s</text>`, num(n.x+10), num(n.y+16), n.Kind)
	fmt.Fprintf(b, `<text class="label" x="%s" y="%s">%s</text>`, num(n.x+10), num(n.y+33), escape(shorten(n.Label, labelChars)))
	if n.Detail != "" {
		fmt.Fprintf(b, `<text class="detail" x="%s" y="%s" text-anchor="end">%s</text>`, num(n.x+nodeWidth-10), num(n.y+16), escape(shorten(n.Detail, 18)))
	}
	b.WriteString("</g>\n")
}

func titleOf(n Node) string {
	if n.Detail == "" {
		return n.Label
	}
	return n.Label + " (" + n.Detail + ")"
}

var edgeClass = map[Style]string{Trigger: "trigger", Counted: "counted", Looped: "looped", Uncounted: "uncounted", Named: "named"}

func drawEdge(b *strings.Builder, e Edge, from, to *placed, arrow string) {
	x1, y1 := from.x+nodeWidth, from.y+nodeHeight/2
	x2, y2 := to.x, to.y+nodeHeight/2
	switch {
	case to.x < from.x:
		x1, x2 = from.x, to.x+nodeWidth
	case to.x == from.x:
		x2 = to.x + nodeWidth
	}
	c1, c2 := x1+(x2-x1)/2, x2-(x2-x1)/2
	if to.x == from.x {
		c1, c2 = x1+columnGap/2, x2+columnGap/2
	}
	fmt.Fprintf(b, `<g class="edge %s">`, edgeClass[e.Style])
	if e.Title != "" {
		fmt.Fprintf(b, `<title>%s</title>`, escape(e.Title))
	}
	fmt.Fprintf(b, `<path d="M%s %s C%s %s %s %s %s %s" marker-end="url(#%s)"/>`,
		num(x1), num(y1), num(c1), num(y1), num(c2), num(y2), num(x2), num(y2), arrow)
	if len(e.Lines) > 0 {
		cx, cy := (x1+x2)/2, (y1+y2)/2
		w := labelWidth(e.Lines)
		if to.x == from.x {
			cx = x1 + labelGap + w/2
		}
		h := float64(len(e.Lines)*lineHeight) + 4
		fmt.Fprintf(b, `<rect class="tag" x="%s" y="%s" width="%s" height="%s" rx="3"/>`, num(cx-w/2), num(cy-h/2), num(w), num(h))
		for i, l := range e.Lines {
			fmt.Fprintf(b, `<text x="%s" y="%s" text-anchor="middle">%s</text>`, num(cx), num(cy-h/2+2+float64(i+1)*lineHeight-3), escape(l))
		}
	}
	b.WriteString("</g>\n")
}

const legendHeight = 36

// LegendItem explains one edge class.
type LegendItem struct{ Class, Text string }

var legendItems = []LegendItem{
	{"trigger", "invokes or serves"},
	{"counted", "calls per invocation (call sites)"},
	{"uncounted", "not all calls counted"},
	{"looped", "some sites run in a loop"},
}

func legendItemWidth(text string) int { return 34 + int(float64(len(text))*charWidth) + 24 }

func legendWidth(items []LegendItem) int {
	w := 0
	for _, it := range items {
		w += legendItemWidth(it.Text)
	}
	return w
}

func drawLegend(b *strings.Builder, y int, items []LegendItem) {
	x := margin
	b.WriteString(`<g class="legend">`)
	for _, it := range items {
		fmt.Fprintf(b, `<g class="edge %s"><path d="M%d %d h28"/></g><text x="%d" y="%d">%s</text>`, it.Class, x, y+14, x+34, y+18, escape(it.Text))
		x += legendItemWidth(it.Text)
	}
	b.WriteString("</g>\n")
}

const style = `<defs><marker id="arrow" viewBox="0 0 10 10" refX="9" refY="5" markerWidth="7" markerHeight="7" orient="auto-start-reverse"><path d="M0 0 L10 5 L0 10 z" fill="#8c959f"/></marker></defs>
<style>
.bg{fill:#ffffff}
text{fill:#1f2328}
.title{font-size:16px;font-weight:600}
.node rect{stroke-width:1.2}
.node .kind{font-size:10px;fill:#57606a;text-transform:uppercase;letter-spacing:.05em}
.node .label{font-weight:600}
.node .detail{font-size:10px;fill:#57606a}
.api rect,.cdn rect,.certificate rect,.zone rect,.resource rect{fill:#eef1f4;stroke:#8c959f}
.route rect,.schedule rect,.event rect{fill:#ddf4ff;stroke:#54aeff}
.function rect{fill:#fbefff;stroke:#c297ff}
.blob rect,.table rect,.database rect,.stream rect,.registry rect,.instance rect{fill:#dafbe1;stroke:#4ac26b}
.secret rect{fill:#fff8c5;stroke:#d4a72c}
.bus rect,.cache rect,.mailer rect{fill:#ffebe9;stroke:#ff8182}
.shared rect{stroke-width:3}
.edge path{fill:none;stroke-width:1.5}
.trigger path{stroke:#54aeff;stroke-width:1}
.counted path{stroke:#57606a}
.looped path{stroke:#bc4c00;stroke-dasharray:6 3}
.uncounted path{stroke:#8c959f;stroke-dasharray:2 3}
.named path{stroke:#8250df;stroke-dasharray:8 4}
.tag{fill:#ffffff;stroke:#d0d7de}
.edge text{font-size:11px}
.looped text{fill:#bc4c00}
.uncounted text{fill:#57606a}
.legend text{font-size:11px;fill:#57606a}
@media (prefers-color-scheme: dark){
.bg{fill:#0d1117}
text{fill:#e6edf3}
.node .kind,.node .detail,.legend text,.uncounted text{fill:#8b949e}
.api rect,.cdn rect,.certificate rect,.zone rect,.resource rect{fill:#161b22;stroke:#6e7681}
.route rect,.schedule rect,.event rect{fill:#0c2d4a;stroke:#388bfd}
.function rect{fill:#2b1747;stroke:#a371f7}
.blob rect,.table rect,.database rect,.stream rect,.registry rect,.instance rect{fill:#0f2e1a;stroke:#3fb950}
.secret rect{fill:#2e2608;stroke:#d29922}
.bus rect,.cache rect,.mailer rect{fill:#3a1414;stroke:#f85149}
.trigger path{stroke:#388bfd}
.counted path{stroke:#8b949e}
.looped path{stroke:#f0883e}
.looped text{fill:#f0883e}
.uncounted path{stroke:#6e7681}
.named path{stroke:#a371f7}
.tag{fill:#0d1117;stroke:#30363d}
}
</style>
`

func shorten(s string, limit int) string {
	r := []rune(s)
	if len(r) <= limit {
		return s
	}
	return string(r[:limit-1]) + "…"
}

func num(f float64) string {
	s := fmt.Sprintf("%.1f", f)
	return strings.TrimSuffix(s, ".0")
}

var escaper = strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;", `"`, "&quot;", "'", "&#39;")

func escape(s string) string { return escaper.Replace(s) }
