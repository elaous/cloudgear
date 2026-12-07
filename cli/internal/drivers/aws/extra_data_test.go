package aws

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/aws/aws-sdk-go-v2/service/dynamodb"
	ddbtypes "github.com/aws/aws-sdk-go-v2/service/dynamodb/types"
	"github.com/aws/aws-sdk-go-v2/service/rds"
	rdstypes "github.com/aws/aws-sdk-go-v2/service/rds/types"
	"github.com/aws/aws-sdk-go-v2/service/route53"
	r53types "github.com/aws/aws-sdk-go-v2/service/route53/types"
	"github.com/aws/aws-sdk-go-v2/service/sesv2"
	sestypes "github.com/aws/aws-sdk-go-v2/service/sesv2/types"
	"github.com/elaous/cloudgear/cli/internal/apply"
	"github.com/elaous/cloudgear/cli/internal/drivers/dns"
	"github.com/elaous/cloudgear/cli/internal/jsonx"
	"github.com/elaous/cloudgear/cli/internal/plan"
	"github.com/elaous/cloudgear/cli/internal/state"
)

func dataHarness(t *testing.T) *harness {
	h := networkHarness(t)
	h.c.fakes["dynamodb"] = DynamoDBAPI(fakeDynamoDB{fakeCloud: h.cloud})
	h.c.fakes["sesv2"] = SESv2API(fakeSES{fakeCloud: h.cloud})
	h.c.fakes["rds"] = RDSAPI(fakeRDS{fakeCloud: h.cloud})
	h.c.fakes["route53"] = Route53API(fakeRoute53{fakeCloud: h.cloud})
	h.cloud.on["ListTagsOfResource"] = func(any) (any, error) {
		out := &dynamodb.ListTagsOfResourceOutput{}
		for k, v := range shopTags() {
			out.Tags = append(out.Tags, ddbtypes.Tag{Key: s(k), Value: s(v)})
		}
		return out, nil
	}
	h.cloud.on["ListTagsForResource"] = func(in any) (any, error) {
		if _, ok := in.(*route53.ListTagsForResourceInput); ok {
			set := &r53types.ResourceTagSet{}
			for k, v := range shopTags() {
				set.Tags = append(set.Tags, r53types.Tag{Key: s(k), Value: s(v)})
			}
			return &route53.ListTagsForResourceOutput{ResourceTagSet: set}, nil
		}
		out := &rds.ListTagsForResourceOutput{}
		for k, v := range shopTags() {
			out.TagList = append(out.TagList, rdstypes.Tag{Key: s(k), Value: s(v)})
		}
		return out, nil
	}
	h.cloud.on["DescribeDBSubnetGroups"] = func(any) (any, error) {
		return &rds.DescribeDBSubnetGroupsOutput{DBSubnetGroups: []rdstypes.DBSubnetGroup{{DBSubnetGroupArn: s("arn:group")}}}, nil
	}
	return h
}

func shopTags() map[string]string {
	tags, _ := baseTags(TagInput{Project: "shop", Version: Version, Env: "prod", Author: "ada"})
	return taggerFor(tags)("x").Map()
}

func optionsObject(pairs ...string) jsonx.Object {
	o := jsonx.Object{}
	for i := 0; i+1 < len(pairs); i += 2 {
		o = o.Set(pairs[i], jsonx.String(pairs[i+1]))
	}
	return o
}

func resourceEntry(typ, name, physical string, options ...string) plan.DesiredEntry {
	spec := obj("physical_name", str(physical), "region", str("eu-west-1"))
	if len(options) > 0 {
		spec = spec.Set("options", optionsObject(options...))
	}
	return plan.DesiredEntry{Kind: "resource", Type: typ, Name: name, PhysicalName: physical, Spec: spec}
}

func stateOf(e plan.DesiredEntry, outputs apply.Outputs) state.Entry {
	return state.Entry{Key: state.Key(e.Type, e.Name), Type: e.Type, Name: e.Name, PhysicalName: e.PhysicalName, Spec: e.Spec, Outputs: outputs}
}

func TestDataDriversAreRegistered(t *testing.T) {
	h := dataHarness(t)
	drivers := driversOf(h.c)
	for _, typ := range []string{"@aws.DynamoDB", "@aws.SES", "@aws.RDS", "@aws.Route53Zone"} {
		if drivers[typ] == nil {
			t.Errorf("%s has no driver", typ)
		}
	}
	for _, typ := range []string{"@aws.DynamoDB", "@aws.RDS"} {
		if _, ok := drivers[typ].(apply.Protector); !ok {
			t.Errorf("%s is not protected", typ)
		}
	}
}

// DynamoDB

