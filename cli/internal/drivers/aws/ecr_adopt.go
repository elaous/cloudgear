package aws

import (
	"context"
	"fmt"
	"strings"

	"github.com/elaous/cloudgear/cli/internal/apply"
	"github.com/elaous/cloudgear/cli/internal/plan"
)

// Adopt is read only; a repository that differs is recorded without its spec.
func (d ecrDriver) Adopt(ctx context.Context, entry plan.DesiredEntry, _ apply.DriverContext, _ apply.AdoptHint) (*apply.Adopted, error) {
	repo, err := d.describe(ctx, entry.PhysicalName)
	if err != nil || repo == nil {
		return nil, err
	}
	want := ecrWantedOf(entry.Spec)
	existing, hasExisting, err := d.lifecycleOf(ctx, entry.PhysicalName)
	if err != nil {
		return nil, err
	}
	policy := ""
	if want.expire {
		policy = lifecyclePolicy(want.keepUntaggedDays)
	}
	onOff := func(on bool) string {
		if on {
			return "on"
		}
		return "off"
	}
	mutability := func(immutable bool) string {
		if immutable {
			return "immutable"
		}
		return "mutable"
	}
	var differences []string
	if scanning := repo.ImageScanningConfiguration != nil && repo.ImageScanningConfiguration.ScanOnPush; scanning != want.scanOnPush {
		differences = append(differences, fmt.Sprintf("scan on push is %s (config: %s)", onOff(!want.scanOnPush), onOff(want.scanOnPush)))
	}
	if tagsDiffer(*repo, want) {
		differences = append(differences, fmt.Sprintf("tags are %s (config: %s)", mutability(!want.immutable), mutability(want.immutable)))
	}
	if policy != "" && !hasExisting {
		differences = append(differences, "it has no lifecycle policy for untagged images")
	}
	matches := policy != "" && hasExisting && canonicalPolicy(existing) == canonicalPolicy(policy)
	if policy != "" && hasExisting && !matches {
		if writtenByCloudgear(existing) {
			differences = append(differences, "its untagged-image expiry differs")
		} else {
			differences = append(differences, "it has a lifecycle policy cloudgear did not write; set keepUntaggedDays: false to leave it alone, or delete that policy")
		}
	}
	if len(differences) > 0 {
		return differing(entry.PhysicalName, ecrOutputs(*repo, "unmanaged"), fmt.Sprintf(`ECR repository "%s": %s`, entry.PhysicalName, strings.Join(differences, "; "))), nil
	}
	lifecycle := "unmanaged"
	if matches {
		lifecycle = "managed"
	}
	return &apply.Adopted{Outputs: ecrOutputs(*repo, lifecycle), Spec: withoutAllowDestroy(entry.Spec)}, nil
}
