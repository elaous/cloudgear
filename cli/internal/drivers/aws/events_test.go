package aws

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/aws/aws-sdk-go-v2/service/eventbridge"
	"github.com/aws/aws-sdk-go-v2/service/eventbridge/types"
	"github.com/aws/aws-sdk-go-v2/service/lambda"
	"github.com/elaous/cloudgear/cli/internal/apply"
	"github.com/elaous/cloudgear/cli/internal/config"
	"github.com/elaous/cloudgear/cli/internal/jsonx"
	"github.com/elaous/cloudgear/cli/internal/plan"
	"github.com/elaous/cloudgear/cli/internal/state"
)

const ruleArn = "arn:aws:events:eu-west-1:123456789012:rule/app-foo-1a2b3c4d"

func eventsHarness(t *testing.T) *harness {
	h := newHarness(t, t.TempDir())
	h.cloud.on["PutRule"] = func(any) (any, error) { return &eventbridge.PutRuleOutput{RuleArn: awsString(ruleArn)}, nil }
	return h
}

func withFunction() fakeContext {
	return fakeContext{{Key: "@aws.Lambda.foo", Type: "@aws.Lambda", Outputs: apply.Out("arn", functionArn)}}
}

func scheduleEntry(query jsonx.Object) plan.DesiredEntry {
	spec := obj("cron", str("0 9 * * *"))
	if query != nil {
		spec = spec.Set("query", query)
	}
	spec = spec.Set("expression", str("cron(0 9 * * ? *)")).Set("function", str("app-foo")).Set("function_key", str("@aws.Lambda.foo"))
	return plan.DesiredEntry{Kind: "resource", Type: "@aws.Schedule", Name: "foo@1a2b3c4d", PhysicalName: "app-foo-1a2b3c4d", Spec: spec}
}

func TestScheduleCreate(t *testing.T) {
	h := eventsHarness(t)
	out, err := scheduleDriver{h.c}.Create(context.Background(), scheduleEntry(nil), withFunction())
	if err != nil {
		t.Fatal(err)
	}
	if got := h.cloud.callList(); got != "PutRule,AddPermission,PutTargets" {
		t.Fatal(got)
	}
	rule := h.cloud.input("PutRule", 0).(*eventbridge.PutRuleInput)
	if *rule.Name != "app-foo-1a2b3c4d" || *rule.ScheduleExpression != "cron(0 9 * * ? *)" || rule.State != types.RuleStateEnabled || *rule.Description != "cloudgear: 0 9 * * * UTC" ||
		len(rule.Tags) != 6 || *rule.Tags[5].Value != "app-foo" {
		t.Fatalf("%+v", rule)
	}
	perm := h.cloud.input("AddPermission", 0).(*lambda.AddPermissionInput)
	if *perm.FunctionName != "app-foo" || *perm.Action != "lambda:InvokeFunction" || *perm.Principal != "events.amazonaws.com" || *perm.SourceArn != ruleArn ||
		!strings.HasPrefix(*perm.StatementId, "cloudgear-schedule-") || len(*perm.StatementId) != len("cloudgear-schedule-")+12 {
		t.Fatalf("%+v", perm)
	}
	targets := h.cloud.input("PutTargets", 0).(*eventbridge.PutTargetsInput)
	if *targets.Rule != "app-foo-1a2b3c4d" || *targets.Targets[0].Id != "cloudgear" || *targets.Targets[0].Arn != functionArn || targets.Targets[0].InputTransformer != nil {
		t.Fatalf("%+v", targets)
	}
	if len(out) != 2 || out[0].Key != "rule_name" || outputsMap(out)["rule_arn"] != ruleArn {
		t.Fatal(out)
	}
	if h.logs[len(h.logs)-1] != "app-foo runs on 0 9 * * * (UTC)" {
		t.Fatal(h.logs)
	}
}

