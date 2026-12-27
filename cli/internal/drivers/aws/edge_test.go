package aws

import (
	"context"
	"errors"
	"strings"
	"testing"

	awssdk "github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/acm"
	acmtypes "github.com/aws/aws-sdk-go-v2/service/acm/types"
	"github.com/aws/aws-sdk-go-v2/service/cloudfront"
	cftypes "github.com/aws/aws-sdk-go-v2/service/cloudfront/types"
	"github.com/aws/aws-sdk-go-v2/service/ec2"
	ec2types "github.com/aws/aws-sdk-go-v2/service/ec2/types"
	"github.com/aws/aws-sdk-go-v2/service/ecr"
	ecrtypes "github.com/aws/aws-sdk-go-v2/service/ecr/types"
	"github.com/aws/aws-sdk-go-v2/service/elasticache"
	ectypes "github.com/aws/aws-sdk-go-v2/service/elasticache/types"
	"github.com/aws/aws-sdk-go-v2/service/kinesis"
	kitypes "github.com/aws/aws-sdk-go-v2/service/kinesis/types"
	"github.com/aws/aws-sdk-go-v2/service/lambda"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/aws/aws-sdk-go-v2/service/ssm"
	ssmtypes "github.com/aws/aws-sdk-go-v2/service/ssm/types"
	"github.com/elaous/cloudgear/cli/internal/apply"
	"github.com/elaous/cloudgear/cli/internal/config"
	"github.com/elaous/cloudgear/cli/internal/drivers/dns"
	"github.com/elaous/cloudgear/cli/internal/jsonx"
	"github.com/elaous/cloudgear/cli/internal/plan"
	"github.com/elaous/cloudgear/cli/internal/state"
)

func edgeHarness(t *testing.T) *harness {
	h := newHarness(t, t.TempDir())
	cloud := h.cloud
	h.c.fakes["acm"] = ACMAPI(fakeACM{fakeCloud: cloud})
	h.c.fakes["cloudfront"] = CloudFrontAPI(fakeCloudFront{fakeCloud: cloud})
	h.c.fakes["ec2"] = EC2API(fakeEC2{fakeCloud: cloud})
	h.c.fakes["ecr"] = ECRAPI(fakeECR{fakeCloud: cloud})
	h.c.fakes["kinesis"] = KinesisAPI(fakeKinesis{fakeCloud: cloud})
	h.c.fakes["elasticache"] = ElastiCacheAPI(fakeElastiCache{fakeCloud: cloud})
	h.c.fakes["ssm"] = SSMAPI(fakeSSM{fakeCloud: cloud})
	h.c.fakes["s3policy"] = BucketPolicyAPI(fakeBucketPolicy{fakeCloud: cloud})
	return h
}

func wantCalls(t *testing.T, h *harness, want string) {
	t.Helper()
	if got := h.cloud.callList(); got != want {
		t.Fatalf("calls\n got %s\nwant %s", got, want)
	}
}

func wantError(t *testing.T, err error, text string) {
	t.Helper()
	if err == nil || !strings.Contains(err.Error(), text) {
		t.Fatalf("error %v, want %q", err, text)
	}
}

func s(v string) *string { return &v }

// network

func networkHarness(t *testing.T) *harness {
	h := edgeHarness(t)
	h.cloud.on["DescribeVpcs"] = func(any) (any, error) {
		return &ec2.DescribeVpcsOutput{Vpcs: []ec2types.Vpc{{VpcId: s("vpc-1")}}}, nil
	}
	h.cloud.on["DescribeSubnets"] = func(any) (any, error) {
		return &ec2.DescribeSubnetsOutput{Subnets: []ec2types.Subnet{
			{SubnetId: s("subnet-b"), AvailabilityZone: s("eu-west-1a"), AvailableIpAddressCount: ptr(int32(10))},
			{SubnetId: s("subnet-a"), AvailabilityZone: s("eu-west-1a"), AvailableIpAddressCount: ptr(int32(200))},
			{SubnetId: s("subnet-c"), AvailabilityZone: s("eu-west-1b"), AvailableIpAddressCount: ptr(int32(5))},
			{SubnetId: s("subnet-d"), AvailabilityZone: s("eu-west-1-wl1-bos-wlz-1"), AvailableIpAddressCount: ptr(int32(500))},
			{SubnetId: s("subnet-e"), AvailabilityZone: s("eu-west-1c"), State: ec2types.SubnetStatePending},
		}}, nil
	}
	h.cloud.on["DescribeSecurityGroups"] = func(any) (any, error) {
		return &ec2.DescribeSecurityGroupsOutput{SecurityGroups: []ec2types.SecurityGroup{{GroupId: s("sg-default")}}}, nil
	}
	return h
}

func ptr[T any](v T) *T { return &v }

func TestNetworkDefaultsPickOneSubnetPerZone(t *testing.T) {
	h := networkHarness(t)
	n, err := h.c.networkOf(context.Background(), map[string]string{"vpc": "default"})
	if err != nil {
		t.Fatal(err)
	}
	if n.VPCID != "vpc-1" || strings.Join(n.SubnetIDs, ",") != "subnet-a,subnet-c" || strings.Join(n.SecurityGroupIDs, ",") != "sg-default" {
		t.Fatalf("%+v", n)
	}
	vpcs := h.cloud.input("DescribeVpcs", 0).(*ec2.DescribeVpcsInput)
	if len(vpcs.VpcIds) != 0 || *vpcs.Filters[0].Name != "is-default" {
		t.Fatalf("%+v", vpcs)
	}
	if len(h.logs) != 1 || h.logs[0] != "using subnets subnet-a, subnet-c of vpc-1; name subnets in the network to choose others" {
		t.Fatal(h.logs)
	}
}

func TestNetworkWithoutVPCOptionIsNil(t *testing.T) {
	h := networkHarness(t)
	n, err := h.c.networkOf(context.Background(), map[string]string{})
	if n != nil || err != nil {
		t.Fatal(n, err)
	}
}

func TestNetworkGivenIDsMustBelongToTheVPC(t *testing.T) {
	h := networkHarness(t)
	_, err := h.c.networkOf(context.Background(), map[string]string{"vpc": "vpc-1", "subnets": "subnet-a,subnet-z"})
	wantError(t, err, "Subnets subnet-z are not in VPC vpc-1")
	_, err = h.c.networkOf(context.Background(), map[string]string{"vpc": "vpc-1", "security_groups": "sg-x"})
	wantError(t, err, "Security groups sg-x are not in VPC vpc-1")
	n, err := h.c.networkOf(context.Background(), map[string]string{"vpc": "vpc-1", "subnets": "subnet-a", "security_groups": "sg-default"})
	if err != nil || strings.Join(n.SubnetIDs, ",") != "subnet-a" {
		t.Fatal(n, err)
	}
}

func TestNetworkErrorsNameTheProblem(t *testing.T) {
	h := networkHarness(t)
	h.cloud.on["DescribeVpcs"] = func(any) (any, error) { return nil, apiErr("InvalidVpcID.NotFound", "gone") }
	_, err := h.c.networkOf(context.Background(), map[string]string{"vpc": "vpc-9"})
	wantError(t, err, "VPC vpc-9 was not found in eu-west-1")
	h.cloud.on["DescribeVpcs"] = func(any) (any, error) { return &ec2.DescribeVpcsOutput{}, nil }
	_, err = h.c.networkOf(context.Background(), map[string]string{"vpc": "default"})
	wantError(t, err, "There is no default VPC in eu-west-1")
}

func TestNetworkResolverIsSetForFunctions(t *testing.T) {
	h := networkHarness(t)
	n, err := h.c.resolveNetwork(context.Background(), []config.KV{{Key: "vpc", Value: "vpc-1"}})
	if err != nil || n == nil || n.VPCID != "vpc-1" {
		t.Fatal(n, err)
	}
}

// certificate

const edgeCertArn = "arn:aws:acm:us-east-1:123456789012:certificate/c9"

func certEntry(forEndpoint bool) plan.DesiredEntry {
	spec := obj("domain", str("cdn.example.com"), "for_endpoint", jsonx.Bool(forEndpoint), "region", str("us-east-1"), "dns_provider", str("aws"), "dns_zone", str("example.com"))
	return plan.DesiredEntry{Kind: "resource", Type: "@aws.Certificate", Name: "cdn.example.com", PhysicalName: "cdn.example.com", Spec: spec}
}

