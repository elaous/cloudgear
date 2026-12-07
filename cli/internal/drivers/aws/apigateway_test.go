package aws

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/aws/aws-sdk-go-v2/service/apigatewayv2"
	"github.com/aws/aws-sdk-go-v2/service/apigatewayv2/types"
	"github.com/aws/aws-sdk-go-v2/service/lambda"
	"github.com/elaous/cloudgear/cli/internal/apply"
	"github.com/elaous/cloudgear/cli/internal/drivers/dns"
	"github.com/elaous/cloudgear/cli/internal/jsonx"
	"github.com/elaous/cloudgear/cli/internal/plan"
	"github.com/elaous/cloudgear/cli/internal/state"
)

const certArn = "arn:aws:acm:eu-west-1:123456789012:certificate/c1"

func apiEntry() plan.DesiredEntry {
	spec := obj("domain", str("api.example.com"), "region", str("eu-west-1"), "dns_provider", str("aws"), "dns_zone", str("example.com"),
		"routes", jsonx.Array{obj("key", str("GET /a"), "function", str("app-foo")), obj("key", str("POST /b"), "function", str("app-foo"))})
	return plan.DesiredEntry{Kind: "resource", Type: "@aws.ApiGateway", Name: "api.example.com", PhysicalName: "api.example.com", Spec: spec,
		Deps: []string{"@aws.Certificate.api.example.com", "@aws.Lambda.foo"}}
}

func apiContext() fakeContext {
	return fakeContext{
		{Key: "@aws.Certificate.api.example.com", Outputs: apply.Out("arn", certArn)},
		{Key: "@aws.Lambda.foo", Type: "@aws.Lambda", PhysicalName: "app-foo", Outputs: apply.Out("arn", functionArn)},
	}
}

func apiHarness(t *testing.T) *harness {
	h := newHarness(t, t.TempDir())
	h.cloud.on["CreateApi"] = func(any) (any, error) {
		return &apigatewayv2.CreateApiOutput{ApiId: awsString("api1"), ApiEndpoint: awsString("https://api1.execute-api.eu-west-1.amazonaws.com")}, nil
	}
	h.cloud.on["CreateIntegration"] = func(any) (any, error) {
		return &apigatewayv2.CreateIntegrationOutput{IntegrationId: awsString("int-1")}, nil
	}
	h.cloud.on["GetDomainName"] = func(any) (any, error) { return nil, apiErr("NotFoundException", "no domain") }
	h.cloud.on["CreateDomainName"] = func(any) (any, error) {
		return &apigatewayv2.CreateDomainNameOutput{DomainNameConfigurations: []types.DomainNameConfiguration{{ApiGatewayDomainName: awsString("d-1.execute-api.eu-west-1.amazonaws.com")}}}, nil
	}
	return h
}

func TestAPIGatewayCreate(t *testing.T) {
	h := apiHarness(t)
	out, err := apiGatewayDriver{h.c}.Create(context.Background(), apiEntry(), apiContext())
	if err != nil {
		t.Fatal(err)
	}
	want := "CreateApi,GetIntegrations,CreateIntegration,GetRoutes,CreateRoute,CreateRoute,AddPermission,CreateStage,GetDomainName,CreateDomainName,CreateApiMapping"
	if got := h.cloud.callList(); got != want {
		t.Fatal(got)
	}
	api := h.cloud.input("CreateApi", 0).(*apigatewayv2.CreateApiInput)
	if *api.Name != "cloudgear-api.example.com" || api.ProtocolType != types.ProtocolTypeHttp || api.Tags["cloudgear:resource"] != "api.example.com" {
		t.Fatalf("%+v", api)
	}
	integration := h.cloud.input("CreateIntegration", 0).(*apigatewayv2.CreateIntegrationInput)
	if *integration.IntegrationUri != functionArn || *integration.PayloadFormatVersion != "2.0" || *integration.Description != "app-foo" {
		t.Fatalf("%+v", integration)
	}
	route := h.cloud.input("CreateRoute", 1).(*apigatewayv2.CreateRouteInput)
	if *route.RouteKey != "POST /b" || *route.Target != "integrations/int-1" || route.AuthorizationType != types.AuthorizationTypeNone {
		t.Fatalf("%+v", route)
	}
	perm := h.cloud.input("AddPermission", 0).(*lambda.AddPermissionInput)
	if *perm.SourceArn != "arn:aws:execute-api:eu-west-1:123456789012:api1/*/*" || *perm.Principal != "apigateway.amazonaws.com" {
		t.Fatalf("%+v", perm)
	}
	stage := h.cloud.input("CreateStage", 0).(*apigatewayv2.CreateStageInput)
	if *stage.StageName != "$default" || !*stage.AutoDeploy {
		t.Fatalf("%+v", stage)
	}
	got := outputsMap(out)
	if got["api_id"] != "api1" || got["domain_name"] != "d-1.execute-api.eu-west-1.amazonaws.com" || got["url"] != "https://api.example.com" || got["domain_created"] != "true" {
		t.Fatal(got)
	}
	record, _ := h.dns.Get(context.Background(), "api.example.com", "CNAME")
	if record == nil || record.Values[0] != "d-1.execute-api.eu-west-1.amazonaws.com" || record.TTL != 300 {
		t.Fatalf("%+v", record)
	}
}

