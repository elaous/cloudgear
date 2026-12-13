package aws

import (
	"context"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/aws/aws-sdk-go-v2/service/acm"
	acmtypes "github.com/aws/aws-sdk-go-v2/service/acm/types"
	"github.com/aws/aws-sdk-go-v2/service/eventbridge"
	"github.com/aws/aws-sdk-go-v2/service/iam"
	iamtypes "github.com/aws/aws-sdk-go-v2/service/iam/types"
	"github.com/aws/aws-sdk-go-v2/service/lambda"
	lambdatypes "github.com/aws/aws-sdk-go-v2/service/lambda/types"
	"github.com/aws/aws-sdk-go-v2/service/s3"

	"github.com/elaous/cloudgear/cli/internal/apply"
	"github.com/elaous/cloudgear/cli/internal/jsonx"
)

func noWrites(t *testing.T, h *harness) {
	t.Helper()
	for _, call := range strings.Split(h.cloud.callList(), ",") {
		for _, verb := range []string{"Put", "Create", "Delete", "Update", "Attach", "Add", "Tag"} {
			if strings.HasPrefix(call, verb) {
				t.Fatalf("adopt wrote: %s", call)
			}
		}
	}
}

func TestSafeNameReplacesEachUTF16Unit(t *testing.T) {
	if got := safeName("a b/é😀"); got != "a_b____" {
		t.Fatal(got)
	}
	if got := safeName("ok-name_1.@"); got != "ok-name_1.@" {
		t.Fatal(got)
	}
}

func TestLambdaAdoptIsNilWhenTheFunctionIsMissing(t *testing.T) {
	h := edgeHarness(t)
	h.cloud.on["GetFunction"] = func(any) (any, error) { return nil, apiErr("ResourceNotFoundException", "no") }
	got, err := lambdaDriver{h.c}.Adopt(context.Background(), fnEntry(fnSpec(), false), fakeContext{}, apply.AdoptHint{})
	if err != nil || got != nil {
		t.Fatal(got, err)
	}
}

func TestLambdaAdoptRefusesAContainerImage(t *testing.T) {
	h := edgeHarness(t)
	h.cloud.on["GetFunction"] = func(any) (any, error) {
		return &lambda.GetFunctionOutput{Configuration: &lambdatypes.FunctionConfiguration{FunctionArn: s(functionArn), PackageType: lambdatypes.PackageTypeImage}}, nil
	}
	_, err := lambdaDriver{h.c}.Adopt(context.Background(), fnEntry(fnSpec(), false), fakeContext{}, apply.AdoptHint{})
	wantError(t, err, "container image")
}

func TestLambdaAdoptExportsTheRolePolicies(t *testing.T) {
	h := edgeHarness(t)
	role := "arn:aws:iam::123456789012:role/app-foo-role"
	h.cloud.on["GetFunction"] = func(any) (any, error) {
		return &lambda.GetFunctionOutput{Configuration: &lambdatypes.FunctionConfiguration{
			FunctionArn: s(functionArn), Role: s(role), Handler: s("old.handler"),
			Environment: &lambdatypes.EnvironmentResponse{Variables: map[string]string{"EXTRA": "1", "CLOUDGEAR_BLOB_DATA": "data"}},
		}}, nil
	}
	h.cloud.on["GetFunctionUrlConfig"] = func(any) (any, error) { return nil, apiErr("ResourceNotFoundException", "no") }
	h.cloud.on["ListRolePolicies"] = func(any) (any, error) {
		return &iam.ListRolePoliciesOutput{PolicyNames: []string{"my policy"}}, nil
	}
	document := url.QueryEscape(`{"Version":"2012-10-17","Statement":[]}`)
	h.cloud.on["GetRolePolicy"] = func(any) (any, error) { return &iam.GetRolePolicyOutput{PolicyDocument: s(document)}, nil }
	h.cloud.on["ListAttachedRolePolicies"] = func(any) (any, error) {
		return &iam.ListAttachedRolePoliciesOutput{AttachedPolicies: []iamtypes.AttachedPolicy{
			{PolicyArn: s("arn:aws:iam::aws:policy/Basic"), PolicyName: s("Basic")},
			{PolicyArn: s("arn:aws:iam::123456789012:policy/team"), PolicyName: s("team")},
		}}, nil
	}
	h.cloud.on["GetIamPolicy"] = func(any) (any, error) {
		return &iam.GetPolicyOutput{Policy: &iamtypes.Policy{DefaultVersionId: s("v1")}}, nil
	}
	h.cloud.on["GetPolicyVersion"] = func(any) (any, error) {
		return &iam.GetPolicyVersionOutput{PolicyVersion: &iamtypes.PolicyVersion{Document: s(`{"Statement":[]}`)}}, nil
	}
	got, err := lambdaDriver{h.c}.Adopt(context.Background(), fnEntry(fnSpec(), false), fakeContext{}, apply.AdoptHint{ExportPolicies: true})
	if err != nil || got == nil {
		t.Fatal(got, err)
	}
	var paths []string
	for _, f := range got.Files {
		paths = append(paths, f.Path)
	}
	if strings.Join(paths, ",") != "app-foo-role/inline-my_policy.json,app-foo-role/managed-team.json,app-foo-role/index.json" {
		t.Fatal(paths)
	}
	if !strings.Contains(got.Files[0].Content, `"Version"`) || !strings.Contains(got.Files[2].Content, `"awsManaged"`) {
		t.Fatal(got.Files)
	}
	notes := strings.Join(got.Notes, "\n")
	if !strings.Contains(notes, "EXTRA") || !strings.Contains(notes, `"old.handler"`) || !strings.Contains(notes, "were exported") {
		t.Fatal(notes)
	}
	if out := outputsMap(got.Outputs); out["arn"] != functionArn || out["role_name"] != "app-foo-role" {
		t.Fatal(out)
	}
	noWrites(t, h)
}

