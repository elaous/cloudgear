package aws

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"

	awssdk "github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/eventbridge"
	"github.com/aws/aws-sdk-go-v2/service/eventbridge/types"
	"github.com/aws/aws-sdk-go-v2/service/lambda"
	"github.com/elaous/cloudgear/cli/internal/apply"
	"github.com/elaous/cloudgear/cli/internal/jsonx"
	"github.com/elaous/cloudgear/cli/internal/plan"
	"github.com/elaous/cloudgear/cli/internal/state"
)

const eventTargetID = "cloudgear"

func eventTags(tags Tags) []types.Tag {
	out := make([]types.Tag, len(tags))
	for i := range tags {
		out[i] = types.Tag{Key: &tags[i].Key, Value: &tags[i].Value}
	}
	return out
}

// eventBusStatementID names the permission that lets a rule on a bus invoke the function.
func eventBusStatementID(rule, bus string) string {
	sum := sha256.Sum256([]byte(bus + "\x00" + rule))
	return "cloudgear-event-" + hex.EncodeToString(sum[:])[:12]
}

func eventPattern(eventType, source string) string {
	pattern := jsonx.Object{}.Set("detail-type", jsonx.Array{jsonx.String(eventType)})
	if source != "" {
		pattern = pattern.Set("source", jsonx.Array{jsonx.String(source)})
	}
	return jsonx.MarshalCompact(pattern)
}

// eventBusDriver creates custom buses only; the default bus is never touched.
type eventBusDriver struct{ c *clients }

func (d eventBusDriver) Create(ctx context.Context, entry plan.DesiredEntry, _ apply.DriverContext) (apply.Outputs, error) {
	input := &eventbridge.CreateEventBusInput{Name: &entry.PhysicalName}
	if d.c.tagger != nil {
		input.Tags = eventTags(d.c.tagger(entry.Name))
	}
	created, err := d.c.events().CreateEventBus(ctx, input)
	if err != nil {
		return nil, err
	}
	d.c.logf("created event bus " + entry.PhysicalName)
	return apply.Out("arn", awssdk.ToString(created.EventBusArn)), nil
}

func (d eventBusDriver) Update(context.Context, plan.DesiredEntry, state.Entry, []string, apply.DriverContext) (apply.Outputs, error) {
	return apply.Outputs{}, nil
}

func (d eventBusDriver) Delete(ctx context.Context, current state.Entry, _ apply.DriverContext) error {
	_, err := d.c.events().DeleteEventBus(ctx, &eventbridge.DeleteEventBusInput{Name: &current.PhysicalName})
	return ignoreCode(err, "ResourceNotFoundException")
}

type eventRuleSpec struct{ Bus, EventType, Source, Function, FunctionKey string }

func parseEventRuleSpec(o jsonx.Object) eventRuleSpec {
	return eventRuleSpec{Bus: specString(o, "bus"), EventType: specString(o, "event_type"), Source: specString(o, "source"), Function: specString(o, "function"), FunctionKey: specString(o, "function_key")}
}

type eventRuleDriver struct{ c *clients }

func busName(bus string) *string {
	if bus == "default" {
		return nil
	}
	return &bus
}

