package plan

import (
	"fmt"
	"slices"

	"github.com/elaous/cloudgear/cli/internal/config"
	"github.com/elaous/cloudgear/cli/internal/jsonx"
	"github.com/elaous/cloudgear/cli/internal/providers"
	"github.com/elaous/cloudgear/cli/internal/state"
)

// gcpAPIEntry is the Google Cloud API Gateway that serves the routed functions of a gcp router.
func gcpAPIEntry(cfg *config.Config, api *config.API) (DesiredEntry, error) {
	if api.Via != "" || api.MethodRouting || len(api.Attached) > 0 {
		return DesiredEntry{}, fmt.Errorf("cloudgear config: %s: API Gateway on gcp serves the router directly; a CDN, method routing and attached origins are not supported", api.Domain)
	}
	cap, err := capability(api.Provider, "api")
	if err != nil {
		return DesiredEntry{}, err
	}
	region := cfg.Region
	if option := optionOf(api.Options, "region"); option != "" {
		region = option
	}
	if !slices.Contains(providers.APIGatewayRegions, region) {
		return DesiredEntry{}, fmt.Errorf("cloudgear config: %s: API Gateway is not available in %q; set the api option region to one of %v", api.Domain, region, providers.APIGatewayRegions)
	}
	type route struct{ key, function string }
	var list []route
	var deps []string
	for i := range cfg.Function {
		fn := &cfg.Function[i]
		if len(fn.Route) == 0 {
			continue
		}
		if fn.Type != "@gcp.CloudFunction" {
			return DesiredEntry{}, fmt.Errorf(`cloudgear config: %s: API Gateway on gcp serves Cloud Functions only, but "%s" is %s`, api.Domain, fn.Name, fn.Type)
		}
		deps = append(deps, state.Key(fn.Type, fn.Name))
		for _, r := range fn.Route {
			method := r.Method
			if method == "*" {
				method = "ANY"
			}
			list = append(list, route{method + " " + r.Path, fn.PhysicalName})
		}
	}
	if len(list) == 0 {
		return DesiredEntry{}, fmt.Errorf("cloudgear config: %s: API Gateway needs at least one route", api.Domain)
	}
	if err := sortLocale(list, func(r route) string { return r.key }); err != nil {
		return DesiredEntry{}, err
	}
	out := jsonx.Array{}
	for _, r := range list {
		out = append(out, obj(m("key", str(r.key)), m("function", str(r.function))))
	}
	members := []jsonx.Member{m("domain", str(api.Domain)), m("region", str(region)), m("routes", out)}
	members = append(members, optionsMember(api.Options)...)
	return DesiredEntry{Kind: "resource", Type: cap.Type, Name: api.Domain, PhysicalName: api.Domain, Spec: obj(members...), Source: api, Deps: deps, Refresh: true}, nil
}
