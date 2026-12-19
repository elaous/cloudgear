package generate

import (
	"strings"
	"testing"

	"github.com/elaous/cloudgear/cli/internal/config"
	"github.com/elaous/cloudgear/cli/internal/plan"
	"github.com/elaous/cloudgear/cli/internal/state"
)

const envHeader = `import { FunctionRouter } from "@cloudgear/functions";
import { DNS } from "@cloudgear/dns";
import { Cert, CDN } from "@cloudgear/cdn";
import { BlobStore } from "@cloudgear/blob";
import { env } from "@cloudgear/core";
`

const envFooter = `
export async function f() { return {}; }
const router = new FunctionRouter("aws", { region: env` + "`AWS_REGION`" + ` }).url("GET", "/f", f);
`

const envBody = "const domain = env`ENV_DOMAIN`;\n" +
	"const dns = new DNS(\"gandi\", `web.${domain}`, { zone: env`ENV_ZONE` });\n" +
	"const cert = new Cert(\"aws\", dns);\n" +
	"const bucket = new BlobStore(\"aws\", `s3://web.${domain}`);\n" +
	"new CDN(\"aws\", cert, { bucket });\n"

func TestEnvReferencesStayOutOfTheGeneratedConfig(t *testing.T) {
	text, err := generateZoneApp(t, envHeader+envBody+envFooter)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{`"web.${ENV_DOMAIN}"`, `"${ENV_ZONE}"`, `"${AWS_REGION}"`} {
		if !strings.Contains(text, want) {
			t.Errorf("config has no %s:\n%s", want, text)
		}
	}
	if strings.Contains(text, "example.com") {
		t.Errorf("a value reached the config:\n%s", text)
	}

	if _, err := config.Load(text, func(string) (string, bool) { return "", false }); err == nil || !strings.Contains(err.Error(), "ENV_DOMAIN, ENV_ZONE") {
		t.Fatalf("unset variables must be named, got %v", err)
	}
	set := map[string]string{"ENV_DOMAIN": "example.com", "ENV_ZONE": "example.com", "AWS_REGION": "eu-west-1"}
	cfg, err := config.Load(text, func(n string) (string, bool) { v, ok := set[n]; return v, ok })
	if err != nil {
		t.Fatal(err)
	}
	actions, err := plan.Plan(cfg, state.New("zone", "aws"))
	if err != nil {
		t.Fatal(err)
	}
	if out := plan.Format(actions); !strings.Contains(out, "web.example.com") || strings.Contains(out, "${") {
		t.Fatalf("plan must show replaced values:\n%s", out)
	}
}

func TestReplacedValuesAreChecked(t *testing.T) {
	text, err := generateZoneApp(t, envHeader+envBody+envFooter)
	if err != nil {
		t.Fatal(err)
	}
	for name, tc := range map[string]struct {
		set  map[string]string
		want string
	}{
		"mixed case":       {map[string]string{"ENV_DOMAIN": "Example.COM", "ENV_ZONE": "example.com", "AWS_REGION": "eu-west-1"}, "lowercase"},
		"trailing dot":     {map[string]string{"ENV_DOMAIN": "example.com.", "ENV_ZONE": "example.com", "AWS_REGION": "eu-west-1"}, "Invalid S3 bucket name"},
		"outside the zone": {map[string]string{"ENV_DOMAIN": "example.com", "ENV_ZONE": "other.org", "AWS_REGION": "eu-west-1"}, "not inside zone"},
		"bad region":       {map[string]string{"ENV_DOMAIN": "example.com", "ENV_ZONE": "example.com", "AWS_REGION": "mars"}, "AWS region"},
		"long bucket":      {map[string]string{"ENV_DOMAIN": strings.Repeat("a", 60) + ".com", "ENV_ZONE": "example.com", "AWS_REGION": "eu-west-1"}, "Invalid S3 bucket name"},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := config.Load(text, func(n string) (string, bool) { v, ok := tc.set[n]; return v, ok })
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("want %q, got %v", tc.want, err)
			}
		})
	}
}

func TestLiteralDollarBraceSurvivesTheRoundTrip(t *testing.T) {
	source := `import { FunctionRouter } from "@cloudgear/functions";
export async function f() { return {}; }
new FunctionRouter("aws", { optionalEnv: ["X"] }).url("GET", "/f/${HOME}", f);
`
	text, err := generateZoneApp(t, source)
	if err != nil {
		t.Skipf("a literal ${ is not accepted in a route here: %v", err)
	}
	if !strings.Contains(text, "$${HOME}") {
		t.Fatalf("a literal ${ must be written as $${:\n%s", text)
	}
	got, err := config.Expand(text, func(string) (string, bool) { return "", false })
	if err != nil || !strings.Contains(got, "${HOME}") || strings.Contains(got, "$${HOME}") {
		t.Fatalf("round trip failed: %v\n%s", err, got)
	}
}

