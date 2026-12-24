package apply

import (
	"github.com/elaous/cloudgear/cli/internal/config"
	"github.com/elaous/cloudgear/cli/internal/jsonx"
	"github.com/elaous/cloudgear/cli/internal/state"
)

func output(st *state.State, typ, name, key string) string {
	e, ok := st.Lookup(state.Key(typ, name))
	if !ok {
		return ""
	}
	s, _ := e.Outputs.MustGet(key).(jsonx.String)
	return string(s)
}

func site(domain, url, id string) jsonx.Object {
	o := jsonx.Object{}.Set("domain", jsonx.String(domain)).Set("url", jsonx.String(url))
	if id != "" {
		o = o.Set("id", jsonx.String(id))
	}
	return o
}

// Endpoints builds endpoints.json; nil when nothing is deployed.
func Endpoints(cfg *config.Config, st *state.State) jsonx.Object {
	routes := jsonx.Object{}
	for _, fn := range cfg.Function {
		url := output(st, fn.Type, fn.Name, "url")
		if url == "" {
			continue
		}
		for _, r := range fn.Route {
			routes = routes.Set(r.Method+" "+r.Path, jsonx.String(url))
		}
	}
	distribution := func(domain string) (jsonx.Object, bool) {
		host := output(st, "@aws.CloudFront", domain, "domain_name")
		if host == "" {
			return nil, false
		}
		url := output(st, "@aws.CloudFront", domain, "url")
		if url == "" {
			url = "https://" + host
		}
		return site(domain, url, output(st, "@aws.CloudFront", domain, "id")), true
	}
	var deployed []jsonx.Member
	for _, c := range cfg.CDN {
		if s, ok := distribution(c.Domain); ok {
			deployed = append(deployed, jsonx.Member{Key: c.Domain, Value: s})
		}
	}
	var first jsonx.Object
	if len(cfg.CDN) > 0 {
		for _, m := range deployed {
			if m.Key == cfg.CDN[0].Domain {
				first = m.Value.(jsonx.Object)
				break
			}
		}
	}
	var api jsonx.Object
	if cfg.API != nil {
		if cfg.API.Via == "cloudfront" {
			if s, ok := distribution(cfg.API.Domain); ok {
				api = s.Set("via", jsonx.String("cloudfront"))
			}
		} else if cfg.API.Provider == "gcp" {
			if url := output(st, "@gcp.ApiGateway", cfg.API.Domain, "url"); url != "" {
				api = site(cfg.API.Domain, url, output(st, "@gcp.ApiGateway", cfg.API.Domain, "gateway_id"))
			}
		} else if url := output(st, "@aws.ApiGateway", cfg.API.Domain, "url"); url != "" {
			api = site(cfg.API.Domain, url, output(st, "@aws.ApiGateway", cfg.API.Domain, "api_id"))
		}
	}
	doc := jsonx.Object{}.Set("provider", jsonx.String(cfg.Provider)).Set("routes", routes)
	if cfg.Authenticated != "" {
		doc = doc.Set("auth", jsonx.String(cfg.Authenticated))
	}
	if first != nil {
		doc = doc.Set("cdn", first)
	}
	if len(cfg.CDN) > 1 && len(deployed) > 0 {
		doc = doc.Set("cdns", jsonx.Object(deployed))
	}
	if api != nil {
		doc = doc.Set("api", api)
	}
	if len(routes) == 0 && first == nil && api == nil && len(deployed) == 0 {
		return nil
	}
	return doc
}
