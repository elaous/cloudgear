// Package callgraph counts store calls and finds the ones that repeat.
package callgraph

import (
	"sort"
	"strconv"
	"strings"
)

const (
	KindBlob   = "blob"
	KindSecret = "secret"
	KindTable  = "table"
)

type Site struct {
	Kind string
	// Subject is the front end's store handle; the analyzer names it.
	Subject   any
	Resource  string
	Operation string
	// At is file:line or file:line:col.
	At string
}

type Call struct {
	Kind      string
	Subject   any
	Resource  string
	Operation string
	Count     int
	InLoop    int
	LoopSites []string
}

type siteRecord struct {
	site Site
	fn   any
	loop bool
}

type pair struct{ from, to any }

type Graph struct {
	sites []*siteRecord
	index map[Site]*siteRecord
	edges map[pair]bool
	order []pair
}

// Site records a call in fn; loop says a loop in fn contains it.
func (g *Graph) Site(fn any, s Site, loop bool) {
	if g.index == nil {
		g.index = map[Site]*siteRecord{}
	}
	if r := g.index[s]; r != nil {
		r.loop = r.loop || loop
		return
	}
	r := &siteRecord{site: s, fn: fn, loop: loop}
	g.index[s] = r
	g.sites = append(g.sites, r)
}

// Edge records a reference from one function to another.
func (g *Graph) Edge(from, to any, loop bool) {
	if g.edges == nil {
		g.edges = map[pair]bool{}
	}
	k := pair{from, to}
	if seen, ok := g.edges[k]; ok {
		g.edges[k] = seen || loop
		return
	}
	g.edges[k] = loop
	g.order = append(g.order, k)
}

// loopedFunctions are called from a loop, from a looped function, or on a cycle.
func (g *Graph) loopedFunctions() map[any]bool {
	next := map[any][]any{}
	for _, k := range g.order {
		next[k.from] = append(next[k.from], k.to)
	}
	looped := map[any]bool{}
	var queue []any
	mark := func(fn any) {
		if !looped[fn] {
			looped[fn] = true
			queue = append(queue, fn)
		}
	}
	for _, k := range g.order {
		if g.edges[k] {
			mark(k.to)
		}
	}
	for _, fn := range cyclic(next) {
		mark(fn)
	}
	for len(queue) > 0 {
		fn := queue[0]
		queue = queue[1:]
		for _, to := range next[fn] {
			mark(to)
		}
	}
	return looped
}

func cyclic(next map[any][]any) []any {
	index, low := map[any]int{}, map[any]int{}
	onStack := map[any]bool{}
	var stack, out []any
	counter := 0
	var visit func(v any)
	visit = func(v any) {
		counter++
		index[v], low[v] = counter, counter
		stack = append(stack, v)
		onStack[v] = true
		for _, w := range next[v] {
			if index[w] == 0 {
				visit(w)
				low[v] = min(low[v], low[w])
			} else if onStack[w] {
				low[v] = min(low[v], index[w])
			}
		}
		if low[v] != index[v] {
			return
		}
		var members []any
		for {
			w := stack[len(stack)-1]
			stack = stack[:len(stack)-1]
			onStack[w] = false
			members = append(members, w)
			if w == v {
				break
			}
		}
		selfCall := false
		for _, w := range next[v] {
			selfCall = selfCall || w == v
		}
		if len(members) > 1 || selfCall {
			out = append(out, members...)
		}
	}
	for _, k := range nodes(next) {
		if index[k] == 0 {
			visit(k)
		}
	}
	return out
}

func nodes(next map[any][]any) []any {
	keys := make([]any, 0, len(next))
	for k := range next {
		keys = append(keys, k)
	}
	return keys
}

func (g *Graph) Calls() []Call {
	looped := g.loopedFunctions()
	type key struct {
		kind      string
		subject   any
		resource  string
		operation string
	}
	byKey := map[key]*Call{}
	var order []key
	for _, r := range g.sites {
		k := key{r.site.Kind, r.site.Subject, r.site.Resource, r.site.Operation}
		c := byKey[k]
		if c == nil {
			c = &Call{Kind: k.kind, Subject: k.subject, Resource: k.resource, Operation: k.operation}
			byKey[k] = c
			order = append(order, k)
		}
		c.Count++
		if r.loop || looped[r.fn] {
			c.InLoop++
			c.LoopSites = append(c.LoopSites, r.site.At)
		}
	}
	out := make([]Call, 0, len(order))
	for _, k := range order {
		c := byKey[k]
		sortPositions(c.LoopSites)
		out = append(out, *c)
	}
	return out
}

func sortPositions(at []string) {
	sort.SliceStable(at, func(i, j int) bool {
		fi, li, ci := splitPosition(at[i])
		fj, lj, cj := splitPosition(at[j])
		if fi != fj {
			return fi < fj
		}
		if li != lj {
			return li < lj
		}
		return ci < cj
	})
}

func splitPosition(at string) (file string, line, col int) {
	parts := strings.Split(at, ":")
	var numbers []int
	for len(parts) > 1 && len(numbers) < 2 {
		n, err := strconv.Atoi(parts[len(parts)-1])
		if err != nil {
			break
		}
		numbers = append([]int{n}, numbers...)
		parts = parts[:len(parts)-1]
	}
	switch len(numbers) {
	case 2:
		line, col = numbers[0], numbers[1]
	case 1:
		line = numbers[0]
	}
	return strings.Join(parts, ":"), line, col
}