func TestAPIGatewayRefusesWithoutCertificateOrInOtherRegion(t *testing.T) {
	h := apiHarness(t)
	_, err := apiGatewayDriver{h.c}.Create(context.Background(), apiEntry(), fakeContext{})
	if err == nil || err.Error() != "Certificate for api.example.com is not issued yet" {
		t.Fatal(err)
	}
	dc := apiContext()
	dc[0].Outputs = apply.Out("arn", "arn:aws:acm:us-east-1:1:certificate/c1")
	_, err = apiGatewayDriver{h.c}.Create(context.Background(), apiEntry(), dc)
	if err == nil || err.Error() != "The certificate for api.example.com is in us-east-1 but the API is in eu-west-1; they must match" {
		t.Fatal(err)
	}
	if h.cloud.callList() != "" {
		t.Fatal("nothing should be created", h.cloud.callList())
	}
}

func TestAPIGatewayNeedsFunctionARNs(t *testing.T) {
	h := apiHarness(t)
	dc := apiContext()[:1]
	_, err := apiGatewayDriver{h.c}.Create(context.Background(), apiEntry(), dc)
	if err == nil || err.Error() != `Function "app-foo" has no ARN yet; apply it first` {
		t.Fatal(err)
	}
}

func TestAPIGatewayRefusesAnExistingDNSRecord(t *testing.T) {
	h := apiHarness(t)
	_ = h.dns.Upsert(context.Background(), dns.Record{Name: "api.example.com", Type: "CNAME", Values: []string{"other.example.net"}})
	_, err := apiGatewayDriver{h.c}.Create(context.Background(), apiEntry(), apiContext())
	if err == nil || err.Error() != "DNS record api.example.com already exists (CNAME other.example.net); remove it or serve the API from another name" {
		t.Fatal(err)
	}
	if h.cloud.callList() != "" {
		t.Fatal(h.cloud.callList())
	}
}

func TestAPIGatewayFailureAfterTheAPIExistsIsPartial(t *testing.T) {
	h := apiHarness(t)
	h.cloud.on["CreateStage"] = func(any) (any, error) { return nil, apiErr("TooManyRequestsException", "slow down") }
	_, err := apiGatewayDriver{h.c}.Create(context.Background(), apiEntry(), apiContext())
	var partial *apply.PartialError
	if !errors.As(err, &partial) || outputsMap(partial.Outputs)["api_id"] != "api1" {
		t.Fatal(err)
	}
	h = apiHarness(t)
	h.cloud.on["CreateApi"] = func(any) (any, error) { return nil, apiErr("Denied", "no") }
	_, err = apiGatewayDriver{h.c}.Create(context.Background(), apiEntry(), apiContext())
	if err == nil || errors.As(err, &partial) {
		t.Fatal("no API was created, so not partial", err)
	}
}

func TestAPIGatewayStageConflictIsIgnored(t *testing.T) {
	h := apiHarness(t)
	h.cloud.on["CreateStage"] = func(any) (any, error) { return nil, apiErr("ConflictException", "exists") }
	if _, err := (apiGatewayDriver{h.c}).Create(context.Background(), apiEntry(), apiContext()); err != nil {
		t.Fatal(err)
	}
}

