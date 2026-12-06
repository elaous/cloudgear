package aws

import (
	"context"

	"github.com/aws/aws-sdk-go-v2/service/dynamodb"
	"github.com/aws/aws-sdk-go-v2/service/rds"
	"github.com/aws/aws-sdk-go-v2/service/route53"
	"github.com/aws/aws-sdk-go-v2/service/sesv2"
)

type fakeDynamoDB struct {
	DynamoDBAPI
	*fakeCloud
}

func (f fakeDynamoDB) CreateTable(_ context.Context, in *dynamodb.CreateTableInput, _ ...func(*dynamodb.Options)) (*dynamodb.CreateTableOutput, error) {
	return typed[dynamodb.CreateTableOutput](f.do("CreateTable", in))
}
func (f fakeDynamoDB) DescribeTable(_ context.Context, in *dynamodb.DescribeTableInput, _ ...func(*dynamodb.Options)) (*dynamodb.DescribeTableOutput, error) {
	return typed[dynamodb.DescribeTableOutput](f.do("DescribeTable", in))
}
func (f fakeDynamoDB) UpdateTable(_ context.Context, in *dynamodb.UpdateTableInput, _ ...func(*dynamodb.Options)) (*dynamodb.UpdateTableOutput, error) {
	return typed[dynamodb.UpdateTableOutput](f.do("UpdateTable", in))
}
func (f fakeDynamoDB) DeleteTable(_ context.Context, in *dynamodb.DeleteTableInput, _ ...func(*dynamodb.Options)) (*dynamodb.DeleteTableOutput, error) {
	return typed[dynamodb.DeleteTableOutput](f.do("DeleteTable", in))
}
func (f fakeDynamoDB) DescribeTimeToLive(_ context.Context, in *dynamodb.DescribeTimeToLiveInput, _ ...func(*dynamodb.Options)) (*dynamodb.DescribeTimeToLiveOutput, error) {
	return typed[dynamodb.DescribeTimeToLiveOutput](f.do("DescribeTimeToLive", in))
}
func (f fakeDynamoDB) UpdateTimeToLive(_ context.Context, in *dynamodb.UpdateTimeToLiveInput, _ ...func(*dynamodb.Options)) (*dynamodb.UpdateTimeToLiveOutput, error) {
	return typed[dynamodb.UpdateTimeToLiveOutput](f.do("UpdateTimeToLive", in))
}

type fakeSES struct {
	SESv2API
	*fakeCloud
}

func (f fakeSES) CreateEmailIdentity(_ context.Context, in *sesv2.CreateEmailIdentityInput, _ ...func(*sesv2.Options)) (*sesv2.CreateEmailIdentityOutput, error) {
	return typed[sesv2.CreateEmailIdentityOutput](f.do("CreateEmailIdentity", in))
}
func (f fakeSES) GetEmailIdentity(_ context.Context, in *sesv2.GetEmailIdentityInput, _ ...func(*sesv2.Options)) (*sesv2.GetEmailIdentityOutput, error) {
	return typed[sesv2.GetEmailIdentityOutput](f.do("GetEmailIdentity", in))
}
func (f fakeSES) DeleteEmailIdentity(_ context.Context, in *sesv2.DeleteEmailIdentityInput, _ ...func(*sesv2.Options)) (*sesv2.DeleteEmailIdentityOutput, error) {
	return typed[sesv2.DeleteEmailIdentityOutput](f.do("DeleteEmailIdentity", in))
}
func (f fakeSES) PutEmailIdentityMailFromAttributes(_ context.Context, in *sesv2.PutEmailIdentityMailFromAttributesInput, _ ...func(*sesv2.Options)) (*sesv2.PutEmailIdentityMailFromAttributesOutput, error) {
	return typed[sesv2.PutEmailIdentityMailFromAttributesOutput](f.do("PutEmailIdentityMailFromAttributes", in))
}