func TestLambdaAdoptRefusesAnARNOfAnotherFunction(t *testing.T) {
	h := edgeHarness(t)
	_, err := lambdaDriver{h.c}.Adopt(context.Background(), fnEntry(fnSpec(), false), fakeContext{}, apply.AdoptHint{ARN: "arn:aws:lambda:eu-west-1:123456789012:function:other"})
	wantError(t, err, `is the function "other", but the config deploys "app-foo"`)
}

func TestS3AdoptIsNilWhenTheBucketIsMissing(t *testing.T) {
	h := edgeHarness(t)
	h.cloud.on["HeadBucket"] = func(any) (any, error) { return nil, apiErr("NotFound", "no") }
	got, err := s3Driver{h.c}.Adopt(context.Background(), bucketEntry("eu-west-1", nil), fakeContext{}, apply.AdoptHint{})
	if err != nil || got != nil {
		t.Fatal(got, err)
	}
}

func TestS3AdoptExportsThePolicyWithoutCDNStatements(t *testing.T) {
	h := edgeHarness(t)
	h.cloud.on["HeadBucket"] = func(any) (any, error) { return nil, nil }
	policy := `{"Version":"2012-10-17","Statement":[{"Sid":"cloudgear-cdn-abc-read","Effect":"Allow"},{"Sid":"mine","Effect":"Deny"}]}`
	h.cloud.on["GetBucketPolicy"] = func(any) (any, error) { return &s3.GetBucketPolicyOutput{Policy: &policy}, nil }
	got, err := s3Driver{h.c}.Adopt(context.Background(), bucketEntry("eu-west-1", nil), fakeContext{}, apply.AdoptHint{ExportPolicies: true})
	if err != nil || got == nil {
		t.Fatal(got, err)
	}
	if outputsMap(got.Outputs)["arn"] != "arn:aws:s3:::data" || len(got.Files) != 1 || got.Files[0].Path != "buckets/data/policy.json" {
		t.Fatalf("%+v", got)
	}
	if strings.Contains(got.Files[0].Content, "cloudgear-cdn-") || !strings.Contains(got.Files[0].Content, `"mine"`) {
		t.Fatal(got.Files[0].Content)
	}
	noWrites(t, h)
}

func TestS3AdoptSaysWhenTheBucketIsNotReadable(t *testing.T) {
	h := edgeHarness(t)
	h.cloud.on["HeadBucket"] = func(any) (any, error) { return nil, apiErr("Forbidden", "no") }
	_, err := s3Driver{h.c}.Adopt(context.Background(), bucketEntry("eu-west-1", nil), fakeContext{}, apply.AdoptHint{})
	wantError(t, err, "cannot read it")
	_, err = s3Driver{h.c}.Adopt(context.Background(), bucketEntry("eu-west-1", nil), fakeContext{}, apply.AdoptHint{ARN: "arn:aws:s3:::other"})
	wantError(t, err, `is the bucket "other"`)
}