func TestAPIGatewayUpdateReconcilesRoutesAndIntegrations(t *testing.T) {
	h := apiHarness(t)
	current := state.Entry{
		Name: "api.example.com", Spec: apiEntry().Spec,
		Outputs: apply.Out("api_id", "api1", "domain_name", "d-1.execute-api.eu-west-1.amazonaws.com", "domain_created", "true", "url", "https://api.example.com"),
	}
	_ = h.dns.Upsert(context.Background(), dns.Record{Name: "api.example.com", Type: "CNAME", Values: []string{"D-1.execute-api.eu-west-1.amazonaws.com."}})
	h.cloud.on["GetIntegrations"] = func(any) (any, error) {
		return &apigatewayv2.GetIntegrationsOutput{Items: []types.Integration{
			{IntegrationId: awsString("int-old"), IntegrationUri: awsString("arn:old"), Description: awsString("app-foo")},
			{IntegrationId: awsString("int-stale"), Description: awsString("gone-fn")},
		}}, nil
	}
	h.cloud.on["GetRoutes"] = func(any) (any, error) {
		return &apigatewayv2.GetRoutesOutput{Items: []types.Route{
			{RouteId: awsString("r1"), RouteKey: awsString("GET /a"), Target: awsString("integrations/int-old")},
			{RouteId: awsString("r2"), RouteKey: awsString("DELETE /c"), Target: awsString("integrations/int-old")},
			{RouteId: awsString("r3"), RouteKey: awsString("$default")},
		}}, nil
	}
	h.cloud.on["GetDomainName"] = func(any) (any, error) {
		return &apigatewayv2.GetDomainNameOutput{DomainNameConfigurations: []types.DomainNameConfiguration{{CertificateArn: awsString(certArn), ApiGatewayDomainName: awsString("d-1.execute-api.eu-west-1.amazonaws.com")}}}, nil
	}
	h.cloud.on["GetApiMappings"] = func(any) (any, error) {
		return &apigatewayv2.GetApiMappingsOutput{Items: []types.ApiMapping{{ApiMappingId: awsString("m1"), ApiId: awsString("api1")}}}, nil
	}
	if _, err := (apiGatewayDriver{h.c}).Update(context.Background(), apiEntry(), current, nil, apiContext()); err != nil {
		t.Fatal(err)
	}
	want := "GetIntegrations,UpdateIntegration,GetRoutes,CreateRoute,DeleteRoute,DeleteIntegration,AddPermission,CreateStage,GetDomainName,GetApiMappings"
	if got := h.cloud.callList(); !strings.HasPrefix(got, want) || h.cloud.count("CreateApi") != 0 || h.cloud.count("CreateApiMapping") != 0 || h.cloud.count("CreateDomainName") != 0 {
		t.Fatal(got)
	}
	if *h.cloud.input("DeleteRoute", 0).(*apigatewayv2.DeleteRouteInput).RouteId != "r2" || *h.cloud.input("DeleteIntegration", 0).(*apigatewayv2.DeleteIntegrationInput).IntegrationId != "int-stale" {
		t.Fatal("wrong things were deleted")
	}
}

func TestAPIGatewayRefusesADomainMappedElsewhere(t *testing.T) {
	h := apiHarness(t)
	h.cloud.on["GetDomainName"] = func(any) (any, error) { return &apigatewayv2.GetDomainNameOutput{}, nil }
	h.cloud.on["GetApiMappings"] = func(any) (any, error) {
		return &apigatewayv2.GetApiMappingsOutput{Items: []types.ApiMapping{{ApiMappingId: awsString("m1"), ApiId: awsString("other")}}}, nil
	}
	_, err := apiGatewayDriver{h.c}.Create(context.Background(), apiEntry(), apiContext())
	if err == nil || err.Error() != "api.example.com already maps to another API (other); remove that mapping first" {
		t.Fatal(err)
	}
}

