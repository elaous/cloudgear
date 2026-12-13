package dns

import (
	"context"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/route53"
	"github.com/aws/aws-sdk-go-v2/service/route53/types"
)

type fakeRoute53 struct {
	sets      []types.ResourceRecordSet
	changes   []types.Change
	pageSize  int
	startName []string
}

func (f *fakeRoute53) ListHostedZonesByName(context.Context, *route53.ListHostedZonesByNameInput, ...func(*route53.Options)) (*route53.ListHostedZonesByNameOutput, error) {
	return &route53.ListHostedZonesByNameOutput{HostedZones: []types.HostedZone{
		{Name: aws.String("example.com."), Id: aws.String("/hostedzone/PRIVATE"), Config: &types.HostedZoneConfig{PrivateZone: true}},
		{Name: aws.String("example.com."), Id: aws.String("/hostedzone/Z1")},
	}}, nil
}

func (f *fakeRoute53) ListResourceRecordSets(_ context.Context, in *route53.ListResourceRecordSetsInput, _ ...func(*route53.Options)) (*route53.ListResourceRecordSetsOutput, error) {
	f.startName = append(f.startName, aws.ToString(in.StartRecordName))
	if f.pageSize == 0 {
		return &route53.ListResourceRecordSetsOutput{ResourceRecordSets: f.sets}, nil
	}
	start := 0
	for i, set := range f.sets {
		if aws.ToString(set.Name) == aws.ToString(in.StartRecordName) && set.Type == in.StartRecordType {
			start = i
			break
		}
	}
	end := min(start+f.pageSize, len(f.sets))
	out := &route53.ListResourceRecordSetsOutput{ResourceRecordSets: f.sets[start:end]}
	if end < len(f.sets) {
		out.IsTruncated = true
		out.NextRecordName = f.sets[end].Name
		out.NextRecordType = f.sets[end].Type
	}
	return out, nil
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

func TestRoute53FindsWildcardStoredAsOctalEscape(t *testing.T) {
	fake := &fakeRoute53{pageSize: 1, sets: []types.ResourceRecordSet{
		{Name: aws.String(`\052.example.com.`), Type: types.RRTypeA, TTL: aws.Int64(30), ResourceRecords: []types.ResourceRecord{{Value: aws.String("1.1.1.1")}}},
		{Name: aws.String(`\052.example.com.`), Type: types.RRTypeTxt, TTL: aws.Int64(60), ResourceRecords: []types.ResourceRecord{{Value: aws.String(`"x"`)}}},
		{Name: aws.String("www.example.com."), Type: types.RRTypeTxt},
	}}
	d := &route53Driver{zone: "example.com", client: fake}
	ctx := context.Background()
	got, err := d.Get(ctx, "*.example.com", TXT)
	if err != nil || got == nil || got.TTL != 60 || got.Values[0] != `"x"` {
		t.Fatalf("%+v %v", got, err)
	}
	if fake.startName[0] != `\052.example.com.` {
		t.Fatalf("start name must use the escaped form, got %q", fake.startName[0])
	}
	if err := d.Remove(ctx, "*.example.com", TXT); err != nil {
		t.Fatal(err)
	}
	if len(fake.changes) != 1 || aws.ToString(fake.changes[0].ResourceRecordSet.Name) != `\052.example.com.` {
		t.Fatalf("%+v", fake.changes)
	}
	if missing, err := d.Get(ctx, "*.example.com", CNAME); err != nil || missing != nil {
		t.Fatalf("%+v %v", missing, err)
	}
}