func TestEnvTagIsChecked(t *testing.T) {
	for name, tc := range map[string]struct{ body, want string }{
		"invalid name":   {"const d = env`MY VAR`; const dns = new DNS(\"gandi\", `web.${d}`, { zone: \"example.com\" }); new Cert(\"aws\", dns);", "not a variable name"},
		"substitution":   {"const x = \"A\"; const d = env`A${x}`; const dns = new DNS(\"gandi\", `web.${d}`, { zone: \"example.com\" }); new Cert(\"aws\", dns);", "without ${} substitutions"},
		"shadowed":       {"const env = (s: TemplateStringsArray) => \"example.com\"; const d = env`ENV_DOMAIN`; const dns = new DNS(\"gandi\", `web.${d}`, { zone: \"example.com\" }); new Cert(\"aws\", dns);", "must be a string literal"},
		"zone is needed": {"const d = env`ENV_DOMAIN`; const dns = new DNS(\"gandi\", `web.${d}`); new Cert(\"aws\", dns);", "zone must be given"},
	} {
		t.Run(name, func(t *testing.T) {
			header := strings.Replace(envHeader, `import { env } from "@cloudgear/core";`+"\n", "", 1)
			if name != "shadowed" {
				header = envHeader
			}
			source := header + tc.body + "\nexport async function f() { return {}; }\nnew FunctionRouter(\"aws\").url(\"GET\", \"/f\", f);\n"
			if _, err := generateZoneApp(t, source); err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("want %q, got %v", tc.want, err)
			}
		})
	}
}

func TestNoMarkerBytesInErrors(t *testing.T) {
	source := envHeader + "const b = env`BUCKET`; new BlobStore(\"aws\", `s3://${b}-Bad`);\n" + envFooter
	_, err := generateZoneApp(t, source)
	if err == nil {
		t.Fatal("expected an error")
	}
	if strings.ContainsAny(err.Error(), "\x00\x01") {
		t.Fatalf("marker byte in %q", err)
	}
}

func TestEnvIsRejectedInUnsupportedPositions(t *testing.T) {
	source := envHeader + "new BlobStore(\"aws\", \"s3://x\", { prefix: env`P` });\n" + envFooter
	if _, err := generateZoneApp(t, source); err == nil {
		t.Fatal("expected env to be rejected here")
	}
}

func TestAttachedOriginsAreStableAcrossRegenerations(t *testing.T) {
	source := envHeader + envBody + envFooter
	first, err := generateZoneApp(t, source)
	if err != nil {
		t.Fatal(err)
	}
	marker := `bucket: "web.${ENV_DOMAIN}"`
	if !strings.Contains(first, marker) {
		t.Fatalf("no cdn block to attach to:\n%s", first)
	}
	attached := "  attached {\n    id: \"api\"\n    origin: \"{\\\"Id\\\":\\\"api\\\",\\\"DomainName\\\":\\\"${API_HOST}\\\",\\\"Note\\\":\\\"$${LIT}\\\"}\"\n  }\n"
	idx := strings.Index(first, marker)
	end := idx + strings.Index(first[idx:], "\n") + 1
	previous := first[:end] + attached + first[end:]
	second, err := generateZoneAppOver(t, source, previous)
	if err != nil {
		t.Fatal(err)
	}
	third, err := generateZoneAppOver(t, source, second)
	if err != nil {
		t.Fatal(err)
	}
	for _, text := range []string{second, third} {
		if !strings.Contains(text, `\"DomainName\":\"${API_HOST}\"`) || !strings.Contains(text, `$${LIT}`) || strings.Contains(text, "$$$") {
			t.Fatalf("attached text changed:\n%s", text)
		}
	}
}

func TestControlBytesInStringsAreNotReadAsReferences(t *testing.T) {
	source := envHeader + "export async function g() { return {}; }\nnew FunctionRouter(\"aws\").url(\"GET\", \"/items/\\u0000SECRET\\u0001\", g);\n"
	text, err := generateZoneApp(t, source)
	if err == nil || strings.Contains(text, "${SECRET}") || !strings.Contains(err.Error(), "cannot decode exactly") {
		t.Fatalf("a control byte must be rejected as undecodable, got %v\n%s", err, text)
	}
}

func TestEnvThroughANamespaceImportAndTwoReferences(t *testing.T) {
	header := strings.Replace(envHeader, `import { env } from "@cloudgear/core";`, `import * as core from "@cloudgear/core";`, 1)
	source := header + "const dns = new DNS(\"gandi\", `${core.env`SUB`}.${core.env`ENV_DOMAIN`}`, { zone: core.env`ENV_ZONE` });\n" +
		"new Cert(\"aws\", dns);\n" +
		"export async function f() { return {}; }\nnew FunctionRouter(\"aws\").url(\"GET\", \"/f\", f);\n"
	text, err := generateZoneApp(t, source)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(text, `"${SUB}.${ENV_DOMAIN}"`) || !strings.Contains(text, `"${ENV_ZONE}"`) {
		t.Fatalf("config:\n%s", text)
	}
}

func TestAdjacentReferencesInAHostnameAreAccepted(t *testing.T) {
	source := envHeader + "const dns = new DNS(\"gandi\", `${env`A`}${env`B`}`, { zone: env`ENV_ZONE` });\nnew Cert(\"aws\", dns);\n" +
		"export async function f() { return {}; }\nnew FunctionRouter(\"aws\").url(\"GET\", \"/f\", f);\n"
	text, err := generateZoneApp(t, source)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(text, `"${A}${B}"`) {
		t.Fatalf("config:\n%s", text)
	}
}