func certHarness(t *testing.T, statuses ...acmtypes.CertificateStatus) *harness {
	h := edgeHarness(t)
	h.cloud.on["RequestCertificate"] = func(any) (any, error) {
		return &acm.RequestCertificateOutput{CertificateArn: s(edgeCertArn)}, nil
	}
	n := 0
	h.cloud.on["DescribeCertificate"] = func(any) (any, error) {
		status := statuses[min(n, len(statuses)-1)]
		n++
		return &acm.DescribeCertificateOutput{Certificate: &acmtypes.CertificateDetail{Status: status, DomainValidationOptions: []acmtypes.DomainValidation{
			{ResourceRecord: &acmtypes.ResourceRecord{Name: s("_abc.cdn.example.com."), Value: s("_xyz.acm-validations.aws.")}},
		}}}, nil
	}
	return h
}

func TestCertificateCreateValidatesThroughDNS(t *testing.T) {
	h := certHarness(t, acmtypes.CertificateStatusPendingValidation, acmtypes.CertificateStatusPendingValidation, acmtypes.CertificateStatusIssued)
	out, err := certificateDriver{h.c}.Create(context.Background(), certEntry(true), fakeContext{})
	if err != nil {
		t.Fatal(err)
	}
	got := outputsMap(out)
	if got["arn"] != edgeCertArn || got["validation_name"] != "_abc.cdn.example.com" || got["validation_value"] != "_xyz.acm-validations.aws." {
		t.Fatal(got)
	}
	in := h.cloud.input("RequestCertificate", 0).(*acm.RequestCertificateInput)
	if *in.DomainName != "cdn.example.com" || in.ValidationMethod != acmtypes.ValidationMethodDns || len(in.Tags) == 0 || in.KeyAlgorithm != "" {
		t.Fatalf("%+v", in)
	}
	record := h.dns.records["CNAME _abc.cdn.example.com"]
	if record.Values[0] != "_xyz.acm-validations.aws." || record.TTL != 300 {
		t.Fatalf("%+v", record)
	}
}

