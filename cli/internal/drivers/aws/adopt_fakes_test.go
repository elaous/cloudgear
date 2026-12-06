package aws

import (
	"context"

	"github.com/aws/aws-sdk-go-v2/service/acm"
	"github.com/aws/aws-sdk-go-v2/service/cloudfront"
	"github.com/aws/aws-sdk-go-v2/service/eventbridge"
	"github.com/aws/aws-sdk-go-v2/service/iam"
	"github.com/aws/aws-sdk-go-v2/service/lambda"
	"github.com/aws/aws-sdk-go-v2/service/s3"
)

func (f *fakeCloud) HeadBucket(_ context.Context, in *s3.HeadBucketInput, _ ...func(*s3.Options)) (*s3.HeadBucketOutput, error) {
	return typed[s3.HeadBucketOutput](f.do("HeadBucket", in))
}
func (f *fakeCloud) GetBucketPolicy(_ context.Context, in *s3.GetBucketPolicyInput, _ ...func(*s3.Options)) (*s3.GetBucketPolicyOutput, error) {
	return typed[s3.GetBucketPolicyOutput](f.do("GetBucketPolicy", in))
}
func (f *fakeCloud) GetFunction(_ context.Context, in *lambda.GetFunctionInput, _ ...func(*lambda.Options)) (*lambda.GetFunctionOutput, error) {
	return typed[lambda.GetFunctionOutput](f.do("GetFunction", in))
}
func (f *fakeCloud) GetFunctionUrlConfig(_ context.Context, in *lambda.GetFunctionUrlConfigInput, _ ...func(*lambda.Options)) (*lambda.GetFunctionUrlConfigOutput, error) {
	return typed[lambda.GetFunctionUrlConfigOutput](f.do("GetFunctionUrlConfig", in))
}
func (f *fakeCloud) ListRolePolicies(_ context.Context, in *iam.ListRolePoliciesInput, _ ...func(*iam.Options)) (*iam.ListRolePoliciesOutput, error) {
	return typed[iam.ListRolePoliciesOutput](f.do("ListRolePolicies", in))
}
func (f *fakeCloud) GetRolePolicy(_ context.Context, in *iam.GetRolePolicyInput, _ ...func(*iam.Options)) (*iam.GetRolePolicyOutput, error) {
	return typed[iam.GetRolePolicyOutput](f.do("GetRolePolicy", in))
}
func (f *fakeCloud) ListAttachedRolePolicies(_ context.Context, in *iam.ListAttachedRolePoliciesInput, _ ...func(*iam.Options)) (*iam.ListAttachedRolePoliciesOutput, error) {
	return typed[iam.ListAttachedRolePoliciesOutput](f.do("ListAttachedRolePolicies", in))
}

// fakeIAM answers the IAM GetPolicy, whose name the Lambda GetPolicy of fakeCloud shares.
type fakeIAM struct{ *fakeCloud }

func (f fakeIAM) GetPolicy(_ context.Context, in *iam.GetPolicyInput, _ ...func(*iam.Options)) (*iam.GetPolicyOutput, error) {
	return typed[iam.GetPolicyOutput](f.do("GetIamPolicy", in))
}

func (f *fakeCloud) GetPolicyVersion(_ context.Context, in *iam.GetPolicyVersionInput, _ ...func(*iam.Options)) (*iam.GetPolicyVersionOutput, error) {
	return typed[iam.GetPolicyVersionOutput](f.do("GetPolicyVersion", in))
}
func (f *fakeCloud) DescribeRule(_ context.Context, in *eventbridge.DescribeRuleInput, _ ...func(*eventbridge.Options)) (*eventbridge.DescribeRuleOutput, error) {
	return typed[eventbridge.DescribeRuleOutput](f.do("DescribeRule", in))
}

func (f fakeACM) ListCertificates(_ context.Context, in *acm.ListCertificatesInput, _ ...func(*acm.Options)) (*acm.ListCertificatesOutput, error) {
	return typed[acm.ListCertificatesOutput](f.do("ListCertificates", in))
}

func (f fakeCloudFront) ListDistributions(_ context.Context, in *cloudfront.ListDistributionsInput, _ ...func(*cloudfront.Options)) (*cloudfront.ListDistributionsOutput, error) {
	return typed[cloudfront.ListDistributionsOutput](f.do("ListDistributions", in))
}
