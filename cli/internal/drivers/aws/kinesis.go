package aws

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"

	awssdk "github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/kinesis"
	"github.com/aws/aws-sdk-go-v2/service/kinesis/types"
	"github.com/elaous/cloudgear/cli/internal/apply"
	"github.com/elaous/cloudgear/cli/internal/jsonx"
	"github.com/elaous/cloudgear/cli/internal/plan"
	"github.com/elaous/cloudgear/cli/internal/state"
)

const (
	defaultShards         = 1
	defaultRetentionHours = 24
	activeAttempts        = 60
	activeWait            = 5 * time.Second
)

type KinesisAPI interface {
	CreateStream(ctx context.Context, in *kinesis.CreateStreamInput, opts ...func(*kinesis.Options)) (*kinesis.CreateStreamOutput, error)
	DeleteStream(ctx context.Context, in *kinesis.DeleteStreamInput, opts ...func(*kinesis.Options)) (*kinesis.DeleteStreamOutput, error)
	DescribeStreamSummary(ctx context.Context, in *kinesis.DescribeStreamSummaryInput, opts ...func(*kinesis.Options)) (*kinesis.DescribeStreamSummaryOutput, error)
	UpdateStreamMode(ctx context.Context, in *kinesis.UpdateStreamModeInput, opts ...func(*kinesis.Options)) (*kinesis.UpdateStreamModeOutput, error)
	UpdateShardCount(ctx context.Context, in *kinesis.UpdateShardCountInput, opts ...func(*kinesis.Options)) (*kinesis.UpdateShardCountOutput, error)
	IncreaseStreamRetentionPeriod(ctx context.Context, in *kinesis.IncreaseStreamRetentionPeriodInput, opts ...func(*kinesis.Options)) (*kinesis.IncreaseStreamRetentionPeriodOutput, error)
	DecreaseStreamRetentionPeriod(ctx context.Context, in *kinesis.DecreaseStreamRetentionPeriodInput, opts ...func(*kinesis.Options)) (*kinesis.DecreaseStreamRetentionPeriodOutput, error)
}

func (c *clients) kinesis() KinesisAPI {
	return clientOf(c, "kinesis", "", func(cfg awssdk.Config) KinesisAPI { return kinesis.NewFromConfig(cfg) })
}

type kinesisWanted struct {
	mode                    types.StreamMode
	shards, retentionHours  int
	hasShards, hasRetention bool
	allowDestroy            bool
}

func kinesisWantedOf(spec jsonx.Object) kinesisWanted {
	options := optionMap(spec)
	w := kinesisWanted{allowDestroy: options["allow_destroy"] == "true"}
	if options["mode"] != "" {
		w.mode = types.StreamModeProvisioned
		if options["mode"] == "on-demand" {
			w.mode = types.StreamModeOnDemand
		}
	}
	if options["shards"] != "" {
		w.hasShards = true
		if n, err := strconv.Atoi(strings.TrimSpace(options["shards"])); err == nil && n >= 1 {
			w.shards = n
		}
	}
	if options["retention_hours"] != "" {
		w.retentionHours, w.hasRetention = atoiOr0(options["retention_hours"]), true
	}
	return w
}

func atoiOr0(text string) int {
	n, _ := strconv.Atoi(text)
	return n
}

func modeOf(summary *types.StreamDescriptionSummary) types.StreamMode {
	if summary.StreamModeDetails != nil && summary.StreamModeDetails.StreamMode != "" {
		return summary.StreamModeDetails.StreamMode
	}
	return types.StreamModeProvisioned
}

func modeText(mode types.StreamMode) string {
	return strings.Replace(strings.ToLower(string(mode)), "_", "-", 1)
}

func kinesisOutputs(summary *types.StreamDescriptionSummary) apply.Outputs {
	shards, retention := "", ""
	if summary.OpenShardCount != nil {
		shards = strconv.Itoa(int(*summary.OpenShardCount))
	}
	if summary.RetentionPeriodHours != nil {
		retention = strconv.Itoa(int(*summary.RetentionPeriodHours))
	}
	return apply.Out("arn", awssdk.ToString(summary.StreamARN), "mode", modeText(modeOf(summary)), "shards", shards, "retention_hours", retention)
}