func TestAPIGatewayRegrantsAPermissionForAnotherAPI(t *testing.T) {
	h := apiHarness(t)
	h.cloud.on["AddPermission"] = func(any) (any, error) {
		if h.cloud.count("AddPermission") == 1 {
			return nil, apiErr("ResourceConflictException", "The statement id (x) provided already exists.")
		}
		return nil, nil
	}
	h.cloud.on["GetPolicy"] = func(any) (any, error) {
		return &lambda.GetPolicyOutput{Policy: awsString(`{"Statement":[{"Sid":"other","Condition":{"ArnLike":{"AWS:SourceArn":"x"}}}]}`)}, nil
	}
	if _, err := (apiGatewayDriver{h.c}).Create(context.Background(), apiEntry(), apiContext()); err != nil {
		t.Fatal(err)
	}
	if h.cloud.count("AddPermission") != 2 || h.cloud.count("RemovePermission") != 1 {
		t.Fatal(h.cloud.callList())
	}

	h = apiHarness(t)
	id := apiGatewayDriver{h.c}.statementID("api.example.com")
	h.cloud.on["AddPermission"] = func(any) (any, error) { return nil, apiErr("ResourceConflictException", "statement id already exists") }
	h.cloud.on["GetPolicy"] = func(any) (any, error) {
		return &lambda.GetPolicyOutput{Policy: awsString(`{"Statement":{"Sid":"` + id + `","Condition":{"ArnLike":{"AWS:SourceArn":"arn:aws:execute-api:eu-west-1:123456789012:api1/*/*"}}}}`)}, nil
	}
	if _, err := (apiGatewayDriver{h.c}).Create(context.Background(), apiEntry(), apiContext()); err != nil {
		t.Fatal(err)
	}
	if h.cloud.count("RemovePermission") != 0 || h.cloud.count("AddPermission") != 1 {
		t.Fatal("an already correct grant is kept", h.cloud.callList())
	}
}

func TestAPIGatewayDelete(t *testing.T) {
	h := apiHarness(t)
	_ = h.dns.Upsert(context.Background(), dns.Record{Name: "api.example.com", Type: "CNAME", Values: []string{"d-1.execute-api.eu-west-1.amazonaws.com"}})
	h.cloud.on["GetApiMappings"] = func(any) (any, error) {
		return &apigatewayv2.GetApiMappingsOutput{Items: []types.ApiMapping{{ApiMappingId: awsString("m1"), ApiId: awsString("api1")}, {ApiMappingId: awsString("m2"), ApiId: awsString("other")}}}, nil
	}
	current := state.Entry{Name: "api.example.com", Spec: apiEntry().Spec,
		Outputs: apply.Out("api_id", "api1", "domain_name", "d-1.execute-api.eu-west-1.amazonaws.com", "domain_created", "true")}
	if err := (apiGatewayDriver{h.c}).Delete(context.Background(), current, fakeContext{}); err != nil {
		t.Fatal(err)
	}
	if got := h.cloud.callList(); got != "GetApiMappings,DeleteApiMapping,DeleteDomainName,DeleteApi,RemovePermission" {
		t.Fatal(got)
	}
	if *h.cloud.input("DeleteApiMapping", 0).(*apigatewayv2.DeleteApiMappingInput).ApiMappingId != "m1" {
		t.Fatal("only this API's mapping is removed")
	}
	if record, _ := h.dns.Get(context.Background(), "api.example.com", "CNAME"); record != nil {
		t.Fatal("the record should be gone")
	}
}

func TestAPIGatewayDeleteKeepsForeignDNSAndDomain(t *testing.T) {
	h := apiHarness(t)
	_ = h.dns.Upsert(context.Background(), dns.Record{Name: "api.example.com", Type: "CNAME", Values: []string{"someone-else.example.net"}})
	h.cloud.on["GetApiMappings"] = func(any) (any, error) { return nil, apiErr("NotFoundException", "no domain") }
	h.cloud.on["DeleteApi"] = func(any) (any, error) { return nil, apiErr("NotFoundException", "gone") }
	current := state.Entry{Name: "api.example.com", Spec: apiEntry().Spec, Outputs: apply.Out("api_id", "api1", "domain_name", "d-1.execute-api.eu-west-1.amazonaws.com")}
	if err := (apiGatewayDriver{h.c}).Delete(context.Background(), current, fakeContext{}); err != nil {
		t.Fatal(err)
	}
	if h.cloud.count("DeleteDomainName") != 0 {
		t.Fatal("a domain cloudgear did not create stays")
	}
	if record, _ := h.dns.Get(context.Background(), "api.example.com", "CNAME"); record == nil {
		t.Fatal("a foreign record stays")
	}
}

func TestServedFunctionsIncludesThePreviousSpec(t *testing.T) {
	spec := obj("routes", jsonx.Array{obj("key", str("GET /"), "function", str("a"))},
		"previous", obj("routes", jsonx.Array{obj("key", str("GET /"), "function", str("b")), obj("key", str("GET /x"), "function", str("a"))}))
	if got := strings.Join(servedFunctions(spec), ","); got != "a,b" {
		t.Fatal(got)
	}
}