func TestCertificateCreateRefusesAForeignRecordOnTheDomain(t *testing.T) {
	h := certHarness(t, acmtypes.CertificateStatusIssued)
	h.dns.records = map[string]dns.Record{"CNAME cdn.example.com": {Name: "cdn.example.com", Type: "CNAME", Values: []string{"other.example.net"}}}
	_, err := certificateDriver{h.c}.Create(context.Background(), certEntry(true), fakeContext{})
	wantError(t, err, "DNS record cdn.example.com already exists (CNAME other.example.net); remove it or serve the site from another name")
	if h.cloud.count("RequestCertificate") != 0 {
		t.Fatal("requested a certificate")
	}
	for _, ctx := range []fakeContext{{{Key: "@aws.CloudFront.cdn.example.com"}}} {
		if _, err := (certificateDriver{h.c}).Create(context.Background(), certEntry(true), ctx); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := (certificateDriver{h.c}).Create(context.Background(), certEntry(false), fakeContext{}); err != nil {
		t.Fatal(err)
	}
}

func TestCertificateCreateKeepsTheARNWhenValidationFails(t *testing.T) {
	h := certHarness(t, acmtypes.CertificateStatusFailed)
	_, err := certificateDriver{h.c}.Create(context.Background(), certEntry(false), fakeContext{})
	var partial *apply.PartialError
	if !errors.As(err, &partial) || !strings.Contains(err.Error(), "ended as FAILED") || outputsMap(partial.Outputs)["arn"] != edgeCertArn {
		t.Fatal(err)
	}
}

func TestCertificateValidationRecordWithAnotherValueFails(t *testing.T) {
	h := certHarness(t, acmtypes.CertificateStatusPendingValidation)
	h.dns.records = map[string]dns.Record{"CNAME _abc.cdn.example.com": {Values: []string{"other."}}}
	_, err := certificateDriver{h.c}.Create(context.Background(), certEntry(false), fakeContext{})
	wantError(t, err, "DNS record _abc.cdn.example.com already exists with a different value (other.); remove it so the certificate can be validated")
}

func TestCertificateUpdateOfAnIssuedCertificateDoesNothing(t *testing.T) {
	h := certHarness(t, acmtypes.CertificateStatusIssued)
	current := state.Entry{Outputs: apply.Out("arn", edgeCertArn), Spec: certEntry(true).Spec}
	out, err := certificateDriver{h.c}.Update(context.Background(), certEntry(true), current, nil, fakeContext{})
	if err != nil || outputsMap(out)["arn"] != edgeCertArn {
		t.Fatal(out, err)
	}
	wantCalls(t, h, "DescribeCertificate")
}

func TestCertificateUpdateRefusesChangesACMCannotMake(t *testing.T) {
	h := certHarness(t, acmtypes.CertificateStatusIssued)
	entry := certEntry(true)
	entry.Spec = entry.Spec.Set("region", str("eu-west-1"))
	_, err := certificateDriver{h.c}.Update(context.Background(), entry, state.Entry{Outputs: apply.Out("arn", edgeCertArn)}, nil, fakeContext{})
	wantError(t, err, "cannot move from us-east-1 to eu-west-1")
	changed := certEntry(true)
	changed.Spec = changed.Spec.Set("options", obj("key_algorithm", str("EC_prime256v1")))
	_, err = certificateDriver{h.c}.Update(context.Background(), changed, state.Entry{Outputs: apply.Out("arn", edgeCertArn), Spec: certEntry(true).Spec}, nil, fakeContext{})
	wantError(t, err, "cannot change key_algorithm")
	_, err = certificateDriver{h.c}.Update(context.Background(), certEntry(true), state.Entry{}, nil, fakeContext{})
	wantError(t, err, "Certificate state has no ARN")
}

func TestCertificateDeleteWaitsWhileInUse(t *testing.T) {
	h := certHarness(t, acmtypes.CertificateStatusIssued)
	n := 0
	h.cloud.on["DeleteCertificate"] = func(any) (any, error) {
		n++
		if n < 3 {
			return nil, apiErr("ResourceInUseException", "in use")
		}
		return nil, nil
	}
	current := state.Entry{Outputs: apply.Out("arn", edgeCertArn, "validation_name", "_abc.cdn.example.com")}
	if err := (certificateDriver{h.c}).Delete(context.Background(), current, fakeContext{}); err != nil {
		t.Fatal(err)
	}
	if h.cloud.count("DeleteCertificate") != 3 || h.logs[0] != "leaving the validation record _abc.cdn.example.com in place" {
		t.Fatal(h.cloud.callList(), h.logs)
	}
}

// route function

func TestRouteFunctionCodeOrdersLongerLiteralsFirst(t *testing.T) {
	code, err := routeFunctionCode([]methodRoute{
		{"GET", "/items/{id}", "app-b"}, {"*", "/items", "app-a"}, {"POST", "/items/new", "app-c"},
	})
	if err != nil {
		t.Fatal(err)
	}
	want := `var ROUTES = [{"method":"POST","regex":"^/items/new/?$","origin":"cloudgear-fn-app-c"},{"method":"GET","regex":"^/items/([^/]+)/?$","origin":"cloudgear-fn-app-b"},{"method":"*","regex":"^/items/?$","origin":"cloudgear-fn-app-a"}].map(`
	if !strings.Contains(code, want) || !strings.HasPrefix(code, "import cf from 'cloudfront';\n") || !strings.HasSuffix(code, "}\n") {
		t.Fatal(code)
	}
}

func TestRouteFunctionCodeWritesLineSeparatorsRaw(t *testing.T) {
	code, err := routeFunctionCode([]methodRoute{{"GET", "/a\u2028b\u2029c", "app"}})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(code, "/a\u2028b\u2029c") || strings.Contains(code, `\u2028`) || strings.Contains(code, `\u2029`) {
		t.Fatal(code)
	}
}

func TestParseJSONMapRejectsNull(t *testing.T) {
	if _, err := parseJSONMap("null"); err == nil {
		t.Fatal("null accepted")
	}
	if m, err := parseJSONMap(`{"Id":"x"}`); err != nil || m["Id"] != "x" {
		t.Fatal(m, err)
	}
}

// cloudfront

func TestAllowedMethodsMapsToTheThreeSets(t *testing.T) {
	for _, c := range []struct {
		in   []string
		want string
		all  bool
	}{
		{[]string{"GET"}, "GET,HEAD", false}, {[]string{"GET", "OPTIONS"}, "GET,HEAD,OPTIONS", false},
		{[]string{"GET", "POST"}, "GET,HEAD,OPTIONS,PUT,POST,PATCH,DELETE", true}, {[]string{"*"}, "GET,HEAD,OPTIONS,PUT,POST,PATCH,DELETE", true},
	} {
		got, all := allowedMethods(c.in)
		if strings.Join(got, ",") != c.want || all != c.all {
			t.Fatal(c.in, got, all)
		}
	}
}

func siteCDN() plan.DesiredEntry {
	spec := obj("domain", str("cdn.example.com"), "dns_provider", str("aws"), "dns_zone", str("example.com"), "bucket", str("site-bucket"), "bucket_region", str("eu-west-1"), "path", str("docs/"))
	return plan.DesiredEntry{Kind: "resource", Type: "@aws.CloudFront", Name: "cdn.example.com", PhysicalName: "cdn.example.com", Spec: spec,
		Deps: []string{"@aws.Certificate.cdn.example.com", "@aws.S3.site"}}
}

func apiCDN() plan.DesiredEntry {
	spec := obj("domain", str("api.example.com"), "dns_provider", str("aws"), "dns_zone", str("example.com"), "bucket", str(""), "bucket_region", str(""), "path", str(""),
		"behaviors", jsonx.Array{obj("pattern", str("/items/*"), "methods", strArray("GET", "POST"), "function", str("app-foo"))},
		"method_routes", jsonx.Array{obj("method", str("GET"), "path", str("/items"), "function", str("app-foo"))})
	return plan.DesiredEntry{Kind: "resource", Type: "@aws.CloudFront", Name: "api.example.com", PhysicalName: "api.example.com", Spec: spec,
		Deps: []string{"@aws.Certificate.api.example.com", "@aws.Lambda.foo"}}
}

func cdnContext(domain string) fakeContext {
	return fakeContext{
		{Key: "@aws.Certificate." + domain, Outputs: apply.Out("arn", edgeCertArn)},
		{Key: "@aws.Lambda.foo", Type: "@aws.Lambda", PhysicalName: "app-foo", Outputs: apply.Out("arn", functionArn, "url", "https://abc.lambda-url.eu-west-1.on.aws/")},
	}
}

func cdnHarness(t *testing.T) *harness {
	h := edgeHarness(t)
	h.cloud.on["CreateOriginAccessControl"] = func(in any) (any, error) {
		name := *in.(*cloudfront.CreateOriginAccessControlInput).OriginAccessControlConfig.Name
		return &cloudfront.CreateOriginAccessControlOutput{OriginAccessControl: &cftypes.OriginAccessControl{Id: s("oac-" + name[strings.LastIndex(name, "-")+1:])}}, nil
	}
	created := &cftypes.Distribution{Id: s("E1"), ARN: s("arn:aws:cloudfront::123456789012:distribution/E1"), DomainName: s("d1.cloudfront.net")}
	h.cloud.on["CreateDistributionWithTags"] = func(any) (any, error) {
		return &cloudfront.CreateDistributionWithTagsOutput{Distribution: created}, nil
	}
	h.cloud.on["GetBucketPolicy"] = func(any) (any, error) { return nil, apiErr("NoSuchBucketPolicy", "none") }
	h.cloud.on["GetDistribution"] = func(any) (any, error) {
		return &cloudfront.GetDistributionOutput{Distribution: &cftypes.Distribution{Status: s("Deployed")}}, nil
	}
	h.cloud.on["DescribeFunction"] = func(any) (any, error) { return &cloudfront.DescribeFunctionOutput{ETag: s("etag-1")}, nil }
	h.cloud.on["PublishFunction"] = func(any) (any, error) {
		return &cloudfront.PublishFunctionOutput{FunctionSummary: &cftypes.FunctionSummary{FunctionMetadata: &cftypes.FunctionMetadata{FunctionARN: s("arn:aws:cloudfront::123456789012:function/routes")}}}, nil
	}
	return h
}

func TestCloudFrontCreatesASiteDistribution(t *testing.T) {
	h := cdnHarness(t)
	out, err := cloudFrontDriver{h.c}.Create(context.Background(), siteCDN(), cdnContext("cdn.example.com"))
	if err != nil {
		t.Fatal(err)
	}
	wantCalls(t, h, "CreateOriginAccessControl,CreateDistributionWithTags,GetBucketPolicy,PutBucketPolicy,GetDistribution")
	got := outputsMap(out)
	if got["id"] != "E1" || got["domain_name"] != "d1.cloudfront.net" || got["url"] != "https://d1.cloudfront.net" || got["status"] != "Deployed" || got["oac_s3"] == "" {
		t.Fatal(got)
	}
	keys := []string{}
	for _, m := range out {
		keys = append(keys, m.Key)
	}
	if strings.Join(keys, ",") != "oac_s3,id,arn,domain_name,url,status" {
		t.Fatal(keys)
	}
	in := h.cloud.input("CreateDistributionWithTags", 0).(*cloudfront.CreateDistributionWithTagsInput)
	config := in.DistributionConfigWithTags.DistributionConfig
	if !strings.HasPrefix(*config.CallerReference, "cloudgear-") || *config.Comment != "cloudgear: cdn.example.com" || *config.DefaultRootObject != "index.html" || config.PriceClass != cftypes.PriceClassPriceClassAll {
		t.Fatalf("%+v", config)
	}
	site := config.Origins.Items[0]
	if *site.Id != "cloudgear-site" || *site.DomainName != "site-bucket.s3.eu-west-1.amazonaws.com" || *site.OriginPath != "/docs" || *site.OriginAccessControlId != got["oac_s3"] || *site.ConnectionAttempts != 3 {
		t.Fatalf("%+v", site)
	}
	d := config.DefaultCacheBehavior
	if *d.TargetOriginId != "cloudgear-site" || *d.CachePolicyId != cachingOptimized || d.ViewerProtocolPolicy != cftypes.ViewerProtocolPolicyRedirectToHttps || *d.GrpcConfig.Enabled {
		t.Fatalf("%+v", d)
	}
	if *config.ViewerCertificate.ACMCertificateArn != edgeCertArn || *config.WebACLId != "" || !*config.IsIPV6Enabled {
		t.Fatalf("%+v", config.ViewerCertificate)
	}
	policy := h.cloud.input("PutBucketPolicy", 0).(*s3.PutBucketPolicyInput)
	tag := distributionTag("cdn.example.com")
	want := `{"Version":"2012-10-17","Statement":[{"Sid":"cloudgear-cdn-` + tag + `-read","Effect":"Allow","Principal":{"Service":"cloudfront.amazonaws.com"},"Action":"s3:GetObject","Resource":"arn:aws:s3:::site-bucket/docs/*","Condition":{"StringEquals":{"AWS:SourceArn":"arn:aws:cloudfront::123456789012:distribution/E1"}}}]}`
	if *policy.Policy != want {
		t.Fatal(*policy.Policy)
	}
	record := h.dns.records["CNAME cdn.example.com"]
	if record.Values[0] != "d1.cloudfront.net" {
		t.Fatalf("%+v", record)
	}
}

func TestCloudFrontCreatesAFunctionDistribution(t *testing.T) {
	h := cdnHarness(t)
	out, err := cloudFrontDriver{h.c}.Create(context.Background(), apiCDN(), cdnContext("api.example.com"))
	if err != nil {
		t.Fatal(err)
	}
	wantCalls(t, h, "CreateOriginAccessControl,CreateFunction,DescribeFunction,PublishFunction,CreateDistributionWithTags,AddPermission,AddPermission,GetDistribution")
	got := outputsMap(out)
	if got["route_function"] != "cloudgear-"+distributionTag("api.example.com")+"-routes" || got["oac_lambda"] == "" || got["oac_s3"] != "" {
		t.Fatal(got)
	}
	config := h.cloud.input("CreateDistributionWithTags", 0).(*cloudfront.CreateDistributionWithTagsInput).DistributionConfigWithTags.DistributionConfig
	origin := config.Origins.Items[0]
	if *origin.Id != "cloudgear-fn-app-foo" || *origin.DomainName != "abc.lambda-url.eu-west-1.on.aws" || origin.CustomOriginConfig.OriginProtocolPolicy != cftypes.OriginProtocolPolicyHttpsOnly {
		t.Fatalf("%+v", origin)
	}
	behavior := config.CacheBehaviors.Items[0]
	if *behavior.PathPattern != "/items/*" || behavior.ViewerProtocolPolicy != cftypes.ViewerProtocolPolicyHttpsOnly || len(behavior.AllowedMethods.Items) != 7 || *behavior.CachePolicyId != cachingDisabled {
		t.Fatalf("%+v", behavior)
	}
	def := config.DefaultCacheBehavior
	if *def.TargetOriginId != "cloudgear-fn-app-foo" || len(def.FunctionAssociations.Items) != 1 || *def.FunctionAssociations.Items[0].FunctionARN != "arn:aws:cloudfront::123456789012:function/routes" || len(def.AllowedMethods.Items) != 2 {
		t.Fatalf("%+v", def)
	}
	if *config.DefaultRootObject != "" {
		t.Fatal(*config.DefaultRootObject)
	}
	url := h.cloud.input("AddPermission", 0).(*lambda.AddPermissionInput)
	invoke := h.cloud.input("AddPermission", 1).(*lambda.AddPermissionInput)
	if *url.Action != "lambda:InvokeFunctionUrl" || url.FunctionUrlAuthType != "AWS_IAM" || *invoke.Action != "lambda:InvokeFunction" || !*invoke.InvokedViaFunctionUrl || *url.Principal != "cloudfront.amazonaws.com" {
		t.Fatalf("%+v %+v", url, invoke)
	}
}

func TestCloudFrontSetsTheResponseHeadersPolicyOnEveryBehavior(t *testing.T) {
	const policy = "67f7725c-6f97-4210-82d7-5512b31e9d03"
	for _, entry := range []plan.DesiredEntry{siteCDN(), apiCDN()} {
		h := cdnHarness(t)
		entry.Spec = entry.Spec.Set("options", obj("response_headers_policy", str(policy)))
		if _, err := (cloudFrontDriver{h.c}).Create(context.Background(), entry, cdnContext(entry.Name)); err != nil {
			t.Fatal(err)
		}
		config := h.cloud.input("CreateDistributionWithTags", 0).(*cloudfront.CreateDistributionWithTagsInput).DistributionConfigWithTags.DistributionConfig
		if got := awssdk.ToString(config.DefaultCacheBehavior.ResponseHeadersPolicyId); got != policy {
			t.Fatalf("%s default behavior: %q", entry.Name, got)
		}
		for _, b := range config.CacheBehaviors.Items {
			if got := awssdk.ToString(b.ResponseHeadersPolicyId); got != policy {
				t.Fatalf("%s %s: %q", entry.Name, *b.PathPattern, got)
			}
		}
	}
}

func TestCloudFrontWarnsWhenThereIsNoWebACLToKeep(t *testing.T) {
	for _, c := range []struct {
		option string
		warns  bool
	}{{"true", true}, {"arn:aws:wafv2:us-east-1:123456789012:global/webacl/main/11111111-1111-1111-1111-111111111111", false}} {
		h := cdnHarness(t)
		entry := siteCDN()
		entry.Spec = entry.Spec.Set("options", obj("web_acl", str(c.option)))
		if _, err := (cloudFrontDriver{h.c}).Create(context.Background(), entry, cdnContext("cdn.example.com")); err != nil {
			t.Fatal(err)
		}
		if got := strings.Contains(strings.Join(h.logs, "\n"), "has no web ACL"); got != c.warns {
			t.Fatalf("%s: warned %v, logs %v", c.option, got, h.logs)
		}
	}
}

func TestCloudFrontNeedsAnIssuedCertificateAndFreeName(t *testing.T) {
	h := cdnHarness(t)
	_, err := cloudFrontDriver{h.c}.Create(context.Background(), siteCDN(), fakeContext{})
	wantError(t, err, "Certificate for cdn.example.com is not issued yet")
	h.dns.records = map[string]dns.Record{"CNAME cdn.example.com": {Values: []string{"foreign.example.net."}}}
	_, err = cloudFrontDriver{h.c}.Create(context.Background(), siteCDN(), cdnContext("cdn.example.com"))
	wantError(t, err, "DNS record cdn.example.com already exists (CNAME foreign.example.net.); remove it or serve the site from another name")
	if h.cloud.count("CreateOriginAccessControl") != 0 {
		t.Fatal("went on")
	}
}

func TestCloudFrontKeepsPartialOutputsWhenCreateFails(t *testing.T) {
	h := cdnHarness(t)
	h.cloud.on["CreateDistributionWithTags"] = func(any) (any, error) { return nil, apiErr("AccessDenied", "no") }
	_, err := cloudFrontDriver{h.c}.Create(context.Background(), siteCDN(), cdnContext("cdn.example.com"))
	var partial *apply.PartialError
	if !errors.As(err, &partial) || outputsMap(partial.Outputs)["oac_s3"] == "" {
		t.Fatal(err)
	}
}

func TestCloudFrontUpdateKeepsUnmanagedSettingsAndDropsUnusedFunctions(t *testing.T) {
	h := cdnHarness(t)
	h.cloud.on["GetDistributionConfig"] = func(any) (any, error) {
		return &cloudfront.GetDistributionConfigOutput{ETag: s("e1"), DistributionConfig: &cftypes.DistributionConfig{
			CallerReference: s("ref-1"), WebACLId: s("acl-1"), Staging: ptr(true), ContinuousDeploymentPolicyId: s("cdp"),
		}}, nil
	}
	spec := siteCDN().Spec.Set("options", obj("web_acl", str("true")))
	entry := siteCDN()
	entry.Spec = spec
	previous := obj("behaviors", jsonx.Array{obj("pattern", str("/x/*"), "methods", strArray("GET"), "function", str("app-foo"))})
	current := state.Entry{Spec: siteCDN().Spec.Set("previous", previous), Outputs: apply.Out("oac_s3", "oac-s3", "oac_lambda", "oac-lambda", "route_function", "routes-fn", "id", "E1", "arn", "arn:aws:cloudfront::1:distribution/E1", "domain_name", "d1.cloudfront.net")}
	h.dns.records = map[string]dns.Record{"CNAME cdn.example.com": {Values: []string{"d1.cloudfront.net"}}}
	h.cloud.on["GetOriginAccessControl"] = func(any) (any, error) {
		return &cloudfront.GetOriginAccessControlOutput{ETag: s("oe")}, nil
	}
	out, err := cloudFrontDriver{h.c}.Update(context.Background(), entry, current, nil, cdnContext("cdn.example.com"))
	if err != nil {
		t.Fatal(err)
	}
	wantCalls(t, h, "GetDistributionConfig,UpdateDistribution,GetBucketPolicy,PutBucketPolicy,GetDistribution,RemovePermission,RemovePermission,GetOriginAccessControl,DeleteOriginAccessControl,DescribeFunction,DeleteFunction")
	update := h.cloud.input("UpdateDistribution", 0).(*cloudfront.UpdateDistributionInput)
	c := update.DistributionConfig
	if *update.IfMatch != "e1" || *c.CallerReference != "ref-1" || *c.WebACLId != "acl-1" || !*c.Staging || *c.ContinuousDeploymentPolicyId != "cdp" {
		t.Fatalf("%+v", c)
	}
	if strings.Contains(strings.Join(h.logs, "\n"), "has no web ACL") {
		t.Fatal(h.logs)
	}
	got := outputsMap(out)
	if got["oac_lambda"] != "" || got["route_function"] != "" || got["id"] != "E1" {
		t.Fatal(got)
	}
}

func TestCloudFrontDeleteDisablesWaitsAndCleansUp(t *testing.T) {
	h := cdnHarness(t)
	h.cloud.on["GetDistributionConfig"] = func(any) (any, error) {
		return &cloudfront.GetDistributionConfigOutput{ETag: s("e1"), DistributionConfig: &cftypes.DistributionConfig{Enabled: ptr(true)}}, nil
	}
	h.cloud.on["GetOriginAccessControl"] = func(any) (any, error) { return &cloudfront.GetOriginAccessControlOutput{ETag: s("oe")}, nil }
	h.cloud.on["GetBucketPolicy"] = func(any) (any, error) {
		tag := distributionTag("cdn.example.com")
		return &s3.GetBucketPolicyOutput{Policy: s(`{"Version":"2012-10-17","Statement":{"Sid":"cloudgear-cdn-` + tag + `-read","Effect":"Allow"}}`)}, nil
	}
	h.dns.records = map[string]dns.Record{"CNAME cdn.example.com": {Values: []string{"d1.cloudfront.net."}}}
	current := state.Entry{Name: "cdn.example.com", Spec: siteCDN().Spec, Outputs: apply.Out("oac_s3", "oac-s3", "id", "E1", "domain_name", "d1.cloudfront.net")}
	if err := (cloudFrontDriver{h.c}).Delete(context.Background(), current, fakeContext{}); err != nil {
		t.Fatal(err)
	}
	wantCalls(t, h, "GetDistributionConfig,UpdateDistribution,GetDistribution,GetDistributionConfig,DeleteDistribution,GetOriginAccessControl,DeleteOriginAccessControl,GetBucketPolicy,DeleteBucketPolicy")
	disabled := h.cloud.input("UpdateDistribution", 0).(*cloudfront.UpdateDistributionInput)
	if *disabled.DistributionConfig.Enabled {
		t.Fatal("not disabled")
	}
	if len(h.dns.calls) == 0 || h.dns.calls[len(h.dns.calls)-1] != "remove cdn.example.com" {
		t.Fatal(h.dns.calls)
	}
}

func TestCloudFrontDeleteLeavesAnAdoptedAccessControl(t *testing.T) {
	h := cdnHarness(t)
	h.cloud.on["GetDistributionConfig"] = func(any) (any, error) {
		return nil, apiErr("NoSuchDistribution", "gone")
	}
	current := state.Entry{Name: "cdn.example.com", Spec: obj("domain", str("cdn.example.com")), Outputs: apply.Out("oac_s3", "oac-s3", "oac_s3_adopted", "true", "id", "E1")}
	if err := (cloudFrontDriver{h.c}).Delete(context.Background(), current, fakeContext{}); err != nil {
		t.Fatal(err)
	}
	wantCalls(t, h, "GetDistributionConfig")
}

func TestAttachedOriginsKeepTheirShapeAndGetDefaults(t *testing.T) {
	spec := parseCDNSpec(siteCDN().Spec)
	spec.Attached = []attachedOrigin{{ID: "legacy", Origin: `{"Id":"legacy","DomainName":"old.example.net","CustomOriginConfig":{"HTTPPort":80,"HTTPSPort":443,"OriginProtocolPolicy":"https-only"}}`,
		Behavior: []attachedBehavior{{PathPattern: "/old/*", Behavior: `{"PathPattern":"/old/*","TargetOriginId":"legacy","ViewerProtocolPolicy":"allow-all","CachePolicyId":"p"}`, Position: 0}}}}
	config, err := buildDistributionConfig(spec, distributionInputs{certificateARN: edgeCertArn, region: "eu-west-1", oacS3: "oac", reference: "r", enabled: true})
	if err != nil {
		t.Fatal(err)
	}
	legacy := config.Origins.Items[1]
	if *legacy.Id != "legacy" || *legacy.ConnectionTimeout != 10 || *legacy.CustomOriginConfig.OriginReadTimeout != 30 || *legacy.CustomOriginConfig.OriginKeepaliveTimeout != 5 || legacy.CustomOriginConfig.IpAddressType != cftypes.IpAddressTypeIpv4 {
		t.Fatalf("%+v", legacy)
	}
	b := config.CacheBehaviors.Items[0]
	if *b.PathPattern != "/old/*" || b.ViewerProtocolPolicy != cftypes.ViewerProtocolPolicyAllowAll || *b.SmoothStreaming || *b.TrustedSigners.Enabled {
		t.Fatalf("%+v", b)
	}
}

// ECR

func ecrEntry(options ...string) plan.DesiredEntry {
	spec := obj("physical_name", str("shop-images"), "region", str("eu-west-1"))
	if len(options) > 0 {
		o := jsonx.Object{}
		for i := 0; i+1 < len(options); i += 2 {
			o = o.Set(options[i], str(options[i+1]))
		}
		spec = spec.Set("options", o)
	}
	return plan.DesiredEntry{Kind: "resource", Type: "@aws.ECR", Name: "images", PhysicalName: "shop-images", Spec: spec}
}

func TestECRCreatesWithScanningAndLifecycle(t *testing.T) {
	h := edgeHarness(t)
	h.cloud.on["DescribeRepositories"] = func(any) (any, error) { return nil, apiErr("RepositoryNotFoundException", "no") }
	h.cloud.on["GetLifecyclePolicy"] = func(any) (any, error) { return nil, apiErr("LifecyclePolicyNotFoundException", "no") }
	h.cloud.on["CreateRepository"] = func(any) (any, error) {
		return &ecr.CreateRepositoryOutput{Repository: &ecrtypes.Repository{RepositoryArn: s("arn:r"), RepositoryUri: s("1.dkr.ecr/shop-images"),
			ImageScanningConfiguration: &ecrtypes.ImageScanningConfiguration{ScanOnPush: true}, ImageTagMutability: ecrtypes.ImageTagMutabilityMutable}}, nil
	}
	out, err := ecrDriver{h.c}.Create(context.Background(), ecrEntry(), fakeContext{})
	if err != nil {
		t.Fatal(err)
	}
	wantCalls(t, h, "DescribeRepositories,CreateRepository,GetLifecyclePolicy,PutLifecyclePolicy")
	got := outputsMap(out)
	if got["arn"] != "arn:r" || got["uri"] != "1.dkr.ecr/shop-images" || got["lifecycle"] != "managed" {
		t.Fatal(got)
	}
	policy := *h.cloud.input("PutLifecyclePolicy", 0).(*ecr.PutLifecyclePolicyInput).LifecyclePolicyText
	want := `{"rules":[{"rulePriority":1,"description":"cloudgear: expire untagged images after 14 days","selection":{"tagStatus":"untagged","countType":"sinceImagePushed","countUnit":"days","countNumber":14},"action":{"type":"expire"}}]}`
	if policy != want {
		t.Fatal(policy)
	}
	create := h.cloud.input("CreateRepository", 0).(*ecr.CreateRepositoryInput)
	if !create.ImageScanningConfiguration.ScanOnPush || create.ImageTagMutability != ecrtypes.ImageTagMutabilityMutable || len(create.Tags) == 0 {
		t.Fatalf("%+v", create)
	}
}

func TestECRRefusesALifecyclePolicyItDidNotWrite(t *testing.T) {
	h := edgeHarness(t)
	h.cloud.on["DescribeRepositories"] = func(any) (any, error) {
		return &ecr.DescribeRepositoriesOutput{Repositories: []ecrtypes.Repository{{RepositoryArn: s("arn:r"), RepositoryUri: s("u")}}}, nil
	}
	h.cloud.on["GetLifecyclePolicy"] = func(any) (any, error) {
		return &ecr.GetLifecyclePolicyOutput{LifecyclePolicyText: s(`{"rules":[{"rulePriority":1,"description":"mine"}]}`)}, nil
	}
	_, err := ecrDriver{h.c}.Update(context.Background(), ecrEntry(), state.Entry{}, nil, fakeContext{})
	wantError(t, err, `ECR repository "shop-images" already has a lifecycle policy that cloudgear did not write`)
	wantCalls(t, h, "DescribeRepositories,GetLifecyclePolicy")
}

func TestECRAdoptsAndConvergesSettings(t *testing.T) {
	h := edgeHarness(t)
	h.cloud.on["DescribeRepositories"] = func(any) (any, error) {
		return &ecr.DescribeRepositoriesOutput{Repositories: []ecrtypes.Repository{{ImageTagMutability: ecrtypes.ImageTagMutabilityImmutable}}}, nil
	}
	h.cloud.on["GetLifecyclePolicy"] = func(any) (any, error) {
		return &ecr.GetLifecyclePolicyOutput{LifecyclePolicyText: s(lifecyclePolicy(30))}, nil
	}
	out, err := ecrDriver{h.c}.Update(context.Background(), ecrEntry("keep_untagged_days", "off"), state.Entry{}, nil, fakeContext{})
	if err != nil {
		t.Fatal(err)
	}
	wantCalls(t, h, "DescribeRepositories,GetLifecyclePolicy,PutImageScanningConfiguration,PutImageTagMutability,DeleteLifecyclePolicy")
	if outputsMap(out)["lifecycle"] != "unmanaged" {
		t.Fatal(outputsMap(out))
	}
	if h.cloud.input("PutImageTagMutability", 0).(*ecr.PutImageTagMutabilityInput).ImageTagMutability != ecrtypes.ImageTagMutabilityMutable {
		t.Fatal("not mutable")
	}
}

func TestECRRefusesToDeleteUnlessAllowed(t *testing.T) {
	h := edgeHarness(t)
	d := ecrDriver{h.c}
	current := state.Entry{PhysicalName: "shop-images", Spec: obj("physical_name", str("shop-images"))}
	if reason := d.Protect(current); reason != `Refusing to delete ECR repository "shop-images": it may hold images. Declare it with allowDestroy: true, apply, then remove it.` {
		t.Fatal(reason)
	}
	wantError(t, d.Delete(context.Background(), current, fakeContext{}), "Refusing to delete ECR repository")
	current.Spec = obj("options", obj("allow_destroy", str("true")))
	if d.Protect(current) != "" {
		t.Fatal("still protected")
	}
	if err := d.Delete(context.Background(), current, fakeContext{}); err != nil {
		t.Fatal(err)
	}
	del := h.cloud.input("DeleteRepository", 0).(*ecr.DeleteRepositoryInput)
	if !del.Force || *del.RepositoryName != "shop-images" {
		t.Fatalf("%+v", del)
	}
}

// Kinesis

func streamEntry(options ...string) plan.DesiredEntry {
	spec := obj("physical_name", str("events"))
	o := jsonx.Object{}
	for i := 0; i+1 < len(options); i += 2 {
		o = o.Set(options[i], str(options[i+1]))
	}
	if len(o) > 0 {
		spec = spec.Set("options", o)
	}
	return plan.DesiredEntry{Kind: "resource", Type: "@aws.Kinesis", Name: "events", PhysicalName: "events", Spec: spec}
}

func summary(status kitypes.StreamStatus, shards, hours int32, mode kitypes.StreamMode) *kinesis.DescribeStreamSummaryOutput {
	return &kinesis.DescribeStreamSummaryOutput{StreamDescriptionSummary: &kitypes.StreamDescriptionSummary{
		StreamARN: s("arn:stream"), StreamStatus: status, OpenShardCount: &shards, RetentionPeriodHours: &hours, StreamModeDetails: &kitypes.StreamModeDetails{StreamMode: mode},
	}}
}

func TestKinesisCreateWaitsUntilActive(t *testing.T) {
	h := edgeHarness(t)
	n := 0
	h.cloud.on["DescribeStreamSummary"] = func(any) (any, error) {
		n++
		switch n {
		case 1:
			return nil, apiErr("ResourceNotFoundException", "no")
		case 2:
			return summary(kitypes.StreamStatusCreating, 2, 24, kitypes.StreamModeProvisioned), nil
		}
		return summary(kitypes.StreamStatusActive, 2, 24, kitypes.StreamModeProvisioned), nil
	}
	out, err := kinesisDriver{h.c}.Create(context.Background(), streamEntry("shards", "2"), fakeContext{})
	if err != nil {
		t.Fatal(err)
	}
	wantCalls(t, h, "DescribeStreamSummary,CreateStream,DescribeStreamSummary,DescribeStreamSummary")
	create := h.cloud.input("CreateStream", 0).(*kinesis.CreateStreamInput)
	if *create.ShardCount != 2 || create.StreamModeDetails.StreamMode != kitypes.StreamModeProvisioned || create.Tags["cloudgear:resource"] != "events" {
		t.Fatalf("%+v", create)
	}
	got := outputsMap(out)
	if got["arn"] != "arn:stream" || got["mode"] != "provisioned" || got["shards"] != "2" || got["retention_hours"] != "24" {
		t.Fatal(got)
	}
}

func TestKinesisRejectsUnusableShards(t *testing.T) {
	for _, v := range []string{"0", "1.5", "-2", "many"} {
		h := edgeHarness(t)
		_, err := kinesisDriver{h.c}.Create(context.Background(), streamEntry("shards", v), fakeContext{})
		wantError(t, err, "shards must be a whole number of at least 1")
		if len(h.cloud.callList()) != 0 {
			t.Fatal(v, h.cloud.callList())
		}
	}
}

func TestECRKeepUntaggedDaysFollowsNumber(t *testing.T) {
	for _, c := range []struct {
		value string
		want  float64
	}{{"", 0}, {"7", 7}, {"1.5", 1.5}} {
		if got := ecrWantedOf(ecrEntry("keep_untagged_days", c.value).Spec).keepUntaggedDays; got != c.want {
			t.Fatal(c.value, got)
		}
	}
	if got := ecrWantedOf(ecrEntry().Spec).keepUntaggedDays; got != 14 {
		t.Fatal(got)
	}
}

func TestKinesisScalesByDoublingAndHalving(t *testing.T) {
	for _, c := range []struct{ from, to, want int }{{1, 8, 2}, {3, 8, 6}, {8, 1, 4}, {3, 1, 2}, {2, 3, 3}} {
		if got := nextShards(c.from, c.to); got != c.want {
			t.Fatal(c, got)
		}
	}
	h := edgeHarness(t)
	shards := int32(1)
	h.cloud.on["DescribeStreamSummary"] = func(any) (any, error) {
		return summary(kitypes.StreamStatusActive, shards, 24, kitypes.StreamModeProvisioned), nil
	}
	h.cloud.on["UpdateShardCount"] = func(in any) (any, error) {
		shards = *in.(*kinesis.UpdateShardCountInput).TargetShardCount
		return nil, nil
	}
	if _, err := (kinesisDriver{h.c}).Update(context.Background(), streamEntry("shards", "4"), state.Entry{}, nil, fakeContext{}); err != nil {
		t.Fatal(err)
	}
	if h.cloud.count("UpdateShardCount") != 2 || *h.cloud.input("UpdateShardCount", 1).(*kinesis.UpdateShardCountInput).TargetShardCount != 4 {
		t.Fatal(h.cloud.callList())
	}
}

func TestKinesisProtectsRetentionAndModeRules(t *testing.T) {
	h := edgeHarness(t)
	h.cloud.on["DescribeStreamSummary"] = func(any) (any, error) {
		return summary(kitypes.StreamStatusActive, 1, 48, kitypes.StreamModeOnDemand), nil
	}
	_, err := kinesisDriver{h.c}.Update(context.Background(), streamEntry("retention_hours", "24"), state.Entry{}, nil, fakeContext{})
	wantError(t, err, `Shortening retention of Kinesis stream "events" from 48 to 24 hours`)
	_, err = kinesisDriver{h.c}.Update(context.Background(), streamEntry("shards", "2"), state.Entry{}, nil, fakeContext{})
	wantError(t, err, `Kinesis stream "events" is on-demand, so shards does not apply`)
	if _, err = (kinesisDriver{h.c}).Update(context.Background(), streamEntry("retention_hours", "24", "allow_destroy", "true"), state.Entry{}, nil, fakeContext{}); err != nil {
		t.Fatal(err)
	}
	if h.cloud.count("DecreaseStreamRetentionPeriod") != 1 {
		t.Fatal(h.cloud.callList())
	}
}

func TestKinesisSwitchesMode(t *testing.T) {
	h := edgeHarness(t)
	mode := kitypes.StreamModeProvisioned
	h.cloud.on["DescribeStreamSummary"] = func(any) (any, error) { return summary(kitypes.StreamStatusActive, 1, 24, mode), nil }
	h.cloud.on["UpdateStreamMode"] = func(any) (any, error) { mode = kitypes.StreamModeOnDemand; return nil, nil }
	out, err := kinesisDriver{h.c}.Update(context.Background(), streamEntry("mode", "on-demand"), state.Entry{}, nil, fakeContext{})
	if err != nil || outputsMap(out)["mode"] != "on-demand" {
		t.Fatal(out, err)
	}
}

func TestKinesisDeleteAndDeletingStream(t *testing.T) {
	h := edgeHarness(t)
	h.cloud.on["DescribeStreamSummary"] = func(any) (any, error) {
		return summary(kitypes.StreamStatusDeleting, 1, 24, kitypes.StreamModeProvisioned), nil
	}
	_, err := kinesisDriver{h.c}.Create(context.Background(), streamEntry(), fakeContext{})
	wantError(t, err, `Kinesis stream "events" is being deleted; run apply again once it is gone`)
	d := kinesisDriver{h.c}
	current := state.Entry{PhysicalName: "events", Spec: obj("physical_name", str("events"))}
	wantError(t, d.Delete(context.Background(), current, fakeContext{}), `Refusing to delete Kinesis stream "events": it holds data.`)
	current.Spec = obj("options", obj("allow_destroy", str("true")))
	if err := d.Delete(context.Background(), current, fakeContext{}); err != nil {
		t.Fatal(err)
	}
	if *h.cloud.input("DeleteStream", 0).(*kinesis.DeleteStreamInput).EnforceConsumerDeletion {
		t.Fatal("enforced consumer deletion")
	}
}

// EC2

func instanceEntry(options ...string) plan.DesiredEntry {
	o := obj("vpc", str("vpc-1"))
	for i := 0; i+1 < len(options); i += 2 {
		o = o.Set(options[i], str(options[i+1]))
	}
	return plan.DesiredEntry{Kind: "resource", Type: "@aws.EC2", Name: "bastion", PhysicalName: "shop-bastion", Spec: obj("physical_name", str("shop-bastion"), "options", o)}
}

func runningInstance() ec2types.Instance {
	return ec2types.Instance{
		InstanceId: s("i-1"), State: &ec2types.InstanceState{Name: ec2types.InstanceStateNameRunning}, InstanceType: "t4g.micro", ImageId: s("ami-1"),
		Placement: &ec2types.Placement{AvailabilityZone: s("eu-west-1a")}, PrivateIpAddress: s("10.0.0.5"), PublicIpAddress: s("3.3.3.3"), PublicDnsName: s("ec2-3.compute"),
		VpcId: s("vpc-1"), SubnetId: s("subnet-a"), SecurityGroups: []ec2types.GroupIdentifier{{GroupId: s("sg-default")}},
		Tags: []ec2types.Tag{{Key: s("cloudgear:managed-by"), Value: s("cloudgear")}},
	}
}

func instanceHarness(t *testing.T) *harness {
	h := networkHarness(t)
	h.cloud.on["GetParameter"] = func(any) (any, error) {
		return &ssm.GetParameterOutput{Parameter: &ssmtypes.Parameter{Value: s("ami-latest")}}, nil
	}
	return h
}

func TestInstanceCreateTriesTheNextSubnetWhenATypeIsUnsupported(t *testing.T) {
	h := instanceHarness(t)
	h.cloud.on["DescribeInstances"] = func(in any) (any, error) {
		if len(in.(*ec2.DescribeInstancesInput).InstanceIds) == 0 {
			return &ec2.DescribeInstancesOutput{}, nil
		}
		return &ec2.DescribeInstancesOutput{Reservations: []ec2types.Reservation{{Instances: []ec2types.Instance{runningInstance()}}}}, nil
	}
	runs := 0
	h.cloud.on["RunInstances"] = func(any) (any, error) {
		runs++
		if runs == 1 {
			return nil, apiErr("Unsupported", "not in this zone")
		}
		return &ec2.RunInstancesOutput{Instances: []ec2types.Instance{{InstanceId: s("i-1")}}}, nil
	}
	out, err := instanceDriver{h.c}.Create(context.Background(), instanceEntry("user_data", "#!/bin/sh"), fakeContext{})
	if err != nil {
		t.Fatal(err)
	}
	if h.cloud.count("RunInstances") != 2 {
		t.Fatal(h.cloud.callList())
	}
	run := h.cloud.input("RunInstances", 1).(*ec2.RunInstancesInput)
	if *run.ImageId != "ami-latest" || run.InstanceType != "t4g.micro" || *run.SubnetId != "subnet-c" || run.MetadataOptions.HttpTokens != ec2types.HttpTokensStateRequired ||
		*run.UserData != "IyEvYmluL3No" || *run.TagSpecifications[0].Tags[0].Key != "Name" || *run.TagSpecifications[0].Tags[0].Value != "shop-bastion" || len(run.TagSpecifications) != 2 {
		t.Fatalf("%+v", run)
	}
	got := outputsMap(out)
	if got["instance_id"] != "i-1" || got["public_ip"] != "3.3.3.3" || got["security_group_ids"] != "sg-default" || got["zone"] != "eu-west-1a" {
		t.Fatal(got)
	}
}

func TestInstanceRefusesForeignAndMismatchedInstances(t *testing.T) {
	h := instanceHarness(t)
	foreign := runningInstance()
	foreign.Tags = nil
	h.cloud.on["DescribeInstances"] = func(any) (any, error) {
		return &ec2.DescribeInstancesOutput{Reservations: []ec2types.Reservation{{Instances: []ec2types.Instance{foreign}}}}, nil
	}
	_, err := instanceDriver{h.c}.Create(context.Background(), instanceEntry(), fakeContext{})
	wantError(t, err, `An instance named "shop-bastion" (i-1) exists that cloudgear did not start`)
	h.cloud.on["DescribeInstances"] = func(any) (any, error) {
		return &ec2.DescribeInstancesOutput{Reservations: []ec2types.Reservation{{Instances: []ec2types.Instance{runningInstance()}}}}, nil
	}
	_, err = instanceDriver{h.c}.Create(context.Background(), instanceEntry("size", "small"), fakeContext{})
	wantError(t, err, `Instance "shop-bastion" already exists but its type is t4g.micro (config: t4g.small)`)
	if h.cloud.count("RunInstances") != 0 {
		t.Fatal("started an instance")
	}
}

func TestInstanceUpdateRefusesCreateOnlyOptions(t *testing.T) {
	h := instanceHarness(t)
	current := state.Entry{Spec: instanceEntry().Spec, Outputs: apply.Out("instance_id", "i-1")}
	_, err := instanceDriver{h.c}.Update(context.Background(), instanceEntry("size", "small"), current, nil, fakeContext{})
	wantError(t, err, `Instance "shop-bastion": size only apply when an instance is created; use a new name to replace it`)
}

func TestInstanceLeavesAStoppedInstanceAlone(t *testing.T) {
	h := instanceHarness(t)
	stopped := runningInstance()
	stopped.State.Name = ec2types.InstanceStateNameStopped
	h.cloud.on["DescribeInstances"] = func(any) (any, error) {
		return &ec2.DescribeInstancesOutput{Reservations: []ec2types.Reservation{{Instances: []ec2types.Instance{stopped}}}}, nil
	}
	current := state.Entry{Spec: instanceEntry().Spec, Outputs: apply.Out("instance_id", "i-1")}
	out, err := instanceDriver{h.c}.Update(context.Background(), instanceEntry(), current, nil, fakeContext{})
	if err != nil || outputsMap(out)["instance_id"] != "i-1" {
		t.Fatal(out, err)
	}
	if h.cloud.count("RunInstances")+h.cloud.count("TerminateInstances") != 0 {
		t.Fatal(h.cloud.callList())
	}
}

func TestInstanceDeleteTerminatesAndWaits(t *testing.T) {
	h := instanceHarness(t)
	reads := 0
	h.cloud.on["DescribeInstances"] = func(any) (any, error) {
		reads++
		live := runningInstance()
		if reads > 1 {
			live.State.Name = ec2types.InstanceStateNameTerminated
		}
		return &ec2.DescribeInstancesOutput{Reservations: []ec2types.Reservation{{Instances: []ec2types.Instance{live}}}}, nil
	}
	d := instanceDriver{h.c}
	current := state.Entry{PhysicalName: "shop-bastion", Spec: instanceEntry().Spec, Outputs: apply.Out("instance_id", "i-1")}
	wantError(t, d.Delete(context.Background(), current, fakeContext{}), `Refusing to terminate instance "shop-bastion": its disk is deleted with it.`)
	current.Spec = obj("options", obj("allow_destroy", str("true")))
	if err := d.Delete(context.Background(), current, fakeContext{}); err != nil {
		t.Fatal(err)
	}
	wantCalls(t, h, "DescribeInstances,TerminateInstances,DescribeInstances")
}

// ElastiCache

func cacheEntry(options ...string) plan.DesiredEntry {
	o := obj("vpc", str("vpc-1"))
	for i := 0; i+1 < len(options); i += 2 {
		o = o.Set(options[i], str(options[i+1]))
	}
	return plan.DesiredEntry{Kind: "resource", Type: "@aws.ElastiCache", Name: "sessions", PhysicalName: "shop-sessions", Spec: obj("physical_name", str("shop-sessions"), "options", o)}
}

func TestElastiCacheCreatesAValkeyReplicationGroup(t *testing.T) {
	h := networkHarness(t)
	reads := 0
	h.cloud.on["DescribeReplicationGroups"] = func(any) (any, error) {
		reads++
		switch reads {
		case 1:
			return nil, apiErr("ReplicationGroupNotFoundFault", "no")
		case 2:
			return &elasticache.DescribeReplicationGroupsOutput{ReplicationGroups: []ectypes.ReplicationGroup{{Status: s("creating"), CacheNodeType: s("cache.t4g.micro")}}}, nil
		}
		return &elasticache.DescribeReplicationGroupsOutput{ReplicationGroups: []ectypes.ReplicationGroup{{
			Status: s("available"), CacheNodeType: s("cache.t4g.micro"),
			NodeGroups: []ectypes.NodeGroup{{PrimaryEndpoint: &ectypes.Endpoint{Address: s("c.cache.amazonaws.com"), Port: ptr(int32(6379))}}},
		}}}, nil
	}
	h.cloud.on["DescribeCacheClusters"] = func(any) (any, error) { return nil, apiErr("CacheClusterNotFoundFault", "no") }
	out, err := elastiCacheDriver{h.c}.Create(context.Background(), cacheEntry(), fakeContext{})
	if err != nil {
		t.Fatal(err)
	}
	wantCalls(t, h, "DescribeVpcs,DescribeSubnets,DescribeSecurityGroups,DescribeReplicationGroups,DescribeCacheClusters,CreateCacheSubnetGroup,CreateReplicationGroup,DescribeReplicationGroups,DescribeReplicationGroups")
	group := h.cloud.input("CreateReplicationGroup", 0).(*elasticache.CreateReplicationGroupInput)
	if *group.Engine != "valkey" || *group.CacheNodeType != "cache.t4g.micro" || *group.NumCacheClusters != 1 {
		t.Fatalf("%+v", group)
	}
	if !*group.AtRestEncryptionEnabled || *group.TransitEncryptionEnabled || *group.AutomaticFailoverEnabled || *group.CacheSubnetGroupName != "shop-sessions" || strings.Join(group.SecurityGroupIds, ",") != "sg-default" {
		t.Fatalf("%+v", group)
	}
	got := outputsMap(out)
	if got["endpoint"] != "c.cache.amazonaws.com:6379" || got["vpc_id"] != "vpc-1" || got["subnet_ids"] != "subnet-a,subnet-c" {
		t.Fatal(got)
	}
}

func TestElastiCacheCreatesAMemcachedCluster(t *testing.T) {
	h := networkHarness(t)
	h.cloud.on["DescribeReplicationGroups"] = func(any) (any, error) { return nil, apiErr("ReplicationGroupNotFoundFault", "no") }
	reads := 0
	h.cloud.on["DescribeCacheClusters"] = func(any) (any, error) {
		reads++
		if reads == 1 {
			return nil, apiErr("CacheClusterNotFoundFault", "no")
		}
		return &elasticache.DescribeCacheClustersOutput{CacheClusters: []ectypes.CacheCluster{{CacheClusterStatus: s("available"), CacheNodeType: s("cache.t4g.small"),
			ConfigurationEndpoint: &ectypes.Endpoint{Address: s("m.cache"), Port: ptr(int32(11211))}}}}, nil
	}
	out, err := elastiCacheDriver{h.c}.Create(context.Background(), cacheEntry("engine", "memcached", "size", "small"), fakeContext{})
	if err != nil {
		t.Fatal(err)
	}
	cluster := h.cloud.input("CreateCacheCluster", 0).(*elasticache.CreateCacheClusterInput)
	if *cluster.Engine != "memcached" || *cluster.CacheNodeType != "cache.t4g.small" || *cluster.NumCacheNodes != 1 || outputsMap(out)["endpoint"] != "m.cache:11211" {
		t.Fatalf("%+v %v", cluster, out)
	}
}

func TestElastiCacheRefusesAMismatchedCacheAndNetworkChange(t *testing.T) {
	h := networkHarness(t)
	h.cloud.on["DescribeReplicationGroups"] = func(any) (any, error) {
		return &elasticache.DescribeReplicationGroupsOutput{ReplicationGroups: []ectypes.ReplicationGroup{{Status: s("available"), CacheNodeType: s("cache.t4g.small")}}}, nil
	}
	_, err := elastiCacheDriver{h.c}.Create(context.Background(), cacheEntry(), fakeContext{})
	wantError(t, err, `Cache "shop-sessions" already exists but node type is cache.t4g.small (config: cache.t4g.micro)`)
	current := state.Entry{Spec: cacheEntry().Spec}
	_, err = elastiCacheDriver{h.c}.Update(context.Background(), cacheEntry("vpc", "vpc-2"), current, nil, fakeContext{})
	wantError(t, err, `Cache "shop-sessions": its network cannot change in place`)
}

func TestElastiCacheDeleteWaitsThenRemovesTheSubnetGroup(t *testing.T) {
	h := networkHarness(t)
	reads := 0
	h.cloud.on["DescribeReplicationGroups"] = func(any) (any, error) {
		reads++
		if reads > 2 {
			return nil, apiErr("ReplicationGroupNotFoundFault", "gone")
		}
		return &elasticache.DescribeReplicationGroupsOutput{ReplicationGroups: []ectypes.ReplicationGroup{{Status: s("available")}}}, nil
	}
	h.cloud.on["DescribeCacheClusters"] = func(any) (any, error) { return nil, apiErr("CacheClusterNotFoundFault", "gone") }
	inUse := 0
	h.cloud.on["DeleteCacheSubnetGroup"] = func(any) (any, error) {
		inUse++
		if inUse == 1 {
			return nil, apiErr("CacheSubnetGroupInUse", "busy")
		}
		return nil, nil
	}
	d := elastiCacheDriver{h.c}
	current := state.Entry{PhysicalName: "shop-sessions", Spec: cacheEntry().Spec}
	wantError(t, d.Delete(context.Background(), current, fakeContext{}), `Refusing to delete cache "shop-sessions": it holds data.`)
	current.Spec = obj("options", obj("allow_destroy", str("true")))
	if err := d.Delete(context.Background(), current, fakeContext{}); err != nil {
		t.Fatal(err)
	}
	if h.cloud.count("DeleteReplicationGroup") != 1 || h.cloud.count("DeleteCacheSubnetGroup") != 2 {
		t.Fatal(h.cloud.callList())
	}
}

// registration

func TestEdgeDriversAreRegistered(t *testing.T) {
	h := edgeHarness(t)
	drivers := driversOf(h.c)
	for _, typ := range []string{"@aws.Certificate", "@aws.CloudFront", "@aws.ECR", "@aws.Kinesis", "@aws.EC2", "@aws.ElastiCache"} {
		if drivers[typ] == nil {
			t.Fatal("missing", typ)
		}
	}
	if networkResolver == nil {
		t.Fatal("the network resolver is not set")
	}
	for _, typ := range []string{"@aws.ECR", "@aws.Kinesis", "@aws.EC2", "@aws.ElastiCache"} {
		if _, ok := drivers[typ].(apply.Protector); !ok {
			t.Fatal("not protected", typ)
		}
	}
}

func TestRecordDriversFallBackToTheBuiltInProviders(t *testing.T) {
	t.Setenv("CLOUDGEAR_DNS_DRIVER", "memory")
	h := edgeHarness(t)
	h.c.dnsFactory = nil
	drivers := driversOf(h.c)
	if drivers == nil || h.c.dnsFactory == nil {
		t.Fatal("no DNS factory")
	}
	zone, err := h.c.dnsFor(context.Background(), "gandi", "edge-test.example", nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := zone.Upsert(context.Background(), dns.Record{Name: "a.edge-test.example", Type: "CNAME", Values: []string{"x."}}); err != nil {
		t.Fatal(err)
	}
	if got, _ := zone.Get(context.Background(), "a.edge-test.example", "CNAME"); got == nil || got.Values[0] != "x." {
		t.Fatal(got)
	}
}

func TestOpenFunctionOriginsSkipTheAccessControl(t *testing.T) {
	spec := parseCDNSpec(siteCDN().Spec)
	spec.OpenFunctions = []string{"hook"}
	config, err := buildDistributionConfig(spec, distributionInputs{
		certificateARN: edgeCertArn, region: "eu-west-1", oacS3: "oac", oacLambda: "oac-fn", reference: "r", enabled: true,
		origins: []functionOrigin{{physical: "items", host: "a.lambda-url.eu-west-1.on.aws"}, {physical: "hook", host: "b.lambda-url.eu-west-1.on.aws", open: true}},
	})
	if err != nil {
		t.Fatal(err)
	}
	signed := map[string]string{}
	for _, o := range config.Origins.Items {
		signed[*o.Id] = func() string {
			if o.OriginAccessControlId == nil {
				return ""
			}
			return *o.OriginAccessControlId
		}()
	}
	if signed[originIDOf("items")] != "oac-fn" || signed[originIDOf("hook")] != "" {
		t.Fatalf("%v", signed)
	}
}
