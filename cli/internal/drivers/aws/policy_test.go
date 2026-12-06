package aws

import (
	"strings"
	"testing"

	"github.com/elaous/cloudgear/cli/internal/config"
)

func binding(service, path, name string, all bool, kms string) config.SecretBinding {
	return config.SecretBinding{SecretRef: config.SecretRef{Service: service, Path: path, Name: name, KMSKey: kms}, Env: "X", All: all}
}

func TestSecretStatementsSSM(t *testing.T) {
	ctx := secretContext{Account: "123456789012", Region: "eu-west-1"}
	statements, err := secretStatements([]config.SecretBinding{binding("ssm", "/app", "db", false, ""), binding("ssm", "/app", "api", false, "")}, ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(statements) != 1 {
		t.Fatalf("%+v", statements)
	}
	s := statements[0]
	resources := s.Resource.([]string)
	if strings.Join(s.Action, ",") != "ssm:GetParameter,ssm:GetParameters" || len(resources) != 2 ||
		resources[0] != "arn:aws:ssm:eu-west-1:123456789012:parameter/app/api" || resources[1] != "arn:aws:ssm:eu-west-1:123456789012:parameter/app/db" {
		t.Fatalf("%+v", s)
	}
}

func TestSecretStatementsAllAndKMS(t *testing.T) {
	ctx := secretContext{Account: "123456789012", Region: "eu-west-1"}
	key := "1234abcd-12ab-34cd-56ef-1234567890ab"
	statements, err := secretStatements([]config.SecretBinding{binding("ssm", "/app", "", true, key), binding("secretsmanager", "prod", "token", false, ""), binding("secretsmanager", "prod", "", true, "")}, ctx)
	if err != nil {
		t.Fatal(err)
	}
	doc := marshalPolicy(statements)
	for _, want := range []string{
		`{"Effect":"Allow","Action":["ssm:GetParameter","ssm:GetParameters"],"Resource":"arn:aws:ssm:eu-west-1:123456789012:parameter/app/*"}`,
		`{"Effect":"Allow","Action":["secretsmanager:GetSecretValue"],"Resource":["arn:aws:secretsmanager:eu-west-1:123456789012:secret:prod/*","arn:aws:secretsmanager:eu-west-1:123456789012:secret:prod/token-??????"]}`,
		`{"Effect":"Allow","Action":["ssm:GetParametersByPath"],"Resource":["arn:aws:ssm:eu-west-1:123456789012:parameter/app","arn:aws:ssm:eu-west-1:123456789012:parameter/app/*"]}`,
		`{"Effect":"Allow","Action":["secretsmanager:ListSecrets"],"Resource":"*"}`,
		`{"Effect":"Allow","Action":["kms:Decrypt"],"Resource":["arn:aws:kms:eu-west-1:123456789012:key/` + key + `"]}`,
	} {
		if !strings.Contains(doc, want) {
			t.Errorf("missing %s in %s", want, doc)
		}
	}
	if strings.Index(doc, "GetParametersByPath") < strings.Index(doc, "GetSecretValue") || strings.Index(doc, "ListSecrets") < strings.Index(doc, "GetParametersByPath") {
		t.Errorf("statement order: %s", doc)
	}
}

func TestSecretStatementsKeyErrors(t *testing.T) {
	ctx := secretContext{Account: "1", Region: "r"}
	for _, key := range []string{"alias/mine", "arn:aws:kms:r:1:alias/mine"} {
		_, err := secretStatements([]config.SecretBinding{binding("ssm", "/a", "b", false, key)}, ctx)
		if err == nil || err.Error() != `kmsKey "`+key+`" must be a key id or ARN; an alias cannot be scoped in IAM` {
			t.Errorf("%s: %v", key, err)
		}
	}
	got, err := secretStatements([]config.SecretBinding{binding("ssm", "/a", "b", false, "arn:aws:kms:r:1:key/abc")}, ctx)
	if err != nil || got[len(got)-1].Resource.([]string)[0] != "arn:aws:kms:r:1:key/abc" {
		t.Fatal(got, err)
	}
}

func TestPolicyDocumentS3AndTracing(t *testing.T) {
	spec := functionSpec{
		Options: []config.KV{{Key: "tracing", Value: "Active"}},
		Permissions: []permissionSpec{
			{Type: "@aws.S3", PhysicalName: "my-bucket", Path: "uploads/", Actions: []string{"s3:GetObject", "s3:ListBucket", "s3:PutObject"}},
			{Type: "@aws.S3", PhysicalName: "other-bucket", Actions: []string{"s3:ListBucket"}},
		},
	}
	doc, err := policyDocument(spec, nil)
	if err != nil {
		t.Fatal(err)
	}
	want := `{"Version":"2012-10-17","Statement":[` +
		`{"Effect":"Allow","Action":["s3:GetObject","s3:PutObject"],"Resource":"arn:aws:s3:::my-bucket/uploads/*"},` +
		`{"Effect":"Allow","Action":["s3:ListBucket"],"Resource":"arn:aws:s3:::my-bucket","Condition":{"StringLike":{"s3:prefix":["uploads/*"]}}},` +
		`{"Effect":"Allow","Action":["s3:ListBucket"],"Resource":"arn:aws:s3:::other-bucket"},` +
		`{"Effect":"Allow","Action":["xray:PutTraceSegments","xray:PutTelemetryRecords"],"Resource":"*"}]}`
	if doc != want {
		t.Fatalf("got  %s\nwant %s", doc, want)
	}
}

func TestPolicyDocumentEventBusNeedsAccount(t *testing.T) {
	spec := functionSpec{Permissions: []permissionSpec{{Type: "@aws.EventBus", PhysicalName: "orders", Actions: []string{"events:PutEvents"}}}}
	if _, err := policyDocument(spec, nil); err == nil || err.Error() != "The account and region are needed to grant a function its event buses" {
		t.Fatal(err)
	}
	doc, err := policyDocument(spec, &secretContext{Account: "123456789012", Region: "eu-west-1"})
	if err != nil || !strings.Contains(doc, `"Resource":"arn:aws:events:eu-west-1:123456789012:event-bus/orders"`) {
		t.Fatal(doc, err)
	}
}

func TestPolicyDocumentErrors(t *testing.T) {
	if _, err := policyDocument(functionSpec{Permissions: []permissionSpec{{Type: "@aws.Kinesis", PhysicalName: "s"}}}, nil); err == nil || err.Error() != "No IAM mapping for permissions on @aws.Kinesis" {
		t.Fatal(err)
	}
	if _, err := policyDocument(functionSpec{Permissions: []permissionSpec{{Type: "@aws.S3", PhysicalName: "Bad_Bucket"}}}, nil); err == nil || !strings.HasPrefix(err.Error(), `Invalid S3 bucket name "Bad_Bucket"`) {
		t.Fatal(err)
	}
	if _, err := policyDocument(functionSpec{Secrets: []config.SecretBinding{binding("ssm", "/a", "b", false, "")}}, nil); err == nil || err.Error() != "The account and region are needed to grant a function its secrets" {
		t.Fatal(err)
	}
}
