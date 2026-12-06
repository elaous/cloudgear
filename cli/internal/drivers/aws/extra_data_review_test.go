package aws

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/aws/aws-sdk-go-v2/service/dynamodb"
	ddbtypes "github.com/aws/aws-sdk-go-v2/service/dynamodb/types"
	"github.com/aws/aws-sdk-go-v2/service/ec2"
	"github.com/aws/aws-sdk-go-v2/service/rds"
	rdstypes "github.com/aws/aws-sdk-go-v2/service/rds/types"
	"github.com/aws/aws-sdk-go-v2/service/route53"
	r53types "github.com/aws/aws-sdk-go-v2/service/route53/types"
	sestypes "github.com/aws/aws-sdk-go-v2/service/sesv2/types"
	"github.com/elaous/cloudgear/cli/internal/apply"
	"github.com/elaous/cloudgear/cli/internal/config"
	"github.com/elaous/cloudgear/cli/internal/state"
)

const importHint = "run cloudgear import to manage it"

func foreignTags() map[string]string {
	return map[string]string{"cloudgear:managed-by": "cloudgear", "cloudgear:project": "other"}
}

func TestAdoptionByNameNeedsCloudgearTags(t *testing.T) {
	t.Run("dynamodb", func(t *testing.T) {
		h := dataHarness(t)
		h.cloud.on["DescribeTable"] = func(any) (any, error) { return tableDescription(ddbtypes.TableStatusActive, true, true), nil }
		h.cloud.on["ListTagsOfResource"] = func(any) (any, error) {
			return &dynamodb.ListTagsOfResourceOutput{Tags: []ddbtypes.Tag{{Key: s("cloudgear:managed-by"), Value: s("cloudgear")}, {Key: s("cloudgear:project"), Value: s("other")}}}, nil
		}
		_, err := dynamoDBDriver{h.c}.Create(context.Background(), ordersEntry(), fakeContext{})
		wantError(t, err, `Table "shop-orders" already exists but cloudgear did not create it for this project; `+importHint)
		h.cloud.on["DescribeTimeToLive"] = func(any) (any, error) { return nil, nil }
		if _, err := (dynamoDBDriver{h.c}).Update(context.Background(), ordersEntry(), state.Entry{}, nil, fakeContext{}); err != nil {
			t.Fatalf("update of a recorded table: %v", err)
		}
	})
	t.Run("route53", func(t *testing.T) {
		h := dataHarness(t)
		h.cloud.on["ListHostedZonesByName"] = func(any) (any, error) {
			return &route53.ListHostedZonesByNameOutput{HostedZones: []r53types.HostedZone{{Id: s("/hostedzone/Z9"), Name: s("example.com.")}}}, nil
		}
		h.cloud.on["ListTagsForResource"] = func(any) (any, error) { return &route53.ListTagsForResourceOutput{}, nil }
		_, err := route53ZoneDriver{h.c}.Create(context.Background(), zoneEntry(), fakeContext{})
		wantError(t, err, importHint)
	})
	t.Run("ses", func(t *testing.T) {
		h := dataHarness(t)
		h.cloud.on["GetEmailIdentity"] = func(any) (any, error) {
			out := identity(true, sestypes.DkimStatusSuccess, "")
			out.Tags = []sestypes.Tag{{Key: s("cloudgear:managed-by"), Value: s("cloudgear")}, {Key: s("cloudgear:project"), Value: s("other")}}
			return out, nil
		}
		_, err := sesDriver{h.c}.Create(context.Background(), mailerEntry(), fakeContext{})
		wantError(t, err, importHint)
		if h.cloud.count("CreateEmailIdentity")+h.dnsCalls() != 0 {
			t.Fatal("touched a foreign identity")
		}
	})
	t.Run("rds instance", func(t *testing.T) {
		h := dataHarness(t)
		h.cloud.on["DescribeDBInstances"] = func(any) (any, error) {
			out := dbInstance("available", "db.t4g.micro", "16.4", true)
			out.DBInstances[0].TagList = rdsTagList(foreignTags())
			return out, nil
		}
		_, err := rdsDriver{h.c}.Create(context.Background(), mainDB(), fakeContext{})
		wantError(t, err, importHint)
	})
	t.Run("rds subnet group", func(t *testing.T) {
		h := dataHarness(t)
		h.cloud.on["DescribeDBInstances"] = func(any) (any, error) { return nil, apiErr("DBInstanceNotFound", "no") }
		h.cloud.on["CreateDBSubnetGroup"] = func(any) (any, error) { return nil, apiErr("DBSubnetGroupAlreadyExists", "yes") }
		h.cloud.on["ListTagsForResource"] = func(any) (any, error) { return &rds.ListTagsForResourceOutput{}, nil }
		_, err := rdsDriver{h.c}.Create(context.Background(), mainDB(), fakeContext{})
		wantError(t, err, `DB subnet group "shop-main" already exists but cloudgear did not create it`)
		if h.cloud.count("CreateDBInstance") != 0 {
			t.Fatal("created an instance in a foreign group")
		}
	})
}

