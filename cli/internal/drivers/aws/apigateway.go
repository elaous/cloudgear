package aws

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"strings"

	awssdk "github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/apigatewayv2"
	"github.com/aws/aws-sdk-go-v2/service/apigatewayv2/types"
	"github.com/aws/aws-sdk-go-v2/service/lambda"
	"github.com/elaous/cloudgear/cli/internal/apply"
	"github.com/elaous/cloudgear/cli/internal/drivers/dns"
	"github.com/elaous/cloudgear/cli/internal/jsonx"
	"github.com/elaous/cloudgear/cli/internal/plan"
	"github.com/elaous/cloudgear/cli/internal/state"
)

const apiStage = "$default"

func apiGatewayIgnoreMissing(err error) error {
	return ignoreCode(err, "NotFoundException", "ResourceNotFoundException")
}

// servedFunctions are the functions the spec routes to, and those of the spec it replaced.
func servedFunctions(spec jsonx.Object) []string {
	var names []string
	add := func(o jsonx.Object) {
		for _, r := range parseRoutes(o) {
			if !contains(names, r.Function) {
				names = append(names, r.Function)
			}
		}
	}
	add(spec)
	add(specObject(spec, "previous"))
	return names
}

func contains(list []string, item string) bool {
	for _, s := range list {
		if s == item {
			return true
		}
	}
	return false
}

type apiGatewayDriver struct{ c *clients }

func (d apiGatewayDriver) statementID(domain string) string {
	sum := sha256.Sum256([]byte(domain))
	return "cloudgear-api-" + hex.EncodeToString(sum[:])[:12]
}

// functionArns finds the ARN of each function a route goes to, in the order the routes name them.
func functionArns(entry plan.DesiredEntry, spec apiSpec, dc apply.DriverContext) ([]string, map[string]string, error) {
	var order []string
	arns := map[string]string{}
	for _, route := range spec.Routes {
		if _, ok := arns[route.Function]; ok {
			continue
		}
		arn := ""
		for _, key := range entry.Deps {
			e, ok := dc.Entry(key)
			if ok && e.Type == "@aws.Lambda" && e.PhysicalName == route.Function {
				arn = specString(e.Outputs, "arn")
				break
			}
		}
		if arn == "" {
			return nil, nil, fmt.Errorf(`Function "%s" has no ARN yet; apply it first`, route.Function)
		}
		arns[route.Function] = arn
		order = append(order, route.Function)
	}
	return order, arns, nil
}

func (d apiGatewayDriver) allow(ctx context.Context, functionName, functionArn string, spec apiSpec, apiID string) error {
	parts := strings.Split(functionArn, ":")
	region, account := "", ""
	if len(parts) > 4 {
		region, account = parts[3], parts[4]
	}
	sourceArn := fmt.Sprintf("arn:aws:execute-api:%s:%s:%s/*/*", region, account, apiID)
	id := d.statementID(spec.Domain)
	grant := func() error {
		_, err := d.c.lambda().AddPermission(ctx, &lambda.AddPermissionInput{
			FunctionName: &functionName, StatementId: &id, Action: awssdk.String("lambda:InvokeFunction"),
			Principal: awssdk.String("apigateway.amazonaws.com"), SourceArn: &sourceArn,
		})
		return err
	}
	err := grant()
	if err == nil || !isStatementExists(err) {
		return err
	}
	granted, err := d.grantsSource(ctx, functionName, id, sourceArn)
	if err != nil {
		return err
	}
	if granted {
		return nil
	}
	if err := d.revoke(ctx, functionName, spec.Domain); err != nil {
		return err
	}
	return grant()
}