func TestScheduleQueryTransformer(t *testing.T) {
	h := eventsHarness(t)
	if _, err := (scheduleDriver{h.c}).Create(context.Background(), scheduleEntry(obj("tenant", str("a/b"), "mode", str("full"))), withFunction()); err != nil {
		t.Fatal(err)
	}
	transformer := h.cloud.input("PutTargets", 0).(*eventbridge.PutTargetsInput).Targets[0].InputTransformer
	want := `{"source":"aws.events","detail-type":"Scheduled Event","time":"<time>","resources":["<rule>"],"cloudgear":{"query":{"tenant":"a/b","mode":"full"}}}`
	if *transformer.InputTemplate != want || transformer.InputPathsMap["time"] != "$.time" || transformer.InputPathsMap["rule"] != "$.resources[0]" {
		t.Fatalf("%+v", transformer)
	}
}

func TestScheduleQueryValidation(t *testing.T) {
	h := eventsHarness(t)
	_, err := scheduleDriver{h.c}.Create(context.Background(), scheduleEntry(obj("a b", str("1"))), withFunction())
	var partial *apply.PartialError
	if !errors.As(err, &partial) || partial.Cause.Error() != "Invalid schedule query a b=1: use letters, digits and _ . : / -" {
		t.Fatal(err)
	}
	if outputsMap(partial.Outputs)["rule_arn"] != ruleArn {
		t.Fatal("the rule exists, so the outputs are kept", partial.Outputs)
	}
	long := strings.Repeat("x", 9000)
	if _, err := queryTransformer([]config.KV{{Key: "k", Value: long}}); err == nil || err.Error() != "The schedule's query is too long for an EventBridge input template (8192 characters)" {
		t.Fatal(err)
	}
}

func TestScheduleNeedsTheFunctionARN(t *testing.T) {
	h := eventsHarness(t)
	_, err := scheduleDriver{h.c}.Create(context.Background(), scheduleEntry(nil), fakeContext{})
	if err == nil || err.Error() != "Function app-foo has no ARN yet; apply it first" || h.cloud.callList() != "" {
		t.Fatal(err, h.cloud.callList())
	}
}

func TestScheduleToleratesExistingPermission(t *testing.T) {
	h := eventsHarness(t)
	h.cloud.on["AddPermission"] = func(any) (any, error) {
		return nil, apiErr("ResourceConflictException", "The statement id (x) provided already exists.")
	}
	if _, err := (scheduleDriver{h.c}).Create(context.Background(), scheduleEntry(nil), withFunction()); err != nil {
		t.Fatal(err)
	}
	h = eventsHarness(t)
	h.cloud.on["AddPermission"] = func(any) (any, error) { return nil, apiErr("AccessDeniedException", "no") }
	_, err := scheduleDriver{h.c}.Create(context.Background(), scheduleEntry(nil), withFunction())
	var partial *apply.PartialError
	if !errors.As(err, &partial) || errCode(partial.Cause) != "AccessDeniedException" {
		t.Fatal(err)
	}
}

func TestScheduleRejectedTargetIsPartial(t *testing.T) {
	h := eventsHarness(t)
	h.cloud.on["PutTargets"] = func(any) (any, error) {
		return &eventbridge.PutTargetsOutput{FailedEntryCount: 1, FailedEntries: []types.PutTargetsResultEntry{{ErrorMessage: awsString("bad arn")}}}, nil
	}
	_, err := scheduleDriver{h.c}.Create(context.Background(), scheduleEntry(nil), withFunction())
	var partial *apply.PartialError
	if !errors.As(err, &partial) || partial.Cause.Error() != "EventBridge rejected the target of app-foo-1a2b3c4d: bad arn" {
		t.Fatal(err)
	}
}

func TestSchedulePutRuleFailureIsPlainOnCreate(t *testing.T) {
	h := eventsHarness(t)
	h.cloud.on["PutRule"] = func(any) (any, error) { return nil, apiErr("LimitExceededException", "too many") }
	_, err := scheduleDriver{h.c}.Create(context.Background(), scheduleEntry(nil), withFunction())
	var partial *apply.PartialError
	if err == nil || errors.As(err, &partial) {
		t.Fatal("nothing was created, so this is not partial", err)
	}
}

