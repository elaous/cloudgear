package aws

import (
	"context"
	"strings"
	"sync"
	"time"

	"github.com/aws/aws-sdk-go-v2/service/apigatewayv2"
	"github.com/aws/aws-sdk-go-v2/service/eventbridge"
	"github.com/aws/aws-sdk-go-v2/service/iam"
	"github.com/aws/aws-sdk-go-v2/service/lambda"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/aws/smithy-go"
	"github.com/elaous/cloudgear/cli/internal/apply"
	"github.com/elaous/cloudgear/cli/internal/config"
	"github.com/elaous/cloudgear/cli/internal/drivers/bundles"
	"github.com/elaous/cloudgear/cli/internal/drivers/dns"
	"github.com/elaous/cloudgear/cli/internal/jsonx"
	"github.com/elaous/cloudgear/cli/internal/state"
)

// fakeCloud answers every SDK call of the five services the drivers use, and records them as "Method" in order.
type fakeCloud struct {
	mu     sync.Mutex
	calls  []string
	inputs []any
	// on answers a method; a nil output is an empty response.
	on map[string]func(in any) (any, error)
}

func (f *fakeCloud) do(method string, in any) (any, error) {
	f.mu.Lock()
	f.calls = append(f.calls, method)
	f.inputs = append(f.inputs, in)
	handler := f.on[method]
	f.mu.Unlock()
	if handler != nil {
		return handler(in)
	}
	return nil, nil
}

func (f *fakeCloud) callList() string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return strings.Join(f.calls, ",")
}

// input is the input of the n-th (from 0) call of a method.
func (f *fakeCloud) input(method string, n int) any {
	f.mu.Lock()
	defer f.mu.Unlock()
	for i, c := range f.calls {
		if c == method {
			if n == 0 {
				return f.inputs[i]
			}
			n--
		}
	}
	return nil
}

func (f *fakeCloud) count(method string) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	n := 0
	for _, c := range f.calls {
		if c == method {
			n++
		}
	}
	return n
}

func typed[T any](out any, err error) (*T, error) {
	if out == nil {
		return new(T), err
	}
	return out.(*T), err
}

func apiErr(code, message string) error { return &smithy.GenericAPIError{Code: code, Message: message} }

func (f *fakeCloud) CreateBucket(_ context.Context, in *s3.CreateBucketInput, _ ...func(*s3.Options)) (*s3.CreateBucketOutput, error) {
	return typed[s3.CreateBucketOutput](f.do("CreateBucket", in))
}
func (f *fakeCloud) DeleteBucket(_ context.Context, in *s3.DeleteBucketInput, _ ...func(*s3.Options)) (*s3.DeleteBucketOutput, error) {
	return typed[s3.DeleteBucketOutput](f.do("DeleteBucket", in))
}
func (f *fakeCloud) PutBucketTagging(_ context.Context, in *s3.PutBucketTaggingInput, _ ...func(*s3.Options)) (*s3.PutBucketTaggingOutput, error) {
	return typed[s3.PutBucketTaggingOutput](f.do("PutBucketTagging", in))
}
func (f *fakeCloud) PutBucketVersioning(_ context.Context, in *s3.PutBucketVersioningInput, _ ...func(*s3.Options)) (*s3.PutBucketVersioningOutput, error) {
	return typed[s3.PutBucketVersioningOutput](f.do("PutBucketVersioning", in))
}
func (f *fakeCloud) PutObjectLockConfiguration(_ context.Context, in *s3.PutObjectLockConfigurationInput, _ ...func(*s3.Options)) (*s3.PutObjectLockConfigurationOutput, error) {
	return typed[s3.PutObjectLockConfigurationOutput](f.do("PutObjectLockConfiguration", in))
}
func (f *fakeCloud) PutBucketWebsite(_ context.Context, in *s3.PutBucketWebsiteInput, _ ...func(*s3.Options)) (*s3.PutBucketWebsiteOutput, error) {
	return typed[s3.PutBucketWebsiteOutput](f.do("PutBucketWebsite", in))
}
func (f *fakeCloud) DeleteBucketWebsite(_ context.Context, in *s3.DeleteBucketWebsiteInput, _ ...func(*s3.Options)) (*s3.DeleteBucketWebsiteOutput, error) {
	return typed[s3.DeleteBucketWebsiteOutput](f.do("DeleteBucketWebsite", in))
}
func (f *fakeCloud) PutBucketCors(_ context.Context, in *s3.PutBucketCorsInput, _ ...func(*s3.Options)) (*s3.PutBucketCorsOutput, error) {
	return typed[s3.PutBucketCorsOutput](f.do("PutBucketCors", in))
}
func (f *fakeCloud) DeleteBucketCors(_ context.Context, in *s3.DeleteBucketCorsInput, _ ...func(*s3.Options)) (*s3.DeleteBucketCorsOutput, error) {
	return typed[s3.DeleteBucketCorsOutput](f.do("DeleteBucketCors", in))
}
func (f *fakeCloud) PutObject(_ context.Context, in *s3.PutObjectInput, _ ...func(*s3.Options)) (*s3.PutObjectOutput, error) {
	return typed[s3.PutObjectOutput](f.do("PutObject", in))
}
func (f *fakeCloud) DeleteObjects(_ context.Context, in *s3.DeleteObjectsInput, _ ...func(*s3.Options)) (*s3.DeleteObjectsOutput, error) {
	return typed[s3.DeleteObjectsOutput](f.do("DeleteObjects", in))
}

