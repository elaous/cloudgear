package permissions

import (
	"strings"
	"testing"

	"github.com/elaous/cloudgear/cli/internal/jsonx"
	"github.com/elaous/cloudgear/cli/internal/plan"
	"github.com/elaous/cloudgear/cli/internal/state"
)

func spec(permission jsonx.Object, secrets jsonx.Array) jsonx.Object {
	return jsonx.Object{{Key: "permissions", Value: jsonx.Array{permission}}, {Key: "secrets", Value: secrets}}
}

func format(t *testing.T, current, desired jsonx.Object) string {
	t.Helper()
	action := plan.Action{Op: plan.Update, Kind: "function", Type: "@aws.Lambda", Name: "f", Desired: &plan.DesiredEntry{Spec: desired}, Current: &state.Entry{Spec: current}}
	text, err := Format([]plan.Action{action})
	if err != nil {
		t.Fatal(err)
	}
	return text
}

// A state entry that lacks a field reads as "undefined" in the TypeScript's keys, so it differs from an empty value.
func TestMissingFieldsAreNotEmptyValues(t *testing.T) {
	actions := jsonx.Array{jsonx.String("s3:PutObject")}
	old := jsonx.Object{{Key: "type", Value: jsonx.String("@aws.S3")}, {Key: "physical_name", Value: jsonx.String("b")}, {Key: "actions", Value: actions}}
	now := jsonx.Object{{Key: "type", Value: jsonx.String("@aws.S3")}, {Key: "physical_name", Value: jsonx.String("b")}, {Key: "path", Value: jsonx.String("")}, {Key: "actions", Value: actions}}
	text := format(t, spec(old, nil), spec(now, nil))
	if !strings.Contains(text, "    + @aws.S3 b: s3:PutObject") || !strings.Contains(text, "    - @aws.S3 b: s3:PutObject") {
		t.Fatalf("%s", text)
	}
}

func TestSecretEnvChangesReadLikeTheTypeScript(t *testing.T) {
	permission := jsonx.Object{{Key: "type", Value: jsonx.String("@aws.S3")}, {Key: "physical_name", Value: jsonx.String("b")}, {Key: "path", Value: jsonx.String("")}, {Key: "actions", Value: jsonx.Array{}}}
	secret := func(env jsonx.Value) jsonx.Array {
		o := jsonx.Object{{Key: "service", Value: jsonx.String("ssm")}, {Key: "path", Value: jsonx.String("/a")}, {Key: "name", Value: jsonx.String("N")}}
		if env != nil {
			o = append(o, jsonx.Member{Key: "env", Value: env})
		}
		return jsonx.Array{o}
	}
	text := format(t, spec(permission, secret(jsonx.Null{})), spec(permission, secret(jsonx.String("X"))))
	if !strings.Contains(text, "secret ssm /a/N as X ( -> X)") {
		t.Fatalf("null to a value: %s", text)
	}
	text = format(t, spec(permission, secret(jsonx.Number("1"))), spec(permission, secret(jsonx.String("1"))))
	if !strings.Contains(text, "(1 -> 1)") {
		t.Fatalf("a number and a string are different: %s", text)
	}
	text = format(t, spec(permission, secret(nil)), spec(permission, secret(jsonx.Null{})))
	if !strings.Contains(text, "( -> )") {
		t.Fatalf("missing to null: %s", text)
	}
}