func TestScheduleUpdateKeepsCurrentOutputs(t *testing.T) {
	h := eventsHarness(t)
	current := state.Entry{PhysicalName: "app-foo-1a2b3c4d", Outputs: apply.Out("rule_name", "app-foo-1a2b3c4d", "rule_arn", "old", "extra", "kept")}
	out, err := scheduleDriver{h.c}.Update(context.Background(), scheduleEntry(nil), current, nil, withFunction())
	if err != nil {
		t.Fatal(err)
	}
	if got := outputsMap(out); got["rule_arn"] != ruleArn || got["extra"] != "kept" {
		t.Fatal(got)
	}
	h.cloud.on["PutRule"] = func(any) (any, error) { return nil, apiErr("InternalException", "oops") }
	_, err = scheduleDriver{h.c}.Update(context.Background(), scheduleEntry(nil), current, nil, withFunction())
	var partial *apply.PartialError
	if !errors.As(err, &partial) {
		t.Fatal("a rule that already existed makes a failed update partial", err)
	}
}

func TestScheduleDelete(t *testing.T) {
	h := eventsHarness(t)
	current := state.Entry{PhysicalName: "app-foo-1a2b3c4d", Spec: scheduleEntry(nil).Spec}
	if err := (scheduleDriver{h.c}).Delete(context.Background(), current, fakeContext{}); err != nil {
		t.Fatal(err)
	}
	if got := h.cloud.callList(); got != "RemoveTargets,DeleteRule,RemovePermission" {
		t.Fatal(got)
	}
	for _, method := range []string{"RemoveTargets", "DeleteRule", "RemovePermission"} {
		h.cloud.on[method] = func(any) (any, error) { return nil, apiErr("ResourceNotFoundException", "gone") }
	}
	if err := (scheduleDriver{h.c}).Delete(context.Background(), current, fakeContext{}); err != nil {
		t.Fatal(err)
	}
}

func busEntry() plan.DesiredEntry {
	return plan.DesiredEntry{Kind: "resource", Type: "@aws.EventBus", Name: "orders", PhysicalName: "app-orders", Spec: obj()}
}

func TestEventBusLifecycle(t *testing.T) {
	h := newHarness(t, t.TempDir())
	h.cloud.on["CreateEventBus"] = func(any) (any, error) {
		return &eventbridge.CreateEventBusOutput{EventBusArn: awsString("arn:aws:events:eu-west-1:1:event-bus/app-orders")}, nil
	}
	out, err := eventBusDriver{h.c}.Create(context.Background(), busEntry(), fakeContext{})
	if err != nil {
		t.Fatal(err)
	}
	in := h.cloud.input("CreateEventBus", 0).(*eventbridge.CreateEventBusInput)
	if *in.Name != "app-orders" || len(in.Tags) != 6 || outputsMap(out)["arn"] != "arn:aws:events:eu-west-1:1:event-bus/app-orders" {
		t.Fatalf("%+v %v", in, out)
	}
	if upd, err := (eventBusDriver{h.c}).Update(context.Background(), busEntry(), state.Entry{}, nil, fakeContext{}); err != nil || len(upd) != 0 {
		t.Fatal(upd, err)
	}
	h.cloud.on["DeleteEventBus"] = func(any) (any, error) { return nil, apiErr("ResourceNotFoundException", "gone") }
	if err := (eventBusDriver{h.c}).Delete(context.Background(), state.Entry{PhysicalName: "app-orders"}, fakeContext{}); err != nil {
		t.Fatal(err)
	}
}