func tableDescription(status ddbtypes.TableStatus, protected bool, onDemand bool) *dynamodb.DescribeTableOutput {
	table := &ddbtypes.TableDescription{
		TableName: s("shop-orders"), TableArn: s("arn:table"), TableStatus: status, DeletionProtectionEnabled: &protected,
		KeySchema:            []ddbtypes.KeySchemaElement{{AttributeName: s("id"), KeyType: ddbtypes.KeyTypeHash}, {AttributeName: s("at"), KeyType: ddbtypes.KeyTypeRange}},
		AttributeDefinitions: []ddbtypes.AttributeDefinition{{AttributeName: s("id"), AttributeType: ddbtypes.ScalarAttributeTypeS}, {AttributeName: s("at"), AttributeType: ddbtypes.ScalarAttributeTypeN}},
	}
	if onDemand {
		table.BillingModeSummary = &ddbtypes.BillingModeSummary{BillingMode: ddbtypes.BillingModePayPerRequest}
	}
	return &dynamodb.DescribeTableOutput{Table: table}
}

func ordersEntry(extra ...string) plan.DesiredEntry {
	options := append([]string{"partition_key", "id", "sort_key", "at", "sort_key_type", "number"}, extra...)
	return resourceEntry("@aws.DynamoDB", "table.orders", "shop-orders", options...)
}

func TestDynamoDBCreatesAProtectedOnDemandTable(t *testing.T) {
	h := dataHarness(t)
	n := 0
	h.cloud.on["DescribeTable"] = func(any) (any, error) {
		n++
		switch n {
		case 1:
			return nil, apiErr("ResourceNotFoundException", "no")
		case 2:
			return tableDescription(ddbtypes.TableStatusCreating, true, true), nil
		}
		return tableDescription(ddbtypes.TableStatusActive, true, true), nil
	}
	h.cloud.on["DescribeTimeToLive"] = func(any) (any, error) {
		return &dynamodb.DescribeTimeToLiveOutput{TimeToLiveDescription: &ddbtypes.TimeToLiveDescription{TimeToLiveStatus: ddbtypes.TimeToLiveStatusDisabled}}, nil
	}
	out, err := dynamoDBDriver{h.c}.Create(context.Background(), ordersEntry("ttl_attribute", "expires"), fakeContext{})
	if err != nil {
		t.Fatal(err)
	}
	wantCalls(t, h, "DescribeTable,CreateTable,DescribeTable,DescribeTable,DescribeTimeToLive,UpdateTimeToLive")
	create := h.cloud.input("CreateTable", 0).(*dynamodb.CreateTableInput)
	if create.BillingMode != ddbtypes.BillingModePayPerRequest || !*create.DeletionProtectionEnabled || len(create.KeySchema) != 2 ||
		create.KeySchema[1].KeyType != ddbtypes.KeyTypeRange || create.AttributeDefinitions[1].AttributeType != ddbtypes.ScalarAttributeTypeN {
		t.Fatalf("%+v", create)
	}
	if len(create.Tags) == 0 || *create.Tags[len(create.Tags)-1].Key != "cloudgear:resource" || *create.Tags[len(create.Tags)-1].Value != "table.orders" {
		t.Fatalf("%+v", create.Tags)
	}
	ttl := h.cloud.input("UpdateTimeToLive", 0).(*dynamodb.UpdateTimeToLiveInput)
	if *ttl.TimeToLiveSpecification.AttributeName != "expires" || !*ttl.TimeToLiveSpecification.Enabled {
		t.Fatalf("%+v", ttl)
	}
	if got := outputsMap(out); got["arn"] != "arn:table" || got["name"] != "shop-orders" {
		t.Fatal(got)
	}
}

func TestDynamoDBAllowDestroyLeavesTheTableUnprotected(t *testing.T) {
	h := dataHarness(t)
	h.cloud.on["DescribeTable"] = func(any) (any, error) {
		if h.cloud.count("CreateTable") == 0 {
			return nil, apiErr("ResourceNotFoundException", "no")
		}
		return tableDescription(ddbtypes.TableStatusActive, false, true), nil
	}
	h.cloud.on["DescribeTimeToLive"] = func(any) (any, error) { return nil, nil }
	if _, err := (dynamoDBDriver{h.c}).Create(context.Background(), ordersEntry("allow_destroy", "true"), fakeContext{}); err != nil {
		t.Fatal(err)
	}
	if create := h.cloud.input("CreateTable", 0).(*dynamodb.CreateTableInput); *create.DeletionProtectionEnabled {
		t.Fatal("protected")
	}
	if h.cloud.count("UpdateTimeToLive") != 0 {
		t.Fatal("TTL touched without ttl_attribute")
	}
}

func TestDynamoDBRefusesAnExistingTableWithOtherKeys(t *testing.T) {
	h := dataHarness(t)
	h.cloud.on["DescribeTable"] = func(any) (any, error) { return tableDescription(ddbtypes.TableStatusActive, true, true), nil }
	entry := resourceEntry("@aws.DynamoDB", "table.orders", "shop-orders", "partition_key", "pk")
	_, err := dynamoDBDriver{h.c}.Create(context.Background(), entry, fakeContext{})
	wantError(t, err, `Table "shop-orders" already exists but the partition key is id (config: pk) and it has the sort key at (config: none)`)
	if h.cloud.count("CreateTable")+h.cloud.count("UpdateTable") != 0 {
		t.Fatal(h.cloud.callList())
	}
}

