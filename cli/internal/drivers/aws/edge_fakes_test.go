package aws

import (
	"context"

	"github.com/aws/aws-sdk-go-v2/service/acm"
	"github.com/aws/aws-sdk-go-v2/service/cloudfront"
	"github.com/aws/aws-sdk-go-v2/service/ec2"
	"github.com/aws/aws-sdk-go-v2/service/ecr"
	"github.com/aws/aws-sdk-go-v2/service/elasticache"
	"github.com/aws/aws-sdk-go-v2/service/kinesis"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/aws/aws-sdk-go-v2/service/ssm"
)

// The wrappers below record the calls of one service on a shared fakeCloud; a method no test needs panics.

type fakeACM struct {
	ACMAPI
	*fakeCloud
}

func (f fakeACM) RequestCertificate(_ context.Context, in *acm.RequestCertificateInput, _ ...func(*acm.Options)) (*acm.RequestCertificateOutput, error) {
	return typed[acm.RequestCertificateOutput](f.do("RequestCertificate", in))
}

func (f fakeACM) DescribeCertificate(_ context.Context, in *acm.DescribeCertificateInput, _ ...func(*acm.Options)) (*acm.DescribeCertificateOutput, error) {
	return typed[acm.DescribeCertificateOutput](f.do("DescribeCertificate", in))
}

func (f fakeACM) DeleteCertificate(_ context.Context, in *acm.DeleteCertificateInput, _ ...func(*acm.Options)) (*acm.DeleteCertificateOutput, error) {
	return typed[acm.DeleteCertificateOutput](f.do("DeleteCertificate", in))
}

type fakeCloudFront struct {
	CloudFrontAPI
	*fakeCloud
}

func (f fakeCloudFront) CreateDistribution(_ context.Context, in *cloudfront.CreateDistributionInput, _ ...func(*cloudfront.Options)) (*cloudfront.CreateDistributionOutput, error) {
	return typed[cloudfront.CreateDistributionOutput](f.do("CreateDistribution", in))
}

func (f fakeCloudFront) CreateDistributionWithTags(_ context.Context, in *cloudfront.CreateDistributionWithTagsInput, _ ...func(*cloudfront.Options)) (*cloudfront.CreateDistributionWithTagsOutput, error) {
	return typed[cloudfront.CreateDistributionWithTagsOutput](f.do("CreateDistributionWithTags", in))
}

func (f fakeCloudFront) UpdateDistribution(_ context.Context, in *cloudfront.UpdateDistributionInput, _ ...func(*cloudfront.Options)) (*cloudfront.UpdateDistributionOutput, error) {
	return typed[cloudfront.UpdateDistributionOutput](f.do("UpdateDistribution", in))
}

func (f fakeCloudFront) GetDistribution(_ context.Context, in *cloudfront.GetDistributionInput, _ ...func(*cloudfront.Options)) (*cloudfront.GetDistributionOutput, error) {
	return typed[cloudfront.GetDistributionOutput](f.do("GetDistribution", in))
}

func (f fakeCloudFront) GetDistributionConfig(_ context.Context, in *cloudfront.GetDistributionConfigInput, _ ...func(*cloudfront.Options)) (*cloudfront.GetDistributionConfigOutput, error) {
	return typed[cloudfront.GetDistributionConfigOutput](f.do("GetDistributionConfig", in))
}

func (f fakeCloudFront) DeleteDistribution(_ context.Context, in *cloudfront.DeleteDistributionInput, _ ...func(*cloudfront.Options)) (*cloudfront.DeleteDistributionOutput, error) {
	return typed[cloudfront.DeleteDistributionOutput](f.do("DeleteDistribution", in))
}

func (f fakeCloudFront) CreateOriginAccessControl(_ context.Context, in *cloudfront.CreateOriginAccessControlInput, _ ...func(*cloudfront.Options)) (*cloudfront.CreateOriginAccessControlOutput, error) {
	return typed[cloudfront.CreateOriginAccessControlOutput](f.do("CreateOriginAccessControl", in))
}

func (f fakeCloudFront) GetOriginAccessControl(_ context.Context, in *cloudfront.GetOriginAccessControlInput, _ ...func(*cloudfront.Options)) (*cloudfront.GetOriginAccessControlOutput, error) {
	return typed[cloudfront.GetOriginAccessControlOutput](f.do("GetOriginAccessControl", in))
}

func (f fakeCloudFront) ListOriginAccessControls(_ context.Context, in *cloudfront.ListOriginAccessControlsInput, _ ...func(*cloudfront.Options)) (*cloudfront.ListOriginAccessControlsOutput, error) {
	return typed[cloudfront.ListOriginAccessControlsOutput](f.do("ListOriginAccessControls", in))
}