func (h *harness) dnsCalls() int { return len(h.dns.calls) }

func TestFailedWaitAfterCreateKeepsTheName(t *testing.T) {
	partialOf := func(t *testing.T, err error) apply.Outputs {
		t.Helper()
		var partial *apply.PartialError
		if !errors.As(err, &partial) {
			t.Fatalf("not a PartialError: %v", err)
		}
		return partial.Outputs
	}
	t.Run("dynamodb", func(t *testing.T) {
		h := dataHarness(t)
		n := 0
		h.cloud.on["DescribeTable"] = func(any) (any, error) {
			if n++; n == 1 {
				return nil, apiErr("ResourceNotFoundException", "no")
			}
			return nil, apiErr("InternalServerError", "boom")
		}
		_, err := dynamoDBDriver{h.c}.Create(context.Background(), ordersEntry(), fakeContext{})
		if got := outputsMap(partialOf(t, err)); got["name"] != "shop-orders" {
			t.Fatal(got)
		}
	})
	t.Run("rds", func(t *testing.T) {
		h := dataHarness(t)
		n := 0
		h.cloud.on["DescribeDBInstances"] = func(any) (any, error) {
			if n++; n == 1 {
				return nil, apiErr("DBInstanceNotFound", "no")
			}
			return nil, apiErr("InternalFailure", "boom")
		}
		_, err := rdsDriver{h.c}.Create(context.Background(), mainDB(), fakeContext{})
		if got := outputsMap(partialOf(t, err)); got["id"] != "shop-main" {
			t.Fatal(got)
		}
	})
	t.Run("ses", func(t *testing.T) {
		h := dataHarness(t)
		n := 0
		h.cloud.on["GetEmailIdentity"] = func(any) (any, error) {
			if n++; n == 1 {
				return nil, apiErr("NotFoundException", "no")
			}
			return nil, apiErr("InternalFailure", "boom")
		}
		_, err := sesDriver{h.c}.Create(context.Background(), mailerEntry(), fakeContext{})
		if got := outputsMap(partialOf(t, err)); got["identity"] != "example.com" {
			t.Fatal(got)
		}
	})
}

func TestSESWithoutADNSProviderDoesNotWaitForVerification(t *testing.T) {
	h := dataHarness(t)
	n := 0
	h.cloud.on["GetEmailIdentity"] = func(any) (any, error) {
		if n++; n == 1 {
			return nil, apiErr("NotFoundException", "no")
		}
		return identity(false, sestypes.DkimStatusPending, ""), nil
	}
	entry := mailerEntry()
	entry.Spec = entry.Spec.Set("dns_provider", str("")).Set("dns_zone", str(""))
	out, err := sesDriver{h.c}.Create(context.Background(), entry, fakeContext{})
	if err != nil {
		t.Fatal(err)
	}
	if got := outputsMap(out); got["status"] != "pending" || got["dkim_tokens"] != "t1,t2,t3" {
		t.Fatal(got)
	}
	if n != 2 || len(h.dns.records) != 0 {
		t.Fatalf("%d lookups, %d records", n, len(h.dns.records))
	}
}

