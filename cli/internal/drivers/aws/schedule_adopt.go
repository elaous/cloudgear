package aws

import (
	"context"
	"fmt"
	"strings"

	awssdk "github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/eventbridge"
	"github.com/elaous/cloudgear/cli/internal/apply"
	"github.com/elaous/cloudgear/cli/internal/plan"
)

// Adopt records a rule on the default bus; its targets are rewritten by the next apply.
func (d scheduleDriver) Adopt(ctx context.Context, entry plan.DesiredEntry, _ apply.DriverContext, hint apply.AdoptHint) (*apply.Adopted, error) {
	if hint.ARN != "" {
		parsed, err := expectArn(hint.ARN, "events", "an EventBridge rule")
		if err != nil {
			return nil, err
		}
		named, isRule := strings.CutPrefix(parsed.Resource, "rule/")
		if !isRule {
			return nil, fmt.Errorf(`"%s" is not an EventBridge rule ARN`, hint.ARN)
		}
		if strings.Contains(named, "/") {
			return nil, fmt.Errorf("%s is a rule on a custom event bus; cloudgear's schedules are rules on the default bus", hint.ARN)
		}
		if named != entry.PhysicalName {
			return nil, fmt.Errorf(`%s is the rule "%s", but the config deploys "%s"`, hint.ARN, named, entry.PhysicalName)
		}
	}
	name := entry.PhysicalName
	rule, err := d.c.events().DescribeRule(ctx, &eventbridge.DescribeRuleInput{Name: &name})
	if err != nil {
		if isCode(err, "ResourceNotFoundException") {
			return nil, nil
		}
		return nil, err
	}
	arn := awssdk.ToString(rule.Arn)
	if arn != "" && hint.ARN != "" && arn != hint.ARN {
		return nil, fmt.Errorf("%s is not the rule that was found (%s); check its region and account", hint.ARN, arn)
	}
	if arn == "" {
		return nil, nil
	}
	return &apply.Adopted{Outputs: apply.Out("rule_name", name, "rule_arn", arn)}, nil
}