func TestDynamoDBAdoptionMovesToOnDemandAndProtection(t *testing.T) {
	h := dataHarness(t)
	h.cloud.on["DescribeTable"] = func(any) (any, error) { return tableDescription(ddbtypes.TableStatusActive, false, false), nil }
	h.cloud.on["DescribeTimeToLive"] = func(any) (any, error) { return nil, nil }
	if _, err := (dynamoDBDriver{h.c}).Update(context.Background(), ordersEntry(), state.Entry{}, nil, fakeContext{}); err != nil {
		t.Fatal(err)
	}
	update := h.cloud.input("UpdateTable", 0).(*dynamodb.UpdateTableInput)
	if update.BillingMode != ddbtypes.BillingModePayPerRequest || !*update.DeletionProtectionEnabled {
		t.Fatalf("%+v", update)
	}
}

func TestDynamoDBTTLChangesAndRemoval(t *testing.T) {
	ttl := func(status ddbtypes.TimeToLiveStatus, attribute string) func(any) (any, error) {
		return func(any) (any, error) {
			return &dynamodb.DescribeTimeToLiveOutput{TimeToLiveDescription: &ddbtypes.TimeToLiveDescription{TimeToLiveStatus: status, AttributeName: &attribute}}, nil
		}
	}
	h := dataHarness(t)
	h.cloud.on["DescribeTable"] = func(any) (any, error) { return tableDescription(ddbtypes.TableStatusActive, true, true), nil }
	h.cloud.on["DescribeTimeToLive"] = ttl(ddbtypes.TimeToLiveStatusEnabled, "expires")
	if _, err := (dynamoDBDriver{h.c}).Update(context.Background(), ordersEntry(), state.Entry{}, nil, fakeContext{}); err != nil {
		t.Fatal(err)
	}
	if off := h.cloud.input("UpdateTimeToLive", 0).(*dynamodb.UpdateTimeToLiveInput); *off.TimeToLiveSpecification.Enabled || h.cloud.count("UpdateTimeToLive") != 1 {
		t.Fatalf("%+v", off)
	}

	h = dataHarness(t)
	h.cloud.on["DescribeTable"] = func(any) (any, error) { return tableDescription(ddbtypes.TableStatusActive, true, true), nil }
	n := 0
	h.cloud.on["DescribeTimeToLive"] = func(any) (any, error) {
		n++
		return ttl(ddbtypes.TimeToLiveStatusEnabled, "old")(nil)
	}
	_, err := dynamoDBDriver{h.c}.Update(context.Background(), ordersEntry("ttl_attribute", "new"), state.Entry{}, nil, fakeContext{})
	wantError(t, err, `TTL is on attribute "old" and AWS allows one TTL change per hour`)
	if h.cloud.count("UpdateTimeToLive") != 0 {
		t.Fatal("changed TTL in place")
	}
}

func TestDynamoDBTTLFailureKeepsTheTableOutputs(t *testing.T) {
	h := dataHarness(t)
	h.cloud.on["DescribeTable"] = func(any) (any, error) { return tableDescription(ddbtypes.TableStatusActive, true, true), nil }
	h.cloud.on["DescribeTimeToLive"] = func(any) (any, error) { return nil, nil }
	h.cloud.on["UpdateTimeToLive"] = func(any) (any, error) { return nil, apiErr("ValidationException", "too soon") }
	_, err := dynamoDBDriver{h.c}.Create(context.Background(), ordersEntry("ttl_attribute", "expires"), fakeContext{})
	var partial *apply.PartialError
	if !errors.As(err, &partial) || outputsMap(partial.Outputs)["arn"] != "arn:table" {
		t.Fatalf("%v", err)
	}
}

func TestDynamoDBDeleteRefusesWithoutAllowDestroy(t *testing.T) {
	h := dataHarness(t)
	d := dynamoDBDriver{h.c}
	current := stateOf(ordersEntry(), nil)
	wantError(t, d.Delete(context.Background(), current, fakeContext{}), `Refusing to delete table "shop-orders": it holds data.`)
	if h.cloud.callList() != "" {
		t.Fatal(h.cloud.callList())
	}
	if d.Protect(current) == "" || d.Protect(stateOf(ordersEntry("allow_destroy", "true"), nil)) != "" {
		t.Fatal("Protect")
	}
}

