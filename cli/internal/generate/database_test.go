package generate

import (
	"strings"
	"testing"

	"github.com/elaous/cloudgear/cli/internal/config"
	"github.com/elaous/cloudgear/cli/internal/plan"
	"github.com/elaous/cloudgear/cli/internal/state"
)

const databaseHeader = "import { FunctionRouter } from \"@cloudgear/functions\";\nimport { Database } from \"@cloudgear/database\";\nimport { Network } from \"@cloudgear/network\";\n"
const databaseFooter = "\nexport async function f() { return {}; }\nnew FunctionRouter(\"aws\").url(\"GET\", \"/f\", f);\n"

func TestAwsDatabaseIsAnRDSResource(t *testing.T) {
	text, err := generateTableApp(t, databaseHeader+`new Database("aws", "main", { postgres: 16, size: "small", allowDestroy: true });
new Database("neon", "analytics");`+databaseFooter)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		`name: "db.main"`, `type: "@aws.RDS"`, `physical_name: "zone-main"`, `key: "pg_version"`, `value: "16"`,
		`key: "size"`, `value: "small"`, `key: "vpc"`, `value: "default"`, `key: "allow_destroy"`, `type: "@neon.Database"`,
	} {
		if !strings.Contains(text, want) {
			t.Errorf("missing %q in:\n%s", want, text)
		}
	}
	cfg, err := config.Decode(text)
	if err != nil {
		t.Fatal(err)
	}
	actions, err := plan.Plan(cfg, state.New("zone", "aws"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(plan.Format(actions), "@aws.RDS") {
		t.Fatalf("the plan has no RDS instance:\n%s", plan.Format(actions))
	}
}

func TestAwsDatabaseUsesTheDeclaredNetwork(t *testing.T) {
	text, err := generateTableApp(t, databaseHeader+`const vpc = new Network("aws", { vpc: "vpc-0123456789abcdef0", subnets: ["subnet-0123456789abcdef0", "subnet-1123456789abcdef0"] });
new Database("aws", "main", { network: vpc });`+databaseFooter)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(text, `value: "vpc-0123456789abcdef0"`) {
		t.Errorf("the declared VPC is not used:\n%s", text)
	}
}

func TestAwsDatabaseDeclarationsAreChecked(t *testing.T) {
	cases := map[string]struct{ body, want string }{
		"name":         {`new Database("aws", "1main");`, `Invalid database name "1main"`},
		"upper case":   {`new Database("aws", "Main");`, "Invalid database name"},
		"double dash":  {`new Database("aws", "a--b");`, "Invalid database name"},
		"size":         {`new Database("aws", "main", { size: "huge" });`, "Unsupported database size"},
		"pg version":   {`new Database("aws", "main", { postgres: 12 });`, "Unsupported Postgres version"},
		"neon region":  {`new Database("aws", "main", { region: "aws-us-east-1" });`, `unknown Database option "region"`},
		"neon size":    {`new Database("neon", "main", { size: "small" });`, `unknown Database option "size"`},
		"other source": {`new Database("gcp", "main");`, `provider must be "neon"`},
		"duplicate":    {"new Database(\"aws\", \"main\");\nnew Database(\"aws\", \"main\");", "declare each database once"},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			if _, err := generateTableApp(t, databaseHeader+c.body+databaseFooter); err == nil || !strings.Contains(err.Error(), c.want) {
				t.Fatalf("got %v, want %q", err, c.want)
			}
		})
	}
}
