package generate

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/elaous/cloudgear/cli/internal/analyze/tsfront"
	"github.com/elaous/cloudgear/cli/internal/config"
	"github.com/elaous/cloudgear/cli/internal/jsonx"
	"github.com/elaous/cloudgear/cli/internal/plan"
	"github.com/elaous/cloudgear/cli/internal/prototxt"
	"github.com/elaous/cloudgear/cli/internal/state"
	"os"
)

func TestMailerIsDeclaredAndPermitted(t *testing.T) {
	root, err := filepath.Abs("../../..")
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	p := tsfront.NewProject()
	p.Root = root
	project := "mail"
	res, err := Generate(p, root, Options{
		Entry:      filepath.Join(root, "cli/internal/generate/testdata/mailer/app.ts"),
		ConfigPath: filepath.Join(dir, "cloudgear.prototxt"),
		BuildDir:   filepath.Join(dir, "build"),
		Project:    &project,
		Bundle: func(name, outDir string, spec BundleSpec) (string, string, error) {
			return filepath.Join(outDir, name, "index.mjs"), "<hash>", nil
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	text := prototxt.Encode(res.Config, Header)
	for _, want := range []string{
		"mailer {", `domain: "example.com"`, `from: "hello@example.com"`,
		`mail_from_subdomain: "bounce"`, `dmarc_policy: "quarantine"`,
		`resource: "mailer.example.com"`, `action: "ses:SendEmail"`,
	} {
		if !strings.Contains(text, want) {
			t.Errorf("missing %q in:\n%s", want, text)
		}
	}

	cfg, err := config.Decode(text)
	if err != nil {
		t.Fatal(err)
	}
	actions, err := plan.Plan(cfg, state.New("mail", "aws"))
	if err != nil {
		t.Fatal(err)
	}
	formatted := plan.Format(actions)
	if !strings.Contains(formatted, "@aws.SES") || !strings.Contains(formatted, "example.com") {
		t.Errorf("the plan has no SES identity:\n%s", formatted)
	}
}

func TestMailerDeclarationsAreChecked(t *testing.T) {
	root, err := filepath.Abs("../../..")
	if err != nil {
		t.Fatal(err)
	}
	header := "import { FunctionRouter } from \"@cloudgear/functions\";\nimport { DNS } from \"@cloudgear/dns\";\nimport { Mailer } from \"@cloudgear/mail\";\n"
	footer := "\nexport async function f() { return {}; }\nnew FunctionRouter(\"aws\").url(\"GET\", \"/f\", f);\n"
	cases := map[string]struct{ body, want string }{
		"sender off the domain": {`const dns = new DNS("aws", "example.com");
const m = new Mailer("aws", dns, { from: "me@other.org" });`, "not on the domain"},
		"wildcard": {`const dns = new DNS("aws", "*.example.com");
const m = new Mailer("aws", dns);`, "wildcard"},
		"bad subdomain": {`const dns = new DNS("aws", "example.com");
const m = new Mailer("aws", dns, { mailFromSubdomain: "Bad.Sub" });`, "mail-from subdomain"},
		"bad dmarc": {`const dns = new DNS("aws", "example.com");
const m = new Mailer("aws", dns, { dmarcPolicy: "maybe" });`, "DMARC"},
		"bad configuration set": {`const dns = new DNS("aws", "example.com");
const m = new Mailer("aws", dns, { configurationSet: "bad name" });`, "configuration set"},
		"invalid provider": {`const dns = new DNS("aws", "example.com");
const m = new Mailer("gcp", dns);`, `Mailer provider must be "aws"`},
		"invalid region": {`const dns = new DNS("aws", "example.com");
const m = new Mailer("aws", dns, { region: "nowhere" });`, "not an AWS region"},
		"unknown option": {`const dns = new DNS("aws", "example.com");
const m = new Mailer("aws", dns, { colour: "red" });`, "colour"},
		"duplicate domain": {`const dns = new DNS("aws", "example.com");
const a = new Mailer("aws", dns);
const b = new Mailer("aws", dns);`, "example.com"},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			dir, err := os.MkdirTemp(filepath.Join(root, "cli/internal/generate/testdata"), "tmp-mailer-")
			if err != nil {
				t.Fatal(err)
			}
			defer os.RemoveAll(dir)
			entry := filepath.Join(dir, "app.ts")
			if err := os.WriteFile(entry, []byte(header+c.body+footer), 0o644); err != nil {
				t.Fatal(err)
			}
			p := tsfront.NewProject()
			p.Root = root
			project := "mail"
			_, err = Generate(p, root, Options{
				Entry: entry, ConfigPath: filepath.Join(dir, "cloudgear.prototxt"), BuildDir: filepath.Join(dir, "build"), Project: &project,
				Bundle: func(name, outDir string, spec BundleSpec) (string, string, error) {
					return filepath.Join(outDir, name, "index.mjs"), "<hash>", nil
				},
			})
			if err == nil || !strings.Contains(err.Error(), c.want) {
				t.Fatalf("got %v, want an error containing %q", err, c.want)
			}
		})
	}
}

func TestMailerBlockDecodesWithTokenAndRegion(t *testing.T) {
	cfg, err := config.Decode(`project: "p"
provider: "aws"
mailer {
  provider: "aws"
  domain: "example.com"
  dns { provider: "aws" domain: "example.com" zone: "example.com" token { provider: "aws" service: "ssm" path: "/x" name: "T" } }
  from: "noreply@example.com"
  region: "eu-west-1"
}
`)
	if err != nil {
		t.Fatal(err)
	}
	m := cfg.Mailer[0]
	if m.Region != "eu-west-1" || m.DNS.Token == nil || m.DNS.Token.Name != "T" {
		t.Fatalf("decoded %+v", m)
	}
	entries, err := plan.DesiredEntries(cfg, state.New("p", "aws"))
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if e.Type == "@aws.SES" && strings.Contains(string(jsonx.MarshalCompact(e.Spec)), `"region":"eu-west-1"`) {
			return
		}
	}
	t.Fatal("no SES entry with the mailer's region")
}
