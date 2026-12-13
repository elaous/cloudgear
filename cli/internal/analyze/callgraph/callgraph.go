// Package callgraph counts the store calls a function makes and finds the ones that run inside loops.
package callgraph

import "sort"

const (
	KindBlob   = "blob"
	KindSecret = "secret"
	KindTable  = "table"
)

// Site is one call to a store operation.
type Site struct {
	Kind string
	// Subject is the front end's handle for the store; the analyzer turns it into a resource name.
	Subject any
	// Resource names the store when Subject is nil.
	Resource  string
	Operation string
	// At is `file:line` or `file:line:col`.
	At string
}

// Call is every site that makes one operation on one store.
type Call struct {
	Kind      string
	Subject   any
	Resource  string
	Operation string
	Count     int
	InLoop    int
	// LoopSites are the positions of the sites in a loop, sorted.
	LoopSites []string
}

type siteRecord struct {
	site Site
	fn   any
	loop bool
}

type edge struct {
	from, to any
	loop     bool
}

// Graph records sites and the calls between the functions that hold them.
type Graph struct {
	sites []*siteRecord
	index map[Site]*siteRecord
	edges []edge
}

// Site records a call made in fn; loop says whether a loop inside fn contains it.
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

// Edge records that from reaches to; loop says whether a loop inside from contains the reference.
func (g *Graph) Edge(from, to any, loop bool) {
	g.edges = append(g.edges, edge{from, to, loop})
}

// Calls aggregates the sites by store and operation. A site is in a loop when its own function has a loop around
// it, or when some chain of calls to its function passes through a loop.
func (g *Graph) Calls() []Call {
	looped := map[any]bool{}
	for changed := true; changed; {
		changed = false
		for _, e := range g.edges {
			if !looped[e.to] && (e.loop || looped[e.from]) {
				looped[e.to] = true
				changed = true
			}
		}
	}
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
		sort.Strings(c.LoopSites)
		out = append(out, *c)
	}
	return out
}