func TestDynamoDBDeleteDropsProtectionThenWaitsUntilGone(t *testing.T) {
	h := dataHarness(t)
	n := 0
	h.cloud.on["DescribeTable"] = func(any) (any, error) {
		n++
		switch n {
		case 1:
			return tableDescription(ddbtypes.TableStatusActive, true, true), nil
		case 2:
			return tableDescription(ddbtypes.TableStatusDeleting, false, true), nil
		}
		return nil, apiErr("ResourceNotFoundException", "gone")
	}
	current := stateOf(ordersEntry("allow_destroy", "true"), nil)
	if err := (dynamoDBDriver{h.c}).Delete(context.Background(), current, fakeContext{}); err != nil {
		t.Fatal(err)
	}
	wantCalls(t, h, "DescribeTable,UpdateTable,DeleteTable,DescribeTable,DescribeTable")
	if *h.cloud.input("UpdateTable", 0).(*dynamodb.UpdateTableInput).DeletionProtectionEnabled {
		t.Fatal("protection kept")
	}
}

func TestDynamoDBWaitStopsWithTheContext(t *testing.T) {
	h := dataHarness(t)
	h.cloud.on["DescribeTable"] = func(any) (any, error) { return tableDescription(ddbtypes.TableStatusCreating, true, true), nil }
	ctx, cancel := context.WithCancel(context.Background())
	h.c.sleepFor = func(context.Context, time.Duration) error { cancel(); return ctx.Err() }
	_, err := dynamoDBDriver{h.c}.Create(ctx, ordersEntry(), fakeContext{})
	if !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
}

// Route 53

func zoneEntry() plan.DesiredEntry {
	return plan.DesiredEntry{Kind: "resource", Type: "@aws.Route53Zone", Name: "example.com", PhysicalName: "example.com", Spec: obj("zone", str("example.com"))}
}

func TestRoute53ZoneCreatesAPublicTaggedZone(t *testing.T) {
	h := dataHarness(t)
	h.cloud.on["CreateHostedZone"] = func(any) (any, error) {
		return &route53.CreateHostedZoneOutput{HostedZone: &r53types.HostedZone{Id: s("/hostedzone/Z1")}, DelegationSet: &r53types.DelegationSet{NameServers: []string{"ns-1.example.", "ns-2.example."}}}, nil
	}
	out, err := route53ZoneDriver{h.c}.Create(context.Background(), zoneEntry(), fakeContext{})
	if err != nil {
		t.Fatal(err)
	}
	wantCalls(t, h, "ListHostedZonesByName,CreateHostedZone,ChangeTagsForResource")
	create := h.cloud.input("CreateHostedZone", 0).(*route53.CreateHostedZoneInput)
	if *create.Name != "example.com" || create.HostedZoneConfig.PrivateZone || *create.CallerReference == "" {
		t.Fatalf("%+v", create)
	}
	tags := h.cloud.input("ChangeTagsForResource", 0).(*route53.ChangeTagsForResourceInput)
	if *tags.ResourceId != "Z1" || tags.ResourceType != r53types.TagResourceTypeHostedzone || len(tags.AddTags) == 0 {
		t.Fatalf("%+v", tags)
	}
	if got := outputsMap(out); got["zone_id"] != "Z1" || got["name_servers"] != "ns-1.example.,ns-2.example." {
		t.Fatal(got)
	}
}

func TestRoute53ZoneAdoptsThePublicZoneOfTheName(t *testing.T) {
	h := dataHarness(t)
	h.cloud.on["ListHostedZonesByName"] = func(any) (any, error) {
		return &route53.ListHostedZonesByNameOutput{HostedZones: []r53types.HostedZone{
			{Id: s("/hostedzone/ZPRIVATE"), Name: s("example.com."), Config: &r53types.HostedZoneConfig{PrivateZone: true}},
			{Id: s("/hostedzone/ZPUBLIC"), Name: s("example.com.")},
		}}, nil
	}
	h.cloud.on["GetHostedZone"] = func(any) (any, error) {
		return &route53.GetHostedZoneOutput{DelegationSet: &r53types.DelegationSet{NameServers: []string{"ns-9.example."}}}, nil
	}
	out, err := route53ZoneDriver{h.c}.Create(context.Background(), zoneEntry(), fakeContext{})
	if err != nil {
		t.Fatal(err)
	}
	wantCalls(t, h, "ListHostedZonesByName,ListTagsForResource,GetHostedZone")
	if got := outputsMap(out); got["zone_id"] != "ZPUBLIC" || got["name_servers"] != "ns-9.example." {
		t.Fatal(got)
	}
}

func TestRoute53ZoneTagFailureKeepsTheZoneID(t *testing.T) {
	h := dataHarness(t)
	h.cloud.on["CreateHostedZone"] = func(any) (any, error) {
		return &route53.CreateHostedZoneOutput{HostedZone: &r53types.HostedZone{Id: s("/hostedzone/Z1")}}, nil
	}
	h.cloud.on["ChangeTagsForResource"] = func(any) (any, error) { return nil, apiErr("Throttling", "slow down") }
	_, err := route53ZoneDriver{h.c}.Create(context.Background(), zoneEntry(), fakeContext{})
	var partial *apply.PartialError
	if !errors.As(err, &partial) || outputsMap(partial.Outputs)["zone_id"] != "Z1" {
		t.Fatalf("%v", err)
	}
}

