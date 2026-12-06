package aws

import (
	"context"
	"strings"
	"testing"

	"github.com/aws/aws-sdk-go-v2/service/dynamodb"
	ddbtypes "github.com/aws/aws-sdk-go-v2/service/dynamodb/types"
	"github.com/aws/aws-sdk-go-v2/service/route53"
	r53types "github.com/aws/aws-sdk-go-v2/service/route53/types"
	sestypes "github.com/aws/aws-sdk-go-v2/service/sesv2/types"
	"github.com/elaous/cloudgear/cli/internal/apply"
	"github.com/elaous/cloudgear/cli/internal/jsonx"
)

func noTTL(any) (any, error) { return &dynamodb.DescribeTimeToLiveOutput{}, nil }

func TestDynamoDBAdoptRecordsAMatchingTable(t *testing.T) {
	h := dataHarness(t)
	h.cloud.on["DescribeTable"] = func(any) (any, error) { return tableDescription(ddbtypes.TableStatusActive, true, true), nil }
	h.cloud.on["DescribeTimeToLive"] = noTTL
	got, err := dynamoDBDriver{h.c}.Adopt(context.Background(), ordersEntry(), fakeContext{}, apply.AdoptHint{})
	if err != nil || got == nil {
		t.Fatal(got, err)
	}
	if out := outputsMap(got.Outputs); out["arn"] != "arn:table" || out["name"] != "shop-orders" || len(got.Notes) != 0 {
		t.Fatalf("%+v", got)
	}
	if jsonx.MarshalCompact(got.Spec) != jsonx.MarshalCompact(ordersEntry().Spec) {
		t.Fatal("a matching table keeps its spec")
	}
	noWrites(t, h)
}

func TestDynamoDBAdoptIsNilWhenMissingOrDeleting(t *testing.T) {
	h := dataHarness(t)
	h.cloud.on["DescribeTable"] = func(any) (any, error) { return nil, apiErr("ResourceNotFoundException", "no") }
	if got, err := (dynamoDBDriver{h.c}).Adopt(context.Background(), ordersEntry(), fakeContext{}, apply.AdoptHint{}); err != nil || got != nil {
		t.Fatal(got, err)
	}
	h.cloud.on["DescribeTable"] = func(any) (any, error) { return tableDescription(ddbtypes.TableStatusDeleting, true, true), nil }
	if got, err := (dynamoDBDriver{h.c}).Adopt(context.Background(), ordersEntry(), fakeContext{}, apply.AdoptHint{}); err != nil || got != nil {
		t.Fatal(got, err)
	}
}

func TestDynamoDBAdoptNotesWhatApplyWillChange(t *testing.T) {
	h := dataHarness(t)
	h.cloud.on["DescribeTable"] = func(any) (any, error) { return tableDescription(ddbtypes.TableStatusActive, false, false), nil }
	h.cloud.on["DescribeTimeToLive"] = noTTL
	got, err := dynamoDBDriver{h.c}.Adopt(context.Background(), ordersEntry("ttl_attribute", "expires"), fakeContext{}, apply.AdoptHint{})
	if err != nil || got == nil || len(got.Notes) != 1 {
		t.Fatal(got, err)
	}
	for _, part := range []string{"billing is not on-demand", "deletion protection is off (config: on)", "TTL is off (config: on expires)", "apply will change it"} {
		if !strings.Contains(got.Notes[0], part) {
			t.Fatalf("%q lacks %q", got.Notes[0], part)
		}
	}
	if jsonx.MarshalCompact(got.Spec) != `{"physical_name":"shop-orders"}` {
		t.Fatal(jsonx.MarshalCompact(got.Spec))
	}
	noWrites(t, h)
}

func TestDynamoDBAdoptNotesKeysThatCannotChange(t *testing.T) {
	h := dataHarness(t)
	h.cloud.on["DescribeTable"] = func(any) (any, error) { return tableDescription(ddbtypes.TableStatusActive, true, true), nil }
	h.cloud.on["DescribeTimeToLive"] = noTTL
	entry := resourceEntry("@aws.DynamoDB", "table.orders", "shop-orders", "partition_key", "pk")
	got, err := dynamoDBDriver{h.c}.Adopt(context.Background(), entry, fakeContext{}, apply.AdoptHint{})
	if err != nil || got == nil || !strings.Contains(got.Notes[0], "cannot change keys in place") {
		t.Fatal(got, err)
	}
}

