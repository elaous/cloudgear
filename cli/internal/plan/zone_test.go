package plan

import (
	"strings"
	"testing"

	"github.com/elaous/cloudgear/cli/internal/config"
	"github.com/elaous/cloudgear/cli/internal/state"
)

const zoneConfig = `project: "p"
provider: "aws"
region: "eu-west-1"
dns_zone { provider: "aws" name: "example.com" }
dns_zone { provider: "aws" name: "another.org" }
certificate { provider: "aws" domain: "a.example.com" dns { provider: "aws" domain: "a.example.com" zone: "example.com" } usage: "cdn" region: "us-east-1" }
certificate { provider: "aws" domain: "b.unmanaged.net" dns { provider: "aws" domain: "b.unmanaged.net" zone: "unmanaged.net" } usage: "cdn" region: "us-east-1" }
mailer { provider: "aws" domain: "mail.example.com" dns { provider: "aws" domain: "mail.example.com" zone: "example.com" } from: "noreply@mail.example.com" }
`

func decodeZoneConfig(t *testing.T, text string) *config.Config {
	t.Helper()
	cfg, err := config.Decode(text)
	if err != nil {
		t.Fatal(err)
	}
	return cfg
}

func TestZonesAreEntriesAndTheirUsersDependOnThem(t *testing.T) {
	entries, err := DesiredEntries(decodeZoneConfig(t, zoneConfig), state.New("p", "aws"))
	if err != nil {
		t.Fatal(err)
	}
	byName := map[string]DesiredEntry{}
	for _, e := range entries {
		byName[e.Type+" "+e.Name] = e
	}
	for _, zone := range []string{"example.com", "another.org"} {
		if _, ok := byName["@aws.Route53Zone "+zone]; !ok {
			t.Errorf("no entry for zone %s", zone)
		}
	}
	want := state.Key("@aws.Route53Zone", "example.com")
	for _, name := range []string{"@aws.Certificate a.example.com", "@aws.SES mail.example.com"} {
		if deps := byName[name].Deps; len(deps) != 1 || deps[0] != want {
			t.Errorf("%s depends on %v, want [%s]", name, deps, want)
		}
	}
	if deps := byName["@aws.Certificate b.unmanaged.net"].Deps; deps != nil {
		t.Errorf("a certificate in an unmanaged zone has no dependencies, got %v", deps)
	}
}

func TestZonesAreDeletedAfterWhatDependsOnThem(t *testing.T) {
	zone := state.Key("@aws.Route53Zone", "example.com")
	cert := state.Key("@aws.Certificate", "a.example.com")
	current := &state.State{Project: "p", Provider: "aws", Entries: []state.Entry{
		{Key: zone, Kind: "resource", Type: "@aws.Route53Zone", Name: "example.com", PhysicalName: "example.com", Deps: []string{}},
		{Key: cert, Kind: "resource", Type: "@aws.Certificate", Name: "a.example.com", PhysicalName: "a.example.com", Deps: []string{zone}},
	}}
	actions, err := Plan(decodeZoneConfig(t, "project: \"p\"\nprovider: \"aws\"\nregion: \"eu-west-1\"\n"), current)
	if err != nil {
		t.Fatal(err)
	}
	var order []string
	for _, a := range actions {
		if a.Op == Delete {
			order = append(order, a.Key)
		}
	}
	if len(order) != 2 || order[0] != cert || order[1] != zone {
		t.Fatalf("delete order %v, want the certificate before the zone", order)
	}
	if text := Format(actions); !strings.Contains(text, "Route53Zone") {
		t.Fatalf("the plan does not show the zone:\n%s", text)
	}
}
