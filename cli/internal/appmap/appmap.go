// Package appmap lists an app's resources and links, and joins several apps.
package appmap

import (
	"bytes"
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"github.com/elaous/cloudgear/cli/internal/config"
	"github.com/elaous/cloudgear/cli/internal/graph"
)

// Version changes when the resources file changes shape.
const Version = 1

// Via says how a link is known.
type Via string

const (
	Code          Via = "code"
	Configuration Via = "configuration"
	Permission    Via = "permission"
	Setting       Via = "setting"
)

// Map is the content of a resources file, of one app or of several joined.
type Map struct {
	Version   int        `json:"version"`
	Apps      []string   `json:"apps"`
	Resources []Resource `json:"resources"`
	Links     []Link     `json:"links"`
	// Refs name things another app may own; joining resolves them.
	Refs  []Ref    `json:"refs,omitempty"`
	Notes []string `json:"notes,omitempty"`
}

type Resource struct {
	ID       string     `json:"id"`
	Kind     graph.Kind `json:"kind"`
	Name     string     `json:"name"`
	Physical string     `json:"physical,omitempty"`
	Provider string     `json:"provider,omitempty"`
	Service  string     `json:"service,omitempty"`
	Region   string     `json:"region,omitempty"`
	// Dry marks a resource that is used but never created.
	Dry  bool     `json:"dry,omitempty"`
	Apps []string `json:"apps"`
}

type Link struct {
	From  string   `json:"from"`
	To    string   `json:"to"`
	Via   Via      `json:"via"`
	Lines []string `json:"lines,omitempty"`
	Loop  bool     `json:"loop,omitempty"`
}

type Ref struct {
	From   string `json:"from"`
	Via    Via    `json:"via"`
	Target string `json:"target"`
	Line   string `json:"line,omitempty"`
}

// Path is the resources file's path next to the config.
func Path(configPath string) string {
	return strings.TrimSuffix(configPath, ".prototxt") + ".resources.json"
}

// appScoped kinds belong to one app even when names match.
var appScoped = map[graph.Kind]bool{graph.Function: true, graph.Route: true, graph.Schedule: true, graph.Event: true, graph.Certificate: true}

func identify(r Resource) string {
	parts := []string{string(r.Kind)}
	switch {
	case appScoped[r.Kind]:
		return string(r.Kind) + ":" + strings.Join(r.Apps, ",") + "/" + r.Name
	case r.Kind == graph.API || r.Kind == graph.CDN:
		parts = append(parts, strings.ToLower(r.Name))
	case r.Kind == graph.Blob || r.Kind == graph.Zone:
		parts = append(parts, r.Provider, r.Name)
	case r.Kind == graph.Secret:
		parts = append(parts, r.Provider, r.Service, r.Region, r.Name)
	default:
		parts = append(parts, r.Provider, r.Region, physicalName(r))
	}
	return strings.Join(parts, ":")
}

func physicalName(r Resource) string {
	if r.Physical != "" {
		return r.Physical
	}
	return r.Name
}

func Encode(m Map) ([]byte, error) {
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	if err := enc.Encode(m); err != nil {
		return nil, err
	}
	return b.Bytes(), nil
}

// Decode reads one app's resources file, filling ${NAME} as the config loader does.
func Decode(data []byte, lookup func(string) (string, bool)) (Map, error) {
	var m Map
	if err := json.Unmarshal(data, &m); err != nil {
		return Map{}, err
	}
	if m.Version != Version {
		return Map{}, fmt.Errorf("version %d is not %d", m.Version, Version)
	}
	if len(m.Apps) != 1 {
		return Map{}, fmt.Errorf("it lists %d apps, not one", len(m.Apps))
	}
	if err := config.ExpandValues(m.values(), lookup); err != nil {
		return Map{}, err
	}
	return m, nil
}

// values points at every string that may hold a ${NAME}.
func (m *Map) values() []*string {
	var out []*string
	all := func(list []string) {
		for i := range list {
			out = append(out, &list[i])
		}
	}
	all(m.Apps)
	all(m.Notes)
	for i := range m.Resources {
		r := &m.Resources[i]
		out = append(out, &r.ID, &r.Name, &r.Physical, &r.Region)
		all(r.Apps)
	}
	for i := range m.Links {
		l := &m.Links[i]
		out = append(out, &l.From, &l.To)
		all(l.Lines)
	}
	for i := range m.Refs {
		r := &m.Refs[i]
		out = append(out, &r.From, &r.Target, &r.Line)
	}
	return out
}

type builder struct {
	m     Map
	ids   map[string]bool
	links map[[3]string]int
}

func newBuilder() *builder {
	return &builder{
		m:     Map{Version: Version, Apps: []string{}, Resources: []Resource{}, Links: []Link{}},
		ids:   map[string]bool{},
		links: map[[3]string]int{},
	}
}

func (b *builder) add(r Resource) string {
	r.ID = identify(r)
	if !b.ids[r.ID] {
		b.ids[r.ID] = true
		b.m.Resources = append(b.m.Resources, r)
	}
	return r.ID
}

func (b *builder) link(from, to string, via Via, loop bool, lines ...string) {
	if from == "" || to == "" {
		return
	}
	key := [3]string{from, to, string(via)}
	i, ok := b.links[key]
	if !ok {
		i = len(b.m.Links)
		b.links[key] = i
		b.m.Links = append(b.m.Links, Link{From: from, To: to, Via: via})
	}
	l := &b.m.Links[i]
	l.Loop = l.Loop || loop
	for _, line := range lines {
		if line != "" && !slices.Contains(l.Lines, line) {
			l.Lines = append(l.Lines, line)
		}
	}
}
