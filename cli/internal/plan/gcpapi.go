package plan

import (
	"fmt"
	"regexp"
	"slices"
	"strings"

	"github.com/elaous/cloudgear/cli/internal/config"
	"github.com/elaous/cloudgear/cli/internal/jsonx"
	"github.com/elaous/cloudgear/cli/internal/providers"
	"github.com/elaous/cloudgear/cli/internal/state"
)

var (
	gatewayMethods   = []string{"GET", "PUT", "POST", "DELETE", "OPTIONS", "HEAD", "PATCH", "ANY"}
	gatewaySegment   = regexp.MustCompile(`^\{[A-Za-z_][A-Za-z0-9_]*\}$`)
	gatewayHasBraces = regexp.MustCompile(`[{}]`)
)

// checkGatewayRoute refuses what an OpenAPI 2.0 operation cannot express.
func checkGatewayRoute(domain, function, method, path string) error {
	if !slices.Contains(gatewayMethods, method) {
		return fmt.Errorf(`cloudgear config: %s: API Gateway cannot serve the method %s of "%s"`, domain, method, function)
	}
	var seen []string
	for _, segment := range strings.Split(path, "/") {
		if !gatewayHasBraces.MatchString(segment) {
			continue
		}
		if !gatewaySegment.MatchString(segment) {
			return fmt.Errorf(`cloudgear config: %s: API Gateway path parameters must fill a whole segment, but "%s" of "%s" does not`, domain, segment, function)
		}
		if slices.Contains(seen, segment) {
			return fmt.Errorf(`cloudgear config: %s: the path "%s" of "%s" repeats the parameter %s`, domain, path, function, segment)
		}
		seen = append(seen, segment)
	}
	return nil
}

// pathShape hides parameter names: /a/{id} and /a/{x} are one OpenAPI path.
func pathShape(path string) string {
	segments := strings.Split(path, "/")
	for i, segment := range segments {
		if gatewaySegment.MatchString(segment) {
			segments[i] = "{}"
		}
	}
	return strings.Join(segments, "/")
}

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
			if err := checkGatewayRoute(api.Domain, fn.Name, method, r.Path); err != nil {
				return DesiredEntry{}, err
			}
			list = append(list, route{method + " " + r.Path, fn.PhysicalName})
		}
	}
	shapes := map[string]string{}
	for _, r := range list {
		_, path, _ := strings.Cut(r.key, " ")
		if other, ok := shapes[pathShape(path)]; ok && other != path {
			return DesiredEntry{}, fmt.Errorf(`cloudgear config: %s: the paths "%s" and "%s" differ only in a parameter name, which API Gateway reads as one path`, api.Domain, other, path)
		}
		shapes[pathShape(path)] = path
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
