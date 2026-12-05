package generate

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/elaous/cloudgear/cli/internal/analyze/tsfront"
	"github.com/elaous/cloudgear/cli/internal/config"
	"github.com/elaous/cloudgear/cli/internal/plan"
	"github.com/elaous/cloudgear/cli/internal/prototxt"
	"github.com/elaous/cloudgear/cli/internal/state"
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
