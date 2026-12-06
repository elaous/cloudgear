package aws

import (
	"context"
	"fmt"
	"strings"

	"github.com/elaous/cloudgear/cli/internal/apply"
	"github.com/elaous/cloudgear/cli/internal/plan"
)

// Adopt is read only; an instance that differs is recorded without its spec.
func (d instanceDriver) Adopt(ctx context.Context, entry plan.DesiredEntry, _ apply.DriverContext, _ apply.AdoptHint) (*apply.Adopted, error) {
	live, err := d.findByName(ctx, entry.PhysicalName)
	if err != nil || live == nil {
		return nil, err
	}
	problems := instanceDifferences(live, optionMap(entry.Spec))
	if len(problems) > 0 {
		return differing(entry.PhysicalName, instanceOutputs(live), fmt.Sprintf(`instance "%s": %s; AWS cannot change that without replacing it`, entry.PhysicalName, strings.Join(problems, "; "))), nil
	}
	return &apply.Adopted{Outputs: instanceOutputs(live), Spec: withoutAllowDestroy(entry.Spec)}, nil
}