func TestRDSRefusesAnotherNetworkAndReportsTheLiveOne(t *testing.T) {
	h := dataHarness(t)
	h.cloud.on["DescribeDBInstances"] = func(any) (any, error) {
		out := dbInstance("available", "db.t4g.micro", "16.4", true)
		out.DBInstances[0].DBSubnetGroup.VpcId = s("vpc-old")
		return out, nil
	}
	_, err := rdsDriver{h.c}.Update(context.Background(), mainDB(), state.Entry{}, nil, fakeContext{})
	wantError(t, err, `it runs in vpc-old (config: vpc-1)`)

	h = dataHarness(t)
	h.cloud.on["DescribeDBInstances"] = func(any) (any, error) {
		out := dbInstance("available", "db.t4g.micro", "16.4", true)
		out.DBInstances[0].VpcSecurityGroups = []rdstypes.VpcSecurityGroupMembership{{VpcSecurityGroupId: s("sg-other")}}
		return out, nil
	}
	_, err = rdsDriver{h.c}.Update(context.Background(), mainDB(), state.Entry{}, nil, fakeContext{})
	wantError(t, err, `its security groups are sg-other (config: sg-default)`)

	h = dataHarness(t)
	h.cloud.on["DescribeDBInstances"] = func(any) (any, error) {
		out := dbInstance("available", "db.t4g.micro", "16.4", true)
		out.DBInstances[0].DBSubnetGroup.Subnets = []rdstypes.Subnet{{SubnetIdentifier: s("subnet-y")}, {SubnetIdentifier: s("subnet-x")}}
		return out, nil
	}
	out, err := rdsDriver{h.c}.Update(context.Background(), mainDB(), state.Entry{}, nil, fakeContext{})
	if err != nil {
		t.Fatal(err)
	}
	if got := outputsMap(out); got["subnet_ids"] != "subnet-x,subnet-y" || got["vpc_id"] != "vpc-1" || got["security_group_ids"] != "sg-default" {
		t.Fatal(got)
	}
}

func TestRDSDeleteStopsWaitingForASettleWhenCanceled(t *testing.T) {
	h := dataHarness(t)
	h.cloud.on["DescribeDBInstances"] = func(any) (any, error) { return dbInstance("modifying", "db.t4g.micro", "16.4", true), nil }
	ctx, cancel := context.WithCancel(context.Background())
	h.c.sleepFor = func(context.Context, time.Duration) error { cancel(); return ctx.Err() }
	err := rdsDriver{h.c}.Delete(ctx, stateOf(mainDB("allow_destroy", "true"), nil), fakeContext{})
	if !errors.Is(err, context.Canceled) || h.cloud.count("DeleteDBInstance") != 0 {
		t.Fatalf("%v, %s", err, h.cloud.callList())
	}
}

func TestRDSDeleteRestoresProtectionWhenTheDeleteFails(t *testing.T) {
	h := dataHarness(t)
	h.cloud.on["DescribeDBInstances"] = func(any) (any, error) { return dbInstance("available", "db.t4g.micro", "16.4", true), nil }
	h.cloud.on["DeleteDBInstance"] = func(any) (any, error) { return nil, apiErr("InvalidDBInstanceState", "busy") }
	err := rdsDriver{h.c}.Delete(context.Background(), stateOf(mainDB("allow_destroy", "true"), nil), fakeContext{})
	wantError(t, err, "busy")
	if h.cloud.count("ModifyDBInstance") != 2 || !*h.cloud.input("ModifyDBInstance", 1).(*rds.ModifyDBInstanceInput).DeletionProtection {
		t.Fatalf("calls %s", h.cloud.callList())
	}
}

func TestRDSDeleteLeavesAStuckSubnetGroupBehind(t *testing.T) {
	h := dataHarness(t)
	h.cloud.on["DescribeDBInstances"] = func(any) (any, error) { return nil, apiErr("DBInstanceNotFound", "gone") }
	h.cloud.on["DeleteDBSubnetGroup"] = func(any) (any, error) { return nil, apiErr("InvalidDBSubnetGroupStateFault", "in use") }
	if err := (rdsDriver{h.c}).Delete(context.Background(), stateOf(mainDB("allow_destroy", "true"), nil), fakeContext{}); err != nil {
		t.Fatal(err)
	}
	if h.cloud.count("DeleteDBSubnetGroup") != rdsGroupAttempts+1 || !strings.Contains(strings.Join(h.logs, "\n"), "left DB subnet group shop-main in place") {
		t.Fatalf("%d tries, logs %v", h.cloud.count("DeleteDBSubnetGroup"), h.logs)
	}
}