func (f *fakeCloud) AddPermission(_ context.Context, in *lambda.AddPermissionInput, _ ...func(*lambda.Options)) (*lambda.AddPermissionOutput, error) {
	return typed[lambda.AddPermissionOutput](f.do("AddPermission", in))
}
func (f *fakeCloud) RemovePermission(_ context.Context, in *lambda.RemovePermissionInput, _ ...func(*lambda.Options)) (*lambda.RemovePermissionOutput, error) {
	return typed[lambda.RemovePermissionOutput](f.do("RemovePermission", in))
}
func (f *fakeCloud) GetPolicy(_ context.Context, in *lambda.GetPolicyInput, _ ...func(*lambda.Options)) (*lambda.GetPolicyOutput, error) {
	return typed[lambda.GetPolicyOutput](f.do("GetPolicy", in))
}
func (f *fakeCloud) CreateFunction(_ context.Context, in *lambda.CreateFunctionInput, _ ...func(*lambda.Options)) (*lambda.CreateFunctionOutput, error) {
	return typed[lambda.CreateFunctionOutput](f.do("CreateFunction", in))
}
func (f *fakeCloud) DeleteFunction(_ context.Context, in *lambda.DeleteFunctionInput, _ ...func(*lambda.Options)) (*lambda.DeleteFunctionOutput, error) {
	return typed[lambda.DeleteFunctionOutput](f.do("DeleteFunction", in))
}
func (f *fakeCloud) GetFunctionConfiguration(_ context.Context, in *lambda.GetFunctionConfigurationInput, _ ...func(*lambda.Options)) (*lambda.GetFunctionConfigurationOutput, error) {
	return typed[lambda.GetFunctionConfigurationOutput](f.do("GetFunctionConfiguration", in))
}
func (f *fakeCloud) UpdateFunctionCode(_ context.Context, in *lambda.UpdateFunctionCodeInput, _ ...func(*lambda.Options)) (*lambda.UpdateFunctionCodeOutput, error) {
	return typed[lambda.UpdateFunctionCodeOutput](f.do("UpdateFunctionCode", in))
}
func (f *fakeCloud) UpdateFunctionConfiguration(_ context.Context, in *lambda.UpdateFunctionConfigurationInput, _ ...func(*lambda.Options)) (*lambda.UpdateFunctionConfigurationOutput, error) {
	return typed[lambda.UpdateFunctionConfigurationOutput](f.do("UpdateFunctionConfiguration", in))
}
func (f *fakeCloud) CreateFunctionUrlConfig(_ context.Context, in *lambda.CreateFunctionUrlConfigInput, _ ...func(*lambda.Options)) (*lambda.CreateFunctionUrlConfigOutput, error) {
	return typed[lambda.CreateFunctionUrlConfigOutput](f.do("CreateFunctionUrlConfig", in))
}
func (f *fakeCloud) UpdateFunctionUrlConfig(_ context.Context, in *lambda.UpdateFunctionUrlConfigInput, _ ...func(*lambda.Options)) (*lambda.UpdateFunctionUrlConfigOutput, error) {
	return typed[lambda.UpdateFunctionUrlConfigOutput](f.do("UpdateFunctionUrlConfig", in))
}
func (f *fakeCloud) DeleteFunctionUrlConfig(_ context.Context, in *lambda.DeleteFunctionUrlConfigInput, _ ...func(*lambda.Options)) (*lambda.DeleteFunctionUrlConfigOutput, error) {
	return typed[lambda.DeleteFunctionUrlConfigOutput](f.do("DeleteFunctionUrlConfig", in))
}
func (f *fakeCloud) PutFunctionConcurrency(_ context.Context, in *lambda.PutFunctionConcurrencyInput, _ ...func(*lambda.Options)) (*lambda.PutFunctionConcurrencyOutput, error) {
	return typed[lambda.PutFunctionConcurrencyOutput](f.do("PutFunctionConcurrency", in))
}
func (f *fakeCloud) DeleteFunctionConcurrency(_ context.Context, in *lambda.DeleteFunctionConcurrencyInput, _ ...func(*lambda.Options)) (*lambda.DeleteFunctionConcurrencyOutput, error) {
	return typed[lambda.DeleteFunctionConcurrencyOutput](f.do("DeleteFunctionConcurrency", in))
}

