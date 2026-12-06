package aws

import (
	"context"
	"strings"
	"testing"

	"github.com/aws/aws-sdk-go-v2/service/ec2"
	ec2types "github.com/aws/aws-sdk-go-v2/service/ec2/types"
	"github.com/aws/aws-sdk-go-v2/service/elasticache"
	ectypes "github.com/aws/aws-sdk-go-v2/service/elasticache/types"
	kitypes "github.com/aws/aws-sdk-go-v2/service/kinesis/types"

	"github.com/elaous/cloudgear/cli/internal/apply"
	"github.com/elaous/cloudgear/cli/internal/jsonx"
)

func TestKinesisAdoptRecordsAMatchingStreamWithItsSpec(t *testing.T) {
	h := edgeHarness(t)
	h.cloud.on["DescribeStreamSummary"] = func(any) (any, error) {
		return summary(kitypes.StreamStatusActive, 1, 24, kitypes.StreamModeProvisioned), nil
	}
	got, err := kinesisDriver{h.c}.Adopt(context.Background(), streamEntry(), fakeContext{}, apply.AdoptHint{})
	if err != nil || got == nil {
		t.Fatal(got, err)
	}
	if outputsMap(got.Outputs)["arn"] != "arn:stream" || len(got.Notes) != 0 || jsonx.MarshalCompact(got.Spec) != `{"physical_name":"events"}` {
		t.Fatalf("%+v", got)
	}
	noWrites(t, h)
}

func TestKinesisAdoptIsNilWhenMissingAndNotesADifference(t *testing.T) {
	h := edgeHarness(t)
	h.cloud.on["DescribeStreamSummary"] = func(any) (any, error) { return nil, apiErr("ResourceNotFoundException", "no") }
	got, err := kinesisDriver{h.c}.Adopt(context.Background(), streamEntry(), fakeContext{}, apply.AdoptHint{})
	if err != nil || got != nil {
		t.Fatal(got, err)
	}
	h.cloud.on["DescribeStreamSummary"] = func(any) (any, error) {
		return summary(kitypes.StreamStatusActive, 2, 24, kitypes.StreamModeProvisioned), nil
	}
	got, err = kinesisDriver{h.c}.Adopt(context.Background(), streamEntry("shards", "4"), fakeContext{}, apply.AdoptHint{})
	if err != nil || got == nil || len(got.Notes) != 1 || !strings.Contains(got.Notes[0], "apply will change it") {
		t.Fatal(got, err)
	}
	if strings.Contains(jsonx.MarshalCompact(got.Spec), "shards") {
		t.Fatal("a differing stream keeps its spec")
	}
}

func instanceListing(instance ec2types.Instance) func(any) (any, error) {
	return func(any) (any, error) {
		return &ec2.DescribeInstancesOutput{Reservations: []ec2types.Reservation{{Instances: []ec2types.Instance{instance}}}}, nil
	}
}

func TestInstanceAdoptRecordsAMatchingInstance(t *testing.T) {
	h := instanceHarness(t)
	h.cloud.on["DescribeInstances"] = instanceListing(runningInstance())
	got, err := instanceDriver{h.c}.Adopt(context.Background(), instanceEntry(), fakeContext{}, apply.AdoptHint{})
	if err != nil || got == nil {
		t.Fatal(got, err)
	}
	if out := outputsMap(got.Outputs); out["instance_id"] != "i-1" || out["private_ip"] != "10.0.0.5" || len(got.Notes) != 0 {
		t.Fatalf("%+v", got)
	}
	noWrites(t, h)
}

func TestInstanceAdoptIsNilWhenMissingAndNotesADifferentType(t *testing.T) {
	h := instanceHarness(t)
	h.cloud.on["DescribeInstances"] = func(any) (any, error) { return &ec2.DescribeInstancesOutput{}, nil }
	got, err := instanceDriver{h.c}.Adopt(context.Background(), instanceEntry(), fakeContext{}, apply.AdoptHint{})
	if err != nil || got != nil {
		t.Fatal(got, err)
	}
	big := runningInstance()
	big.InstanceType = "m5.large"
	h.cloud.on["DescribeInstances"] = instanceListing(big)
	got, err = instanceDriver{h.c}.Adopt(context.Background(), instanceEntry(), fakeContext{}, apply.AdoptHint{})
	if err != nil || got == nil || len(got.Notes) != 1 || !strings.Contains(got.Notes[0], "type is m5.large") {
		t.Fatal(got, err)
	}
}

func cacheGroup(status, nodeType string) func(any) (any, error) {
	return func(any) (any, error) {
		return &elasticache.DescribeReplicationGroupsOutput{ReplicationGroups: []ectypes.ReplicationGroup{{
			Status: s(status), CacheNodeType: s(nodeType),
			NodeGroups: []ectypes.NodeGroup{{PrimaryEndpoint: &ectypes.Endpoint{Address: s("c.cache.amazonaws.com"), Port: ptr(int32(6379))}}},
		}}}, nil
	}
}

func TestElastiCacheAdoptRecordsAnAvailableMatchingCache(t *testing.T) {
	h := networkHarness(t)
	h.cloud.on["DescribeReplicationGroups"] = cacheGroup("available", "cache.t4g.micro")
	got, err := elastiCacheDriver{h.c}.Adopt(context.Background(), cacheEntry(), fakeContext{}, apply.AdoptHint{})
	if err != nil || got == nil {
		t.Fatal(got, err)
	}
	if outputsMap(got.Outputs)["endpoint"] != "c.cache.amazonaws.com:6379" || len(got.Notes) != 0 {
		t.Fatalf("%+v", got)
	}
	noWrites(t, h)
}

func TestElastiCacheAdoptIsNilWhenMissingAndNotesAWrongNodeType(t *testing.T) {
	h := networkHarness(t)
	h.cloud.on["DescribeReplicationGroups"] = func(any) (any, error) { return nil, apiErr("ReplicationGroupNotFoundFault", "no") }
	h.cloud.on["DescribeCacheClusters"] = func(any) (any, error) { return nil, apiErr("CacheClusterNotFoundFault", "no") }
	got, err := elastiCacheDriver{h.c}.Adopt(context.Background(), cacheEntry(), fakeContext{}, apply.AdoptHint{})
	if err != nil || got != nil {
		t.Fatal(got, err)
	}
	h.cloud.on["DescribeReplicationGroups"] = cacheGroup("available", "cache.m5.large")
	got, err = elastiCacheDriver{h.c}.Adopt(context.Background(), cacheEntry(), fakeContext{}, apply.AdoptHint{})
	if err != nil || got == nil || len(got.Notes) != 1 || !strings.Contains(got.Notes[0], "node type is cache.m5.large") {
		t.Fatal(got, err)
	}
}
