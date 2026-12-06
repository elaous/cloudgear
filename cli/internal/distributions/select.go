// Package distributions picks, invalidates and dumps the CDNs a project has deployed (src/cdnselect.ts,
// src/dumpdistributions.ts, invalidateDistribution in src/deploy/aws/cloudfront.ts).
package distributions

import (
	"fmt"
	"sort"
	"strings"

	"github.com/elaous/cloudgear/cli/internal/config"
	"github.com/elaous/cloudgear/cli/internal/jsonx"
	"github.com/elaous/cloudgear/cli/internal/state"
)

// Output is a string output of an entry; absent or non-string outputs read as "".
func Output(e state.Entry, key string) string {
	if v, ok := e.Outputs.Get(key); ok {
		if s, ok := v.(jsonx.String); ok {
			return string(s)
		}
	}
	return ""
}

// Sites lists the deployed non-router distributions still declared in the config.
func Sites(cfg *config.Config, st *state.State) []state.Entry {
	declared := map[string]bool{}
	for _, cdn := range cfg.CDN {
		declared[cdn.Domain] = true
	}
	var found []state.Entry
	for _, e := range st.Entries {
		deployed := (e.Type == "@aws.CloudFront" && Output(e, "id") != "") || (e.Type == "@gcp.CloudCdn" && Output(e, "url_map") != "")
		if !deployed || (cfg.API != nil && e.Name == cfg.API.Domain) {
			continue
		}
		if bucket, isString := e.Spec.MustGet("bucket").(jsonx.String); isString && bucket == "" {
			continue
		}
		if len(declared) == 0 || declared[e.Name] {
			found = append(found, e)
		}
	}
	return found
}

// Pick chooses the distribution to act on: the one named, or the only one.
func Pick(sites []state.Entry, domain string) (state.Entry, error) {
	if len(sites) == 0 {
		return state.Entry{}, fmt.Errorf("No CDN has been deployed; run `cloudgear apply` first")
	}
	names := make([]string, len(sites))
	for i, e := range sites {
		names[i] = e.Name
	}
	sort.Strings(names)
	if domain != "" {
		for _, e := range sites {
			if e.Name == domain {
				return e, nil
			}
		}
		return state.Entry{}, fmt.Errorf(`No site CDN is deployed on "%s" (deployed: %s); the router's distribution cannot be invalidated here`, domain, strings.Join(names, ", "))
	}
	if len(sites) > 1 {
		return state.Entry{}, fmt.Errorf("Several CDNs are deployed; choose one with --domain (%s)", strings.Join(names, ", "))
	}
	return sites[0], nil
}
