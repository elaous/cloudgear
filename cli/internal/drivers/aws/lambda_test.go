package aws

import (
	"archive/zip"
	"bytes"
	"context"
	"io"
	"strings"
	"testing"

	"github.com/aws/aws-sdk-go-v2/service/iam"
	iamtypes "github.com/aws/aws-sdk-go-v2/service/iam/types"
	"github.com/aws/aws-sdk-go-v2/service/lambda"
	"github.com/aws/aws-sdk-go-v2/service/lambda/types"
	"github.com/elaous/cloudgear/cli/internal/apply"
	"github.com/elaous/cloudgear/cli/internal/config"
	"github.com/elaous/cloudgear/cli/internal/drivers/bundles"
	"github.com/elaous/cloudgear/cli/internal/jsonx"
	"github.com/elaous/cloudgear/cli/internal/plan"
	"github.com/elaous/cloudgear/cli/internal/state"
)

const functionArn = "arn:aws:lambda:eu-west-1:123456789012:function:app-foo"

func fnSpec(overrides ...any) jsonx.Object {
	spec := obj(
		"physical_name", str("app-foo"), "runtime", str("nodejs22.x"), "memory_mb", num("256"), "timeout_s", num("10"), "code", str("v1"),
		"reserved_concurrency", num("0"), "auth", str("iam"), "invokers", jsonx.Array{},
		"env", obj("CLOUDGEAR_BLOB_DATA", str("data")),
		"permissions", jsonx.Array{obj("type", str("@aws.S3"), "physical_name", str("data"), "path", str(""), "actions", strArray("s3:ListBucket", "s3:PutObject"))},
	)
	for i := 0; i+1 < len(overrides); i += 2 {
		spec = spec.Set(overrides[i].(string), overrides[i+1].(jsonx.Value))
	}
	return spec
}

func fnEntry(spec jsonx.Object, routes bool) plan.DesiredEntry {
	fn := &config.Function{Name: "foo", Type: "@aws.Lambda", PhysicalName: "app-foo"}
	if routes {
		fn.Route = []config.Route{{Method: "POST", Path: "/foo/{param}", Name: "foo"}}
	}
	return plan.DesiredEntry{Kind: "function", Type: "@aws.Lambda", Name: "foo", PhysicalName: "app-foo", Spec: spec, Source: fn}
}

func currentOf(spec jsonx.Object, outputs apply.Outputs) state.Entry {
	return state.Entry{Key: "@aws.Lambda.foo", Kind: "function", Type: "@aws.Lambda", Name: "foo", PhysicalName: "app-foo", Spec: spec, Outputs: outputs}
}

func lambdaHarness(t *testing.T) (*harness, lambdaDriver) {
	h := newHarness(t, t.TempDir())
	h.cloud.on["CreateRole"] = func(in any) (any, error) {
		name := *in.(*iam.CreateRoleInput).RoleName
		arn := "arn:aws:iam::123456789012:role/" + name
		return &iam.CreateRoleOutput{Role: &iamtypes.Role{Arn: &arn}}, nil
	}
	h.cloud.on["CreateFunction"] = func(in any) (any, error) {
		arn := functionArn
		return &lambda.CreateFunctionOutput{FunctionArn: &arn}, nil
	}
	h.cloud.on["GetFunctionConfiguration"] = func(any) (any, error) {
		return &lambda.GetFunctionConfigurationOutput{State: types.StateActive, LastUpdateStatus: types.LastUpdateStatusSuccessful}, nil
	}
	h.cloud.on["CreateFunctionUrlConfig"] = func(in any) (any, error) {
		url := "https://app-foo.lambda-url.eu-west-1.on.aws/"
		return &lambda.CreateFunctionUrlConfigOutput{FunctionUrl: &url}, nil
	}
	return h, lambdaDriver{h.c}
}