func ruleEntry(bus string) plan.DesiredEntry {
	spec := obj("bus", str(bus), "event_type", str("order.placed"), "source", str("shop"), "function", str("app-foo"), "function_key", str("@aws.Lambda.foo"))
	return plan.DesiredEntry{Kind: "resource", Type: "@aws.EventRule", Name: "foo@abcd1234", PhysicalName: "app-foo-abcd1234", Spec: spec}
}

func TestEventRuleOnACustomBus(t *testing.T) {
	h := eventsHarness(t)
	out, err := eventRuleDriver{h.c}.Create(context.Background(), ruleEntry("app-orders"), withFunction())
	if err != nil {
		t.Fatal(err)
	}
	rule := h.cloud.input("PutRule", 0).(*eventbridge.PutRuleInput)
	if *rule.EventBusName != "app-orders" || *rule.EventPattern != `{"detail-type":["order.placed"],"source":["shop"]}` || *rule.Description != "cloudgear: order.placed from shop" {
		t.Fatalf("%+v", rule)
	}
	targets := h.cloud.input("PutTargets", 0).(*eventbridge.PutTargetsInput)
	if *targets.EventBusName != "app-orders" || *targets.Rule != "app-foo-abcd1234" {
		t.Fatalf("%+v", targets)
	}
	perm := h.cloud.input("AddPermission", 0).(*lambda.AddPermissionInput)
	if !strings.HasPrefix(*perm.StatementId, "cloudgear-event-") || *perm.SourceArn != ruleArn {
		t.Fatalf("%+v", perm)
	}
	if outputsMap(out)["rule_name"] != "app-foo-abcd1234" || h.logs[len(h.logs)-1] != "app-foo runs on order.placed events of app-orders" {
		t.Fatal(out, h.logs)
	}
}

func TestEventRuleOnTheDefaultBusAndWithoutSource(t *testing.T) {
	h := eventsHarness(t)
	entry := ruleEntry("default")
	entry.Spec = entry.Spec.Set("source", str(""))
	if _, err := (eventRuleDriver{h.c}).Create(context.Background(), entry, withFunction()); err != nil {
		t.Fatal(err)
	}
	rule := h.cloud.input("PutRule", 0).(*eventbridge.PutRuleInput)
	if rule.EventBusName != nil || *rule.EventPattern != `{"detail-type":["order.placed"]}` || *rule.Description != "cloudgear: order.placed" {
		t.Fatalf("%+v", rule)
	}
	if h.cloud.input("PutTargets", 0).(*eventbridge.PutTargetsInput).EventBusName != nil {
		t.Fatal("default bus is not named")
	}
	if h.logs[len(h.logs)-1] != "app-foo runs on order.placed events" {
		t.Fatal(h.logs)
	}
}

func TestEventRuleStatementIDDependsOnBus(t *testing.T) {
	if eventBusStatementID("r", "a") == eventBusStatementID("r", "b") || eventBusStatementID("r", "a") != eventBusStatementID("r", "a") {
		t.Fatal("statement ids")
	}
}

func TestEventRuleDeleteAndUpdate(t *testing.T) {
	h := eventsHarness(t)
	current := state.Entry{PhysicalName: "app-foo-abcd1234", Spec: ruleEntry("app-orders").Spec, Outputs: apply.Out("rule_name", "app-foo-abcd1234", "rule_arn", "old")}
	if err := (eventRuleDriver{h.c}).Delete(context.Background(), current, fakeContext{}); err != nil {
		t.Fatal(err)
	}
	if got := h.cloud.callList(); got != "RemoveTargets,DeleteRule,RemovePermission" {
		t.Fatal(got)
	}
	if *h.cloud.input("DeleteRule", 0).(*eventbridge.DeleteRuleInput).EventBusName != "app-orders" {
		t.Fatal("bus")
	}
	out, err := eventRuleDriver{h.c}.Update(context.Background(), ruleEntry("app-orders"), current, nil, withFunction())
	if err != nil || outputsMap(out)["rule_arn"] != ruleArn {
		t.Fatal(out, err)
	}
}