func TestRDSAdoptRecordsAMatchingInstance(t *testing.T) {
	h := dataHarness(t)
	h.cloud.on["DescribeDBInstances"] = func(any) (any, error) { return dbInstance("available", "db.t4g.micro", "16.4", true), nil }
	got, err := rdsDriver{h.c}.Adopt(context.Background(), mainDB(), fakeContext{}, apply.AdoptHint{})
	if err != nil || got == nil {
		t.Fatal(got, err)
	}
	out := outputsMap(got.Outputs)
	if out["arn"] != "arn:db" || out["host"] != "shop-main.example.rds" || out["master_secret_arn"] != "arn:secret" || out["vpc_id"] != "vpc-1" || len(got.Notes) != 0 {
		t.Fatalf("%+v", got)
	}
	noWrites(t, h)
}

func TestRDSAdoptIsNilWhenMissing(t *testing.T) {
	h := dataHarness(t)
	h.cloud.on["DescribeDBInstances"] = func(any) (any, error) { return nil, apiErr("DBInstanceNotFound", "no") }
	if got, err := (rdsDriver{h.c}).Adopt(context.Background(), mainDB(), fakeContext{}, apply.AdoptHint{}); err != nil || got != nil {
		t.Fatal(got, err)
	}
}

func TestRDSAdoptNotesNetworkClassAndProtection(t *testing.T) {
	h := dataHarness(t)
	h.cloud.on["DescribeDBInstances"] = func(any) (any, error) {
		out := dbInstance("available", "db.t4g.large", "16.4", false)
		out.DBInstances[0].DBSubnetGroup.VpcId = s("vpc-old")
		return out, nil
	}
	got, err := rdsDriver{h.c}.Adopt(context.Background(), mainDB(), fakeContext{}, apply.AdoptHint{})
	if err != nil || got == nil || len(got.Notes) != 1 {
		t.Fatal(got, err)
	}
	for _, part := range []string{"it runs in vpc-old (config: vpc-1)", "its class is db.t4g.large (config: db.t4g.micro)", "deletion protection is off (config: on)"} {
		if !strings.Contains(got.Notes[0], part) {
			t.Fatalf("%q lacks %q", got.Notes[0], part)
		}
	}
	if outputsMap(got.Outputs)["vpc_id"] != "vpc-old" {
		t.Fatal("outputs report the live network")
	}
	noWrites(t, h)
}

func TestRoute53ZoneAdoptRecordsThePublicZone(t *testing.T) {
	h := dataHarness(t)
	h.cloud.on["ListHostedZonesByName"] = func(any) (any, error) {
		return &route53.ListHostedZonesByNameOutput{HostedZones: []r53types.HostedZone{
			{Id: s("/hostedzone/ZPRIVATE"), Name: s("example.com."), Config: &r53types.HostedZoneConfig{PrivateZone: true}},
			{Id: s("/hostedzone/ZPUBLIC"), Name: s("example.com.")},
		}}, nil
	}
	h.cloud.on["GetHostedZone"] = func(any) (any, error) {
		return &route53.GetHostedZoneOutput{DelegationSet: &r53types.DelegationSet{NameServers: []string{"ns-1.example.", "ns-2.example."}}}, nil
	}
	got, err := route53ZoneDriver{h.c}.Adopt(context.Background(), zoneEntry(), fakeContext{}, apply.AdoptHint{})
	if err != nil || got == nil {
		t.Fatal(got, err)
	}
	if out := outputsMap(got.Outputs); out["zone_id"] != "ZPUBLIC" || out["name_servers"] != "ns-1.example.,ns-2.example." {
		t.Fatalf("%+v", got)
	}
	wantCalls(t, h, "ListHostedZonesByName,GetHostedZone")
}