func recordSets(sets ...r53types.ResourceRecordSet) func(any) (any, error) {
	return func(any) (any, error) { return &route53.ListResourceRecordSetsOutput{ResourceRecordSets: sets}, nil }
}

func TestRoute53ZoneDeleteRefusesWhileRecordsRemain(t *testing.T) {
	h := dataHarness(t)
	h.cloud.on["ListResourceRecordSets"] = recordSets(
		r53types.ResourceRecordSet{Name: s("example.com."), Type: r53types.RRTypeNs},
		r53types.ResourceRecordSet{Name: s("example.com."), Type: r53types.RRTypeSoa},
		r53types.ResourceRecordSet{Name: s("www.example.com."), Type: r53types.RRTypeCname},
	)
	current := stateOf(zoneEntry(), apply.Out("zone_id", "Z1"))
	err := route53ZoneDriver{h.c}.Delete(context.Background(), current, fakeContext{})
	wantError(t, err, `Refusing to delete hosted zone "example.com": it still holds 1 record(s) (www.example.com CNAME)`)
	if h.cloud.count("DeleteHostedZone") != 0 {
		t.Fatal("deleted")
	}
}

func TestRoute53ZoneDeleteRemovesAnEmptyZone(t *testing.T) {
	h := dataHarness(t)
	h.cloud.on["ListResourceRecordSets"] = recordSets(
		r53types.ResourceRecordSet{Name: s("example.com."), Type: r53types.RRTypeNs},
		r53types.ResourceRecordSet{Name: s("example.com."), Type: r53types.RRTypeSoa},
	)
	current := stateOf(zoneEntry(), apply.Out("zone_id", "Z1"))
	if err := (route53ZoneDriver{h.c}).Delete(context.Background(), current, fakeContext{}); err != nil {
		t.Fatal(err)
	}
	wantCalls(t, h, "ListResourceRecordSets,DeleteHostedZone")
	if *h.cloud.input("DeleteHostedZone", 0).(*route53.DeleteHostedZoneInput).Id != "Z1" {
		t.Fatal("wrong zone")
	}
}

// SES

func mailerEntry(extra ...jsonx.Member) plan.DesiredEntry {
	spec := obj("domain", str("example.com"), "region", str("eu-west-1"), "from", str("noreply@example.com"))
	for _, m := range extra {
		spec = spec.Set(m.Key, m.Value)
	}
	spec = spec.Set("dns_provider", str("aws")).Set("dns_zone", str("example.com"))
	return plan.DesiredEntry{Kind: "resource", Type: "@aws.SES", Name: "example.com", PhysicalName: "example.com", Spec: spec}
}

func identity(verified bool, status sestypes.DkimStatus, mailFrom string) *sesv2.GetEmailIdentityOutput {
	out := &sesv2.GetEmailIdentityOutput{
		VerifiedForSendingStatus: verified,
		DkimAttributes:           &sestypes.DkimAttributes{Status: status, Tokens: []string{"t1", "t2", "t3"}},
	}
	for k, v := range shopTags() {
		out.Tags = append(out.Tags, sestypes.Tag{Key: s(k), Value: s(v)})
	}
	if mailFrom != "" {
		out.MailFromAttributes = &sestypes.MailFromAttributes{MailFromDomain: &mailFrom}
	}
	return out
}

func TestSESCreatesIdentityWritesRecordsAndWaitsForVerification(t *testing.T) {
	h := dataHarness(t)
	n := 0
	h.cloud.on["GetEmailIdentity"] = func(any) (any, error) {
		n++
		switch n {
		case 1:
			return nil, apiErr("NotFoundException", "no")
		case 2, 3:
			return identity(false, sestypes.DkimStatusPending, ""), nil
		}
		return identity(true, sestypes.DkimStatusSuccess, "bounce.example.com"), nil
	}
	entry := mailerEntry(jsonx.Member{Key: "mail_from_subdomain", Value: str("bounce")}, jsonx.Member{Key: "dmarc_policy", Value: str("quarantine")})
	out, err := sesDriver{h.c}.Create(context.Background(), entry, fakeContext{})
	if err != nil {
		t.Fatal(err)
	}
	wantCalls(t, h, "GetEmailIdentity,CreateEmailIdentity,GetEmailIdentity,PutEmailIdentityMailFromAttributes,GetEmailIdentity,GetEmailIdentity")
	create := h.cloud.input("CreateEmailIdentity", 0).(*sesv2.CreateEmailIdentityInput)
	if *create.EmailIdentity != "example.com" || create.DkimSigningAttributes.NextSigningKeyLength != sestypes.DkimSigningKeyLengthRsa2048Bit || len(create.Tags) == 0 {
		t.Fatalf("%+v", create)
	}
	if put := h.cloud.input("PutEmailIdentityMailFromAttributes", 0).(*sesv2.PutEmailIdentityMailFromAttributesInput); *put.MailFromDomain != "bounce.example.com" {
		t.Fatalf("%+v", put)
	}
	for key, want := range map[string]string{
		"CNAME t1._domainkey.example.com": "t1.dkim.amazonses.com",
		"MX bounce.example.com":           "10 feedback-smtp.eu-west-1.amazonses.com",
		"TXT bounce.example.com":          spfValue,
		"TXT _dmarc.example.com":          "v=DMARC1; p=quarantine",
	} {
		if got := h.dns.records[key]; len(got.Values) != 1 || got.Values[0] != want {
			t.Errorf("%s = %+v", key, got)
		}
	}
	if len(h.dns.records) != 6 {
		t.Fatalf("%d records", len(h.dns.records))
	}
	if got := outputsMap(out); got["status"] != "verified" || got["dkim_tokens"] != "t1,t2,t3" || got["region"] != "eu-west-1" {
		t.Fatal(got)
	}
}