func deletingError(name string) error {
	return fmt.Errorf(`Kinesis stream "%s" is being deleted; run apply again once it is gone`, name)
}

// Kinesis allows at most doubling or halving per step.
func nextShards(current, target int) int {
	if target > current {
		return min(target, current*2)
	}
	return max(target, (current+1)/2)
}

type kinesisDriver struct{ c *clients }

func (d kinesisDriver) Protect(current state.Entry) string {
	if destroyAllowed(current) {
		return ""
	}
	return fmt.Sprintf(`Refusing to delete Kinesis stream "%s": it holds data. Declare it with allowDestroy: true, apply, then remove it.`, current.PhysicalName)
}

func (d kinesisDriver) describe(ctx context.Context, name string) (*types.StreamDescriptionSummary, error) {
	out, err := d.c.kinesis().DescribeStreamSummary(ctx, &kinesis.DescribeStreamSummaryInput{StreamName: &name})
	if err != nil {
		if isCode(err, "ResourceNotFoundException") {
			return nil, nil
		}
		return nil, err
	}
	return out.StreamDescriptionSummary, nil
}

// A stream accepts one change at a time.
func (d kinesisDriver) active(ctx context.Context, name string) (*types.StreamDescriptionSummary, error) {
	for attempt := 0; attempt < activeAttempts; attempt++ {
		summary, err := d.describe(ctx, name)
		if err != nil {
			return nil, err
		}
		if summary == nil {
			return nil, fmt.Errorf(`Kinesis stream "%s" disappeared while waiting for it`, name)
		}
		switch summary.StreamStatus {
		case types.StreamStatusActive:
			return summary, nil
		case types.StreamStatusDeleting:
			return nil, deletingError(name)
		}
		if err := d.c.sleep(ctx, activeWait); err != nil {
			return nil, err
		}
	}
	return nil, fmt.Errorf(`Kinesis stream "%s" is still not ACTIVE after %d seconds; run apply again`, name, int(activeAttempts*activeWait/time.Second))
}

func (d kinesisDriver) converge(ctx context.Context, name string, want kinesisWanted) (*types.StreamDescriptionSummary, error) {
	api := d.c.kinesis()
	summary, err := d.active(ctx, name)
	if err != nil {
		return nil, err
	}
	mode := want.mode
	if mode == "" {
		mode = modeOf(summary)
	}
	if want.hasShards && mode == types.StreamModeOnDemand {
		return nil, fmt.Errorf(`Kinesis stream "%s" is on-demand, so shards does not apply; remove shards or set mode: "provisioned"`, name)
	}
	if want.hasRetention && summary.RetentionPeriodHours != nil && want.retentionHours < int(*summary.RetentionPeriodHours) && !want.allowDestroy {
		return nil, fmt.Errorf("Shortening retention of Kinesis stream \"%s\" from %d to %d hours makes older records unreadable for good. Declare it with allowDestroy: true to allow that", name, *summary.RetentionPeriodHours, want.retentionHours)
	}
	if want.mode != "" && modeOf(summary) != want.mode {
		if _, err := api.UpdateStreamMode(ctx, &kinesis.UpdateStreamModeInput{StreamARN: summary.StreamARN, StreamModeDetails: &types.StreamModeDetails{StreamMode: want.mode}}); err != nil {
			return nil, err
		}
		d.c.logf(fmt.Sprintf("switching Kinesis stream %s to %s", name, modeText(want.mode)))
		if summary, err = d.active(ctx, name); err != nil {
			return nil, err
		}
	}
	if want.hasShards && mode == types.StreamModeProvisioned {
		for summary.OpenShardCount != nil && int(*summary.OpenShardCount) != want.shards {
			target := nextShards(int(*summary.OpenShardCount), want.shards)
			if _, err := api.UpdateShardCount(ctx, &kinesis.UpdateShardCountInput{StreamName: &name, TargetShardCount: awssdk.Int32(int32(target)), ScalingType: types.ScalingTypeUniformScaling}); err != nil {
				return nil, err
			}
			d.c.logf(fmt.Sprintf("scaling Kinesis stream %s to %d shards", name, target))
			if summary, err = d.active(ctx, name); err != nil {
				return nil, err
			}
		}
	}
	if want.hasRetention && (summary.RetentionPeriodHours == nil || int(*summary.RetentionPeriodHours) != want.retentionHours) {
		current := defaultRetentionHours
		if summary.RetentionPeriodHours != nil {
			current = int(*summary.RetentionPeriodHours)
		}
		hours := awssdk.Int32(int32(want.retentionHours))
		if want.retentionHours > current {
			_, err = api.IncreaseStreamRetentionPeriod(ctx, &kinesis.IncreaseStreamRetentionPeriodInput{StreamName: &name, RetentionPeriodHours: hours})
		} else {
			_, err = api.DecreaseStreamRetentionPeriod(ctx, &kinesis.DecreaseStreamRetentionPeriodInput{StreamName: &name, RetentionPeriodHours: hours})
		}
		if err != nil {
			return nil, err
		}
		if summary, err = d.active(ctx, name); err != nil {
			return nil, err
		}
	}
	return summary, nil
}