func (f fakeCloudFront) DeleteOriginAccessControl(_ context.Context, in *cloudfront.DeleteOriginAccessControlInput, _ ...func(*cloudfront.Options)) (*cloudfront.DeleteOriginAccessControlOutput, error) {
	return typed[cloudfront.DeleteOriginAccessControlOutput](f.do("DeleteOriginAccessControl", in))
}

func (f fakeCloudFront) CreateFunction(_ context.Context, in *cloudfront.CreateFunctionInput, _ ...func(*cloudfront.Options)) (*cloudfront.CreateFunctionOutput, error) {
	return typed[cloudfront.CreateFunctionOutput](f.do("CreateFunction", in))
}

func (f fakeCloudFront) UpdateFunction(_ context.Context, in *cloudfront.UpdateFunctionInput, _ ...func(*cloudfront.Options)) (*cloudfront.UpdateFunctionOutput, error) {
	return typed[cloudfront.UpdateFunctionOutput](f.do("UpdateFunction", in))
}

func (f fakeCloudFront) DescribeFunction(_ context.Context, in *cloudfront.DescribeFunctionInput, _ ...func(*cloudfront.Options)) (*cloudfront.DescribeFunctionOutput, error) {
	return typed[cloudfront.DescribeFunctionOutput](f.do("DescribeFunction", in))
}

func (f fakeCloudFront) PublishFunction(_ context.Context, in *cloudfront.PublishFunctionInput, _ ...func(*cloudfront.Options)) (*cloudfront.PublishFunctionOutput, error) {
	return typed[cloudfront.PublishFunctionOutput](f.do("PublishFunction", in))
}

func (f fakeCloudFront) DeleteFunction(_ context.Context, in *cloudfront.DeleteFunctionInput, _ ...func(*cloudfront.Options)) (*cloudfront.DeleteFunctionOutput, error) {
	return typed[cloudfront.DeleteFunctionOutput](f.do("DeleteFunction", in))
}

type fakeEC2 struct {
	EC2API
	*fakeCloud
}

func (f fakeEC2) DescribeVpcs(_ context.Context, in *ec2.DescribeVpcsInput, _ ...func(*ec2.Options)) (*ec2.DescribeVpcsOutput, error) {
	return typed[ec2.DescribeVpcsOutput](f.do("DescribeVpcs", in))
}

func (f fakeEC2) DescribeSubnets(_ context.Context, in *ec2.DescribeSubnetsInput, _ ...func(*ec2.Options)) (*ec2.DescribeSubnetsOutput, error) {
	return typed[ec2.DescribeSubnetsOutput](f.do("DescribeSubnets", in))
}

func (f fakeEC2) DescribeSecurityGroups(_ context.Context, in *ec2.DescribeSecurityGroupsInput, _ ...func(*ec2.Options)) (*ec2.DescribeSecurityGroupsOutput, error) {
	return typed[ec2.DescribeSecurityGroupsOutput](f.do("DescribeSecurityGroups", in))
}

func (f fakeEC2) DescribeInstances(_ context.Context, in *ec2.DescribeInstancesInput, _ ...func(*ec2.Options)) (*ec2.DescribeInstancesOutput, error) {
	return typed[ec2.DescribeInstancesOutput](f.do("DescribeInstances", in))
}

func (f fakeEC2) DescribeImages(_ context.Context, in *ec2.DescribeImagesInput, _ ...func(*ec2.Options)) (*ec2.DescribeImagesOutput, error) {
	return typed[ec2.DescribeImagesOutput](f.do("DescribeImages", in))
}

func (f fakeEC2) RunInstances(_ context.Context, in *ec2.RunInstancesInput, _ ...func(*ec2.Options)) (*ec2.RunInstancesOutput, error) {
	return typed[ec2.RunInstancesOutput](f.do("RunInstances", in))
}

func (f fakeEC2) TerminateInstances(_ context.Context, in *ec2.TerminateInstancesInput, _ ...func(*ec2.Options)) (*ec2.TerminateInstancesOutput, error) {
	return typed[ec2.TerminateInstancesOutput](f.do("TerminateInstances", in))
}

type fakeECR struct {
	ECRAPI
	*fakeCloud
}

func (f fakeECR) CreateRepository(_ context.Context, in *ecr.CreateRepositoryInput, _ ...func(*ecr.Options)) (*ecr.CreateRepositoryOutput, error) {
	return typed[ecr.CreateRepositoryOutput](f.do("CreateRepository", in))
}

