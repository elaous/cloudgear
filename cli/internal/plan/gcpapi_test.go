package plan

import (
	"strings"
	"testing"

	"github.com/elaous/cloudgear/cli/internal/config"
	"github.com/elaous/cloudgear/cli/internal/jsonx"
	"github.com/elaous/cloudgear/cli/internal/state"
)

func gatewayConfig(api config.API) *config.Config {
	fn := config.Function{Name: "api", PhysicalName: "proj-api", Type: "@gcp.CloudFunction", Runtime: "nodejs22", Route: []config.Route{{Method: "GET", Path: "/items/{id}"}, {Method: "*", Path: "/x"}}}
	api.Provider, api.Domain = "gcp", "api.example.com"
	return &config.Config{Project: "proj", Provider: "gcp", Region: "us-central1", Authenticated: "iam", Function: []config.Function{fn}, API: &api}
}

func TestGCPAPIIsAnApiGatewayEntryThatDependsOnItsFunctions(t *testing.T) {
	entries, err := DesiredEntries(gatewayConfig(config.API{Options: []config.KV{{Key: "project", Value: "other-123"}}}), state.New("proj", "gcp"))
	if err != nil {
		t.Fatal(err)
	}
	gateway := entries[len(entries)-1]
	if gateway.Type != "@gcp.ApiGateway" || gateway.Name != "api.example.com" || !gateway.Refresh || len(gateway.Deps) != 1 || gateway.Deps[0] != state.Key("@gcp.CloudFunction", "api") {
		t.Fatalf("got %+v", gateway)
	}
	if region, _ := gateway.Spec.Get("region"); jsonx.MarshalCompact(region) != `"us-central1"` {
		t.Fatalf("region %v", region)
	}
}

func TestGCPAPIRefusals(t *testing.T) {
	cases := map[string]struct {
		mutate func(*config.Config)
		want   string
	}{
		"cdn":       {func(c *config.Config) { c.API.Via = "cloudfront" }, "serves the router directly"},
		"region":    {func(c *config.Config) { c.Region = "europe-west3" }, "not available in"},
		"override":  {func(c *config.Config) { c.API.Options = []config.KV{{Key: "region", Value: "mars-1"}} }, "must be one of"},
		"no routes": {func(c *config.Config) { c.Function[0].Route = nil }, "at least one route"},
		"segment":   {func(c *config.Config) { c.Function[0].Route[0].Path = "/a-{id}" }, "whole segment"},
		"repeated":  {func(c *config.Config) { c.Function[0].Route[0].Path = "/a/{id}/b/{id}" }, "repeats the parameter"},
		"same path": {func(c *config.Config) {
			c.Function[0].Route = append(c.Function[0].Route, config.Route{Method: "POST", Path: "/items/{x}"})
		}, "differ only in a parameter name"},
		"method": {func(c *config.Config) { c.Function[0].Route[0].Method = "TRACE" }, "cannot serve the method TRACE"},
		"other":  {func(c *config.Config) { c.Function[0].Type = "@aws.Lambda" }, "Cloud Functions only"},
	}
	for name, c := range cases {
		cfg := gatewayConfig(config.API{})
		c.mutate(cfg)
		if _, err := DesiredEntries(cfg, state.New("proj", "gcp")); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: got %v", name, err)
		}
	}
}

func TestGCPAPIBlockDecodesAndPlans(t *testing.T) {
	cfg, err := config.Decode(`project: "proj"
provider: "gcp"
region: "us-central1"
authenticated: "iam"
function {
  name: "api"
  type: "@gcp.CloudFunction"
  physical_name: "proj-api"
  runtime: "nodejs22"
  memory_mb: 256
  timeout_s: 30
  source { file: "api.ts" export: "handler" }
  bundle { path: "api.mjs" sha256: "abc" }
  route { method: "GET" path: "/items/{id}" name: "items" }
}
api { provider: "gcp" domain: "api.example.com" options { key: "project" value: "other-123" } }
`)
	if err != nil {
		t.Fatal(err)
	}
	entries, err := DesiredEntries(cfg, state.New("proj", "gcp"))
	if err != nil {
		t.Fatal(err)
	}
	if last := entries[len(entries)-1]; last.Type != "@gcp.ApiGateway" {
		t.Fatalf("got %s", last.Type)
	}
}
