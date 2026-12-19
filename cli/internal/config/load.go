package config

import (
	"fmt"
	"regexp"
	"strings"
)

var (
	replacedHost   = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]*[a-z0-9])?(\.[a-z0-9]([a-z0-9-]*[a-z0-9])?)*$`)
	replacedRegion = regexp.MustCompile(`^[a-z]{2,5}(-[a-z]+)+-\d$`)
)

// Load replaces the ${NAME} references in a config text, decodes it, and checks what only the replaced values
// reveal: hostnames, zones, regions and secret paths.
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
		if err := checkHost(d.domain, d.zone); err != nil {
			return err
		}
	}
	for _, r := range regions(cfg) {
		if cfg.Provider == "aws" && r != "" && !replacedRegion.MatchString(r) {
			return fmt.Errorf("cloudgear config: %q is not an AWS region such as \"eu-west-1\"", r)
		}
	}
	for _, p := range secretPaths(cfg) {
		if err := checkSecretPath(p); err != nil {
			return err
		}
	}
	return nil
}

type hostPair struct{ domain, zone string }

func hostPairs(cfg *Config) []hostPair {
	var out []hostPair
	for _, c := range cfg.Certificate {
		out = append(out, hostPair{c.Domain, c.DNS.Zone})
	}
	for _, c := range cfg.CDN {
		out = append(out, hostPair{c.Domain, ""})
	}
	if cfg.API != nil {
		out = append(out, hostPair{cfg.API.Domain, ""})
	}
	for _, m := range cfg.Mailer {
		out = append(out, hostPair{m.Domain, m.DNS.Zone})
	}
	return out
}

func checkHost(domain, zone string) error {
	base := strings.TrimPrefix(domain, "*.")
	for _, h := range []string{base, zone} {
		if h != "" && (len(h) > 253 || !replacedHost.MatchString(h)) {
			return fmt.Errorf("cloudgear config: %q must be a lowercase host name without a trailing dot", h)
		}
	}
	if zone != "" && base != zone && !strings.HasSuffix(base, "."+zone) {
		return fmt.Errorf("cloudgear config: domain %q is not inside zone %q", domain, zone)
	}
	return nil
}

func regions(cfg *Config) []string {
	out := []string{cfg.Region}
	for _, c := range cfg.Certificate {
		out = append(out, c.Region)
	}
	for _, f := range cfg.Function {
		for _, s := range f.Secret {
			if s.Provider == "aws" {
				out = append(out, s.Region)
			}
		}
	}
	return out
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