func (d apiGatewayDriver) grantsSource(ctx context.Context, functionName, id, sourceArn string) (bool, error) {
	out, err := d.c.lambda().GetPolicy(ctx, &lambda.GetPolicyInput{FunctionName: &functionName})
	if err != nil {
		return false, err
	}
	var doc struct {
		Statement json.RawMessage `json:"Statement"`
	}
	if err := json.Unmarshal([]byte(awssdk.ToString(out.Policy)), &doc); err != nil {
		return false, err
	}
	type stmt struct {
		Sid       string `json:"Sid"`
		Condition struct {
			ArnLike map[string]string `json:"ArnLike"`
		} `json:"Condition"`
	}
	var statements []stmt
	if len(doc.Statement) > 0 && doc.Statement[0] == '[' {
		if err := json.Unmarshal(doc.Statement, &statements); err != nil {
			return false, err
		}
	} else if len(doc.Statement) > 0 {
		var one stmt
		if err := json.Unmarshal(doc.Statement, &one); err != nil {
			return false, err
		}
		statements = []stmt{one}
	}
	for _, s := range statements {
		if s.Sid == id && s.Condition.ArnLike["AWS:SourceArn"] == sourceArn {
			return true, nil
		}
	}
	return false, nil
}

func (d apiGatewayDriver) revoke(ctx context.Context, functionName, domain string) error {
	id := d.statementID(domain)
	_, err := d.c.lambda().RemovePermission(ctx, &lambda.RemovePermissionInput{FunctionName: &functionName, StatementId: &id})
	return apiGatewayIgnoreMissing(err)
}

// page reads every page of a listing.
func page[T any](read func(token *string) ([]T, *string, error)) ([]T, error) {
	var items []T
	var token *string
	for {
		got, next, err := read(token)
		if err != nil {
			return nil, err
		}
		items = append(items, got...)
		if next == nil {
			return items, nil
		}
		token = next
	}
}

func (d apiGatewayDriver) mappings(ctx context.Context, domain string) ([]types.ApiMapping, error) {
	return page(func(token *string) ([]types.ApiMapping, *string, error) {
		r, err := d.c.apigateway().GetApiMappings(ctx, &apigatewayv2.GetApiMappingsInput{DomainName: &domain, NextToken: token})
		if err != nil {
			return nil, nil, err
		}
		return r.Items, r.NextToken, nil
	})
}

type orderedTargets struct {
	keys    []string
	targets map[string]string
}