func TestRoute53ZoneAdoptIsNilWithoutAPublicZone(t *testing.T) {
	h := dataHarness(t)
	h.cloud.on["ListHostedZonesByName"] = func(any) (any, error) {
		return &route53.ListHostedZonesByNameOutput{HostedZones: []r53types.HostedZone{
			{Id: s("/hostedzone/ZPRIVATE"), Name: s("example.com."), Config: &r53types.HostedZoneConfig{PrivateZone: true}},
		}}, nil
	}
	if got, err := (route53ZoneDriver{h.c}).Adopt(context.Background(), zoneEntry(), fakeContext{}, apply.AdoptHint{}); err != nil || got != nil {
		t.Fatal(got, err)
	}
}

func TestSESAdoptRecordsAVerifiedIdentity(t *testing.T) {
	h := dataHarness(t)
	h.cloud.on["GetEmailIdentity"] = func(any) (any, error) { return identity(true, sestypes.DkimStatusSuccess, ""), nil }
	got, err := sesDriver{h.c}.Adopt(context.Background(), mailerEntry(), fakeContext{}, apply.AdoptHint{})
	if err != nil || got == nil {
		t.Fatal(got, err)
	}
	if out := outputsMap(got.Outputs); out["status"] != "verified" || out["dkim_tokens"] != "t1,t2,t3" || out["identity"] != "example.com" || out["region"] != "eu-west-1" || len(got.Notes) != 0 {
		t.Fatalf("%+v", got)
	}
	wantCalls(t, h, "GetEmailIdentity")
}

func TestSESAdoptIsNilWhenMissing(t *testing.T) {
	h := dataHarness(t)
	h.cloud.on["GetEmailIdentity"] = func(any) (any, error) { return nil, apiErr("NotFoundException", "no") }
	if got, err := (sesDriver{h.c}).Adopt(context.Background(), mailerEntry(), fakeContext{}, apply.AdoptHint{}); err != nil || got != nil {
		t.Fatal(got, err)
	}
}

func TestSESAdoptNotesPendingVerificationAndMailFrom(t *testing.T) {
	h := dataHarness(t)
	h.cloud.on["GetEmailIdentity"] = func(any) (any, error) { return identity(false, sestypes.DkimStatusPending, ""), nil }
	got, err := sesDriver{h.c}.Adopt(context.Background(), mailerEntry(jsonx.Member{Key: "mail_from_subdomain", Value: jsonx.String("bounce")}), fakeContext{}, apply.AdoptHint{})
	if err != nil || got == nil || len(got.Notes) != 1 {
		t.Fatal(got, err)
	}
	for _, part := range []string{"its mail-from domain is not bounce.example.com", "SES has not verified it yet"} {
		if !strings.Contains(got.Notes[0], part) {
			t.Fatalf("%q lacks %q", got.Notes[0], part)
		}
	}
	if outputsMap(got.Outputs)["status"] != "pending" {
		t.Fatal("status is pending")
	}
}

func TestSESAdoptRefusesAWildcardDomain(t *testing.T) {
	h := dataHarness(t)
	entry := mailerEntry(jsonx.Member{Key: "domain", Value: jsonx.String("*.example.com")})
	if _, err := (sesDriver{h.c}).Adopt(context.Background(), entry, fakeContext{}, apply.AdoptHint{}); err == nil {
		t.Fatal("wildcard accepted")
	}
}

func noTagCalls(t *testing.T, h *harness) {
	t.Helper()
	for _, call := range strings.Split(h.cloud.callList(), ",") {
		if strings.Contains(call, "Tag") {
			t.Fatalf("adopt made a tag call: %s", call)
		}
	}
}

func ttlStatus(status ddbtypes.TimeToLiveStatus, attribute string) func(any) (any, error) {
	return func(any) (any, error) {
		return &dynamodb.DescribeTimeToLiveOutput{TimeToLiveDescription: &ddbtypes.TimeToLiveDescription{TimeToLiveStatus: status, AttributeName: &attribute}}, nil
	}
}