func (f *fakeCloud) CreateRole(_ context.Context, in *iam.CreateRoleInput, _ ...func(*iam.Options)) (*iam.CreateRoleOutput, error) {
	return typed[iam.CreateRoleOutput](f.do("CreateRole", in))
}
func (f *fakeCloud) DeleteRole(_ context.Context, in *iam.DeleteRoleInput, _ ...func(*iam.Options)) (*iam.DeleteRoleOutput, error) {
	return typed[iam.DeleteRoleOutput](f.do("DeleteRole", in))
}
func (f *fakeCloud) AttachRolePolicy(_ context.Context, in *iam.AttachRolePolicyInput, _ ...func(*iam.Options)) (*iam.AttachRolePolicyOutput, error) {
	return typed[iam.AttachRolePolicyOutput](f.do("AttachRolePolicy", in))
}
func (f *fakeCloud) DetachRolePolicy(_ context.Context, in *iam.DetachRolePolicyInput, _ ...func(*iam.Options)) (*iam.DetachRolePolicyOutput, error) {
	return typed[iam.DetachRolePolicyOutput](f.do("DetachRolePolicy", in))
}
func (f *fakeCloud) PutRolePolicy(_ context.Context, in *iam.PutRolePolicyInput, _ ...func(*iam.Options)) (*iam.PutRolePolicyOutput, error) {
	return typed[iam.PutRolePolicyOutput](f.do("PutRolePolicy", in))
}
func (f *fakeCloud) DeleteRolePolicy(_ context.Context, in *iam.DeleteRolePolicyInput, _ ...func(*iam.Options)) (*iam.DeleteRolePolicyOutput, error) {
	return typed[iam.DeleteRolePolicyOutput](f.do("DeleteRolePolicy", in))
}

func (f *fakeCloud) CreateEventBus(_ context.Context, in *eventbridge.CreateEventBusInput, _ ...func(*eventbridge.Options)) (*eventbridge.CreateEventBusOutput, error) {
	return typed[eventbridge.CreateEventBusOutput](f.do("CreateEventBus", in))
}
func (f *fakeCloud) DeleteEventBus(_ context.Context, in *eventbridge.DeleteEventBusInput, _ ...func(*eventbridge.Options)) (*eventbridge.DeleteEventBusOutput, error) {
	return typed[eventbridge.DeleteEventBusOutput](f.do("DeleteEventBus", in))
}
func (f *fakeCloud) PutRule(_ context.Context, in *eventbridge.PutRuleInput, _ ...func(*eventbridge.Options)) (*eventbridge.PutRuleOutput, error) {
	return typed[eventbridge.PutRuleOutput](f.do("PutRule", in))
}
func (f *fakeCloud) DeleteRule(_ context.Context, in *eventbridge.DeleteRuleInput, _ ...func(*eventbridge.Options)) (*eventbridge.DeleteRuleOutput, error) {
	return typed[eventbridge.DeleteRuleOutput](f.do("DeleteRule", in))
}
func (f *fakeCloud) PutTargets(_ context.Context, in *eventbridge.PutTargetsInput, _ ...func(*eventbridge.Options)) (*eventbridge.PutTargetsOutput, error) {
	return typed[eventbridge.PutTargetsOutput](f.do("PutTargets", in))
}
func (f *fakeCloud) RemoveTargets(_ context.Context, in *eventbridge.RemoveTargetsInput, _ ...func(*eventbridge.Options)) (*eventbridge.RemoveTargetsOutput, error) {
	return typed[eventbridge.RemoveTargetsOutput](f.do("RemoveTargets", in))
}

