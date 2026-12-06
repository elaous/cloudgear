package aws

import (
	"context"
	"fmt"
	"strings"

	"github.com/elaous/cloudgear/cli/internal/apply"
	"github.com/elaous/cloudgear/cli/internal/plan"
)

// Adopt is read only; a cache that differs is recorded without its spec.
func (d elastiCacheDriver) Adopt(ctx context.Context, entry plan.DesiredEntry, _ apply.DriverContext, _ apply.AdoptHint) (*apply.Adopted, error) {
	found, err := d.find(ctx, entry.PhysicalName)
	if err != nil || found == nil {
		return nil, err
	}
	engine, nodeType := cacheWanted(optionMap(entry.Spec))
	problems := cacheDifferences(found, engine, nodeType)
	outputs := cacheOutputs(entry.PhysicalName, found, nil)
	if found.status != "available" {
		problems = append(problems, fmt.Sprintf("it is %s, so it has no endpoint yet; apply will wait for it", found.status))
	}
	if len(problems) > 0 {
		return differing(entry.PhysicalName, outputs, fmt.Sprintf(`cache "%s": %s; AWS cannot change that in place`, entry.PhysicalName, strings.Join(problems, "; "))), nil
	}
	return &apply.Adopted{Outputs: outputs, Spec: withoutAllowDestroy(entry.Spec)}, nil
}
