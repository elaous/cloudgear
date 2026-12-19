package config

import (
	"fmt"
	"regexp"
	"strings"
)

var (
	replacedHost      = regexp.MustCompile(`^(?:[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?\.)+[a-z][a-z0-9-]{0,61}[a-z0-9]$`)
	replacedAWSRegion = regexp.MustCompile(`^[a-z]{2,5}(-[a-z]+)+-\d$`)
	replacedGCPRegion = regexp.MustCompile(`^[a-z]+-[a-z]+\d+$`)
)

// Load replaces the ${NAME} references in a config text, decodes it, and checks what only the replaced values
// reveal: hostnames, zones, regions, paths and secret paths.
func Load(text string, lookup func(string) (string, bool)) (*Config, error) {
	replaced, err := Expand(text, lookup)
	if err != nil {
		return nil, err
	}
	cfg, err := Decode(replaced)
	if err != nil {
		return nil, err
	}
	if replaced != text {
		if err := checkReplaced(cfg); err != nil {
			return nil, err
		}
	}
	return cfg, nil
}

func checkReplaced(cfg *Config) error {
	for _, d := range hostPairs(cfg) {
		if err := checkHost(d.domain, d.zone, d.wild); err != nil {
			return err
		}
	}
	for _, name := range zoneNames(cfg) {
		if err := checkHost(name, "", false); err != nil {
			return err
		}
	}
	for _, r := range regions(cfg) {
		if err := checkRegion(r.provider, r.region); err != nil {
			return err
		}
	}
	for _, c := range cfg.CDN {
		if err := checkPath(c.Path); err != nil {
			return err
		}
	}
	for _, p := range secretPaths(cfg) {
		if err := checkSecretPath(p); err != nil {
			return err
		}
	}
	return nil
}

type hostPair struct {
	domain, zone string
	wild         bool
}

func hostPairs(cfg *Config) []hostPair {
	var out []hostPair
	for _, c := range cfg.Certificate {
		out = append(out, hostPair{c.Domain, c.DNS.Zone, true}, hostPair{c.DNS.Domain, c.DNS.Zone, true})
	}
	for _, c := range cfg.CDN {
		out = append(out, hostPair{c.Domain, "", false}, hostPair{c.Certificate, "", true})
	}
	if cfg.API != nil {
		out = append(out, hostPair{cfg.API.Domain, "", false}, hostPair{cfg.API.Certificate, "", true})
	}
	for _, m := range cfg.Mailer {
		out = append(out, hostPair{m.Domain, m.DNS.Zone, false}, hostPair{m.DNS.Domain, m.DNS.Zone, false})
	}
	return out
}

func zoneNames(cfg *Config) []string {
	var out []string
	for _, z := range cfg.DNSZone {
		out = append(out, z.Name)
	}
	return out
}

func checkHost(domain, zone string, wild bool) error {
	base := domain
	if wild {
		base = strings.TrimPrefix(domain, "*.")
	}
	for _, h := range []string{base, zone} {
		if h != "" && (len(h) > 253 || !replacedHost.MatchString(h)) {
			return fmt.Errorf("cloudgear config: %q must be a lowercase host name without a trailing dot", h)
		}
	}
	if zone != "" && base != "" && base != zone && !strings.HasSuffix(base, "."+zone) {
		return fmt.Errorf("cloudgear config: domain %q is not inside zone %q", domain, zone)
	}
	return nil
}

type providerRegion struct{ provider, region string }

func regions(cfg *Config) []providerRegion {
	out := []providerRegion{{cfg.Provider, cfg.Region}}
	for _, c := range cfg.Certificate {
		out = append(out, providerRegion{c.Provider, c.Region})
	}
	for _, m := range cfg.Mailer {
		out = append(out, providerRegion{m.Provider, m.Region})
	}
	for _, r := range cfg.Resource {
		out = append(out, providerRegion{cfg.Provider, r.Region})
	}
	for _, f := range cfg.Function {
		for _, s := range f.Secret {
			out = append(out, providerRegion{s.Provider, s.Region})
		}
	}
	return out
}

func checkRegion(provider, region string) error {
	if region == "" {
		return nil
	}
	switch provider {
	case "aws":
		if !replacedAWSRegion.MatchString(region) {
			return fmt.Errorf("cloudgear config: %q is not an AWS region such as \"eu-west-1\"", region)
		}
	case "gcp":
		if !replacedGCPRegion.MatchString(region) {
			return fmt.Errorf("cloudgear config: %q is not a GCP region such as \"us-central1\"", region)
		}
	}
	return nil
}

func checkPath(path string) error {
	if strings.ContainsAny(path, "?*$") || strings.Contains(path, "..") {
		return fmt.Errorf("cloudgear config: path %q must not contain \"..\", \"?\", \"*\" or \"$\"", path)
	}
	return nil
}

func secretPaths(cfg *Config) []string {
	var out []string
	for _, f := range cfg.Function {
		for _, s := range f.Secret {
			if s.Path != "" {
				out = append(out, s.Path)
			}
		}
	}
	return out
}

func checkSecretPath(path string) error {
	prefix := strings.TrimRight(strings.TrimSuffix(path, "/*"), "/")
	segments := strings.Split(prefix, "/")
	bad := !strings.HasPrefix(prefix, "/") || len(segments) < 2 || len(segments) > 15
	for _, s := range segments[1:] {
		if !validName(s) {
			bad = true
		}
	}
	if bad {
		return fmt.Errorf("cloudgear config: invalid secret path %q: expected \"/segment/segment\" using letters, digits, \"_\", \".\" and \"-\"", path)
	}
	return nil
}