func TestSESKeepsOutputsWhenVerificationDoesNotFinish(t *testing.T) {
	h := dataHarness(t)
	n := 0
	h.cloud.on["GetEmailIdentity"] = func(any) (any, error) {
		n++
		if n == 1 {
			return nil, apiErr("NotFoundException", "no")
		}
		return identity(false, sestypes.DkimStatusPending, ""), nil
	}
	_, err := sesDriver{h.c}.Create(context.Background(), mailerEntry(), fakeContext{})
	var partial *apply.PartialError
	if !errors.As(err, &partial) || !strings.Contains(err.Error(), `SES has not verified "example.com"`) || outputsMap(partial.Outputs)["status"] != "pending" {
		t.Fatalf("%v", err)
	}
	if len(h.dns.records) != 3 {
		t.Fatalf("records %v", h.dns.records)
	}
}

func TestSESFailedDKIMStopsTheWait(t *testing.T) {
	h := dataHarness(t)
	h.cloud.on["GetEmailIdentity"] = func(any) (any, error) { return identity(false, sestypes.DkimStatusFailed, ""), nil }
	_, err := sesDriver{h.c}.Create(context.Background(), mailerEntry(), fakeContext{})
	wantError(t, err, `SES could not verify the DKIM records of "example.com"`)
}

func TestSESRefusesAWildcardDomain(t *testing.T) {
	h := dataHarness(t)
	entry := mailerEntry()
	entry.Spec = entry.Spec.Set("domain", str("*.example.com"))
	_, err := sesDriver{h.c}.Create(context.Background(), entry, fakeContext{})
	wantError(t, err, "a wildcard cannot send mail")
}

func TestSESDeleteRemovesOnlyTheRecordsItWrote(t *testing.T) {
	h := dataHarness(t)
	h.cloud.on["GetEmailIdentity"] = func(any) (any, error) { return identity(true, sestypes.DkimStatusSuccess, ""), nil }
	h.dns.records = map[string]dns.Record{
		"CNAME t1._domainkey.example.com": {Name: "t1._domainkey.example.com", Type: "CNAME", Values: []string{"t1.dkim.amazonses.com"}},
		"CNAME t2._domainkey.example.com": {Name: "t2._domainkey.example.com", Type: "CNAME", Values: []string{"elsewhere.example.net"}},
	}
	entry := mailerEntry()
	if err := (sesDriver{h.c}).Delete(context.Background(), stateOf(entry, nil), fakeContext{}); err != nil {
		t.Fatal(err)
	}
	if _, ok := h.dns.records["CNAME t1._domainkey.example.com"]; ok {
		t.Fatal("own record kept")
	}
	if _, ok := h.dns.records["CNAME t2._domainkey.example.com"]; !ok {
		t.Fatal("foreign record removed")
	}
	wantCalls(t, h, "GetEmailIdentity,DeleteEmailIdentity")
}

// RDS

func dbInstance(status string, class, version string, protected bool) *rds.DescribeDBInstancesOutput {
	port := int32(5432)
	return &rds.DescribeDBInstancesOutput{DBInstances: []rdstypes.DBInstance{{
		DBInstanceIdentifier: s("shop-main"), DBInstanceArn: s("arn:db"), DBInstanceStatus: &status, DBInstanceClass: &class,
		Engine: s("postgres"), EngineVersion: &version, DeletionProtection: &protected, TagList: rdsTagList(shopTags()),
		DBSubnetGroup:     &rdstypes.DBSubnetGroup{VpcId: s("vpc-1"), Subnets: []rdstypes.Subnet{{SubnetIdentifier: s("subnet-a")}, {SubnetIdentifier: s("subnet-c")}}},
		VpcSecurityGroups: []rdstypes.VpcSecurityGroupMembership{{VpcSecurityGroupId: s("sg-default")}},
		Endpoint:          &rdstypes.Endpoint{Address: s("shop-main.example.rds"), Port: &port},
		MasterUserSecret:  &rdstypes.MasterUserSecret{SecretArn: s("arn:secret")},
	}}}
}