func TestLambdaCreateCallsInOrder(t *testing.T) {
	h, d := lambdaHarness(t)
	out, err := d.Create(context.Background(), fnEntry(fnSpec(), true), fakeContext{})
	if err != nil {
		t.Fatal(err)
	}
	want := "CreateRole,AttachRolePolicy,PutRolePolicy,CreateFunction,GetFunctionConfiguration,CreateFunctionUrlConfig"
	if got := h.cloud.callList(); got != want {
		t.Fatalf("calls %s", got)
	}
	role := h.cloud.input("CreateRole", 0).(*iam.CreateRoleInput)
	if *role.RoleName != "app-foo-role" || len(role.Tags) != 6 || *role.Tags[len(role.Tags)-1].Key != "cloudgear:resource" || *role.Tags[len(role.Tags)-1].Value != "foo" {
		t.Fatalf("role %+v", role)
	}
	if got := *h.cloud.input("AttachRolePolicy", 0).(*iam.AttachRolePolicyInput).PolicyArn; got != basicExecutionPolicy {
		t.Fatal(got)
	}
	put := h.cloud.input("PutRolePolicy", 0).(*iam.PutRolePolicyInput)
	wantPolicy := `{"Version":"2012-10-17","Statement":[{"Effect":"Allow","Action":["s3:PutObject"],"Resource":"arn:aws:s3:::data/*"},{"Effect":"Allow","Action":["s3:ListBucket"],"Resource":"arn:aws:s3:::data"}]}`
	if *put.PolicyName != "cloudgear" || *put.PolicyDocument != wantPolicy {
		t.Fatalf("policy %s", *put.PolicyDocument)
	}
	create := h.cloud.input("CreateFunction", 0).(*lambda.CreateFunctionInput)
	if *create.FunctionName != "app-foo" || *create.Handler != "index.handler" || create.Runtime != types.RuntimeNodejs22x ||
		*create.Role != "arn:aws:iam::123456789012:role/app-foo-role" || *create.MemorySize != 256 || *create.Timeout != 10 ||
		create.Environment.Variables["CLOUDGEAR_BLOB_DATA"] != "data" || create.Environment.Variables["NODE_OPTIONS"] != "--enable-source-maps" ||
		create.TracingConfig.Mode != types.TracingModePassThrough || *create.EphemeralStorage.Size != 512 || create.VpcConfig != nil ||
		create.Tags["cloudgear:resource"] != "foo" || len(create.Architectures) != 0 {
		t.Fatalf("create %+v", create)
	}
	r := zipReader(t, create.Code.ZipFile)
	if len(r.File) != 1 || r.File[0].Name != "index.mjs" || readZipFile(t, r.File[0]) != "export const handler = 1" {
		t.Fatalf("zip %v", r.File)
	}
	if url := *h.cloud.input("CreateFunctionUrlConfig", 0).(*lambda.CreateFunctionUrlConfigInput); url.AuthType != types.FunctionUrlAuthTypeAwsIam {
		t.Fatal(url.AuthType)
	}
	got := outputsMap(out)
	if got["arn"] != functionArn || got["role_name"] != "app-foo-role" || got["role_arn"] != "arn:aws:iam::123456789012:role/app-foo-role" || got["url"] != "https://app-foo.lambda-url.eu-west-1.on.aws/" {
		t.Fatal(got)
	}
	if keys := out[0].Key + out[1].Key + out[2].Key + out[3].Key; keys != "arnrole_namerole_arnurl" {
		t.Fatal("output order", keys)
	}
}

