package pkg_test

import (
	"strings"
	"testing"

	"github.com/elaous/cloudgear/pkg/database"
	"github.com/elaous/cloudgear/pkg/iam"
	"github.com/elaous/cloudgear/pkg/instance"
	"github.com/elaous/cloudgear/pkg/network"
	"github.com/elaous/cloudgear/pkg/registry"
	"github.com/elaous/cloudgear/pkg/stream"
)

func TestDeclarationConstants(t *testing.T) {
	if strings.Join(instance.Sizes, ",") != "micro,small,medium" || instance.MaxUserDataBytes != 16384 {
		t.Error("instance constants")
	}
	if network.MaxSubnets != 16 || network.MaxSecurityGroups != 5 {
		t.Error("network constants")
	}
	if registry.DefaultKeepUntaggedDays != 14 || stream.DefaultShards != 1 || stream.DefaultRetentionHours != 24 || iam.MaxPolicyChars != 10240 {
		t.Error("defaults")
	}
	if strings.Join(database.Providers, ",") != "neon,aws" || len(database.PostgresVersions) != 4 {
		t.Error("database constants")
	}
}

func TestUserDataLimitCountsBytes(t *testing.T) {
	if _, err := instance.New("aws", "web", instance.WithUserData(strings.Repeat("a", instance.MaxUserDataBytes))); err != nil {
		t.Fatal(err)
	}
	_, err := instance.New("aws", "web", instance.WithUserData(strings.Repeat("a", instance.MaxUserDataBytes+1)))
	if err == nil || err.Error() != "userData is over 16384 bytes" {
		t.Errorf("one byte over: %v", err)
	}
	if _, err := instance.New("aws", "web", instance.WithUserData(strings.Repeat("é", 8193))); err == nil {
		t.Error("multi-byte text is counted in bytes")
	}
}

func TestPolicyDocumentLimitCountsCompactJSON(t *testing.T) {
	statement := func(padding int) map[string]any {
		return map[string]any{"Effect": "Allow", "Action": "s3:GetObject", "Resource": strings.Repeat("a", padding)}
	}
	document := func(padding int) iam.Document {
		return iam.Document{"Version": "2012-10-17", "Statement": statement(padding)}
	}
	base := len(`{"Version":"2012-10-17","Statement":{"Action":"s3:GetObject","Effect":"Allow","Resource":""}}`)
	if err := iam.AssertPolicyDocument(document(iam.MaxPolicyChars-base), "p"); err != nil {
		t.Errorf("at the limit: %v", err)
	}
	err := iam.AssertPolicyDocument(document(iam.MaxPolicyChars-base+1), "p")
	if err == nil || err.Error() != "The document of p is over IAM's 10240 characters" {
		t.Errorf("one over: %v", err)
	}
}

func TestOptionsAreRecorded(t *testing.T) {
	got, err := registry.New("aws", "app", registry.WithKeepUntaggedForever())
	if err != nil || !got.Options.KeepUntaggedForever || got.Options.KeepUntaggedDays != nil {
		t.Errorf("forever: %+v %v", got, err)
	}
	got, err = registry.New("aws", "app", registry.WithKeepUntaggedForever(), registry.WithKeepUntaggedDays(7))
	if err != nil || got.Options.KeepUntaggedForever || *got.Options.KeepUntaggedDays != 7 {
		t.Errorf("last option wins: %+v %v", got, err)
	}
	vpc, err := network.New("aws", network.WithVPC("vpc-01234567"))
	if err != nil {
		t.Fatal(err)
	}
	box, err := instance.New("aws", "web", instance.WithNetwork(vpc), instance.WithSize("small"))
	if err != nil || box.Options.Network != vpc || *box.Options.Size != "small" || box.Provider != "aws" || box.Name != "web" {
		t.Errorf("instance: %+v %v", box, err)
	}
	policy, err := iam.New("aws", iam.Options{Name: "reader", Document: iam.Document{"Version": "2012-10-17", "Statement": map[string]any{"Effect": "Allow", "Action": "s3:*", "Resource": "x"}}})
	if err != nil || policy.Name() != "reader" || policy.Document()["Version"] != "2012-10-17" {
		t.Errorf("policy: %+v %v", policy, err)
	}
}

func TestPolicyLimitCountsSeparatorsAsOneCharacter(t *testing.T) {
	document := func(padding int) iam.Document {
		return iam.Document{"Version": "2012-10-17", "Statement": map[string]any{"Effect": "Allow", "Action": "s3:GetObject", "Resource": "\u2028" + strings.Repeat("a", padding)}}
	}
	base := len(`{"Version":"2012-10-17","Statement":{"Action":"s3:GetObject","Effect":"Allow","Resource":""}}`) + 1
	if err := iam.AssertPolicyDocument(document(iam.MaxPolicyChars-base), "p"); err != nil {
		t.Errorf("at the limit: %v", err)
	}
	if err := iam.AssertPolicyDocument(document(iam.MaxPolicyChars-base+1), "p"); err == nil {
		t.Error("one over the limit")
	}
}