func TestDynamoDBAdoptStripsAllowDestroyOnACleanMatch(t *testing.T) {
	h := dataHarness(t)
	h.cloud.on["DescribeTable"] = func(any) (any, error) { return tableDescription(ddbtypes.TableStatusActive, false, true), nil }
	h.cloud.on["DescribeTimeToLive"] = ttlStatus(ddbtypes.TimeToLiveStatusEnabled, "expires")
	got, err := dynamoDBDriver{h.c}.Adopt(context.Background(), ordersEntry("allow_destroy", "true", "ttl_attribute", "expires"), fakeContext{}, apply.AdoptHint{})
	if err != nil || got == nil || len(got.Notes) != 0 {
		t.Fatal(got, err)
	}
	if spec := jsonx.MarshalCompact(got.Spec); strings.Contains(spec, "allow_destroy") || !strings.Contains(spec, "expires") {
		t.Fatal(spec)
	}
	noTagCalls(t, h)
}

func TestDynamoDBAdoptTTLMismatchCannotChangeInPlace(t *testing.T) {
	h := dataHarness(t)
	h.cloud.on["DescribeTable"] = func(any) (any, error) { return tableDescription(ddbtypes.TableStatusActive, true, true), nil }
	h.cloud.on["DescribeTimeToLive"] = ttlStatus(ddbtypes.TimeToLiveStatusEnabled, "old")
	got, err := dynamoDBDriver{h.c}.Adopt(context.Background(), ordersEntry("ttl_attribute", "expires"), fakeContext{}, apply.AdoptHint{})
	if err != nil || got == nil || !strings.Contains(got.Notes[0], "TTL is on old (config: on expires)") || strings.Contains(got.Notes[0], "apply will change") {
		t.Fatal(got, err)
	}
	h.cloud.on["DescribeTimeToLive"] = ttlStatus(ddbtypes.TimeToLiveStatusDisabling, "old")
	got, err = dynamoDBDriver{h.c}.Adopt(context.Background(), ordersEntry("ttl_attribute", "expires"), fakeContext{}, apply.AdoptHint{})
	if err != nil || got == nil || !strings.Contains(got.Notes[0], "being disabled") || strings.Contains(got.Notes[0], "apply will change") {
		t.Fatal(got, err)
	}
}

func TestDynamoDBAdoptNotesAnUnusableTable(t *testing.T) {
	h := dataHarness(t)
	h.cloud.on["DescribeTable"] = func(any) (any, error) { return tableDescription(ddbtypes.TableStatusArchived, true, true), nil }
	h.cloud.on["DescribeTimeToLive"] = noTTL
	got, err := dynamoDBDriver{h.c}.Adopt(context.Background(), ordersEntry(), fakeContext{}, apply.AdoptHint{})
	if err != nil || got == nil || !strings.Contains(got.Notes[0], "ARCHIVED and cannot be used") {
		t.Fatal(got, err)
	}
}

func TestRDSAdoptStripsAllowDestroyOnACleanMatch(t *testing.T) {
	h := dataHarness(t)
	h.cloud.on["DescribeDBInstances"] = func(any) (any, error) { return dbInstance("available", "db.t4g.micro", "16.4", false), nil }
	got, err := rdsDriver{h.c}.Adopt(context.Background(), mainDB("allow_destroy", "true", "pg_version", "16"), fakeContext{}, apply.AdoptHint{})
	if err != nil || got == nil || len(got.Notes) != 0 {
		t.Fatal(got, err)
	}
	if spec := jsonx.MarshalCompact(got.Spec); strings.Contains(spec, "allow_destroy") || !strings.Contains(spec, "pg_version") {
		t.Fatal(spec)
	}
	noTagCalls(t, h)
}

func TestRDSAdoptIsNilWhenDeleting(t *testing.T) {
	h := dataHarness(t)
	h.cloud.on["DescribeDBInstances"] = func(any) (any, error) { return dbInstance("deleting", "db.t4g.micro", "16.4", true), nil }
	if got, err := (rdsDriver{h.c}).Adopt(context.Background(), mainDB(), fakeContext{}, apply.AdoptHint{}); err != nil || got != nil {
		t.Fatal(got, err)
	}
}

