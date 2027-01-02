package appmap

import (
	"fmt"
	"slices"
	"strings"

	"github.com/elaous/cloudgear/cli/internal/config"
	"github.com/elaous/cloudgear/cli/internal/graph"
)

var typeKinds = map[string]graph.Kind{
	"@aws.S3": graph.Blob, "@gcp.GCS": graph.Blob,
	"@aws.EventBus": graph.Bus, "@aws.ECR": graph.Registry, "@aws.ElastiCache": graph.Cache,
	"@aws.DynamoDB": graph.Table, "@aws.EC2": graph.Instance, "@aws.Kinesis": graph.Stream,
	"@aws.RDS": graph.Database, "@neon.Database": graph.Database,
}

// prefixes are the config's resource name prefixes.
var prefixes = map[graph.Kind]string{
	graph.Bus: "bus.", graph.Registry: "registry.", graph.Cache: "cache.", graph.Table: "table.",
	graph.Instance: "instance.", graph.Stream: "stream.", graph.Database: "db.",
}

func providerOf(typ string) string {
	name, _, _ := strings.Cut(strings.TrimPrefix(typ, "@"), ".")
	return name
}

type appBuilder struct {
	*builder
	cfg *config.Config
	// byName maps a config resource name, such as "table.orders", to its ID.
	byName map[string]string
	certs  map[string]string
	zones  map[string]string
}

// FromConfig lists what one app's config declares; data says which accesses the code makes.
func FromConfig(cfg *config.Config, data graph.Data) Map {
	b := &appBuilder{builder: newBuilder(), cfg: cfg, byName: map[string]string{}, certs: map[string]string{}, zones: map[string]string{}}
	b.m.Apps = []string{cfg.Project}
	b.resources()
	b.edges()
	made := map[string]graph.FunctionData{}
	for _, f := range data.Functions {
		made[f.Name] = f
	}
	for _, f := range cfg.Function {
		b.function(f, made[f.Name].Calls, made[f.Name].Uncounted)
	}
	return b.m
}

func (b *appBuilder) own(r Resource) string {
	r.Apps = []string{b.cfg.Project}
	return b.add(r)
}

// region is a resource's own, else the app's where they share a provider.
func (b *appBuilder) region(provider, own string) string {
	if own == "" && provider == b.cfg.Provider {
		return b.cfg.Region
	}
	return own
}

func (b *appBuilder) resources() {
	for _, z := range b.cfg.DNSZone {
		b.zones[z.Name] = b.own(Resource{Kind: graph.Zone, Name: z.Name, Provider: z.Provider})
	}
	for _, r := range b.cfg.Resource {
		kind, ok := typeKinds[r.Type]
		if !ok {
			kind = graph.Other
		}
		name := strings.TrimPrefix(r.Name, prefixes[kind])
		if kind == graph.Blob {
			name = r.PhysicalName
		}
		provider := providerOf(r.Type)
		b.byName[r.Name] = b.own(Resource{Kind: kind, Name: name, Physical: r.PhysicalName, Provider: provider, Region: b.region(provider, r.Region), Dry: r.Dry})
	}
}

// edges adds certificates, CDNs, the API and mailers.
func (b *appBuilder) edges() {
	for _, c := range b.cfg.Certificate {
		id := b.own(Resource{Kind: graph.Certificate, Name: c.Domain, Provider: c.Provider, Region: c.Region})
		b.certs[c.Domain] = id
		b.link(id, b.zones[c.DNS.Zone], Configuration, false)
	}
	cert := func(named, domain string) string {
		if named == "" {
			named = domain
		}
		return b.certs[named]
	}
	for _, c := range b.cfg.CDN {
		id := b.own(Resource{Kind: graph.CDN, Name: c.Domain, Provider: c.Provider})
		b.link(id, b.byName[c.Bucket], Configuration, false, c.Path)
		b.link(id, cert(c.Certificate, c.Domain), Configuration, false)
		b.origins(id, c.Attached)
	}
	if api := b.cfg.API; api != nil {
		id := b.own(Resource{Kind: graph.API, Name: api.Domain, Provider: api.Provider})
		b.link(id, cert(api.Certificate, api.Domain), Configuration, false)
		b.origins(id, api.Attached)
	}
	for _, m := range b.cfg.Mailer {
		id := b.own(Resource{Kind: graph.Mailer, Name: m.Domain, Provider: m.Provider, Region: b.region(m.Provider, m.Region)})
		b.byName["mailer."+m.Domain] = id
		b.link(id, b.zones[m.DNS.Zone], Configuration, false)
	}
}