func (f *fakeCloud) CreateApi(_ context.Context, in *apigatewayv2.CreateApiInput, _ ...func(*apigatewayv2.Options)) (*apigatewayv2.CreateApiOutput, error) {
	return typed[apigatewayv2.CreateApiOutput](f.do("CreateApi", in))
}
func (f *fakeCloud) DeleteApi(_ context.Context, in *apigatewayv2.DeleteApiInput, _ ...func(*apigatewayv2.Options)) (*apigatewayv2.DeleteApiOutput, error) {
	return typed[apigatewayv2.DeleteApiOutput](f.do("DeleteApi", in))
}
func (f *fakeCloud) CreateApiMapping(_ context.Context, in *apigatewayv2.CreateApiMappingInput, _ ...func(*apigatewayv2.Options)) (*apigatewayv2.CreateApiMappingOutput, error) {
	return typed[apigatewayv2.CreateApiMappingOutput](f.do("CreateApiMapping", in))
}
func (f *fakeCloud) DeleteApiMapping(_ context.Context, in *apigatewayv2.DeleteApiMappingInput, _ ...func(*apigatewayv2.Options)) (*apigatewayv2.DeleteApiMappingOutput, error) {
	return typed[apigatewayv2.DeleteApiMappingOutput](f.do("DeleteApiMapping", in))
}
func (f *fakeCloud) GetApiMappings(_ context.Context, in *apigatewayv2.GetApiMappingsInput, _ ...func(*apigatewayv2.Options)) (*apigatewayv2.GetApiMappingsOutput, error) {
	return typed[apigatewayv2.GetApiMappingsOutput](f.do("GetApiMappings", in))
}
func (f *fakeCloud) CreateDomainName(_ context.Context, in *apigatewayv2.CreateDomainNameInput, _ ...func(*apigatewayv2.Options)) (*apigatewayv2.CreateDomainNameOutput, error) {
	return typed[apigatewayv2.CreateDomainNameOutput](f.do("CreateDomainName", in))
}
func (f *fakeCloud) GetDomainName(_ context.Context, in *apigatewayv2.GetDomainNameInput, _ ...func(*apigatewayv2.Options)) (*apigatewayv2.GetDomainNameOutput, error) {
	return typed[apigatewayv2.GetDomainNameOutput](f.do("GetDomainName", in))
}
func (f *fakeCloud) UpdateDomainName(_ context.Context, in *apigatewayv2.UpdateDomainNameInput, _ ...func(*apigatewayv2.Options)) (*apigatewayv2.UpdateDomainNameOutput, error) {
	return typed[apigatewayv2.UpdateDomainNameOutput](f.do("UpdateDomainName", in))
}
func (f *fakeCloud) DeleteDomainName(_ context.Context, in *apigatewayv2.DeleteDomainNameInput, _ ...func(*apigatewayv2.Options)) (*apigatewayv2.DeleteDomainNameOutput, error) {
	return typed[apigatewayv2.DeleteDomainNameOutput](f.do("DeleteDomainName", in))
}
func (f *fakeCloud) CreateIntegration(_ context.Context, in *apigatewayv2.CreateIntegrationInput, _ ...func(*apigatewayv2.Options)) (*apigatewayv2.CreateIntegrationOutput, error) {
	return typed[apigatewayv2.CreateIntegrationOutput](f.do("CreateIntegration", in))
}
func (f *fakeCloud) GetIntegrations(_ context.Context, in *apigatewayv2.GetIntegrationsInput, _ ...func(*apigatewayv2.Options)) (*apigatewayv2.GetIntegrationsOutput, error) {
	return typed[apigatewayv2.GetIntegrationsOutput](f.do("GetIntegrations", in))
}
func (f *fakeCloud) UpdateIntegration(_ context.Context, in *apigatewayv2.UpdateIntegrationInput, _ ...func(*apigatewayv2.Options)) (*apigatewayv2.UpdateIntegrationOutput, error) {
	return typed[apigatewayv2.UpdateIntegrationOutput](f.do("UpdateIntegration", in))
}
func (f *fakeCloud) DeleteIntegration(_ context.Context, in *apigatewayv2.DeleteIntegrationInput, _ ...func(*apigatewayv2.Options)) (*apigatewayv2.DeleteIntegrationOutput, error) {
	return typed[apigatewayv2.DeleteIntegrationOutput](f.do("DeleteIntegration", in))
}
func (f *fakeCloud) CreateRoute(_ context.Context, in *apigatewayv2.CreateRouteInput, _ ...func(*apigatewayv2.Options)) (*apigatewayv2.CreateRouteOutput, error) {
	return typed[apigatewayv2.CreateRouteOutput](f.do("CreateRoute", in))
}
func (f *fakeCloud) GetRoutes(_ context.Context, in *apigatewayv2.GetRoutesInput, _ ...func(*apigatewayv2.Options)) (*apigatewayv2.GetRoutesOutput, error) {
	return typed[apigatewayv2.GetRoutesOutput](f.do("GetRoutes", in))
}
func (f *fakeCloud) UpdateRoute(_ context.Context, in *apigatewayv2.UpdateRouteInput, _ ...func(*apigatewayv2.Options)) (*apigatewayv2.UpdateRouteOutput, error) {
	return typed[apigatewayv2.UpdateRouteOutput](f.do("UpdateRoute", in))
}
func (f *fakeCloud) DeleteRoute(_ context.Context, in *apigatewayv2.DeleteRouteInput, _ ...func(*apigatewayv2.Options)) (*apigatewayv2.DeleteRouteOutput, error) {
	return typed[apigatewayv2.DeleteRouteOutput](f.do("DeleteRoute", in))
}
func (f *fakeCloud) CreateStage(_ context.Context, in *apigatewayv2.CreateStageInput, _ ...func(*apigatewayv2.Options)) (*apigatewayv2.CreateStageOutput, error) {
	return typed[apigatewayv2.CreateStageOutput](f.do("CreateStage", in))
}