func (f fakeECR) DeleteRepository(_ context.Context, in *ecr.DeleteRepositoryInput, _ ...func(*ecr.Options)) (*ecr.DeleteRepositoryOutput, error) {
	return typed[ecr.DeleteRepositoryOutput](f.do("DeleteRepository", in))
}

func (f fakeECR) DescribeRepositories(_ context.Context, in *ecr.DescribeRepositoriesInput, _ ...func(*ecr.Options)) (*ecr.DescribeRepositoriesOutput, error) {
	return typed[ecr.DescribeRepositoriesOutput](f.do("DescribeRepositories", in))
}

func (f fakeECR) GetLifecyclePolicy(_ context.Context, in *ecr.GetLifecyclePolicyInput, _ ...func(*ecr.Options)) (*ecr.GetLifecyclePolicyOutput, error) {
	return typed[ecr.GetLifecyclePolicyOutput](f.do("GetLifecyclePolicy", in))
}

func (f fakeECR) PutLifecyclePolicy(_ context.Context, in *ecr.PutLifecyclePolicyInput, _ ...func(*ecr.Options)) (*ecr.PutLifecyclePolicyOutput, error) {
	return typed[ecr.PutLifecyclePolicyOutput](f.do("PutLifecyclePolicy", in))
}

func (f fakeECR) DeleteLifecyclePolicy(_ context.Context, in *ecr.DeleteLifecyclePolicyInput, _ ...func(*ecr.Options)) (*ecr.DeleteLifecyclePolicyOutput, error) {
	return typed[ecr.DeleteLifecyclePolicyOutput](f.do("DeleteLifecyclePolicy", in))
}

func (f fakeECR) PutImageScanningConfiguration(_ context.Context, in *ecr.PutImageScanningConfigurationInput, _ ...func(*ecr.Options)) (*ecr.PutImageScanningConfigurationOutput, error) {
	return typed[ecr.PutImageScanningConfigurationOutput](f.do("PutImageScanningConfiguration", in))
}

func (f fakeECR) PutImageTagMutability(_ context.Context, in *ecr.PutImageTagMutabilityInput, _ ...func(*ecr.Options)) (*ecr.PutImageTagMutabilityOutput, error) {
	return typed[ecr.PutImageTagMutabilityOutput](f.do("PutImageTagMutability", in))
}

type fakeKinesis struct {
	KinesisAPI
	*fakeCloud
}

func (f fakeKinesis) CreateStream(_ context.Context, in *kinesis.CreateStreamInput, _ ...func(*kinesis.Options)) (*kinesis.CreateStreamOutput, error) {
	return typed[kinesis.CreateStreamOutput](f.do("CreateStream", in))
}

func (f fakeKinesis) DeleteStream(_ context.Context, in *kinesis.DeleteStreamInput, _ ...func(*kinesis.Options)) (*kinesis.DeleteStreamOutput, error) {
	return typed[kinesis.DeleteStreamOutput](f.do("DeleteStream", in))
}

func (f fakeKinesis) DescribeStreamSummary(_ context.Context, in *kinesis.DescribeStreamSummaryInput, _ ...func(*kinesis.Options)) (*kinesis.DescribeStreamSummaryOutput, error) {
	return typed[kinesis.DescribeStreamSummaryOutput](f.do("DescribeStreamSummary", in))
}

func (f fakeKinesis) UpdateStreamMode(_ context.Context, in *kinesis.UpdateStreamModeInput, _ ...func(*kinesis.Options)) (*kinesis.UpdateStreamModeOutput, error) {
	return typed[kinesis.UpdateStreamModeOutput](f.do("UpdateStreamMode", in))
}

func (f fakeKinesis) UpdateShardCount(_ context.Context, in *kinesis.UpdateShardCountInput, _ ...func(*kinesis.Options)) (*kinesis.UpdateShardCountOutput, error) {
	return typed[kinesis.UpdateShardCountOutput](f.do("UpdateShardCount", in))
}

func (f fakeKinesis) IncreaseStreamRetentionPeriod(_ context.Context, in *kinesis.IncreaseStreamRetentionPeriodInput, _ ...func(*kinesis.Options)) (*kinesis.IncreaseStreamRetentionPeriodOutput, error) {
	return typed[kinesis.IncreaseStreamRetentionPeriodOutput](f.do("IncreaseStreamRetentionPeriod", in))
}