func TestRDSAdoptNotesStatusAccurately(t *testing.T) {
	h := dataHarness(t)
	h.cloud.on["DescribeDBInstances"] = func(any) (any, error) { return dbInstance("modifying", "db.t4g.micro", "16.4", true), nil }
	got, err := rdsDriver{h.c}.Adopt(context.Background(), mainDB(), fakeContext{}, apply.AdoptHint{})
	if err != nil || got == nil || !strings.Contains(got.Notes[0], "it is modifying; apply will wait for it") {
		t.Fatal(got, err)
	}
	h.cloud.on["DescribeDBInstances"] = func(any) (any, error) { return dbInstance("incompatible-network", "db.t4g.micro", "16.4", true), nil }
	got, err = rdsDriver{h.c}.Adopt(context.Background(), mainDB(), fakeContext{}, apply.AdoptHint{})
	if err != nil || got == nil || !strings.Contains(got.Notes[0], "ended up incompatible-network") || strings.Contains(got.Notes[0], "apply will wait") {
		t.Fatal(got, err)
	}
}

func TestRDSAdoptNotesEngineAndMajorMismatch(t *testing.T) {
	h := dataHarness(t)
	h.cloud.on["DescribeDBInstances"] = func(any) (any, error) {
		out := dbInstance("available", "db.t4g.micro", "15.4", true)
		out.DBInstances[0].Engine = s("mysql")
		return out, nil
	}
	got, err := rdsDriver{h.c}.Adopt(context.Background(), mainDB("pg_version", "16"), fakeContext{}, apply.AdoptHint{})
	if err != nil || got == nil {
		t.Fatal(got, err)
	}
	for _, part := range []string{"it runs mysql (config: postgres)", "it runs Postgres 15 (config: 16)"} {
		if !strings.Contains(got.Notes[0], part) {
			t.Fatalf("%q lacks %q", got.Notes[0], part)
		}
	}
}

func TestRoute53ZoneAdoptAcceptsATrailingDotName(t *testing.T) {
	h := dataHarness(t)
	h.cloud.on["ListHostedZonesByName"] = func(in any) (any, error) {
		if got := *in.(*route53.ListHostedZonesByNameInput).DNSName; got != "example.com." {
			t.Fatal(got)
		}
		return &route53.ListHostedZonesByNameOutput{HostedZones: []r53types.HostedZone{{Id: s("/hostedzone/Z9"), Name: s("example.com.")}}}, nil
	}
	h.cloud.on["GetHostedZone"] = func(any) (any, error) { return &route53.GetHostedZoneOutput{}, nil }
	entry := zoneEntry()
	entry.PhysicalName = "example.com."
	got, err := route53ZoneDriver{h.c}.Adopt(context.Background(), entry, fakeContext{}, apply.AdoptHint{})
	if err != nil || got == nil || outputsMap(got.Outputs)["zone_id"] != "Z9" {
		t.Fatal(got, err)
	}
	noTagCalls(t, h)
}

func TestSESAdoptStripsAllowDestroyOnACleanMatch(t *testing.T) {
	h := dataHarness(t)
	h.cloud.on["GetEmailIdentity"] = func(any) (any, error) { return identity(true, sestypes.DkimStatusSuccess, "bounce.example.com"), nil }
	entry := mailerEntry(jsonx.Member{Key: "mail_from_subdomain", Value: jsonx.String("bounce")}, jsonx.Member{Key: "allow_destroy", Value: jsonx.String("true")})
	got, err := sesDriver{h.c}.Adopt(context.Background(), entry, fakeContext{}, apply.AdoptHint{})
	if err != nil || got == nil || len(got.Notes) != 0 {
		t.Fatal(got, err)
	}
	if outputsMap(got.Outputs)["mail_from_domain"] != "bounce.example.com" {
		t.Fatalf("%+v", got.Outputs)
	}
	noTagCalls(t, h)
}

func TestSESAdoptWithoutDNSProviderIsPendingWithoutANote(t *testing.T) {
	h := dataHarness(t)
	h.cloud.on["GetEmailIdentity"] = func(any) (any, error) { return identity(false, sestypes.DkimStatusPending, ""), nil }
	entry := mailerEntry()
	entry.Spec = entry.Spec.Set("dns_provider", jsonx.String(""))
	got, err := sesDriver{h.c}.Adopt(context.Background(), entry, fakeContext{}, apply.AdoptHint{})
	if err != nil || got == nil || len(got.Notes) != 0 || outputsMap(got.Outputs)["status"] != "pending" {
		t.Fatal(got, err)
	}
}
