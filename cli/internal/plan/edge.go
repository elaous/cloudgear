package plan

import (
	"fmt"
	"sort"

	"github.com/elaous/cloudgear/cli/internal/config"
	"github.com/elaous/cloudgear/cli/internal/jsonx"
	"github.com/elaous/cloudgear/cli/internal/routes"
	"github.com/elaous/cloudgear/cli/internal/state"
)

// gcpCertificateProject is the project the CDN of a certificate lives in: that of its bucket.
func gcpCertificateProject(cfg *config.Config, domain string) (string, error) {
	var projects []string
	for _, c := range cfg.CDN {
		certificate := c.Certificate
		if certificate == "" {
			certificate = c.Domain
		}
		if certificate != domain {
			continue
		}
		project := ""
		for _, r := range cfg.Resource {
			if r.Name == c.Bucket {
				project = optionOf(r.Options, "project")
				break
			}
		}
		found := false
		for _, p := range projects {
			found = found || p == project
		}
		if !found {
			projects = append(projects, project)
		}
	}
	if len(projects) > 1 {
		return "", fmt.Errorf("cloudgear config: the CDNs that share the certificate for %s have buckets in different projects", domain)
	}
	if len(projects) == 0 {
		return "", nil
	}
	return projects[0], nil
}

func optionOf(options []config.KV, key string) string {
	for _, kv := range options {
		if kv.Key == key {
			return kv.Value
		}
	}
	return ""
}

func hasOption(options []config.KV, key string) bool {
	for _, kv := range options {
		if kv.Key == key {
			return true
		}
	}
	return false
}

func dnsMembers(c *config.Certificate) []jsonx.Member { return dnsOfMembers(c.DNS) }

func dnsOfMembers(dns config.DNS) []jsonx.Member {
	out := []jsonx.Member{m("dns_provider", str(dns.Provider)), m("dns_zone", str(dns.Zone))}
	if dns.Token != nil {
		out = append(out, m("dns_token", secretRef(*dns.Token)))
	}
	return out
}

// zoneEntries are the hosted zones cloudgear creates; records and identities in them wait for the zone.
func zoneEntries(cfg *config.Config) ([]DesiredEntry, error) {
	var entries []DesiredEntry
	for i := range cfg.DNSZone {
		zone := &cfg.DNSZone[i]
		cap, err := capability(zone.Provider, "dns")
		if err != nil {
			return nil, err
		}
		entries = append(entries, DesiredEntry{Kind: "resource", Type: cap.Type, Name: zone.Name, PhysicalName: zone.Name, Spec: obj(m("zone", str(zone.Name))), Source: zone})
	}
	return entries, nil
}

func zoneDeps(cfg *config.Config, dns config.DNS) []string {
	for _, zone := range cfg.DNSZone {
		if zone.Provider == dns.Provider && zone.Name == dns.Zone {
			if cap, err := capability(zone.Provider, "dns"); err == nil {
				return []string{state.Key(cap.Type, zone.Name)}
			}
		}
	}
	return nil
}

// mailerEntries are the SES identities: one per Mailer, verified through the records written in its DNS zone.
func mailerEntries(cfg *config.Config) ([]DesiredEntry, error) {
	var entries []DesiredEntry
	for i := range cfg.Mailer {
		mailer := &cfg.Mailer[i]
		cap, err := capability(mailer.Provider, "mail")
		if err != nil {
			return nil, err
		}
		region := mailer.Region
		if region == "" {
			region = cfg.Region
		}
		members := []jsonx.Member{m("domain", str(mailer.Domain)), m("region", str(region)), m("from", str(mailer.From))}
		if mailer.MailFromSubdomain != "" {
			members = append(members, m("mail_from_subdomain", str(mailer.MailFromSubdomain)))
		}
		if mailer.DmarcPolicy != "" {
			members = append(members, m("dmarc_policy", str(mailer.DmarcPolicy)))
		}
		if mailer.ConfigurationSet != "" {
			members = append(members, m("configuration_set", str(mailer.ConfigurationSet)))
		}
		members = append(members, optionsMember(mailer.Options)...)
		members = append(members, dnsOfMembers(mailer.DNS)...)
		entries = append(entries, DesiredEntry{Kind: "resource", Type: cap.Type, Name: mailer.Domain, PhysicalName: mailer.Domain, Spec: obj(members...), Source: mailer, Deps: zoneDeps(cfg, mailer.DNS)})
	}
	return entries, nil
}