func (f fakeKinesis) DecreaseStreamRetentionPeriod(_ context.Context, in *kinesis.DecreaseStreamRetentionPeriodInput, _ ...func(*kinesis.Options)) (*kinesis.DecreaseStreamRetentionPeriodOutput, error) {
	return typed[kinesis.DecreaseStreamRetentionPeriodOutput](f.do("DecreaseStreamRetentionPeriod", in))
}

type fakeElastiCache struct {
	ElastiCacheAPI
	*fakeCloud
}

func (f fakeElastiCache) DescribeReplicationGroups(_ context.Context, in *elasticache.DescribeReplicationGroupsInput, _ ...func(*elasticache.Options)) (*elasticache.DescribeReplicationGroupsOutput, error) {
	return typed[elasticache.DescribeReplicationGroupsOutput](f.do("DescribeReplicationGroups", in))
}

func (f fakeElastiCache) DescribeCacheClusters(_ context.Context, in *elasticache.DescribeCacheClustersInput, _ ...func(*elasticache.Options)) (*elasticache.DescribeCacheClustersOutput, error) {
	return typed[elasticache.DescribeCacheClustersOutput](f.do("DescribeCacheClusters", in))
}

func (f fakeElastiCache) CreateCacheSubnetGroup(_ context.Context, in *elasticache.CreateCacheSubnetGroupInput, _ ...func(*elasticache.Options)) (*elasticache.CreateCacheSubnetGroupOutput, error) {
	return typed[elasticache.CreateCacheSubnetGroupOutput](f.do("CreateCacheSubnetGroup", in))
}

func (f fakeElastiCache) CreateCacheCluster(_ context.Context, in *elasticache.CreateCacheClusterInput, _ ...func(*elasticache.Options)) (*elasticache.CreateCacheClusterOutput, error) {
	return typed[elasticache.CreateCacheClusterOutput](f.do("CreateCacheCluster", in))
}

func (f fakeElastiCache) CreateReplicationGroup(_ context.Context, in *elasticache.CreateReplicationGroupInput, _ ...func(*elasticache.Options)) (*elasticache.CreateReplicationGroupOutput, error) {
	return typed[elasticache.CreateReplicationGroupOutput](f.do("CreateReplicationGroup", in))
}

func (f fakeElastiCache) DeleteCacheCluster(_ context.Context, in *elasticache.DeleteCacheClusterInput, _ ...func(*elasticache.Options)) (*elasticache.DeleteCacheClusterOutput, error) {
	return typed[elasticache.DeleteCacheClusterOutput](f.do("DeleteCacheCluster", in))
}

func (f fakeElastiCache) DeleteReplicationGroup(_ context.Context, in *elasticache.DeleteReplicationGroupInput, _ ...func(*elasticache.Options)) (*elasticache.DeleteReplicationGroupOutput, error) {
	return typed[elasticache.DeleteReplicationGroupOutput](f.do("DeleteReplicationGroup", in))
}

func (f fakeElastiCache) DeleteCacheSubnetGroup(_ context.Context, in *elasticache.DeleteCacheSubnetGroupInput, _ ...func(*elasticache.Options)) (*elasticache.DeleteCacheSubnetGroupOutput, error) {
	return typed[elasticache.DeleteCacheSubnetGroupOutput](f.do("DeleteCacheSubnetGroup", in))
}

type fakeSSM struct {
	SSMAPI
	*fakeCloud
}

func (f fakeSSM) GetParameter(_ context.Context, in *ssm.GetParameterInput, _ ...func(*ssm.Options)) (*ssm.GetParameterOutput, error) {
	return typed[ssm.GetParameterOutput](f.do("GetParameter", in))
}

type fakeBucketPolicy struct {
	BucketPolicyAPI
	*fakeCloud
}

func (f fakeBucketPolicy) GetBucketPolicy(_ context.Context, in *s3.GetBucketPolicyInput, _ ...func(*s3.Options)) (*s3.GetBucketPolicyOutput, error) {
	return typed[s3.GetBucketPolicyOutput](f.do("GetBucketPolicy", in))
}

func (f fakeBucketPolicy) PutBucketPolicy(_ context.Context, in *s3.PutBucketPolicyInput, _ ...func(*s3.Options)) (*s3.PutBucketPolicyOutput, error) {
	return typed[s3.PutBucketPolicyOutput](f.do("PutBucketPolicy", in))
}

func (f fakeBucketPolicy) DeleteBucketPolicy(_ context.Context, in *s3.DeleteBucketPolicyInput, _ ...func(*s3.Options)) (*s3.DeleteBucketPolicyOutput, error) {
	return typed[s3.DeleteBucketPolicyOutput](f.do("DeleteBucketPolicy", in))
}