type fakeRDS struct {
	RDSAPI
	*fakeCloud
}

func (f fakeRDS) CreateDBInstance(_ context.Context, in *rds.CreateDBInstanceInput, _ ...func(*rds.Options)) (*rds.CreateDBInstanceOutput, error) {
	return typed[rds.CreateDBInstanceOutput](f.do("CreateDBInstance", in))
}
func (f fakeRDS) DescribeDBInstances(_ context.Context, in *rds.DescribeDBInstancesInput, _ ...func(*rds.Options)) (*rds.DescribeDBInstancesOutput, error) {
	return typed[rds.DescribeDBInstancesOutput](f.do("DescribeDBInstances", in))
}
func (f fakeRDS) ModifyDBInstance(_ context.Context, in *rds.ModifyDBInstanceInput, _ ...func(*rds.Options)) (*rds.ModifyDBInstanceOutput, error) {
	return typed[rds.ModifyDBInstanceOutput](f.do("ModifyDBInstance", in))
}
func (f fakeRDS) DeleteDBInstance(_ context.Context, in *rds.DeleteDBInstanceInput, _ ...func(*rds.Options)) (*rds.DeleteDBInstanceOutput, error) {
	return typed[rds.DeleteDBInstanceOutput](f.do("DeleteDBInstance", in))
}
func (f fakeRDS) CreateDBSubnetGroup(_ context.Context, in *rds.CreateDBSubnetGroupInput, _ ...func(*rds.Options)) (*rds.CreateDBSubnetGroupOutput, error) {
	return typed[rds.CreateDBSubnetGroupOutput](f.do("CreateDBSubnetGroup", in))
}
func (f fakeRDS) DeleteDBSubnetGroup(_ context.Context, in *rds.DeleteDBSubnetGroupInput, _ ...func(*rds.Options)) (*rds.DeleteDBSubnetGroupOutput, error) {
	return typed[rds.DeleteDBSubnetGroupOutput](f.do("DeleteDBSubnetGroup", in))
}

type fakeRoute53 struct {
	Route53API
	*fakeCloud
}

func (f fakeRoute53) CreateHostedZone(_ context.Context, in *route53.CreateHostedZoneInput, _ ...func(*route53.Options)) (*route53.CreateHostedZoneOutput, error) {
	return typed[route53.CreateHostedZoneOutput](f.do("CreateHostedZone", in))
}
func (f fakeRoute53) GetHostedZone(_ context.Context, in *route53.GetHostedZoneInput, _ ...func(*route53.Options)) (*route53.GetHostedZoneOutput, error) {
	return typed[route53.GetHostedZoneOutput](f.do("GetHostedZone", in))
}
func (f fakeRoute53) ListHostedZonesByName(_ context.Context, in *route53.ListHostedZonesByNameInput, _ ...func(*route53.Options)) (*route53.ListHostedZonesByNameOutput, error) {
	return typed[route53.ListHostedZonesByNameOutput](f.do("ListHostedZonesByName", in))
}
func (f fakeRoute53) ListResourceRecordSets(_ context.Context, in *route53.ListResourceRecordSetsInput, _ ...func(*route53.Options)) (*route53.ListResourceRecordSetsOutput, error) {
	return typed[route53.ListResourceRecordSetsOutput](f.do("ListResourceRecordSets", in))
}
func (f fakeRoute53) DeleteHostedZone(_ context.Context, in *route53.DeleteHostedZoneInput, _ ...func(*route53.Options)) (*route53.DeleteHostedZoneOutput, error) {
	return typed[route53.DeleteHostedZoneOutput](f.do("DeleteHostedZone", in))
}
func (f fakeRoute53) ChangeTagsForResource(_ context.Context, in *route53.ChangeTagsForResourceInput, _ ...func(*route53.Options)) (*route53.ChangeTagsForResourceOutput, error) {
	return typed[route53.ChangeTagsForResourceOutput](f.do("ChangeTagsForResource", in))
}
