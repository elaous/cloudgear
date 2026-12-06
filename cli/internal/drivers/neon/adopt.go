package neon

import (
	"context"
	"fmt"
	"strings"

	"github.com/elaous/cloudgear/cli/internal/apply"
	"github.com/elaous/cloudgear/cli/internal/jsonx"
	"github.com/elaous/cloudgear/cli/internal/plan"
)

var _ apply.Adopter = (*database)(nil)

// withoutAllowDestroy keeps adoption from granting deletion; the next apply records allow_destroy.
func withoutAllowDestroy(spec jsonx.Object) jsonx.Object {
	var kept, rest jsonx.Object
	options, _ := spec.MustGet("options").(jsonx.Object)
	for _, m := range options {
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

// Adopt is read only; a project that differs is recorded without its spec.
func (d *database) Adopt(ctx context.Context, entry plan.DesiredEntry, _ apply.DriverContext, _ apply.AdoptHint) (*apply.Adopted, error) {
	found, err := d.api.findByName(ctx, entry.PhysicalName)
	if err != nil || found == nil {
		return nil, err
	}
	problems := differences(*found, wantedOf(entry))
	if len(problems) > 0 {
		return &apply.Adopted{
			Outputs: outputsOf(*found),
			Spec:    jsonx.Object{}.Set("physical_name", jsonx.String(entry.PhysicalName)),
			Notes:   []string{fmt.Sprintf(`Neon project "%s": %s; apply cannot change that, so update setup.ts to match`, entry.PhysicalName, strings.Join(problems, " and "))},
		}, nil
	}
	return &apply.Adopted{Outputs: outputsOf(*found), Spec: withoutAllowDestroy(entry.Spec)}, nil
}