func TestCertificateAdoptPicksTheIssuedOneThatExpiresLast(t *testing.T) {
	h := edgeHarness(t)
	soon, later := time.Now().Add(24*time.Hour), time.Now().Add(240*time.Hour)
	h.cloud.on["ListCertificates"] = func(any) (any, error) {
		return &acm.ListCertificatesOutput{CertificateSummaryList: []acmtypes.CertificateSummary{
			{CertificateArn: s("arn:soon"), DomainName: s("cdn.example.com"), Status: acmtypes.CertificateStatusIssued, NotAfter: &soon, KeyAlgorithm: "RSA-2048"},
			{CertificateArn: s("arn:later"), DomainName: s("cdn.example.com"), Status: acmtypes.CertificateStatusIssued, NotAfter: &later, KeyAlgorithm: "RSA-2048"},
			{CertificateArn: s("arn:other"), DomainName: s("other.example.com"), Status: acmtypes.CertificateStatusIssued, NotAfter: &later},
		}}, nil
	}
	got, err := certificateDriver{h.c}.Adopt(context.Background(), certEntry(false), fakeContext{}, apply.AdoptHint{})
	if err != nil || got == nil {
		t.Fatal(got, err)
	}
	if outputsMap(got.Outputs)["arn"] != "arn:later" || len(got.Notes) != 1 || !strings.Contains(got.Notes[0], "2 certificates exist") {
		t.Fatalf("%+v", got)
	}
	noWrites(t, h)
}

func TestCertificateAdoptIsNilWithoutAMatchAndRecordsADifferentKey(t *testing.T) {
	h := edgeHarness(t)
	h.cloud.on["ListCertificates"] = func(any) (any, error) { return &acm.ListCertificatesOutput{}, nil }
	got, err := certificateDriver{h.c}.Adopt(context.Background(), certEntry(false), fakeContext{}, apply.AdoptHint{})
	if err != nil || got != nil {
		t.Fatal(got, err)
	}
	h.cloud.on["ListCertificates"] = func(any) (any, error) {
		return &acm.ListCertificatesOutput{CertificateSummaryList: []acmtypes.CertificateSummary{
			{CertificateArn: s("arn:ec"), DomainName: s("cdn.example.com"), Status: acmtypes.CertificateStatusIssued, KeyAlgorithm: "EC_prime256v1"},
		}}, nil
	}
	got, err = certificateDriver{h.c}.Adopt(context.Background(), certEntry(false), fakeContext{}, apply.AdoptHint{})
	if err != nil || got == nil {
		t.Fatal(got, err)
	}
	if !strings.Contains(jsonx.MarshalCompact(got.Spec), `"key_algorithm":"EC_prime256v1"`) {
		t.Fatal(jsonx.MarshalCompact(got.Spec))
	}
}

func TestScheduleAdoptRecordsAnExistingRule(t *testing.T) {
	h := eventsHarness(t)
	h.cloud.on["DescribeRule"] = func(any) (any, error) { return &eventbridge.DescribeRuleOutput{Arn: s(ruleArn)}, nil }
	got, err := scheduleDriver{h.c}.Adopt(context.Background(), scheduleEntry(nil), fakeContext{}, apply.AdoptHint{})
	if err != nil || got == nil {
		t.Fatal(got, err)
	}
	if out := outputsMap(got.Outputs); out["rule_name"] != "app-foo-1a2b3c4d" || out["rule_arn"] != ruleArn {
		t.Fatal(out)
	}
	noWrites(t, h)
}

func TestScheduleAdoptIsNilWhenMissingAndRefusesAForeignARN(t *testing.T) {
	h := eventsHarness(t)
	h.cloud.on["DescribeRule"] = func(any) (any, error) { return nil, apiErr("ResourceNotFoundException", "no") }
	got, err := scheduleDriver{h.c}.Adopt(context.Background(), scheduleEntry(nil), fakeContext{}, apply.AdoptHint{})
	if err != nil || got != nil {
		t.Fatal(got, err)
	}
	_, err = scheduleDriver{h.c}.Adopt(context.Background(), scheduleEntry(nil), fakeContext{}, apply.AdoptHint{ARN: "arn:aws:events:eu-west-1:123456789012:rule/other"})
	wantError(t, err, `is the rule "other"`)
}