func (d kinesisDriver) ensure(ctx context.Context, entry plan.DesiredEntry) (apply.Outputs, error) {
	want := kinesisWantedOf(entry.Spec)
	name := entry.PhysicalName
	if want.hasShards && want.shards < 1 {
		return nil, fmt.Errorf(`Kinesis stream "%s": shards must be a whole number of at least 1, got "%s"`, name, optionMap(entry.Spec)["shards"])
	}
	existing, err := d.describe(ctx, name)
	if err != nil {
		return nil, err
	}
	if existing != nil && existing.StreamStatus == types.StreamStatusDeleting {
		return nil, deletingError(name)
	}
	if existing != nil {
		d.c.logf("adopted existing Kinesis stream " + name)
	} else {
		mode := want.mode
		if mode == "" {
			mode = types.StreamModeProvisioned
		}
		input := &kinesis.CreateStreamInput{StreamName: &name, StreamModeDetails: &types.StreamModeDetails{StreamMode: mode}}
		if mode == types.StreamModeProvisioned {
			shards := defaultShards
			if want.hasShards {
				shards = want.shards
			}
			input.ShardCount = awssdk.Int32(int32(shards))
		}
		if d.c.tagger != nil {
			input.Tags = d.c.tagger(entry.Name).Map()
		}
		if _, err := d.c.kinesis().CreateStream(ctx, input); err != nil {
			if !isCode(err, "ResourceInUseException") {
				return nil, err
			}
		} else {
			d.c.logf("created Kinesis stream " + name)
		}
	}
	summary, err := d.converge(ctx, name, want)
	if err != nil {
		return nil, err
	}
	return kinesisOutputs(summary), nil
}

func (d kinesisDriver) Create(ctx context.Context, entry plan.DesiredEntry, _ apply.DriverContext) (apply.Outputs, error) {
	return d.ensure(ctx, entry)
}

func (d kinesisDriver) Update(ctx context.Context, entry plan.DesiredEntry, _ state.Entry, _ []string, _ apply.DriverContext) (apply.Outputs, error) {
	return d.ensure(ctx, entry)
}

func (d kinesisDriver) Delete(ctx context.Context, current state.Entry, _ apply.DriverContext) error {
	if reason := d.Protect(current); reason != "" {
		return fmt.Errorf("%s", reason)
	}
	name := current.PhysicalName
	_, err := d.c.kinesis().DeleteStream(ctx, &kinesis.DeleteStreamInput{StreamName: &name, EnforceConsumerDeletion: awssdk.Bool(false)})
	if err != nil {
		return ignoreCode(err, "ResourceNotFoundException")
	}
	d.c.logf("deleted Kinesis stream " + name)
	return nil
}
