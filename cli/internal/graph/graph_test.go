package graph

import (
	"encoding/xml"
	"fmt"
	"io"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

func sample() Graph {
	return Graph{
		Title: "app resource graph",
		Nodes: []Node{
			{ID: "function:save", Kind: Function, Label: "save"},
			{ID: "function:load", Kind: Function, Label: "load"},
			{ID: "route:POST /save", Kind: Route, Label: "POST /save"},
			{ID: "route:GET /load", Kind: Route, Label: "GET /load"},
			{ID: "blob:data", Kind: Blob, Label: "data", Detail: "aws"},
			{ID: "secret:/app/TOKEN", Kind: Secret, Label: "/app/TOKEN"},
			{ID: "api:api.example.com", Kind: API, Label: "api.example.com"},
		},
		Edges: []Edge{
			{From: "route:POST /save", To: "function:save"},
			{From: "route:GET /load", To: "function:load"},
			{From: "function:save", To: "blob:data", Lines: []string{"put ×2, 1 in loop", "delete ×1"}, Style: Looped},
			{From: "function:load", To: "secret:/app/TOKEN", Lines: []string{"get ×1"}, Style: Counted},
			{From: "function:load", To: "blob:data", Lines: []string{"logs/ read"}, Style: Uncounted},
			{From: "api:api.example.com", To: "route:GET /load"},
			{From: "api:api.example.com", To: "route:POST /save"},
		},
	}
}

func TestSVGIsWellFormedXML(t *testing.T) {
	d := xml.NewDecoder(strings.NewReader(string(SVG(sample()))))
	for {
		_, err := d.Token()
		if err != nil {
			if err == io.EOF {
				return
			}
			t.Fatal(err)
		}
	}
}

func TestSVGDrawsEveryNodeAndEdgeLabel(t *testing.T) {
	out := string(SVG(sample()))
	for _, want := range []string{
		`<text class="title" x="24" y="38">app resource graph</text>`,
		`<g class="node function"><title>save</title>`,
		`<g class="node blob"><title>data (aws)</title>`,
		`<g class="edge looped">`,
		`<g class="edge uncounted">`,
		`>put ×2, 1 in loop</text>`,
		`>delete ×1</text>`,
		`>logs/ read</text>`,
	} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q", want)
		}
	}
	if got := strings.Count(out, `<g class="node `); got != 7 {
		t.Errorf("%d nodes drawn, want 7", got)
	}
	if got := strings.Count(out, `marker-end="url(#arrow)"`); got != 7 {
		t.Errorf("%d edges drawn, want 7", got)
	}
}

var nodeAt = regexp.MustCompile(`<g class="node (\w+)"><title>([^<]*)</title><rect x="([\d.]+)" y="([\d.]+)"`)

func positions(t *testing.T, svg string) map[string][2]float64 {
	t.Helper()
	out := map[string][2]float64{}
	for _, m := range nodeAt.FindAllStringSubmatch(svg, -1) {
		x, errX := strconv.ParseFloat(m[3], 64)
		y, errY := strconv.ParseFloat(m[4], 64)
		if errX != nil || errY != nil {
			t.Fatalf("position of %s: %v %v", m[2], errX, errY)
		}
		out[m[2]] = [2]float64{x, y}
	}
	return out
}

func TestSVGPlacesKindsInColumnsAndFollowsNeighborOrder(t *testing.T) {
	at := positions(t, string(SVG(sample())))
	if at["api.example.com"][0] != 24 || at["POST /save"][0] != 414 || at["save"][0] != 804 || at["data (aws)"][0] != 1194 {
		t.Fatalf("columns: %v", at)
	}
	if at["save"][1] != at["POST /save"][1] || at["load"][1] != at["GET /load"][1] {
		t.Errorf("functions are not beside their routes: %v", at)
	}
	if at["data (aws)"][1] >= at["/app/TOKEN"][1] {
		t.Errorf("data sits under the secret though save is above load: %v", at)
	}
}

