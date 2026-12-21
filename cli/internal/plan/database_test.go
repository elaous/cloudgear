package plan

import (
	"strings"
	"testing"

	"github.com/elaous/cloudgear/cli/internal/jsonx"
	"github.com/elaous/cloudgear/cli/internal/state"
)

const databaseConfig = `project: "p"
provider: "aws"
region: "eu-west-1"
authenticated: "iam"
mailer { provider: "aws" domain: "mail.example.com" region: "eu-central-1" dns { provider: "aws" domain: "mail.example.com" zone: "example.com" } from: "noreply@mail.example.com" }
resource { name: "db.main" type: "@aws.RDS" physical_name: "p-main" dry: false source: "x.ts:1" }
function {
  name: "foo" type: "@aws.Lambda" physical_name: "p-foo" runtime: "nodejs22.x" memory_mb: 256 timeout_s: 10
  source { file: "x.ts" export: "foo" input_type: "T" }
  route { method: "POST" path: "/foo" name: "foo" }
  bundle { path: "build/foo/index.mjs" sha256: "00" }
  permission { resource: "db.main" path: "" action: "secretsmanager:GetSecretValue" }
  permission { resource: "mailer.mail.example.com" path: "" action: "ses:SendEmail" }
  env { key: "OTHER" value: "1" }
  reserved_concurrency: 0
}
`

func functionEntry(t *testing.T, text string) DesiredEntry {
	t.Helper()
	entries, err := DesiredEntries(decodeZoneConfig(t, text), state.New("p", "aws"))
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if e.Kind == "function" {
			return e
		}
	}
	t.Fatal("no function entry")
	return DesiredEntry{}
}

func permissionOf(t *testing.T, e DesiredEntry, typ string) jsonx.Object {
	t.Helper()
	list, _ := e.Spec.MustGet("permissions").(jsonx.Array)
	for _, item := range list {
		if p, ok := item.(jsonx.Object); ok && p.MustGet("type") == jsonx.String(typ) {
			return p
		}
	}
	t.Fatalf("no permission on %s", typ)
	return nil
}

func TestDatabaseAccessReferencesTheDatabaseOutputs(t *testing.T) {
	e := functionEntry(t, databaseConfig)
	key := state.Key("@aws.RDS", "db.main")
	p := permissionOf(t, e, "@aws.RDS")
	for member, output := range map[string]string{"secret_arn": "master_secret_arn", "port": "port", "security_group_ids": "security_group_ids"} {
		if got := p.MustGet(member); got != jsonx.String(OutputReference+key+"#"+output) {
			t.Errorf("%s = %v", member, got)
		}
	}
	env := e.Spec.MustGet("env").(jsonx.Object)
	for name, output := range map[string]string{"CLOUDGEAR_DB_MAIN_HOST": "host", "CLOUDGEAR_DB_MAIN_PORT": "port", "CLOUDGEAR_DB_MAIN_SECRET_ARN": "master_secret_arn"} {
		if got := env.MustGet(name); got != jsonx.String(OutputReference+key+"#"+output) {
			t.Errorf("%s = %v", name, got)
		}
	}
	if !e.Refresh {
		t.Error("the function is not refreshed when the database changes")
	}
	found := false
	for _, dep := range e.Deps {
		found = found || dep == key
	}
	if !found {
		t.Errorf("deps %v lack the database", e.Deps)
	}
}

func TestMailPermissionCarriesTheMailerRegion(t *testing.T) {
	p := permissionOf(t, functionEntry(t, databaseConfig), "@aws.SES")
	if got := p.MustGet("region"); got != jsonx.String("eu-central-1") {
		t.Fatalf("region = %v", got)
	}
}

func TestFunctionWithoutDatabaseAccessGetsNoDatabaseVariables(t *testing.T) {
	text := `project: "p"
provider: "aws"
region: "eu-west-1"
authenticated: "iam"
resource { name: "db.main" type: "@aws.RDS" physical_name: "p-main" dry: false source: "x.ts:1" }
function {
  name: "foo" type: "@aws.Lambda" physical_name: "p-foo" runtime: "nodejs22.x" memory_mb: 256 timeout_s: 10
  source { file: "x.ts" export: "foo" input_type: "T" }
  bundle { path: "build/foo/index.mjs" sha256: "00" }
  reserved_concurrency: 0
}
`
	e := functionEntry(t, text)
	if env := e.Spec.MustGet("env").(jsonx.Object); len(env) != 0 || e.Refresh {
		t.Fatalf("env %v refresh %v", env, e.Refresh)
	}
}

func TestOpenURLFunctionIsUnsignedAndHasNoInvokers(t *testing.T) {
	text := strings.Replace(databaseConfig, "reserved_concurrency: 0", "reserved_concurrency: 0\n  open_url: true", 1)
	text = strings.Replace(text, `authenticated: "iam"`, "authenticated: \"iam\"\ninvoker: \"arn:aws:iam::1:role/x\"", 1)
	spec := functionEntry(t, text).Spec
	auth, _ := spec.Get("auth")
	invokers, _ := spec.Get("invokers")
	if got := jsonx.MarshalCompact(auth); got != `"none"` {
		t.Fatalf("auth %s", got)
	}
	if got := jsonx.MarshalCompact(invokers); got != `[]` {
		t.Fatalf("invokers %s", got)
	}
}