func rdsTagList(tags map[string]string) []rdstypes.Tag {
	var out []rdstypes.Tag
	for k, v := range tags {
		out = append(out, rdstypes.Tag{Key: s(k), Value: s(v)})
	}
	return out
}

func mainDB(options ...string) plan.DesiredEntry {
	return resourceEntry("@aws.RDS", "db.main", "shop-main", append([]string{"vpc", "default"}, options...)...)
}

func TestRDSCreatesAnEncryptedPrivateInstance(t *testing.T) {
	h := dataHarness(t)
	n := 0
	h.cloud.on["DescribeDBInstances"] = func(any) (any, error) {
		n++
		switch n {
		case 1:
			return nil, apiErr("DBInstanceNotFound", "no")
		case 2:
			return dbInstance("creating", "db.t4g.small", "16.4", true), nil
		}
		return dbInstance("available", "db.t4g.small", "16.4", true), nil
	}
	out, err := rdsDriver{h.c}.Create(context.Background(), mainDB("size", "small", "pg_version", "16"), fakeContext{})
	if err != nil {
		t.Fatal(err)
	}
	group := h.cloud.input("CreateDBSubnetGroup", 0).(*rds.CreateDBSubnetGroupInput)
	if *group.DBSubnetGroupName != "shop-main" || strings.Join(group.SubnetIds, ",") != "subnet-a,subnet-c" {
		t.Fatalf("%+v", group)
	}
	in := h.cloud.input("CreateDBInstance", 0).(*rds.CreateDBInstanceInput)
	if *in.Engine != "postgres" || *in.EngineVersion != "16" || *in.DBInstanceClass != "db.t4g.small" || !*in.StorageEncrypted || *in.PubliclyAccessible ||
		!*in.DeletionProtection || !*in.ManageMasterUserPassword || *in.BackupRetentionPeriod != 7 || *in.DBSubnetGroupName != "shop-main" ||
		strings.Join(in.VpcSecurityGroupIds, ",") != "sg-default" || len(in.Tags) == 0 {
		t.Fatalf("%+v", in)
	}
	got := outputsMap(out)
	if got["id"] != "shop-main" || got["endpoint"] != "shop-main.example.rds:5432" || got["master_secret_arn"] != "arn:secret" || got["vpc_id"] != "vpc-1" {
		t.Fatal(got)
	}
	if h.cloud.count("ModifyDBInstance") != 0 {
		t.Fatal("modified a fresh instance")
	}
}

func TestRDSDefaultsAreMicroAndVersion16(t *testing.T) {
	h := dataHarness(t)
	h.cloud.on["DescribeDBInstances"] = func(any) (any, error) {
		if h.cloud.count("CreateDBInstance") == 0 {
			return nil, apiErr("DBInstanceNotFound", "no")
		}
		return dbInstance("available", "db.t4g.micro", "16.4", false), nil
	}
	if _, err := (rdsDriver{h.c}).Create(context.Background(), mainDB("allow_destroy", "true"), fakeContext{}); err != nil {
		t.Fatal(err)
	}
	in := h.cloud.input("CreateDBInstance", 0).(*rds.CreateDBInstanceInput)
	if *in.DBInstanceClass != "db.t4g.micro" || *in.EngineVersion != "16" || *in.DeletionProtection {
		t.Fatalf("%+v", in)
	}
}

func TestRDSRemovesItsSubnetGroupWhenTheInstanceFails(t *testing.T) {
	h := dataHarness(t)
	h.cloud.on["DescribeDBInstances"] = func(any) (any, error) { return nil, apiErr("DBInstanceNotFound", "no") }
	h.cloud.on["CreateDBInstance"] = func(any) (any, error) { return nil, apiErr("InvalidParameterValue", "bad class") }
	_, err := rdsDriver{h.c}.Create(context.Background(), mainDB(), fakeContext{})
	wantError(t, err, "bad class")
	wantCalls(t, h, "DescribeVpcs,DescribeSubnets,DescribeSecurityGroups,DescribeDBInstances,CreateDBSubnetGroup,CreateDBInstance,DeleteDBSubnetGroup")
}

func TestRDSKeepsAnExistingGroupWhenTheInstanceFails(t *testing.T) {
	h := dataHarness(t)
	h.cloud.on["DescribeDBInstances"] = func(any) (any, error) { return nil, apiErr("DBInstanceNotFound", "no") }
	h.cloud.on["CreateDBSubnetGroup"] = func(any) (any, error) { return nil, apiErr("DBSubnetGroupAlreadyExists", "yes") }
	h.cloud.on["CreateDBInstance"] = func(any) (any, error) { return nil, apiErr("InvalidParameterValue", "bad") }
	if _, err := (rdsDriver{h.c}).Create(context.Background(), mainDB(), fakeContext{}); err == nil {
		t.Fatal("no error")
	}
	if h.cloud.count("DeleteDBSubnetGroup") != 0 {
		t.Fatal("deleted a group it did not create")
	}
}