func TestSVGDropsEmptyColumnsAndEdgesToUnknownNodes(t *testing.T) {
	g := Graph{
		Title: "t",
		Nodes: []Node{{ID: "function:f", Kind: Function, Label: "f"}, {ID: "blob:b", Kind: Blob, Label: "b"}},
		Edges: []Edge{{From: "function:f", To: "blob:b"}, {From: "function:f", To: "blob:missing"}},
	}
	out := string(SVG(g))
	at := positions(t, out)
	if at["f"][0] != 24 || at["b"][0] != 414 {
		t.Errorf("columns: %v", at)
	}
	if got := strings.Count(out, `marker-end="url(#arrow)"`); got != 1 {
		t.Errorf("%d edges drawn, want 1", got)
	}
}

func TestSVGEscapesAndShortensLabels(t *testing.T) {
	g := Graph{Title: `a<b & "c"`, Nodes: []Node{{ID: "secret:x", Kind: Secret, Label: "/a/very/long/secret/path/that/goes/on/and/on"}}}
	out := string(SVG(g))
	if !strings.Contains(out, `a&lt;b &amp; &quot;c&quot;`) {
		t.Error("title not escaped")
	}
	if !strings.Contains(out, `<title>/a/very/long/secret/path/that/goes/on/and/on</title>`) || !strings.Contains(out, `>/a/very/long/secret/path/that…</text>`) {
		t.Error("label not shortened with the full name kept in its title")
	}
}

func TestSVGFitsTheLegendWithASingleColumn(t *testing.T) {
	out := string(SVG(Graph{Title: "t", Nodes: []Node{{ID: "function:f", Kind: Function, Label: "f"}}}))
	want := fmt.Sprintf(`width="%d"`, 2*margin+legendWidth(legendItems))
	if !strings.Contains(out, want) {
		t.Errorf("svg does not start %s wide", want)
	}
}

func TestSVGDrawsTriggersApartFromCalls(t *testing.T) {
	out := string(SVG(sample()))
	if got := strings.Count(out, `<g class="edge trigger"><path d="M`); got != 5 {
		t.Errorf("%d trigger edges, want 4 plus the legend's", got)
	}
}

func TestSVGIsDeterministic(t *testing.T) {
	if string(SVG(sample())) != string(SVG(sample())) {
		t.Error("two runs differ")
	}
}

func TestDataExpandsEnvReferences(t *testing.T) {
	d := Data{Functions: []FunctionData{{Calls: []Call{{Resource: "web.${STAGE}"}}, Uncounted: []string{"blob ${STAGE}-${UNSET}"}}}}
	d.Expand(func(name string) (string, bool) { return "y", name == "STAGE" })
	if got := d.Functions[0]; got.Calls[0].Resource != "web.y" || got.Uncounted[0] != "blob y-${UNSET}" {
		t.Errorf("got %+v", got)
	}
}

func TestSVGHoldsALabelBesideItsColumn(t *testing.T) {
	out := string(SVG(Graph{
		Nodes:  []Node{{ID: "a", Kind: Function, Label: "a"}, {ID: "b", Kind: Function, Label: "b"}},
		Edges:  []Edge{{From: "a", To: "b", Lines: []string{strings.Repeat("x", 24)}}},
		Legend: []LegendItem{{Class: "counted", Text: "c"}},
	}))
	number := func(pattern string) float64 {
		m := regexp.MustCompile(pattern).FindStringSubmatch(out)
		if m == nil {
			t.Fatalf("no %s in %s", pattern, out)
		}
		v, _ := strconv.ParseFloat(m[1], 64)
		return v
	}
	width := number(`<svg [^>]*width="([0-9.]+)"`)
	left, tag := number(`<rect class="tag" x="([0-9.]+)"`), number(`<rect class="tag" [^>]*width="([0-9.]+)"`)
	if left < float64(margin+nodeWidth) || left+tag > width {
		t.Errorf("label spans %v to %v in %v", left, left+tag, width)
	}
}
