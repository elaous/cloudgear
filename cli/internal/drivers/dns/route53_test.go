package dns

import (
	"context"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/route53"
	"github.com/aws/aws-sdk-go-v2/service/route53/types"
)

type fakeRoute53 struct {
	sets    []types.ResourceRecordSet
	changes []types.Change
}

func (f *fakeRoute53) ListHostedZonesByName(context.Context, *route53.ListHostedZonesByNameInput, ...func(*route53.Options)) (*route53.ListHostedZonesByNameOutput, error) {
	return &route53.ListHostedZonesByNameOutput{HostedZones: []types.HostedZone{
		{Name: aws.String("example.com."), Id: aws.String("/hostedzone/PRIVATE"), Config: &types.HostedZoneConfig{PrivateZone: true}},
		{Name: aws.String("example.com."), Id: aws.String("/hostedzone/Z1")},
	}}, nil
}

func (f *fakeRoute53) ListResourceRecordSets(context.Context, *route53.ListResourceRecordSetsInput, ...func(*route53.Options)) (*route53.ListResourceRecordSetsOutput, error) {
	return &route53.ListResourceRecordSetsOutput{ResourceRecordSets: f.sets}, nil
}

func (f *fakeRoute53) ChangeResourceRecordSets(_ context.Context, in *route53.ChangeResourceRecordSetsInput, _ ...func(*route53.Options)) (*route53.ChangeResourceRecordSetsOutput, error) {
	f.changes = append(f.changes, in.ChangeBatch.Changes...)
	return &route53.ChangeResourceRecordSetsOutput{}, nil
}

func TestRoute53UpsertGetAndRemove(t *testing.T) {
	fake := &fakeRoute53{}
	d := &route53Driver{zone: "example.com", client: fake}
	ctx := context.Background()
	if err := d.Upsert(ctx, Record{Name: "_a.example.com", Type: TXT, Values: []string{"v=1"}}); err != nil {
		t.Fatal(err)
	}
	change := fake.changes[0]
	set := change.ResourceRecordSet
	if change.Action != types.ChangeActionUpsert || aws.ToString(set.Name) != "_a.example.com." || aws.ToInt64(set.TTL) != DefaultTTL || aws.ToString(set.ResourceRecords[0].Value) != `"v=1"` {
		t.Fatalf("%+v", change)
	}
	if d.zoneID != "Z1" {
		t.Fatalf("the public zone must be chosen, got %q", d.zoneID)
	}
	fake.sets = []types.ResourceRecordSet{{Name: aws.String("www.example.com."), Type: types.RRTypeCname, TTL: aws.Int64(60), ResourceRecords: []types.ResourceRecord{{Value: aws.String("t.goog.")}}}}
	got, err := d.Get(ctx, "www.example.com", CNAME)
	if err != nil || got == nil || got.Values[0] != "t.goog." || got.TTL != 60 {
		t.Fatalf("%+v %v", got, err)
	}
	if missing, _ := d.Get(ctx, "www.example.com", A); missing != nil {
		t.Fatal("a record of another type is not this record")
	}
	if err := d.Remove(ctx, "www.example.com", CNAME); err != nil || fake.changes[1].Action != types.ChangeActionDelete {
		t.Fatalf("%v %+v", err, fake.changes)
	}
}