func TestRDSRefusesAnotherMajorVersionOnlyWhenDeclared(t *testing.T) {
	h := dataHarness(t)
	h.cloud.on["DescribeDBInstances"] = func(any) (any, error) { return dbInstance("available", "db.t4g.micro", "15.7", true), nil }
	_, err := rdsDriver{h.c}.Create(context.Background(), mainDB("pg_version", "16"), fakeContext{})
	wantError(t, err, `Database "shop-main" already exists but it runs Postgres 15 (config: 16)`)
	if _, err := (rdsDriver{h.c}).Create(context.Background(), mainDB(), fakeContext{}); err != nil {
		t.Fatalf("undeclared version: %v", err)
	}
}

func TestRDSUpdateChangesClassAndProtectionTogether(t *testing.T) {
	h := dataHarness(t)
	h.cloud.on["DescribeDBInstances"] = func(any) (any, error) {
		if h.cloud.count("ModifyDBInstance") > 0 {
			return dbInstance("available", "db.t4g.medium", "16.4", false), nil
		}
		return dbInstance("available", "db.t4g.micro", "16.4", true), nil
	}
	if _, err := (rdsDriver{h.c}).Update(context.Background(), mainDB("size", "medium", "allow_destroy", "true"), state.Entry{}, nil, fakeContext{}); err != nil {
		t.Fatal(err)
	}
	modify := h.cloud.input("ModifyDBInstance", 0).(*rds.ModifyDBInstanceInput)
	if *modify.DBInstanceClass != "db.t4g.medium" || *modify.DeletionProtection || !*modify.ApplyImmediately {
		t.Fatalf("%+v", modify)
	}
}

func TestRDSDeleteRefusesWithoutAllowDestroy(t *testing.T) {
	h := dataHarness(t)
	err := rdsDriver{h.c}.Delete(context.Background(), stateOf(mainDB(), nil), fakeContext{})
	wantError(t, err, `Refusing to delete database "shop-main": it holds data.`)
	if h.cloud.callList() != "" {
		t.Fatal(h.cloud.callList())
	}
}

func TestRDSDeleteTakesAFinalSnapshotAndRemovesTheGroup(t *testing.T) {
	h := dataHarness(t)
	n := 0
	h.cloud.on["DescribeDBInstances"] = func(any) (any, error) {
		n++
		switch n {
		case 1:
			return dbInstance("available", "db.t4g.micro", "16.4", true), nil
		case 2:
			return dbInstance("deleting", "db.t4g.micro", "16.4", false), nil
		}
		return nil, apiErr("DBInstanceNotFound", "gone")
	}
	groupTries := 0
	h.cloud.on["DeleteDBSubnetGroup"] = func(any) (any, error) {
		groupTries++
		if groupTries == 1 {
			return nil, apiErr("InvalidDBSubnetGroupStateFault", "in use")
		}
		return nil, nil
	}
	current := stateOf(mainDB("allow_destroy", "true"), nil)
	if err := (rdsDriver{h.c}).Delete(context.Background(), current, fakeContext{}); err != nil {
		t.Fatal(err)
	}
	wantCalls(t, h, "DescribeDBInstances,ModifyDBInstance,DeleteDBInstance,DescribeDBInstances,DescribeDBInstances,DeleteDBSubnetGroup,DeleteDBSubnetGroup")
	if m := h.cloud.input("ModifyDBInstance", 0).(*rds.ModifyDBInstanceInput); *m.DeletionProtection {
		t.Fatal("protection kept")
	}
	del := h.cloud.input("DeleteDBInstance", 0).(*rds.DeleteDBInstanceInput)
	if *del.SkipFinalSnapshot || !strings.HasPrefix(*del.FinalDBSnapshotIdentifier, "shop-main-final-") || *del.DeleteAutomatedBackups {
		t.Fatalf("%+v", del)
	}
}

// Function access

func TestPolicyDocumentGrantsTablesAndMailIdentities(t *testing.T) {
	spec := functionSpec{Permissions: []permissionSpec{
		{Type: "@aws.DynamoDB", PhysicalName: "shop-orders", Actions: []string{"dynamodb:GetItem", "dynamodb:PutItem"}},
		{Type: "@aws.SES", PhysicalName: "example.com", Actions: []string{"ses:SendEmail"}},
	}}
	doc, err := policyDocument(spec, &secretContext{Account: "123456789012", Region: "eu-west-1"})
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		`{"Effect":"Allow","Action":["dynamodb:GetItem","dynamodb:PutItem"],"Resource":"arn:aws:dynamodb:eu-west-1:123456789012:table/shop-orders"}`,
		`{"Effect":"Allow","Action":["ses:SendEmail"],"Resource":"arn:aws:ses:eu-west-1:123456789012:identity/example.com"}`,
	} {
		if !strings.Contains(doc, want) {
			t.Errorf("missing %s in %s", want, doc)
		}
	}
	if _, err := policyDocument(spec, nil); err == nil {
		t.Fatal("no account, no error")
	}
}
