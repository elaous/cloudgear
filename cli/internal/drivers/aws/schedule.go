package aws

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"regexp"

	awssdk "github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/eventbridge"
	"github.com/aws/aws-sdk-go-v2/service/eventbridge/types"
	"github.com/aws/aws-sdk-go-v2/service/lambda"
	"github.com/elaous/cloudgear/cli/internal/apply"
	"github.com/elaous/cloudgear/cli/internal/config"
	"github.com/elaous/cloudgear/cli/internal/jsonx"
	"github.com/elaous/cloudgear/cli/internal/plan"
	"github.com/elaous/cloudgear/cli/internal/state"
)

var (
	queryName  = regexp.MustCompile(`^[A-Za-z0-9_.:/-]+$`)
	queryValue = regexp.MustCompile(`^[A-Za-z0-9_.:/-]*$`)
)

const maxInputTemplate = 8192

// queryTransformer adds the query under cloudgear.query; the adapter reads it.
func queryTransformer(query []config.KV) (*types.InputTransformer, error) {
	object := jsonx.Object{}
	for _, kv := range query {
		if !queryName.MatchString(kv.Key) || !queryValue.MatchString(kv.Value) {
			return nil, fmt.Errorf("Invalid schedule query %s=%s: use letters, digits and _ . : / -", kv.Key, kv.Value)
		}
		object = object.Set(kv.Key, jsonx.String(kv.Value))
	}
	template := `{"source":"aws.events","detail-type":"Scheduled Event","time":"<time>","resources":["<rule>"],"cloudgear":{"query":` + jsonx.MarshalCompact(jsonx.JSOrder(object)) + `}}`
	if utf16Len(template) > maxInputTemplate {
		return nil, fmt.Errorf("The schedule's query is too long for an EventBridge input template (%d characters)", maxInputTemplate)
	}
	return &types.InputTransformer{InputPathsMap: map[string]string{"time": "$.time", "rule": "$.resources[0]"}, InputTemplate: &template}, nil
}

func scheduleStatementID(rule string) string {
	sum := sha256.Sum256([]byte(rule))
	return "cloudgear-schedule-" + hex.EncodeToString(sum[:])[:12]
}

type scheduleSpec struct {
	Cron, Expression, Function, FunctionKey string
	Query                                   []config.KV
	HasQuery                                bool
}

func parseScheduleSpec(o jsonx.Object) scheduleSpec {
	s := scheduleSpec{Cron: specString(o, "cron"), Expression: specString(o, "expression"), Function: specString(o, "function"), FunctionKey: specString(o, "function_key")}
	if q, ok := o.MustGet("query").(jsonx.Object); ok {
		s.HasQuery = true
		s.Query = stringMap(q)
	}
	return s
}

type scheduleDriver struct{ c *clients }

func (d scheduleDriver) converge(ctx context.Context, ruleName string, spec scheduleSpec, functionArn string, outputs apply.Outputs) (apply.Outputs, error) {
	if functionArn == "" {
		return nil, fmt.Errorf("Function %s has no ARN yet; apply it first", spec.Function)
	}
	description := "cloudgear: " + spec.Cron + " UTC"
	input := &eventbridge.PutRuleInput{Name: &ruleName, ScheduleExpression: &spec.Expression, State: types.RuleStateEnabled, Description: &description}
	if d.c.tagger != nil {
		input.Tags = eventTags(d.c.tagger(spec.Function))
	}
	rule, err := d.c.events().PutRule(ctx, input)
	if err != nil {
		return nil, partialIfStarted(err, outputs)
	}
	outputs = outputs.Set("rule_name", jsonx.String(ruleName)).Set("rule_arn", jsonx.String(awssdk.ToString(rule.RuleArn)))
	err = func() error {
		_, err := d.c.lambda().AddPermission(ctx, &lambda.AddPermissionInput{
			FunctionName: &spec.Function, StatementId: awssdk.String(scheduleStatementID(ruleName)),
			Action: awssdk.String("lambda:InvokeFunction"), Principal: awssdk.String("events.amazonaws.com"), SourceArn: rule.RuleArn,
		})
		if err != nil && !isStatementExists(err) {
			return err
		}
		target := types.Target{Id: awssdk.String(eventTargetID), Arn: &functionArn}
		if spec.HasQuery {
			if target.InputTransformer, err = queryTransformer(spec.Query); err != nil {
				return err
			}
		}
		put, err := d.c.events().PutTargets(ctx, &eventbridge.PutTargetsInput{Rule: &ruleName, Targets: []types.Target{target}})
		if err != nil {
			return err
		}
		if put.FailedEntryCount > 0 {
			return fmt.Errorf("EventBridge rejected the target of %s: %s", ruleName, failedMessage(put.FailedEntries))
		}
		d.c.logf(fmt.Sprintf("%s runs on %s (UTC)", spec.Function, spec.Cron))
		return nil
	}()
	if err != nil {
		return nil, &apply.PartialError{Cause: err, Outputs: outputs}
	}
	return outputs, nil
}

func (d scheduleDriver) Create(ctx context.Context, entry plan.DesiredEntry, dc apply.DriverContext) (apply.Outputs, error) {
	spec := parseScheduleSpec(entry.Spec)
	return d.converge(ctx, entry.PhysicalName, spec, functionArnOf(dc, spec.FunctionKey), apply.Outputs{})
}

func (d scheduleDriver) Update(ctx context.Context, entry plan.DesiredEntry, current state.Entry, _ []string, dc apply.DriverContext) (apply.Outputs, error) {
	spec := parseScheduleSpec(entry.Spec)
	return d.converge(ctx, entry.PhysicalName, spec, functionArnOf(dc, spec.FunctionKey), append(apply.Outputs{}, current.Outputs...))
}

func (d scheduleDriver) Delete(ctx context.Context, current state.Entry, _ apply.DriverContext) error {
	spec := parseScheduleSpec(current.Spec)
	name := current.PhysicalName
	if _, err := d.c.events().RemoveTargets(ctx, &eventbridge.RemoveTargetsInput{Rule: &name, Ids: []string{eventTargetID}}); ignoreCode(err, "ResourceNotFoundException") != nil {
		return err
	}
	if _, err := d.c.events().DeleteRule(ctx, &eventbridge.DeleteRuleInput{Name: &name}); ignoreCode(err, "ResourceNotFoundException") != nil {
		return err
	}
	_, err := d.c.lambda().RemovePermission(ctx, &lambda.RemovePermissionInput{FunctionName: &spec.Function, StatementId: awssdk.String(scheduleStatementID(name))})
	return ignoreCode(err, "ResourceNotFoundException")
}
