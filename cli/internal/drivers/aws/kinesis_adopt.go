package aws

import (
	"context"
	"fmt"
	"strconv"
	"strings"

	"github.com/aws/aws-sdk-go-v2/service/kinesis/types"
	"github.com/elaous/cloudgear/cli/internal/apply"
	"github.com/elaous/cloudgear/cli/internal/plan"
)

func kinesisDifferences(summary *types.StreamDescriptionSummary, want kinesisWanted) []string {
	var out []string
	mode := modeOf(summary)
	if want.mode != "" && mode != want.mode {
		out = append(out, fmt.Sprintf("mode is %s (config: %s)", modeText(mode), modeText(want.mode)))
	}
	effective := want.mode
	if effective == "" {
		effective = mode
	}
	if want.hasShards && effective == types.StreamModeProvisioned && (summary.OpenShardCount == nil || int(*summary.OpenShardCount) != want.shards) {
		out = append(out, fmt.Sprintf("%s shards (config: %d)", countText(summary.OpenShardCount), want.shards))
	}
	if want.hasShards && effective == types.StreamModeOnDemand {
		out = append(out, "shards is set but the stream is on-demand")
	}
	if want.hasRetention && (summary.RetentionPeriodHours == nil || int(*summary.RetentionPeriodHours) != want.retentionHours) {
		out = append(out, fmt.Sprintf("retention is %s hours (config: %d)", countText(summary.RetentionPeriodHours), want.retentionHours))
	}
	return out
}

func countText(n *int32) string {
	if n == nil {
		return "undefined"
	}
	return strconv.Itoa(int(*n))
}

// Adopt is read only; a stream that differs is recorded without its spec.
func (d kinesisDriver) Adopt(ctx context.Context, entry plan.DesiredEntry, _ apply.DriverContext, _ apply.AdoptHint) (*apply.Adopted, error) {
	summary, err := d.describe(ctx, entry.PhysicalName)
	if err != nil || summary == nil || summary.StreamStatus == types.StreamStatusDeleting {
		return nil, err
	}
	problems := kinesisDifferences(summary, kinesisWantedOf(entry.Spec))
	if len(problems) > 0 {
		return differing(entry.PhysicalName, kinesisOutputs(summary), fmt.Sprintf(`Kinesis stream "%s": %s; apply will change it to match the config`, entry.PhysicalName, strings.Join(problems, "; "))), nil
	}
	return &apply.Adopted{Outputs: kinesisOutputs(summary), Spec: withoutAllowDestroy(entry.Spec)}, nil
}
