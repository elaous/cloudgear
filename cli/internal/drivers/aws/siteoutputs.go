package aws

import (
	"context"

	"github.com/elaous/cloudgear/cli/internal/apply"
	"github.com/elaous/cloudgear/cli/internal/drivers/sitesync"
	"github.com/elaous/cloudgear/cli/internal/jsonx"
	"github.com/elaous/cloudgear/cli/internal/plan"
)

// manifestOutput is empty when nothing was ever uploaded; "" clears an earlier manifest.
func manifestOutput(manifest sitesync.Manifest, hadManifest bool) apply.Outputs {
	value, present := manifest.Output(hadManifest)
	if !present {
		return nil
	}
	return apply.Out(plan.SiteManifest, value)
}

// mergeOutputs puts later outputs over earlier ones, as `{...a, ...b}` does.
func mergeOutputs(parts ...apply.Outputs) apply.Outputs {
	merged := apply.Outputs{}
	for _, part := range parts {
		for _, m := range part {
			merged = merged.Set(m.Key, m.Value)
		}
	}
	return merged
}

// syncSiteFiles uploads new and changed files and deletes removed ones when pruning; manifest is updated as it goes,
// even on failure.
func syncSiteFiles(ctx context.Context, target sitesync.Target, options jsonx.Object, root string, manifest sitesync.Manifest) error {
	files, err := plan.ReadSiteFiles(options, root)
	if err != nil {
		return err
	}
	return sitesync.SyncFiles(ctx, target, files, stringOption(options, "site_prune") == "true", manifest)
}

func stringOption(options jsonx.Object, key string) string { return specString(options, key) }