func TestRDSModifyWaitsForTheChangeToStartAndFinish(t *testing.T) {
	h := dataHarness(t)
	n := 0
	h.cloud.on["DescribeDBInstances"] = func(any) (any, error) {
		if h.cloud.count("ModifyDBInstance") == 0 {
			return dbInstance("available", "db.t4g.micro", "16.4", true), nil
		}
		n++
		switch n {
		case 1:
			return dbInstance("available", "db.t4g.micro", "16.4", true), nil
		case 2:
			return dbInstance("modifying", "db.t4g.micro", "16.4", true), nil
		}
		return dbInstance("available", "db.t4g.medium", "16.4", true), nil
	}
	out, err := rdsDriver{h.c}.Update(context.Background(), mainDB("size", "medium"), state.Entry{}, nil, fakeContext{})
	if err != nil {
		t.Fatal(err)
	}
	if got := outputsMap(out); got["id"] != "shop-main" || n != 3 {
		t.Fatalf("%v after %d lookups", got, n)
	}
}

func TestRoute53ZoneProtectRefusesWhileRecordsRemain(t *testing.T) {
	h := dataHarness(t)
	current := stateOf(zoneEntry(), apply.Out("zone_id", "Z1"))
	h.cloud.on["ListResourceRecordSets"] = recordSets(
		r53types.ResourceRecordSet{Name: s("example.com."), Type: r53types.RRTypeNs},
		r53types.ResourceRecordSet{Name: s("example.com."), Type: r53types.RRTypeSoa},
	)
	if reason := (route53ZoneDriver{h.c}).Protect(current); reason != "" {
		t.Fatal(reason)
	}
	h.cloud.on["ListResourceRecordSets"] = recordSets(r53types.ResourceRecordSet{Name: s("www.example.com."), Type: r53types.RRTypeCname})
	if reason := (route53ZoneDriver{h.c}).Protect(current); !strings.Contains(reason, `Refusing to delete hosted zone "example.com"`) {
		t.Fatal(reason)
	}
}

func TestDynamoDBTTLLimitIsModeled(t *testing.T) {
	h := dataHarness(t)
	h.cloud.on["DescribeTable"] = func(any) (any, error) { return tableDescription(ddbtypes.TableStatusActive, true, true), nil }
	enabled := true
	h.cloud.on["DescribeTimeToLive"] = func(any) (any, error) {
		status := ddbtypes.TimeToLiveStatusDisabled
		if enabled {
			status = ddbtypes.TimeToLiveStatusEnabled
		}
		return &dynamodb.DescribeTimeToLiveOutput{TimeToLiveDescription: &ddbtypes.TimeToLiveDescription{TimeToLiveStatus: status, AttributeName: s("old")}}, nil
	}
	changes := 0
	h.cloud.on["UpdateTimeToLive"] = func(in any) (any, error) {
		if changes++; changes > 1 {
			return nil, apiErr("ValidationException", "Time to live has been modified multiple times within a fixed interval")
		}
		enabled = *in.(*dynamodb.UpdateTimeToLiveInput).TimeToLiveSpecification.Enabled
		return nil, nil
	}
	d := dynamoDBDriver{h.c}
	if _, err := d.Update(context.Background(), ordersEntry(), state.Entry{}, nil, fakeContext{}); err != nil {
		t.Fatalf("removal: %v", err)
	}
	// Enabling the new attribute right after would be the second change inside the hour.
	_, err := d.Update(context.Background(), ordersEntry("ttl_attribute", "new"), state.Entry{}, nil, fakeContext{})
	if err == nil || changes != 2 {
		t.Fatalf("changes %d, err %v", changes, err)
	}
}