func zipReader(t *testing.T, data []byte) *zip.Reader {
	r, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func readZipFile(t *testing.T, f *zip.File) string {
	rc, err := f.Open()
	if err != nil {
		t.Fatal(err)
	}
	defer rc.Close()
	data, _ := io.ReadAll(rc)
	return string(data)
}

func TestLambdaCreateWithoutRoutesHasNoURL(t *testing.T) {
	h, d := lambdaHarness(t)
	out, err := d.Create(context.Background(), fnEntry(fnSpec("scheduled_only", jsonx.Bool(true)), false), fakeContext{})
	if err != nil {
		t.Fatal(err)
	}
	if h.cloud.count("CreateFunctionUrlConfig") != 0 || len(out) != 3 {
		t.Fatal(h.cloud.callList(), out)
	}
}

func TestLambdaCreateRetriesWhileRolePropagates(t *testing.T) {
	h, d := lambdaHarness(t)
	attempts := 0
	h.cloud.on["CreateFunction"] = func(any) (any, error) {
		attempts++
		if attempts < 3 {
			return nil, apiErr("InvalidParameterValueException", "The role defined for the function cannot be assumed by Lambda.")
		}
		return &lambda.CreateFunctionOutput{FunctionArn: awsString(functionArn)}, nil
	}
	if _, err := d.Create(context.Background(), fnEntry(fnSpec(), true), fakeContext{}); err != nil {
		t.Fatal(err)
	}
	if h.cloud.count("CreateFunction") != 3 {
		t.Fatal(h.cloud.callList())
	}
}

func TestLambdaCreateGivesUpAfterTenRetries(t *testing.T) {
	h, d := lambdaHarness(t)
	h.cloud.on["CreateFunction"] = func(any) (any, error) {
		return nil, apiErr("InvalidParameterValueException", "The role defined for the function cannot be assumed by Lambda.")
	}
	if _, err := d.Create(context.Background(), fnEntry(fnSpec(), true), fakeContext{}); err == nil {
		t.Fatal("expected failure")
	}
	if h.cloud.count("CreateFunction") != 11 || h.cloud.count("DeleteRole") != 1 {
		t.Fatal(h.cloud.callList())
	}
}

func TestLambdaMidCreateFailureRollsBack(t *testing.T) {
	h, d := lambdaHarness(t)
	h.cloud.on["CreateFunctionUrlConfig"] = func(any) (any, error) { return nil, apiErr("Boom", "boom") }
	_, err := d.Create(context.Background(), fnEntry(fnSpec(), true), fakeContext{})
	if err == nil || !strings.Contains(err.Error(), "boom") {
		t.Fatal(err)
	}
	calls := strings.Split(h.cloud.callList(), ",")
	if tail := strings.Join(calls[len(calls)-4:], ","); tail != "DeleteFunction,DeleteRolePolicy,DetachRolePolicy,DeleteRole" {
		t.Fatal(tail)
	}
}

func TestLambdaExistingRoleIsLeftAlone(t *testing.T) {
	h, d := lambdaHarness(t)
	h.cloud.on["CreateRole"] = func(any) (any, error) { return nil, apiErr("EntityAlreadyExists", "exists") }
	if _, err := d.Create(context.Background(), fnEntry(fnSpec(), true), fakeContext{}); err == nil {
		t.Fatal("expected failure")
	}
	if h.cloud.callList() != "CreateRole" {
		t.Fatal(h.cloud.callList())
	}
}

func TestLambdaCreateFailedStateStopsTheWait(t *testing.T) {
	h, d := lambdaHarness(t)
	h.cloud.on["GetFunctionConfiguration"] = func(any) (any, error) {
		return &lambda.GetFunctionConfigurationOutput{State: types.StateFailed, StateReason: awsString("bad zip")}, nil
	}
	_, err := d.Create(context.Background(), fnEntry(fnSpec(), true), fakeContext{})
	if err == nil || err.Error() != "Lambda app-foo failed: bad zip" {
		t.Fatal(err)
	}
}

func TestLambdaWaitTimesOut(t *testing.T) {
	h, d := lambdaHarness(t)
	h.cloud.on["GetFunctionConfiguration"] = func(any) (any, error) {
		return &lambda.GetFunctionConfigurationOutput{State: types.StatePending}, nil
	}
	err := d.waitForFunction(context.Background(), "app-foo", 3)
	if err == nil || err.Error() != "Timed out waiting for Lambda app-foo to become active" || h.cloud.count("GetFunctionConfiguration") != 3 {
		t.Fatal(err)
	}
}

func TestLambdaIAMURLGrantsNothingWithoutInvokers(t *testing.T) {
	h, d := lambdaHarness(t)
	if _, err := d.Create(context.Background(), fnEntry(fnSpec(), true), fakeContext{}); err != nil {
		t.Fatal(err)
	}
	if h.cloud.count("AddPermission") != 0 {
		t.Fatal("nobody should be granted access")
	}
}

func TestLambdaInvokersAreGrantedBothActions(t *testing.T) {
	h, d := lambdaHarness(t)
	role := "arn:aws:iam::123456789012:role/caller"
	if _, err := d.Create(context.Background(), fnEntry(fnSpec("invokers", strArray(role)), true), fakeContext{}); err != nil {
		t.Fatal(err)
	}
	url := h.cloud.input("AddPermission", 0).(*lambda.AddPermissionInput)
	invoke := h.cloud.input("AddPermission", 1).(*lambda.AddPermissionInput)
	if *url.Action != "lambda:InvokeFunctionUrl" || *url.Principal != role || url.FunctionUrlAuthType != types.FunctionUrlAuthTypeAwsIam ||
		*invoke.Action != "lambda:InvokeFunction" || *invoke.Principal != role || !*invoke.InvokedViaFunctionUrl || *url.StatementId == *invoke.StatementId {
		t.Fatalf("%+v %+v", url, invoke)
	}
}

func TestLambdaPublicURL(t *testing.T) {
	h, d := lambdaHarness(t)
	if _, err := d.Create(context.Background(), fnEntry(fnSpec("auth", str("none"), "invokers", strArray("ignored")), true), fakeContext{}); err != nil {
		t.Fatal(err)
	}
	if h.cloud.input("CreateFunctionUrlConfig", 0).(*lambda.CreateFunctionUrlConfigInput).AuthType != types.FunctionUrlAuthTypeNone {
		t.Fatal("auth type")
	}
	url := h.cloud.input("AddPermission", 0).(*lambda.AddPermissionInput)
	invoke := h.cloud.input("AddPermission", 1).(*lambda.AddPermissionInput)
	if *url.StatementId != "cloudgear-public-url" || *url.Principal != "*" || url.FunctionUrlAuthType != types.FunctionUrlAuthTypeNone ||
		*invoke.StatementId != "cloudgear-public-invoke" || !*invoke.InvokedViaFunctionUrl {
		t.Fatalf("%+v %+v", url, invoke)
	}
}

func TestLambdaStatementThatExistsIsSkippedButConflictsAreNot(t *testing.T) {
	h, d := lambdaHarness(t)
	h.cloud.on["AddPermission"] = func(any) (any, error) {
		return nil, apiErr("ResourceConflictException", "The statement id (cloudgear-public-url) provided already exists. Please provide a new statement id.")
	}
	if _, err := d.Create(context.Background(), fnEntry(fnSpec("auth", str("none")), true), fakeContext{}); err != nil {
		t.Fatal(err)
	}
	h, d = lambdaHarness(t)
	h.cloud.on["AddPermission"] = func(any) (any, error) {
		return nil, apiErr("ResourceConflictException", "The operation cannot be performed at this time. An update is in progress for resource")
	}
	if _, err := d.Create(context.Background(), fnEntry(fnSpec("auth", str("none")), true), fakeContext{}); err == nil || !strings.Contains(err.Error(), "update is in progress") {
		t.Fatal(err)
	}
}

func TestLambdaReservedConcurrencyOnCreate(t *testing.T) {
	h, d := lambdaHarness(t)
	if _, err := d.Create(context.Background(), fnEntry(fnSpec("reserved_concurrency", num("5")), true), fakeContext{}); err != nil {
		t.Fatal(err)
	}
	put := h.cloud.input("PutFunctionConcurrency", 0).(*lambda.PutFunctionConcurrencyInput)
	if *put.FunctionName != "app-foo" || *put.ReservedConcurrentExecutions != 5 {
		t.Fatalf("%+v", put)
	}
}

func baseOutputs() apply.Outputs {
	return apply.Out("arn", functionArn, "role_name", "app-foo-role", "role_arn", "arn:aws:iam::123456789012:role/app-foo-role", "url", "https://app-foo.lambda-url.eu-west-1.on.aws/")
}

func TestLambdaUpdateCodeAndDropPolicy(t *testing.T) {
	h, d := lambdaHarness(t)
	current := currentOf(fnSpec(), baseOutputs())
	next := fnSpec("code", str("v2"), "permissions", jsonx.Array{})
	out, err := d.Update(context.Background(), fnEntry(next, true), current, []string{"code", "permissions"}, fakeContext{})
	if err != nil {
		t.Fatal(err)
	}
	if got := h.cloud.callList(); got != "DeleteRolePolicy,UpdateFunctionCode,GetFunctionConfiguration" {
		t.Fatal(got)
	}
	if len(out) != 0 {
		t.Fatal(out)
	}
}

func TestLambdaUpdateConcurrencyChangeAndClear(t *testing.T) {
	h, d := lambdaHarness(t)
	current := currentOf(fnSpec(), baseOutputs())
	if _, err := d.Update(context.Background(), fnEntry(fnSpec("reserved_concurrency", num("8")), true), current, []string{"config"}, fakeContext{}); err != nil {
		t.Fatal(err)
	}
	if got := h.cloud.callList(); got != "UpdateFunctionConfiguration,GetFunctionConfiguration,PutFunctionConcurrency" {
		t.Fatal(got)
	}
	h, d = lambdaHarness(t)
	current = currentOf(fnSpec("reserved_concurrency", num("8")), baseOutputs())
	if _, err := d.Update(context.Background(), fnEntry(fnSpec(), true), current, []string{"config"}, fakeContext{}); err != nil {
		t.Fatal(err)
	}
	if h.cloud.count("DeleteFunctionConcurrency") != 1 {
		t.Fatal(h.cloud.callList())
	}
}

func TestLambdaUpdateInvokersAddsAndRemovesTheDifference(t *testing.T) {
	h, d := lambdaHarness(t)
	current := currentOf(fnSpec("invokers", strArray("arn:aws:iam::123456789012:role/caller")), baseOutputs())
	if _, err := d.Update(context.Background(), fnEntry(fnSpec("invokers", strArray("123456789012")), true), current, []string{"invokers"}, fakeContext{}); err != nil {
		t.Fatal(err)
	}
	if got := h.cloud.callList(); got != "RemovePermission,RemovePermission,AddPermission,AddPermission" {
		t.Fatal(got)
	}
	if *h.cloud.input("AddPermission", 0).(*lambda.AddPermissionInput).Principal != "123456789012" {
		t.Fatal("principal")
	}
}

func TestLambdaUpdateAuthSwapsPermissions(t *testing.T) {
	h, d := lambdaHarness(t)
	current := currentOf(fnSpec("invokers", strArray("123456789012")), baseOutputs())
	if _, err := d.Update(context.Background(), fnEntry(fnSpec("auth", str("none")), true), current, []string{"auth", "invokers"}, fakeContext{}); err != nil {
		t.Fatal(err)
	}
	want := "UpdateFunctionUrlConfig,RemovePermission,RemovePermission,AddPermission,AddPermission"
	if got := h.cloud.callList(); got != want {
		t.Fatal(got)
	}
	if h.cloud.input("UpdateFunctionUrlConfig", 0).(*lambda.UpdateFunctionUrlConfigInput).AuthType != types.FunctionUrlAuthTypeNone {
		t.Fatal("auth type")
	}
}

func TestLambdaUpdateScheduledOnlyDropsTheURL(t *testing.T) {
	h, d := lambdaHarness(t)
	current := currentOf(fnSpec(), baseOutputs())
	out, err := d.Update(context.Background(), fnEntry(fnSpec("scheduled_only", jsonx.Bool(true)), false), current, nil, fakeContext{})
	if err != nil {
		t.Fatal(err)
	}
	if got := h.cloud.callList(); got != "DeleteFunctionUrlConfig" {
		t.Fatal(got)
	}
	if outputsMap(out)["url"] != "" || len(out) != 1 {
		t.Fatal(out)
	}
}

func TestLambdaUpdateCreatesURLWhenRoutesAppear(t *testing.T) {
	h, d := lambdaHarness(t)
	current := currentOf(fnSpec("scheduled_only", jsonx.Bool(true)), apply.Out("arn", functionArn, "role_name", "app-foo-role", "url", ""))
	out, err := d.Update(context.Background(), fnEntry(fnSpec(), true), current, nil, fakeContext{})
	if err != nil {
		t.Fatal(err)
	}
	if h.cloud.count("CreateFunctionUrlConfig") != 1 || outputsMap(out)["url"] != "https://app-foo.lambda-url.eu-west-1.on.aws/" {
		t.Fatal(h.cloud.callList(), out)
	}
}

func TestLambdaDeleteToleratesMissingPieces(t *testing.T) {
	h, d := lambdaHarness(t)
	h.cloud.on["DeleteFunction"] = func(any) (any, error) { return nil, apiErr("ResourceNotFoundException", "gone") }
	h.cloud.on["DetachRolePolicy"] = func(any) (any, error) { return nil, apiErr("NoSuchEntity", "gone") }
	if err := d.Delete(context.Background(), currentOf(fnSpec(), baseOutputs()), fakeContext{}); err != nil {
		t.Fatal(err)
	}
	if got := h.cloud.callList(); got != "DeleteFunction,DeleteRolePolicy,DetachRolePolicy,DeleteRole" {
		t.Fatal(got)
	}
}

func TestLambdaDeleteLeavesAnImportedRoleAndSharedPolicies(t *testing.T) {
	h, d := lambdaHarness(t)
	policies := jsonx.Array{obj("name", str("mine"), "document", str("{}")), obj("name", str("shared"), "document", str("{}"))}
	current := currentOf(fnSpec("policies", policies), apply.Out("arn", functionArn, "role_name", "shared-role"))
	other := state.Entry{Type: "@aws.Lambda", PhysicalName: "other", Spec: obj("policies", jsonx.Array{obj("name", str("shared"), "document", str("{}"))}), Outputs: apply.Out("role_name", "shared-role")}
	if err := d.Delete(context.Background(), current, fakeContext{other}); err != nil {
		t.Fatal(err)
	}
	if got := h.cloud.callList(); got != "DeleteFunction,DeleteRolePolicy,DeleteRolePolicy" {
		t.Fatal(got)
	}
	if name := *h.cloud.input("DeleteRolePolicy", 0).(*iam.DeleteRolePolicyInput).PolicyName; name != "cloudgear-app-foo" {
		t.Fatal(name)
	}
	if name := *h.cloud.input("DeleteRolePolicy", 1).(*iam.DeleteRolePolicyInput).PolicyName; name != "mine" {
		t.Fatal(name)
	}
}

func TestLambdaEnvironmentResolvesOutputReferences(t *testing.T) {
	h, d := lambdaHarness(t)
	ref := plan.OutputReference + "@aws.Kinesis.stream#arn"
	spec := fnSpec("env", obj("STREAM", str(ref), "PLAIN", str("x")), "options", obj("env.EXTRA", str("1"), "tracing", str("Active")))
	dc := fakeContext{{Key: "@aws.Kinesis.stream", Outputs: apply.Out("arn", "arn:aws:kinesis:eu-west-1:1:stream/s")}}
	if _, err := d.Create(context.Background(), fnEntry(spec, true), dc); err != nil {
		t.Fatal(err)
	}
	vars := h.cloud.input("CreateFunction", 0).(*lambda.CreateFunctionInput).Environment.Variables
	if vars["STREAM"] != "arn:aws:kinesis:eu-west-1:1:stream/s" || vars["PLAIN"] != "x" || vars["EXTRA"] != "1" {
		t.Fatal(vars)
	}
	if h.cloud.input("CreateFunction", 0).(*lambda.CreateFunctionInput).TracingConfig.Mode != types.TracingModeActive {
		t.Fatal("tracing")
	}
	policy := *h.cloud.input("PutRolePolicy", 0).(*iam.PutRolePolicyInput).PolicyDocument
	if !strings.Contains(policy, "xray:PutTraceSegments") {
		t.Fatal(policy)
	}

	h, d = lambdaHarness(t)
	_, err := d.Create(context.Background(), fnEntry(spec, true), fakeContext{})
	if err == nil || err.Error() != "@aws.Kinesis.stream has no arn yet, so STREAM cannot be set; apply it first" {
		t.Fatal(err)
	}
	if h.cloud.count("DeleteRole") != 1 {
		t.Fatal("a failure before CreateFunction should roll the role back", h.cloud.callList())
	}
}

func TestLambdaArchiveBundleIsUploadedAsIs(t *testing.T) {
	h, d := lambdaHarness(t)
	h.c.bundles = fakeBundles{index: []byte("PK-finished-zip")}
	spec := fnSpec("archive", jsonx.Bool(true), "handler", str("app.main"), "architecture", str("arm64"))
	entry := fnEntry(spec, true)
	entry.Source.(*config.Function).Bundle.Archive = true
	if _, err := d.Create(context.Background(), entry, fakeContext{}); err != nil {
		t.Fatal(err)
	}
	create := h.cloud.input("CreateFunction", 0).(*lambda.CreateFunctionInput)
	if string(create.Code.ZipFile) != "PK-finished-zip" || *create.Handler != "app.main" || create.Architectures[0] != types.ArchitectureArm64 {
		t.Fatalf("%+v", create)
	}
	if _, set := create.Environment.Variables["NODE_OPTIONS"]; set {
		t.Fatal("a finished zip is not a Node program")
	}
}

func TestLambdaScriptBundleZipHoldsIncludedFiles(t *testing.T) {
	h, d := lambdaHarness(t)
	h.c.bundles = fakeBundles{index: []byte("main"), included: []bundles.File{{Name: "data/a.txt", Data: []byte("a")}}}
	if _, err := d.Create(context.Background(), fnEntry(fnSpec(), true), fakeContext{}); err != nil {
		t.Fatal(err)
	}
	r := zipReader(t, h.cloud.input("CreateFunction", 0).(*lambda.CreateFunctionInput).Code.ZipFile)
	if len(r.File) != 2 || r.File[0].Name != "index.mjs" || r.File[1].Name != "data/a.txt" || readZipFile(t, r.File[1]) != "a" || r.File[0].Mode().Perm() != 0o644 {
		t.Fatal(r.File)
	}
}

func TestLambdaVPCNeedsAResolver(t *testing.T) {
	_, d := lambdaHarness(t)
	saved := networkResolver
	defer func() { networkResolver = saved }()
	networkResolver = nil
	if _, err := d.Create(context.Background(), fnEntry(fnSpec("options", obj("vpc", str("default"))), true), fakeContext{}); err == nil {
		t.Fatal("expected failure without a network resolver")
	}
}

func TestLambdaVPCCreateAttachesAccessPolicy(t *testing.T) {
	h, d := lambdaHarness(t)
	saved := networkResolver
	defer func() { networkResolver = saved }()
	networkResolver = func(context.Context, *clients, []config.KV) (*ResolvedNetwork, error) {
		return &ResolvedNetwork{VPCID: "vpc-1", SubnetIDs: []string{"subnet-a", "subnet-b"}, SecurityGroupIDs: []string{"sg-1"}}, nil
	}
	out, err := d.Create(context.Background(), fnEntry(fnSpec("options", obj("vpc", str("default"))), true), fakeContext{})
	if err != nil {
		t.Fatal(err)
	}
	if got := h.cloud.callList(); !strings.HasPrefix(got, "CreateRole,AttachRolePolicy,AttachRolePolicy,PutRolePolicy") {
		t.Fatal(got)
	}
	if *h.cloud.input("AttachRolePolicy", 1).(*iam.AttachRolePolicyInput).PolicyArn != vpcAccessPolicy {
		t.Fatal("vpc policy")
	}
	vpc := h.cloud.input("CreateFunction", 0).(*lambda.CreateFunctionInput).VpcConfig
	if strings.Join(vpc.SubnetIds, ",") != "subnet-a,subnet-b" || strings.Join(vpc.SecurityGroupIds, ",") != "sg-1" {
		t.Fatalf("%+v", vpc)
	}
	got := outputsMap(out)
	if got["vpc_id"] != "vpc-1" || got["subnet_ids"] != "subnet-a,subnet-b" || got["security_group_ids"] != "sg-1" {
		t.Fatal(got)
	}
}

func TestLambdaUpdateOutOfVPCDetachesTheAccessPolicy(t *testing.T) {
	h, d := lambdaHarness(t)
	current := currentOf(fnSpec("options", obj("vpc", str("default"))), mergeOutputs(baseOutputs(), apply.Out("vpc_id", "vpc-1", "subnet_ids", "s", "security_group_ids", "g")))
	out, err := d.Update(context.Background(), fnEntry(fnSpec(), true), current, []string{"config"}, fakeContext{})
	if err != nil {
		t.Fatal(err)
	}
	if got := h.cloud.callList(); got != "UpdateFunctionConfiguration,GetFunctionConfiguration,DetachRolePolicy" {
		t.Fatal(got)
	}
	cfg := h.cloud.input("UpdateFunctionConfiguration", 0).(*lambda.UpdateFunctionConfigurationInput)
	if len(cfg.VpcConfig.SubnetIds) != 0 || cfg.VpcConfig.SubnetIds == nil {
		t.Fatalf("%+v", cfg.VpcConfig)
	}
	if got := outputsMap(out); got["vpc_id"] != "" || got["subnet_ids"] != "" {
		t.Fatal(got)
	}
}

func TestLambdaPolicySizeLimit(t *testing.T) {
	_, d := lambdaHarness(t)
	big := obj("name", str("big"), "document", str(strings.Repeat("x", maxRolePolicyChars)))
	_, err := d.Create(context.Background(), fnEntry(fnSpec("policies", jsonx.Array{big}), true), fakeContext{})
	if err == nil || !strings.HasPrefix(err.Error(), "The inline policies of app-foo-role would total") {
		t.Fatal(err)
	}
}

func TestLambdaDeclaredPoliciesAreWrittenAndStalePoliciesRemoved(t *testing.T) {
	h, d := lambdaHarness(t)
	policies := jsonx.Array{obj("name", str("extra"), "document", str(`{"Version":"2012-10-17","Statement":[]}`))}
	current := currentOf(fnSpec("policies", jsonx.Array{obj("name", str("old"), "document", str("{}"))}), baseOutputs())
	if _, err := d.Update(context.Background(), fnEntry(fnSpec("policies", policies), true), current, []string{"permissions"}, fakeContext{}); err != nil {
		t.Fatal(err)
	}
	if got := h.cloud.callList(); got != "DeleteRolePolicy,PutRolePolicy,PutRolePolicy" {
		t.Fatal(got)
	}
	if *h.cloud.input("DeleteRolePolicy", 0).(*iam.DeleteRolePolicyInput).PolicyName != "old" || *h.cloud.input("PutRolePolicy", 1).(*iam.PutRolePolicyInput).PolicyName != "extra" {
		t.Fatal("policy names")
	}
}

func TestLambdaPutRolePolicyRetriesWhileTheRolePropagates(t *testing.T) {
	h, d := lambdaHarness(t)
	n := 0
	h.cloud.on["PutRolePolicy"] = func(any) (any, error) {
		n++
		if n < 3 {
			return nil, apiErr("NoSuchEntity", "role not found")
		}
		return nil, nil
	}
	if _, err := d.Create(context.Background(), fnEntry(fnSpec(), true), fakeContext{}); err != nil {
		t.Fatal(err)
	}
	if h.cloud.count("PutRolePolicy") != 3 {
		t.Fatal(h.cloud.callList())
	}
}

func TestAccountOf(t *testing.T) {
	if got, err := accountOf("arn:aws:iam::123456789012:role/x"); err != nil || got != "123456789012" {
		t.Fatal(got, err)
	}
	if _, err := accountOf(""); err == nil || err.Error() != "The function's role has no ARN in state; destroy and apply it again to grant it secrets" {
		t.Fatal(err)
	}
}