func (d apiGatewayDriver) converge(ctx context.Context, entry plan.DesiredEntry, dc apply.DriverContext, outputs *apply.Outputs, served []string) error {
	spec := parseAPISpec(entry.Spec)
	region := spec.Region
	if region == "" {
		region = d.c.region
	}
	certificate, _ := dc.Entry(state.Key("@aws.Certificate", spec.Domain))
	certArn := specString(certificate.Outputs, "arn")
	if certArn == "" {
		return fmt.Errorf("Certificate for %s is not issued yet", spec.Domain)
	}
	if certRegion := arnPart(certArn, 3); certRegion != region {
		return fmt.Errorf("The certificate for %s is in %s but the API is in %s; they must match", spec.Domain, certRegion, region)
	}
	order, arns, err := functionArns(entry, spec, dc)
	if err != nil {
		return err
	}

	zone, err := d.c.dnsFor(ctx, spec.DNSProvider, spec.DNSZone, spec.DNSToken)
	if err != nil {
		return err
	}
	record, err := zone.Get(ctx, spec.Domain, "CNAME")
	if err != nil {
		return err
	}
	if record != nil && !(specString(*outputs, "domain_name") != "" && dns.SameTarget(first(record.Values), specString(*outputs, "domain_name"))) {
		return fmt.Errorf("DNS record %s already exists (CNAME %s); remove it or serve the API from another name", spec.Domain, first(record.Values))
	}

	gw := d.c.apigateway()
	if specString(*outputs, "api_id") == "" {
		d.c.logf("creating the API for " + spec.Domain)
		input := &apigatewayv2.CreateApiInput{Name: awssdk.String("cloudgear-" + spec.Domain), ProtocolType: types.ProtocolTypeHttp, Description: awssdk.String("Managed by cloudgear")}
		if d.c.tagger != nil {
			input.Tags = d.c.tagger(spec.Domain).Map()
		}
		created, err := gw.CreateApi(ctx, input)
		if err != nil {
			return err
		}
		*outputs = outputs.Set("api_id", jsonx.String(awssdk.ToString(created.ApiId))).Set("api_endpoint", jsonx.String(awssdk.ToString(created.ApiEndpoint)))
	}
	apiID := specString(*outputs, "api_id")

	d.c.logf(fmt.Sprintf("connecting %d route(s) to %d function(s)", len(spec.Routes), len(arns)))
	integrations, err := page(func(token *string) ([]types.Integration, *string, error) {
		r, err := gw.GetIntegrations(ctx, &apigatewayv2.GetIntegrationsInput{ApiId: &apiID, NextToken: token})
		if err != nil {
			return nil, nil, err
		}
		return r.Items, r.NextToken, nil
	})
	if err != nil {
		return err
	}
	integrationOf := map[string]string{}
	for _, physical := range order {
		arn := arns[physical]
		var existing *types.Integration
		for i := range integrations {
			if awssdk.ToString(integrations[i].Description) == physical {
				existing = &integrations[i]
				break
			}
		}
		if existing == nil {
			created, err := gw.CreateIntegration(ctx, &apigatewayv2.CreateIntegrationInput{
				ApiId: &apiID, IntegrationType: types.IntegrationTypeAwsProxy, IntegrationUri: &arn, PayloadFormatVersion: awssdk.String("2.0"), Description: &physical,
			})
			if err != nil {
				return err
			}
			integrationOf[physical] = awssdk.ToString(created.IntegrationId)
			continue
		}
		if awssdk.ToString(existing.IntegrationUri) != arn {
			if _, err := gw.UpdateIntegration(ctx, &apigatewayv2.UpdateIntegrationInput{ApiId: &apiID, IntegrationId: existing.IntegrationId, IntegrationUri: &arn}); err != nil {
				return err
			}
		}
		integrationOf[physical] = awssdk.ToString(existing.IntegrationId)
	}

	routes, err := page(func(token *string) ([]types.Route, *string, error) {
		r, err := gw.GetRoutes(ctx, &apigatewayv2.GetRoutesInput{ApiId: &apiID, NextToken: token})
		if err != nil {
			return nil, nil, err
		}
		return r.Items, r.NextToken, nil
	})
	if err != nil {
		return err
	}
	wanted := orderedTargets{targets: map[string]string{}}
	for _, route := range spec.Routes {
		if _, ok := wanted.targets[route.Key]; !ok {
			wanted.keys = append(wanted.keys, route.Key)
		}
		wanted.targets[route.Key] = "integrations/" + integrationOf[route.Function]
	}
	for _, routeKey := range wanted.keys {
		target := wanted.targets[routeKey]
		var existing *types.Route
		for i := range routes {
			if awssdk.ToString(routes[i].RouteKey) == routeKey {
				existing = &routes[i]
				break
			}
		}
		if existing == nil {
			if _, err := gw.CreateRoute(ctx, &apigatewayv2.CreateRouteInput{ApiId: &apiID, RouteKey: &routeKey, Target: &target, AuthorizationType: types.AuthorizationTypeNone}); err != nil {
				return err
			}
		} else if awssdk.ToString(existing.Target) != target {
			if _, err := gw.UpdateRoute(ctx, &apigatewayv2.UpdateRouteInput{ApiId: &apiID, RouteId: existing.RouteId, Target: &target}); err != nil {
				return err
			}
		}
	}
	for _, route := range routes {
		key := awssdk.ToString(route.RouteKey)
		if _, ok := wanted.targets[key]; !ok && !strings.HasPrefix(key, "$") {
			if _, err := gw.DeleteRoute(ctx, &apigatewayv2.DeleteRouteInput{ApiId: &apiID, RouteId: route.RouteId}); err != nil {
				return err
			}
		}
	}
	used := map[string]bool{}
	for _, id := range integrationOf {
		used[id] = true
	}
	for _, integration := range integrations {
		if !used[awssdk.ToString(integration.IntegrationId)] {
			if _, err := gw.DeleteIntegration(ctx, &apigatewayv2.DeleteIntegrationInput{ApiId: &apiID, IntegrationId: integration.IntegrationId}); err != nil {
				return err
			}
		}
	}

	d.c.logf("allowing API Gateway to invoke the functions")
	for _, physical := range order {
		if err := d.allow(ctx, physical, arns[physical], spec, apiID); err != nil {
			return err
		}
	}
	for _, gone := range served {
		if _, ok := arns[gone]; !ok {
			if err := d.revoke(ctx, gone, spec.Domain); err != nil {
				return err
			}
		}
	}

	if _, err := gw.CreateStage(ctx, &apigatewayv2.CreateStageInput{ApiId: &apiID, StageName: awssdk.String(apiStage), AutoDeploy: awssdk.Bool(true)}); err != nil && !isCode(err, "ConflictException") {
		return err
	}

	d.c.logf("creating the custom domain " + spec.Domain)
	configuration := []types.DomainNameConfiguration{{CertificateArn: &certArn, EndpointType: types.EndpointTypeRegional, SecurityPolicy: types.SecurityPolicyTls12}}
	var configs []types.DomainNameConfiguration
	found := true
	got, err := gw.GetDomainName(ctx, &apigatewayv2.GetDomainNameInput{DomainName: &spec.Domain})
	if err != nil {
		if !isCode(err, "NotFoundException") {
			return err
		}
		found = false
	} else {
		configs = got.DomainNameConfigurations
	}
	var mappings []types.ApiMapping
	if found {
		if mappings, err = d.mappings(ctx, spec.Domain); err != nil {
			return err
		}
	}
	var root *types.ApiMapping
	for i := range mappings {
		if awssdk.ToString(mappings[i].ApiMappingKey) == "" {
			root = &mappings[i]
			break
		}
	}
	if root != nil && awssdk.ToString(root.ApiId) != apiID {
		return fmt.Errorf("%s already maps to another API (%s); remove that mapping first", spec.Domain, awssdk.ToString(root.ApiId))
	}
	switch {
	case !found:
		input := &apigatewayv2.CreateDomainNameInput{DomainName: &spec.Domain, DomainNameConfigurations: configuration}
		if d.c.tagger != nil {
			input.Tags = d.c.tagger(spec.Domain).Map()
		}
		created, err := gw.CreateDomainName(ctx, input)
		if err != nil {
			return err
		}
		configs = created.DomainNameConfigurations
		*outputs = outputs.Set("domain_created", jsonx.String("true"))
	case len(configs) == 0 || awssdk.ToString(configs[0].CertificateArn) != certArn:
		updated, err := gw.UpdateDomainName(ctx, &apigatewayv2.UpdateDomainNameInput{DomainName: &spec.Domain, DomainNameConfigurations: configuration})
		if err != nil {
			return err
		}
		configs = updated.DomainNameConfigurations
	}
	if len(configs) == 0 {
		return fmt.Errorf("API Gateway returned no configuration for the domain %s", spec.Domain)
	}
	domainName := awssdk.ToString(configs[0].ApiGatewayDomainName)
	*outputs = outputs.Set("domain_name", jsonx.String(domainName)).Set("url", jsonx.String("https://"+spec.Domain))
	if root == nil {
		if _, err := gw.CreateApiMapping(ctx, &apigatewayv2.CreateApiMappingInput{DomainName: &spec.Domain, ApiId: &apiID, Stage: awssdk.String(apiStage)}); err != nil {
			return err
		}
	}

	d.c.logf(fmt.Sprintf("pointing %s at %s", spec.Domain, domainName))
	if err := zone.Upsert(ctx, dns.Record{Name: spec.Domain, Type: "CNAME", Values: []string{domainName}, TTL: 300}); err != nil {
		return err
	}
	d.c.logf(fmt.Sprintf("%s serves %d route(s)", spec.Domain, len(spec.Routes)))
	return nil
}