func databaseSpec() functionSpec {
	return functionSpec{
		PhysicalName: "shop-foo", Options: []config.KV{{Key: "vpc", Value: "default"}},
		Permissions: []permissionSpec{{
			Type: "@aws.RDS", PhysicalName: "shop-main", Actions: []string{"secretsmanager:GetSecretValue"},
			SecretARN: "@output:@aws.RDS/db.main#master_secret_arn", Port: "@output:@aws.RDS/db.main#port", SecurityGroups: "@output:@aws.RDS/db.main#security_group_ids",
		}},
	}
}

func databaseContext() fakeContext {
	return fakeContext{{Key: "@aws.RDS/db.main", Outputs: apply.Out("master_secret_arn", "arn:secret", "port", "5432", "security_group_ids", "sg-db1,sg-db2")}}
}

func TestFunctionDatabaseAccessResolvesOutputs(t *testing.T) {
	spec, err := resolveDatabases(databaseSpec(), databaseContext())
	if err != nil {
		t.Fatal(err)
	}
	if p := spec.Permissions[0]; p.SecretARN != "arn:secret" || p.Port != "5432" || p.SecurityGroups != "sg-db1,sg-db2" {
		t.Fatalf("%+v", p)
	}
	if _, err := resolveDatabases(databaseSpec(), fakeContext{}); err == nil || !strings.Contains(err.Error(), "apply it first") {
		t.Fatalf("%v", err)
	}
	doc, err := policyDocument(spec, nil)
	if err != nil || !strings.Contains(doc, `{"Effect":"Allow","Action":["secretsmanager:GetSecretValue"],"Resource":"arn:secret"}`) {
		t.Fatalf("%s %v", doc, err)
	}
	bad := spec
	bad.Permissions = []permissionSpec{{Type: "@aws.RDS", PhysicalName: "shop-main", Actions: []string{"secretsmanager:*"}, SecretARN: "arn:secret"}}
	if _, err := policyDocument(bad, nil); err == nil || !strings.Contains(err.Error(), "only secretsmanager:GetSecretValue is granted") {
		t.Fatalf("%v", err)
	}
}

func TestFunctionDatabaseAccessOpensTheDatabasePort(t *testing.T) {
	h := dataHarness(t)
	spec, err := resolveDatabases(databaseSpec(), databaseContext())
	if err != nil {
		t.Fatal(err)
	}
	if err := (lambdaDriver{h.c}).allowDatabases(context.Background(), spec); err != nil {
		t.Fatal(err)
	}
	if h.cloud.count("AuthorizeSecurityGroupIngress") != 2 {
		t.Fatal(h.cloud.callList())
	}
	in := h.cloud.input("AuthorizeSecurityGroupIngress", 1).(*ec2.AuthorizeSecurityGroupIngressInput)
	rule := in.IpPermissions[0]
	if *in.GroupId != "sg-db2" || *rule.IpProtocol != "tcp" || *rule.FromPort != 5432 || *rule.ToPort != 5432 || *rule.UserIdGroupPairs[0].GroupId != "sg-default" {
		t.Fatalf("%+v", in)
	}
}

func TestFunctionDatabaseAccessToleratesExistingRulesAndNeedsAVPC(t *testing.T) {
	h := dataHarness(t)
	h.cloud.on["AuthorizeSecurityGroupIngress"] = func(any) (any, error) { return nil, apiErr("InvalidPermission.Duplicate", "exists") }
	spec, _ := resolveDatabases(databaseSpec(), databaseContext())
	if err := (lambdaDriver{h.c}).allowDatabases(context.Background(), spec); err != nil {
		t.Fatal(err)
	}
	spec.Options = nil
	wantError(t, lambdaDriver{h.c}.allowDatabases(context.Background(), spec), "runs outside a VPC")
}

func TestMailAccessUsesTheMailerRegion(t *testing.T) {
	spec := functionSpec{Permissions: []permissionSpec{{Type: "@aws.SES", PhysicalName: "example.com", Region: "eu-central-1", Actions: []string{"ses:SendEmail"}}}}
	doc, err := policyDocument(spec, &secretContext{Account: "123456789012", Region: "eu-west-1"})
	if err != nil || !strings.Contains(doc, "arn:aws:ses:eu-central-1:123456789012:identity/example.com") {
		t.Fatalf("%s %v", doc, err)
	}
}