func (b *appBuilder) function(f config.Function, calls []graph.Call, uncounted []string) {
	id := b.own(Resource{Kind: graph.Function, Name: f.Name, Physical: f.PhysicalName, Provider: providerOf(f.Type), Region: b.cfg.Region})
	api := ""
	if b.cfg.API != nil {
		api = identify(Resource{Kind: graph.API, Name: b.cfg.API.Domain})
	}
	for _, r := range f.Route {
		name := r.Method + " " + r.Path
		route := b.own(Resource{Kind: graph.Route, Name: name})
		b.link(api, route, Configuration, false)
		b.link(route, id, Configuration, false)
	}
	for _, cron := range f.Schedule {
		b.link(b.own(Resource{Kind: graph.Schedule, Name: f.Name + " " + cron}), id, Configuration, false)
	}
	for _, q := range f.QuerySchedule {
		pairs := make([]string, len(q.Query))
		for i, kv := range q.Query {
			pairs[i] = kv.Key + "=" + kv.Value
		}
		name := f.Name + " " + q.Cron + "?" + strings.Join(pairs, "&")
		b.link(b.own(Resource{Kind: graph.Schedule, Name: name}), id, Configuration, false)
	}
	for _, e := range f.Event {
		event := b.own(Resource{Kind: graph.Event, Name: strings.TrimSpace(strings.TrimPrefix(e.Bus, "bus.") + " " + e.Type + " " + e.Source)})
		b.link(b.byName[e.Bus], event, Configuration, false)
		b.link(event, id, Configuration, false)
	}

	b.secrets(id, f, calls)
	linked := map[string]bool{}
	counted := map[string]bool{}
	for _, c := range calls {
		name := c.Resource
		switch c.Kind {
		case "blob":
		case "table":
			name = "table." + name
		default:
			continue
		}
		to := b.byName[name]
		line := fmt.Sprintf("%s ×%d", c.Operation, c.Count)
		if c.InLoop > 0 {
			line += fmt.Sprintf(", %d in loop", c.InLoop)
		}
		b.link(id, to, Code, c.InLoop > 0, line)
		linked[to] = true
		if c.Kind == "blob" && !slices.Contains(uncounted, "blob "+c.Resource) {
			counted[to] = true
		}
	}
	for _, p := range f.Permission {
		to := b.byName[p.Resource]
		switch {
		case strings.HasPrefix(p.Resource, "table."), strings.HasPrefix(p.Resource, "bus."), strings.HasPrefix(p.Resource, "mailer."):
			if !linked[to] {
				b.link(id, to, Code, false, actions(p.Action))
			}
		// Calls explain the whole permission, or it is listed too.
		case !counted[to]:
			b.link(id, to, Permission, false, strings.TrimSpace(p.Path+" "+actions(p.Action)))
		}
		linked[to] = true
	}
	for _, e := range f.Env {
		if to := b.byName[e.ValueFrom]; e.FromEntry && !linked[to] {
			b.link(id, to, Code, false)
		}
		if !e.FromEntry {
			b.settings(id, e.Key, e.Value)
		}
	}
	for _, kv := range f.Options {
		if key, ok := strings.CutPrefix(kv.Key, "env."); ok {
			b.settings(id, key, kv.Value)
		}
	}
	b.policies(id, f)
}

// actions drops the service prefix, which the resource already shows.
func actions(list []string) string {
	short := make([]string, len(list))
	for i, a := range list {
		_, name, ok := strings.Cut(a, ":")
		if !ok {
			name = a
		}
		short[i] = name
	}
	return strings.Join(short, ", ")
}

func (b *appBuilder) secrets(id string, f config.Function, calls []graph.Call) {
	read := map[string][]graph.Call{}
	for _, c := range calls {
		if c.Kind == "secret" {
			read[c.Resource] = append(read[c.Resource], c)
		}
	}
	for _, s := range f.Secret {
		name := s.Path + "/" + s.Name
		if s.All || s.Name == "" {
			name = s.Path + "/*"
		}
		to := b.own(Resource{Kind: graph.Secret, Name: name, Provider: s.Provider, Service: s.Service, Region: b.region(s.Provider, s.Region)})
		switch {
		case len(read[name]) > 0:
			for _, c := range read[name] {
				b.link(id, to, Code, c.InLoop > 0, fmt.Sprintf("%s ×%d", c.Operation, c.Count))
			}
		case s.Env != "":
			b.link(id, to, Configuration, false, "env "+s.Env)
		case s.All:
			b.link(id, to, Configuration, false)
		default:
			b.link(id, to, Code, false)
		}
	}
}