func first(list []string) string {
	if len(list) == 0 {
		return ""
	}
	return list[0]
}

// arnPart is the colon-separated part of an ARN at the index; empty when there is none.
func arnPart(arn string, index int) string {
	parts := strings.Split(arn, ":")
	if index >= len(parts) {
		return ""
	}
	return parts[index]
}

func (d apiGatewayDriver) Create(ctx context.Context, entry plan.DesiredEntry, dc apply.DriverContext) (apply.Outputs, error) {
	outputs := apply.Outputs{}
	if err := d.converge(ctx, entry, dc, &outputs, nil); err != nil {
		if specString(outputs, "api_id") != "" {
			return nil, &apply.PartialError{Cause: err, Outputs: outputs}
		}
		return nil, err
	}
	return outputs, nil
}

func (d apiGatewayDriver) Update(ctx context.Context, entry plan.DesiredEntry, current state.Entry, _ []string, dc apply.DriverContext) (apply.Outputs, error) {
	outputs := append(apply.Outputs{}, current.Outputs...)
	if err := d.converge(ctx, entry, dc, &outputs, servedFunctions(current.Spec)); err != nil {
		return nil, &apply.PartialError{Cause: err, Outputs: outputs}
	}
	return outputs, nil
}

func (d apiGatewayDriver) Delete(ctx context.Context, current state.Entry, _ apply.DriverContext) error {
	domain := specString(current.Spec, "domain")
	if domain == "" {
		domain = current.Name
	}
	gw := d.c.apigateway()
	domainName := specString(current.Outputs, "domain_name")
	apiID := specString(current.Outputs, "api_id")
	if provider, zone := specString(current.Spec, "dns_provider"), specString(current.Spec, "dns_zone"); domainName != "" && provider != "" && zone != "" {
		zone, err := d.c.dnsFor(ctx, provider, zone, parseSecretRef(specObject(current.Spec, "dns_token")))
		if err != nil {
			return err
		}
		record, err := zone.Get(ctx, domain, "CNAME")
		if err != nil {
			return err
		}
		if record != nil && dns.SameTarget(first(record.Values), domainName) {
			if err := zone.Remove(ctx, domain, "CNAME"); err != nil {
				return err
			}
		}
	}
	if apiID != "" {
		mappings, err := d.mappings(ctx, domain)
		if err != nil && !isCode(err, "NotFoundException") {
			return err
		}
		for _, m := range mappings {
			if awssdk.ToString(m.ApiId) != apiID {
				continue
			}
			if _, err := gw.DeleteApiMapping(ctx, &apigatewayv2.DeleteApiMappingInput{DomainName: &domain, ApiMappingId: m.ApiMappingId}); apiGatewayIgnoreMissing(err) != nil {
				return err
			}
		}
	}
	if specString(current.Outputs, "domain_created") == "true" {
		if _, err := gw.DeleteDomainName(ctx, &apigatewayv2.DeleteDomainNameInput{DomainName: &domain}); apiGatewayIgnoreMissing(err) != nil {
			return err
		}
	}
	if apiID != "" {
		if _, err := gw.DeleteApi(ctx, &apigatewayv2.DeleteApiInput{ApiId: &apiID}); apiGatewayIgnoreMissing(err) != nil {
			return err
		}
	}
	for _, fn := range servedFunctions(current.Spec) {
		if err := d.revoke(ctx, fn, domain); err != nil {
			return err
		}
	}
	return nil
}