// fakeBundles returns the same bundle for every function.
type fakeBundles struct {
	index    []byte
	included []bundles.File
}

func (b fakeBundles) ReadBundle(*config.Function) ([]byte, error) { return b.index, nil }
func (b fakeBundles) ReadIncluded(*config.Function) ([]bundles.File, error) {
	return b.included, nil
}

// fakeDNS keeps records in memory.
type fakeDNS struct {
	mu      sync.Mutex
	records map[string]dns.Record
	calls   []string
}

func (d *fakeDNS) Upsert(_ context.Context, r dns.Record) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.calls = append(d.calls, "upsert "+r.Name)
	if d.records == nil {
		d.records = map[string]dns.Record{}
	}
	d.records[string(r.Type)+" "+r.Name] = r
	return nil
}
func (d *fakeDNS) Remove(_ context.Context, name string, typ dns.RecordType) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.calls = append(d.calls, "remove "+name)
	delete(d.records, string(typ)+" "+name)
	return nil
}
func (d *fakeDNS) Get(_ context.Context, name string, typ dns.RecordType) (*dns.Record, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	r, ok := d.records[string(typ)+" "+name]
	if !ok {
		return nil, nil
	}
	return &r, nil
}

// fakeContext is a driver context over a few state entries.
type fakeContext []state.Entry

func (c fakeContext) Entry(key string) (state.Entry, bool) {
	for _, e := range c {
		if e.Key == key {
			return e, true
		}
	}
	return state.Entry{}, false
}
func (c fakeContext) Entries() []state.Entry { return c }

type harness struct {
	cloud *fakeCloud
	c     *clients
	dns   *fakeDNS
	logs  []string
}

func newHarness(t interface{ Helper() }, dir string) *harness {
	cloud := &fakeCloud{on: map[string]func(any) (any, error){
		"HeadBucket": func(any) (any, error) { return nil, apiErr("NotFound", "no such bucket") },
	}}
	h := &harness{cloud: cloud, dns: &fakeDNS{}}
	tags, _ := baseTags(TagInput{Project: "shop", Version: Version, Env: "prod", Author: "ada"})
	h.c = &clients{
		region: "eu-west-1", tagger: taggerFor(tags), log: func(m string) { h.logs = append(h.logs, m) },
		sleepFor:   func(context.Context, time.Duration) error { return nil },
		dnsFactory: func(context.Context, string, string, *config.SecretRef) (dns.Driver, error) { return h.dns, nil },
		bundles:    fakeBundles{index: []byte("export const handler = 1")}, siteRoot: dir,
		fakes: map[string]any{"s3": S3API(cloud), "lambda": LambdaAPI(cloud), "iam": IAMAPI(fakeIAM{cloud}), "events": EventsAPI(cloud), "apigateway": APIGatewayAPI(cloud)},
	}
	return h
}

func awsString(s string) *string { return &s }

func str(s string) jsonx.Value { return jsonx.String(s) }
func num(n string) jsonx.Value { return jsonx.Number(n) }

func obj(pairs ...any) jsonx.Object {
	o := jsonx.Object{}
	for i := 0; i+1 < len(pairs); i += 2 {
		o = o.Set(pairs[i].(string), pairs[i+1].(jsonx.Value))
	}
	return o
}

func strArray(items ...string) jsonx.Array {
	a := jsonx.Array{}
	for _, s := range items {
		a = append(a, jsonx.String(s))
	}
	return a
}

func outputsMap(o apply.Outputs) map[string]string {
	out := map[string]string{}
	for _, m := range o {
		out[m.Key] = string(m.Value.(jsonx.String))
	}
	return out
}
