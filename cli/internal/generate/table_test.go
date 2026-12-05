package generate

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/elaous/cloudgear/cli/internal/analyze/tsfront"
	"github.com/elaous/cloudgear/cli/internal/config"
	"github.com/elaous/cloudgear/cli/internal/plan"
	"github.com/elaous/cloudgear/cli/internal/prototxt"
	"github.com/elaous/cloudgear/cli/internal/state"
)

func TestTableIsAResourceWithAnEnvVarAndPermissions(t *testing.T) {
	source, err := os.ReadFile("testdata/table/app.ts")
	if err != nil {
		t.Fatal(err)
	}
	text, err := generateTableApp(t, string(source))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		`name: "table.orders"`, `type: "@aws.DynamoDB"`, `physical_name: "zone-orders"`,
		`key: "partition_key"`, `value: "customer"`, `key: "ttl_attribute"`, `key: "allow_destroy"`,
		`key: "CLOUDGEAR_TABLE_ORDERS"`, `value_from: "table.orders"`,
		`action: "dynamodb:Query"`, `action: "dynamodb:PutItem"`, `name: "table.unused-table"`,
	} {
		if !strings.Contains(text, want) {
			t.Errorf("missing %q in:\n%s", want, text)
		}
	}
	if strings.Contains(text, "CLOUDGEAR_TABLE_UNUSED_TABLE") {
		t.Errorf("a table no function uses gets no environment variable:\n%s", text)
	}
	cfg, err := config.Decode(text)
	if err != nil {
		t.Fatal(err)
	}
	actions, err := plan.Plan(cfg, state.New("zone", "aws"))
	if err != nil {
		t.Fatal(err)
	}
	formatted := plan.Format(actions)
	if !strings.Contains(formatted, "@aws.DynamoDB") {
		t.Fatalf("the plan has no table:\n%s", formatted)
	}
	table, function := strings.Index(formatted, "table.orders"), strings.Index(formatted, "place")
	if table < 0 || function < 0 || table > function {
		t.Fatalf("the table must be created before the function that uses it:\n%s", formatted)
	}
}

func TestTableDeclarationsAreChecked(t *testing.T) {
	header := "import { FunctionRouter } from \"@cloudgear/functions\";\nimport { Table } from \"@cloudgear/table\";\n"
	footer := "\nexport async function f() { return {}; }\nnew FunctionRouter(\"aws\").url(\"GET\", \"/f\", f);\n"
	cases := map[string]struct{ body, want string }{
		"no options":     {`const t = new Table("aws", "t");`, "needs options"},
		"no partition":   {`const t = new Table("aws", "t", { sortKey: "s" });`, "needs a partitionKey"},
		"bad name":       {`const t = new Table("aws", "1t", { partitionKey: "id" });`, `Invalid table name "1t"`},
		"same keys":      {`const t = new Table("aws", "t", { partitionKey: "id", sortKey: "id" });`, "is the partition key"},
		"sort type":      {`const t = new Table("aws", "t", { partitionKey: "id", sortKeyType: "number" });`, "sortKeyType needs a sortKey"},
		"key type":       {`const t = new Table("aws", "t", { partitionKey: "id", partitionKeyType: "date" });`, `Unsupported key type "date"`},
		"ttl is key":     {`const t = new Table("aws", "t", { partitionKey: "id", ttlAttribute: "id" });`, "is a key"},
		"unknown option": {`const t = new Table("aws", "t", { partitionKey: "id", colour: "red" });`, "colour"},
		"empty sort key": {`const t = new Table("aws", "t", { partitionKey: "id", sortKey: "" });`, `Invalid sort key`},
		"empty ttl":      {`const t = new Table("aws", "t", { partitionKey: "id", ttlAttribute: "" });`, `Invalid ttl attribute`},
		"empty type":     {`const t = new Table("aws", "t", { partitionKey: "id", partitionKeyType: "" });`, `Unsupported key type ""`},
		"bad region":     {`const t = new Table("aws", "t", { partitionKey: "id", region: "nowhere" });`, "not an AWS region"},
		"other region":   {`const t = new Table("aws", "t", { partitionKey: "id", region: "ap-south-1" });`, "router region"},
		"not a variable": {`new Table("aws", "t", { partitionKey: "id" });`, "assign new Table"},
		"duplicate":      {"const a = new Table(\"aws\", \"t\", { partitionKey: \"id\" });\nconst b = new Table(\"aws\", \"t\", { partitionKey: \"id\" });", "declare each table once"},
		"env var clash":  {"const a = new Table(\"aws\", \"my-t\", { partitionKey: \"id\" });\nconst b = new Table(\"aws\", \"my_t\", { partitionKey: \"id\" });", "same env var"},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			if _, err := generateTableApp(t, header+c.body+footer); err == nil || !strings.Contains(err.Error(), c.want) {
				t.Fatalf("got %v, want %q", err, c.want)
			}
		})
	}
}

func generateTableApp(t *testing.T, source string) (string, error) {
	t.Helper()
	root, err := filepath.Abs("../../..")
	if err != nil {
		t.Fatal(err)
	}
	dir, err := os.MkdirTemp(filepath.Join(root, "cli/internal/generate/testdata"), "tmp-table-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	entry := filepath.Join(dir, "app.ts")
	if err := os.WriteFile(entry, []byte(source), 0o644); err != nil {
		t.Fatal(err)
	}
	p := tsfront.NewProject()
	p.Root = root
	project := "zone"
	res, err := Generate(p, root, Options{
		Entry: entry, ConfigPath: filepath.Join(dir, "cloudgear.prototxt"), BuildDir: filepath.Join(dir, "build"), Project: &project,
		Bundle: func(name, outDir string, spec BundleSpec) (string, string, error) {
			return filepath.Join(outDir, name, "index.mjs"), "<hash>", nil
		},
	})
	if err != nil {
		return "", err
	}
	return prototxt.Encode(res.Config, Header), nil
}