func (d eventRuleDriver) converge(ctx context.Context, ruleName string, spec eventRuleSpec, functionArn string, outputs apply.Outputs) (apply.Outputs, error) {
	if functionArn == "" {
		return nil, fmt.Errorf("Function %s has no ARN yet; apply it first", spec.Function)
	}
	bus := busName(spec.Bus)
	description := "cloudgear: " + spec.EventType
	if spec.Source != "" {
		description += " from " + spec.Source
	}
	input := &eventbridge.PutRuleInput{
		Name: &ruleName, EventBusName: bus, EventPattern: awssdk.String(eventPattern(spec.EventType, spec.Source)),
		State: types.RuleStateEnabled, Description: &description,
	}
	if d.c.tagger != nil {
		input.Tags = eventTags(d.c.tagger(spec.Function))
	}
	rule, err := d.c.events().PutRule(ctx, input)
	if err != nil {
		return nil, partialIfStarted(err, outputs)
	}
	ruleArn := awssdk.ToString(rule.RuleArn)
	outputs = outputs.Set("rule_name", jsonx.String(ruleName)).Set("rule_arn", jsonx.String(ruleArn))
	err = func() error {
		_, err := d.c.lambda().AddPermission(ctx, &lambda.AddPermissionInput{
			FunctionName: &spec.Function, StatementId: awssdk.String(eventBusStatementID(ruleName, spec.Bus)),
			Action: awssdk.String("lambda:InvokeFunction"), Principal: awssdk.String("events.amazonaws.com"), SourceArn: rule.RuleArn,
		})
		if err != nil && !isStatementExists(err) {
			return err
		}
		put, err := d.c.events().PutTargets(ctx, &eventbridge.PutTargetsInput{Rule: &ruleName, EventBusName: bus, Targets: []types.Target{{Id: awssdk.String(eventTargetID), Arn: &functionArn}}})
		if err != nil {
			return err
		}
		if put.FailedEntryCount > 0 {
			return fmt.Errorf("EventBridge rejected the target of %s: %s", ruleName, failedMessage(put.FailedEntries))
		}
		where := ""
		if spec.Bus != "default" {
			where = " of " + spec.Bus
		}
		d.c.logf(fmt.Sprintf("%s runs on %s events%s", spec.Function, spec.EventType, where))
		return nil
	}()
	if err != nil {
		return nil, &apply.PartialError{Cause: err, Outputs: outputs}
	}
	return outputs, nil
}

// partialIfStarted reports err as a partial apply once the rule has an ARN in the outputs.
func partialIfStarted(err error, outputs apply.Outputs) error {
	if specString(outputs, "rule_arn") != "" {
		return &apply.PartialError{Cause: err, Outputs: outputs}
	}
	return err
}

func failedMessage(entries []types.PutTargetsResultEntry) string {
	if len(entries) == 0 {
		return "undefined"
	}
	return awssdk.ToString(entries[0].ErrorMessage)
}

func functionArnOf(dc apply.DriverContext, functionKey string) string {
	entry, ok := dc.Entry(functionKey)
	if !ok {
		return ""
	}
	return specString(entry.Outputs, "arn")
}

func (d eventRuleDriver) Create(ctx context.Context, entry plan.DesiredEntry, dc apply.DriverContext) (apply.Outputs, error) {
	spec := parseEventRuleSpec(entry.Spec)
	return d.converge(ctx, entry.PhysicalName, spec, functionArnOf(dc, spec.FunctionKey), apply.Outputs{})
}

func (d eventRuleDriver) Update(ctx context.Context, entry plan.DesiredEntry, current state.Entry, _ []string, dc apply.DriverContext) (apply.Outputs, error) {
	spec := parseEventRuleSpec(entry.Spec)
	return d.converge(ctx, entry.PhysicalName, spec, functionArnOf(dc, spec.FunctionKey), append(apply.Outputs{}, current.Outputs...))
}

func (d eventRuleDriver) Delete(ctx context.Context, current state.Entry, _ apply.DriverContext) error {
	spec := parseEventRuleSpec(current.Spec)
	name := current.PhysicalName
	bus := busName(spec.Bus)
	if _, err := d.c.events().RemoveTargets(ctx, &eventbridge.RemoveTargetsInput{Rule: &name, EventBusName: bus, Ids: []string{eventTargetID}}); ignoreCode(err, "ResourceNotFoundException") != nil {
		return err
	}
	if _, err := d.c.events().DeleteRule(ctx, &eventbridge.DeleteRuleInput{Name: &name, EventBusName: bus}); ignoreCode(err, "ResourceNotFoundException") != nil {
		return err
	}
	_, err := d.c.lambda().RemovePermission(ctx, &lambda.RemovePermissionInput{FunctionName: &spec.Function, StatementId: awssdk.String(eventBusStatementID(name, spec.Bus))})
	return ignoreCode(err, "ResourceNotFoundException")
}