func edgeEntries(cfg *config.Config, resources map[string]*config.Resource, physicalOf func(string) (string, error)) ([]DesiredEntry, error) {
	var entries []DesiredEntry
	certificates := map[string]*config.Certificate{}
	for i := range cfg.Certificate {
		certificates[cfg.Certificate[i].Domain] = &cfg.Certificate[i]
	}
	certificateKeyOf := func(domain, what string) (string, error) {
		c, ok := certificates[domain]
		if !ok {
			return "", fmt.Errorf(`cloudgear config: %s needs a certificate for "%s"`, what, domain)
		}
		if c.Usage != what {
			return "", fmt.Errorf(`cloudgear config: the certificate for "%s" must have usage "%s"`, domain, what)
		}
		cap, err := capability(c.Provider, "cdn")
		if err != nil {
			return "", err
		}
		return state.Key(cap.Certificate, domain), nil
	}

	for i := range cfg.Certificate {
		c := &cfg.Certificate[i]
		cap, err := capability(c.Provider, "cdn")
		if err != nil {
			return nil, err
		}
		if c.Provider == "gcp" && (c.Usage == "api" || c.Region != "") {
			return nil, fmt.Errorf("cloudgear config: the gcp certificate for %s is global and only serves a CDN", c.Domain)
		}
		if c.Provider == "aws" && c.Usage == "cdn" && c.Region != "" && c.Region != CloudFrontRegion {
			return nil, fmt.Errorf("cloudgear config: the certificate for %s serves a CDN, so it must be in %s", c.Domain, CloudFrontRegion)
		}
		if c.Usage == "api" && c.Region != "" && c.Region != cfg.Region {
			return nil, fmt.Errorf("cloudgear config: the certificate for %s serves the API, so it must be in the function region", c.Domain)
		}
		members := []jsonx.Member{m("domain", str(c.Domain)), m("for_endpoint", jsonx.Bool(c.Usage != ""))}
		if c.Provider == "gcp" {
			project, err := gcpCertificateProject(cfg, c.Domain)
			if err != nil {
				return nil, err
			}
			members = append(members, m("project", str(project)))
		}
		region := c.Region
		switch {
		case c.Provider == "gcp":
			region = GlobalRegion
		case region == "" && c.Usage == "api":
			region = cfg.Region
		case region == "":
			region = CloudFrontRegion
		}
		members = append(members, m("region", str(region)))
		members = append(members, optionsMember(c.Options)...)
		members = append(members, dnsMembers(c)...)
		entries = append(entries, DesiredEntry{Kind: "resource", Type: cap.Certificate, Name: c.Domain, PhysicalName: c.Domain, Spec: obj(members...), Source: c, Deps: zoneDeps(cfg, c.DNS)})
	}

	for i := range cfg.CDN {
		cdn := &cfg.CDN[i]
		certificateDomain := cdn.Certificate
		if certificateDomain == "" {
			certificateDomain = cdn.Domain
		}
		if !wildcardCovers(certificateDomain, cdn.Domain) {
			return nil, fmt.Errorf(`cloudgear config: the certificate "%s" does not cover the CDN's domain "%s"`, certificateDomain, cdn.Domain)
		}
		certificate := certificates[certificateDomain]
		certificateKey, err := certificateKeyOf(certificateDomain, "cdn")
		if err != nil {
			return nil, err
		}
		cap, err := capability(cdn.Provider, "cdn")
		if err != nil {
			return nil, err
		}
		bucket, ok := resources[cdn.Bucket]
		if !ok {
			return nil, fmt.Errorf(`cloudgear config: cdn bucket "%s" is not a declared resource`, cdn.Bucket)
		}
		if cdn.Provider == "gcp" {
			for j := range cfg.CDN {
				other := &cfg.CDN[j]
				if other != cdn && other.Provider == "gcp" && other.Bucket == cdn.Bucket {
					return nil, fmt.Errorf(`cloudgear config: the gcp CDNs "%s" and "%s" serve the same bucket "%s"; give each its own`, cdn.Domain, other.Domain, cdn.Bucket)
				}
			}
			if cdn.Path != "" {
				return nil, fmt.Errorf(`cloudgear config: the gcp CDN "%s" serves the root of its bucket; remove the path "%s"`, cdn.Domain, cdn.Path)
			}
		}
		bucketProvider, err := providerOfType(bucket.Type)
		if err != nil {
			return nil, err
		}
		if bucketProvider != cdn.Provider {
			return nil, fmt.Errorf(`cloudgear config: the %s CDN "%s" serves bucket "%s", which is a %s`, cdn.Provider, cdn.Domain, cdn.Bucket, bucket.Type)
		}
		if certificate.Provider != cdn.Provider {
			return nil, fmt.Errorf(`cloudgear config: the %s CDN "%s" uses a %s certificate`, cdn.Provider, cdn.Domain, certificate.Provider)
		}
		if cdn.Provider == "gcp" && optionOf(bucket.Options, "public_read") != "true" {
			return nil, fmt.Errorf(`cloudgear config: the gcp CDN "%s" makes bucket "%s" public; set options public_read "true" on the bucket`, cdn.Domain, cdn.Bucket)
		}
		bucketPhysical, err := physicalOf(cdn.Bucket)
		if err != nil {
			return nil, err
		}
		members := []jsonx.Member{m("domain", str(cdn.Domain))}
		if certificateDomain != cdn.Domain {
			members = append(members, m("certificate_domain", str(certificateDomain)))
		}
		members = append(members, dnsMembers(certificate)...)
		members = append(members, m("bucket", str(bucketPhysical)), m("bucket_region", str(bucket.Region)), m("path", str(cdn.Path)))
		if cdn.Provider == "gcp" {
			members = append(members, m("project", str(optionOf(bucket.Options, "project"))))
		}
		members = append(members, optionsMember(cdn.Options)...)
		if cdn.Provider != "gcp" {
			attached, err := attachedSpec(cdn.Attached, cdn.Domain, nil)
			if err != nil {
				return nil, err
			}
			members = append(members, attached...)
		}
		entries = append(entries, DesiredEntry{
			Kind: "resource", Type: cap.Type, Name: cdn.Domain, PhysicalName: cdn.Domain, Spec: obj(members...), Source: cdn,
			Deps: []string{certificateKey, state.Key(bucket.Type, bucket.Name)}, Refresh: cdn.Provider == "gcp",
		})
	}

	if api := cfg.API; api != nil && api.Provider == "gcp" {
		entry, err := gcpAPIEntry(cfg, api)
		if err != nil {
			return nil, err
		}
		entries = append(entries, entry)
	} else if api != nil && api.Via == "cloudfront" {
		certificateDomain := api.Certificate
		if certificateDomain == "" {
			certificateDomain = api.Domain
		}
		if !wildcardCovers(certificateDomain, api.Domain) {
			return nil, fmt.Errorf(`cloudgear config: the certificate "%s" does not cover the API's domain "%s"`, certificateDomain, api.Domain)
		}
		certificate := certificates[certificateDomain]
		certificateKey, err := certificateKeyOf(certificateDomain, "cdn")
		if err != nil {
			return nil, err
		}
		var routed []*config.Function
		var edge []routes.Route
		var openFunctions []string
		for i := range cfg.Function {
			if fn := &cfg.Function[i]; len(fn.Route) > 0 {
				routed = append(routed, fn)
				if fn.OpenURL {
					openFunctions = append(openFunctions, fn.PhysicalName)
				}
				for _, r := range fn.Route {
					edge = append(edge, routes.Route{Method: r.Method, Path: r.Path, Function: fn.PhysicalName})
				}
			}
		}
		if api.MethodRouting && len(edge) == 0 {
			return nil, fmt.Errorf("cloudgear config: %s: method routing needs at least one route", api.Domain)
		}
		if !api.MethodRouting {
			conflicts, err := routes.Conflicts(edge)
			if err != nil {
				return nil, &Unsupported{err.Error()}
			}
			if len(conflicts) > 0 {
				return nil, fmt.Errorf("cloudgear config: paths reach different functions, which CloudFront cannot tell apart; regenerate the config with the current CLI")
			}
		}
		cap, err := capability(api.Provider, "cdn")
		if err != nil {
			return nil, err
		}
		members := []jsonx.Member{m("domain", str(api.Domain))}
		if certificateDomain != api.Domain {
			members = append(members, m("certificate_domain", str(certificateDomain)))
		}
		members = append(members, dnsMembers(certificate)...)
		members = append(members, m("bucket", str("")), m("bucket_region", str("")), m("path", str("")))
		members = append(members, optionsMember(api.Options)...)
		if len(openFunctions) > 0 {
			sort.Strings(openFunctions)
			members = append(members, m("open_functions", strs(openFunctions)))
		}
		var ownPatterns []string
		if api.MethodRouting {
			type route struct{ method, path, function string }
			list := make([]route, len(edge))
			for i, r := range edge {
				list[i] = route{r.Method, routes.Shape(r.Path), r.Function}
			}
			if err := sortLocale(list, func(r route) string { return r.path + " " + r.method }); err != nil {
				return nil, err
			}
			out := jsonx.Array{}
			for _, r := range list {
				out = append(out, obj(m("method", str(r.method)), m("path", str(r.path)), m("function", str(r.function))))
			}
			members = append(members, m("method_routes", out))
		} else {
			behaviors, err := routes.Behaviors(edge)
			if err != nil {
				return nil, &Unsupported{err.Error()}
			}
			out := jsonx.Array{}
			for _, b := range behaviors {
				out = append(out, obj(m("pattern", str(b.Pattern)), m("methods", strs(b.Methods)), m("function", str(b.Function))))
				ownPatterns = append(ownPatterns, b.Pattern)
			}
			members = append(members, m("behaviors", out))
		}
		attached, err := attachedSpec(api.Attached, api.Domain, ownPatterns)
		if err != nil {
			return nil, err
		}
		members = append(members, attached...)
		deps := []string{certificateKey}
		for _, fn := range routed {
			deps = append(deps, state.Key(fn.Type, fn.Name))
		}
		entries = append(entries, DesiredEntry{Kind: "resource", Type: cap.Type, Name: api.Domain, PhysicalName: api.Domain, Spec: obj(members...), Source: api, Deps: deps, Refresh: true})
	} else if api != nil {
		certificate := certificates[api.Domain]
		certificateKey, err := certificateKeyOf(api.Domain, "api")
		if err != nil {
			return nil, err
		}
		type route struct{ key, function string }
		var list []route
		var routed []*config.Function
		for i := range cfg.Function {
			fn := &cfg.Function[i]
			if len(fn.Route) == 0 {
				continue
			}
			routed = append(routed, fn)
			for _, r := range fn.Route {
				method := r.Method
				if method == "*" {
					method = "ANY"
				}
				list = append(list, route{method + " " + r.Path, fn.PhysicalName})
			}
		}
		cap, err := capability(api.Provider, "api")
		if err != nil {
			return nil, err
		}
		if err := sortLocale(list, func(r route) string { return r.key }); err != nil {
			return nil, err
		}
		out := jsonx.Array{}
		for _, r := range list {
			out = append(out, obj(m("key", str(r.key)), m("function", str(r.function))))
		}
		members := []jsonx.Member{m("domain", str(api.Domain)), m("region", str(cfg.Region))}
		members = append(members, dnsMembers(certificate)...)
		members = append(members, m("routes", out))
		deps := []string{certificateKey}
		for _, fn := range routed {
			deps = append(deps, state.Key(fn.Type, fn.Name))
		}
		entries = append(entries, DesiredEntry{Kind: "resource", Type: cap.Type, Name: api.Domain, PhysicalName: api.Domain, Spec: obj(members...), Source: api, Deps: deps, Refresh: true})
	}
	return entries, nil
}
