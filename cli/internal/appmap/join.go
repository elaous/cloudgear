package appmap

import (
	"fmt"
	"slices"
	"strings"

	"github.com/elaous/cloudgear/cli/internal/graph"
)

// owned kinds can be created by only one app.
var owned = map[graph.Kind]bool{graph.Blob: true, graph.Table: true, graph.Bus: true, graph.API: true, graph.CDN: true, graph.Zone: true, graph.Mailer: true, graph.Database: true}

// Join merges apps on the resources they name in common and resolves their references.
// region fills the AWS resources whose app sets none.
func Join(maps []Map, region string) (Map, error) {
	b := newBuilder()
	index := map[string]int{}
	owners := map[string][]string{}
	var refs []Ref
	for _, m := range maps {
		app := m.Apps[0]
		if slices.Contains(b.m.Apps, app) {
			return Map{}, fmt.Errorf("two apps are named %q; generate one again with --project <name>", app)
		}
		b.m.Apps = append(b.m.Apps, app)
		ids := map[string]string{}
		for _, r := range m.Resources {
			local := r.ID
			if r.Region == "" && r.Provider == "aws" && r.Kind != graph.Certificate {
				r.Region = region
			}
			r.Apps = []string{app}
			r.ID = identify(r)
			ids[local] = r.ID
			if !r.Dry {
				owners[r.ID] = append(owners[r.ID], app)
			}
			i, ok := index[r.ID]
			if !ok {
				index[r.ID] = len(b.m.Resources)
				b.m.Resources = append(b.m.Resources, r)
				continue
			}
			have := &b.m.Resources[i]
			if !slices.Contains(have.Apps, app) {
				have.Apps = append(have.Apps, app)
			}
			have.Dry = have.Dry && r.Dry
		}
		for _, l := range m.Links {
			b.link(ids[l.From], ids[l.To], l.Via, l.Loop, l.Lines...)
		}
		for _, ref := range m.Refs {
			ref.From = ids[ref.From]
			refs = append(refs, ref)
		}
		b.m.Notes = append(b.m.Notes, m.Notes...)
	}
	for _, r := range b.m.Resources {
		if apps := owners[r.ID]; owned[r.Kind] && len(apps) > 1 && !(r.Kind == graph.Bus && r.Name == "default") {
			b.m.Notes = append(b.m.Notes, fmt.Sprintf("%s %q is created by %s; only one app can own it", r.Kind, r.Name, strings.Join(apps, " and ")))
		}
	}
	b.resolve(refs, index)
	return b.m, nil
}

func (b *builder) resolve(refs []Ref, index map[string]int) {
	for _, ref := range refs {
		i, ok := index[ref.From]
		if !ok {
			continue
		}
		from := b.m.Resources[i]
		if wildcard(ref.Target) {
			note := fmt.Sprintf("%s/%s: the permission on %q is a wildcard, so it is not drawn as links", from.Apps[0], from.Name, ref.Target)
			if !slices.Contains(b.m.Notes, note) {
				b.m.Notes = append(b.m.Notes, note)
			}
			continue
		}
		words := []string{ref.Target}
		if ref.Via == Setting {
			// A filled variable may hold several values.
			words = targets(ref.Target)
		}
		for _, word := range words {
			for _, r := range b.m.Resources {
				if r.ID != ref.From && names(word, r) {
					b.link(ref.From, r.ID, ref.Via, false, ref.Line)
				}
			}
		}
	}
}

type arn struct{ service, region, resource string }

func parseARN(s string) (arn, bool) {
	parts := strings.SplitN(s, ":", 6)
	if len(parts) != 6 || parts[0] != "arn" {
		return arn{}, false
	}
	return arn{service: parts[2], region: parts[3], resource: parts[5]}, true
}

// arnName is the kind and name an ARN points at; an object or index path is dropped.
func arnName(a arn) (graph.Kind, string) {
	first := func(s, sep string) string {
		head, _, _ := strings.Cut(s, sep)
		return head
	}
	switch a.service {
	case "s3":
		return graph.Blob, first(a.resource, "/")
	case "dynamodb":
		if rest, ok := strings.CutPrefix(a.resource, "table/"); ok {
			return graph.Table, first(rest, "/")
		}
	case "events":
		if rest, ok := strings.CutPrefix(a.resource, "event-bus/"); ok {
			return graph.Bus, rest
		}
	case "lambda":
		if rest, ok := strings.CutPrefix(a.resource, "function:"); ok {
			return graph.Function, first(rest, ":")
		}
	}
	return "", ""
}

func wildcard(target string) bool {
	if target == "*" {
		return true
	}
	a, ok := parseARN(target)
	if !ok {
		return false
	}
	kind, name := arnName(a)
	if kind != "" {
		return strings.ContainsAny(name, "*?")
	}
	switch a.service {
	case "s3", "dynamodb", "events", "lambda":
		return strings.ContainsAny(a.resource, "*?")
	}
	return strings.ContainsAny(a.service, "*?")
}

// names reports whether a reference's target is r.
func names(target string, r Resource) bool {
	for scheme, provider := range map[string]string{"s3://": "aws", "gs://": "gcp"} {
		if rest, ok := strings.CutPrefix(target, scheme); ok {
			bucket, _, _ := strings.Cut(rest, "/")
			return r.Kind == graph.Blob && r.Provider == provider && r.Name == bucket
		}
	}
	a, ok := parseARN(target)
	if !ok {
		host := hostOf(target)
		return host != "" && (r.Kind == graph.API || r.Kind == graph.CDN) && strings.EqualFold(r.Name, host)
	}
	kind, name := arnName(a)
	if kind == "" || r.Kind != kind || r.Provider != "aws" || physicalName(r) != name {
		return false
	}
	return kind == graph.Blob || a.region == "" || r.Region == "" || strings.ContainsAny(a.region, "*?") || a.region == r.Region
}
