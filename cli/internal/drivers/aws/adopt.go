package aws

import (
	"github.com/elaous/cloudgear/cli/internal/apply"
	"github.com/elaous/cloudgear/cli/internal/jsonx"
)

var (
	_ apply.Adopter = s3Driver{}
	_ apply.Adopter = lambdaDriver{}
	_ apply.Adopter = scheduleDriver{}
	_ apply.Adopter = certificateDriver{}
	_ apply.Adopter = cloudFrontDriver{}
	_ apply.Adopter = ecrDriver{}
	_ apply.Adopter = kinesisDriver{}
	_ apply.Adopter = instanceDriver{}
	_ apply.Adopter = elastiCacheDriver{}
)

// withoutAllowDestroy keeps adoption from granting deletion; the next apply records allow_destroy.
func withoutAllowDestroy(spec jsonx.Object) jsonx.Object {
	var kept, rest jsonx.Object
	for _, m := range specOptions(spec) {
		if m.Key != "allow_destroy" {
			kept = append(kept, m)
		}
	}
	for _, m := range spec {
		if m.Key != "options" {
			rest = append(rest, m)
		}
	}
	if len(kept) > 0 {
		rest = append(rest, jsonx.Member{Key: "options", Value: kept})
	}
	return rest
}

// differing records the lookup without a spec, so the next plan shows the change.
func differing(name string, outputs apply.Outputs, note string) *apply.Adopted {
	return &apply.Adopted{Outputs: outputs, Spec: jsonx.Object{}.Set("physical_name", jsonx.String(name)), Notes: []string{note}}
}
