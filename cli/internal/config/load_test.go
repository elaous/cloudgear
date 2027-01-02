package config

import (
	"strings"
	"testing"
)

const certConfig = "project: \"p\"\nprovider: \"aws\"\ncertificate {\n  provider: \"aws\"\n  domain: \"${HOST}\"\n  dns {\n    provider: \"gandi\"\n    domain: \"${HOST}\"\n    zone: \"${ZONE}\"\n  }\n}\n"

func TestLoadChecksReplacedHostsAndZones(t *testing.T) {
	for name, tc := range map[string]struct {
		host, zone, want string
	}{
		"fine":         {"web.example.com", "example.com", ""},
		"mixed case":   {"Web.example.com", "example.com", "lowercase host name"},
		"trailing dot": {"web.example.com.", "example.com", "lowercase host name"},
		"one label":    {"localhost", "localhost", "lowercase host name"},
		"an address":   {"1.2.3.4", "1.2.3.4", "lowercase host name"},
		"outside zone": {"web.example.com", "other.org", "not inside zone"},
	} {
		t.Run(name, func(t *testing.T) {
			set := map[string]string{"HOST": tc.host, "ZONE": tc.zone}
			_, err := Load(certConfig, lookupFrom(set))
			if tc.want == "" && err != nil || tc.want != "" && (err == nil || !strings.Contains(err.Error(), tc.want)) {
				t.Fatalf("got %v", err)
			}
		})
	}
}

func TestLoadChecksReplacedRegions(t *testing.T) {
	text := "project: \"p\"\nprovider: \"aws\"\nregion: \"${R}\"\n"
	for name, tc := range map[string]struct{ region, want string }{
		"fine":       {"eu-west-1", ""},
		"bad region": {"mars", "region"},
		"upper case": {"EU-west-1", "region"},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := Load(text, lookupFrom(map[string]string{"R": tc.region}))
			if tc.want == "" && err != nil && strings.Contains(err.Error(), "region") || tc.want != "" && (err == nil || !strings.Contains(err.Error(), tc.want)) {
				t.Fatalf("got %v", err)
			}
		})
	}
}

func TestLoadRejectsAWildcardWhereTheGeneratorDoes(t *testing.T) {
	text := "project: \"p\"\nprovider: \"aws\"\ncdn {\n  provider: \"aws\"\n  domain: \"${H}\"\n  bucket: \"b\"\n  path: \"\"\n}\n"
	if _, err := Load(text, lookupFrom(map[string]string{"H": "*.example.com"})); err == nil {
		t.Fatal("a wildcard CDN domain must be rejected")
	}
}

func TestReadKeepsReferencesThatDecodeChecks(t *testing.T) {
	text := `project: "a" provider: "aws" function { name: "f" type: "t" physical_name: "f" runtime: "r" source { file: "a" export: "f" } bundle { path: "b" sha256: "s" } secret { region: "${R}" path: "/app/${STAGE}" name: "TOKEN" } }`
	cfg, err := Read(text)
	if err != nil {
		t.Fatal(err)
	}
	if s := cfg.Function[0].Secret[0]; s.Path != "/app/${STAGE}" || s.Region != "${R}" {
		t.Errorf("secret = %+v", s)
	}
	if _, err := Decode(text); err == nil {
		t.Error("Decode accepted an unfilled reference")
	}
}
