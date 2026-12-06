package main

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/cloudfront"
	"github.com/aws/aws-sdk-go-v2/service/cloudfront/types"

	"github.com/elaous/cloudgear/cli/internal/apply"
	"github.com/elaous/cloudgear/cli/internal/distributions"
	"github.com/elaous/cloudgear/cli/internal/secrets"
)

const secretConfig = `project: "p"
provider: "aws"
function { name: "f" type: "@aws.Lambda" physical_name: "p-f" runtime: "r" source { file: "a.ts" export: "f" } bundle { path: "x" sha256: "y" } secret { path: "/app" name: "STRIPE_KEY" env: "STRIPE_KEY" } secret { path: "/app" name: "API" env: "API_KEY" } }
`

func project(t *testing.T, config string) (string, options) {
	t.Helper()
	dir := t.TempDir()
	path := filepath.Join(dir, "cloudgear.prototxt")
	if err := os.WriteFile(path, []byte(config), 0o644); err != nil {
		t.Fatal(err)
	}
	return dir, options{config: path}
}

func memorySecrets(t *testing.T) {
	t.Helper()
	t.Setenv("CLOUDGEAR_SECRETS_DRIVER", "memory")
	secrets.ResetMemory()
}

func runSecretsCLI(t *testing.T, opts options, stdin string, args ...string) (stdout, stderr string, err error) {
	t.Helper()
	var out, errOut bytes.Buffer
	err = runSecrets(context.Background(), opts, args, strings.NewReader(stdin), &out, &errOut)
	return out.String(), errOut.String(), err
}

func TestSecretsSetReadsTheValueFromStdinAndListShowsIt(t *testing.T) {
	memorySecrets(t)
	_, opts := project(t, secretConfig)
	out, errOut, err := runSecretsCLI(t, opts, "sk-live\r\n", "set", "STRIPE_KEY")
	if err != nil || out != "cloudgear: stored STRIPE_KEY under /app\n" || errOut != "" {
		t.Fatalf("%q %q %v", out, errOut, err)
	}
	if v, _, _ := (secrets.Memory{}).Get(context.Background(), "/app/STRIPE_KEY"); v != "sk-live" {
		t.Fatalf("%q", v)
	}
	out, _, err = runSecretsCLI(t, opts, "", "list")
	if err != nil || out != "/app (ssm)\n  ok       STRIPE_KEY\n  missing  API\n" {
		t.Fatalf("%q %v", out, err)
	}
}

func TestSecretsSetFromAnEnvFileReportsWhatItSkipped(t *testing.T) {
	memorySecrets(t)
	dir, opts := project(t, secretConfig)
	file := filepath.Join(dir, "prod.env")
	if err := os.WriteFile(file, []byte("API_KEY=k\nZED=1\nALPHA=2\nSTRIPE_KEY=\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	opts.fromEnvfile, opts.allowUnignored = file, true
	out, errOut, err := runSecretsCLI(t, opts, "", "set")
	if err != nil {
		t.Fatal(err)
	}
	if out != "cloudgear: stored API under /app\n" {
		t.Fatalf("%q", out)
	}
	want := "warning: empty values skipped: STRIPE_KEY\nwarning: declared nowhere, skipped (use --all to store): ZED, ALPHA\n"
	if errOut != want {
		t.Fatalf("%q", errOut)
	}
	opts.all = true
	out, _, err = runSecretsCLI(t, opts, "", "set")
	if err != nil || !strings.Contains(out, "stored ALPHA, API, ZED under /app") {
		t.Fatalf("%q %v", out, err)
	}
}

func TestSecretsSetNothingStoredAndMissingWarning(t *testing.T) {
	memorySecrets(t)
	dir, opts := project(t, secretConfig)
	file := filepath.Join(dir, "prod.env")
	if err := os.WriteFile(file, []byte("OTHER=1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	opts.fromEnvfile, opts.allowUnignored = file, true
	out, errOut, err := runSecretsCLI(t, opts, "", "set")
	if err != nil || out != "cloudgear: nothing stored\n" || !strings.HasPrefix(errOut, "warning: not provided: /app/STRIPE_KEY, /app/API\n") {
		t.Fatalf("%q %q %v", out, errOut, err)
	}
}

func TestSecretsUsageErrors(t *testing.T) {
	memorySecrets(t)
	dir, opts := project(t, secretConfig)
	cases := []struct {
		opts options
		args []string
		want string
	}{
		{opts, []string{"nope"}, "Usage: cloudgear secrets set|list"},
		{opts, nil, "Usage: cloudgear secrets set|list"},
		{opts, []string{"set"}, "Usage: cloudgear secrets set <NAME> (value on stdin) | --from-envfile <file>"},
		{options{config: opts.config, fromEnvfile: "x.env"}, []string{"set", "NAME"}, "Pass either NAME or --from-envfile, not both"},
		{options{config: filepath.Join(dir, "missing.prototxt")}, []string{"list"}, "missing.prototxt not found; run `cloudgear generate <entry.ts>` first"},
	}
	for _, c := range cases {
		_, _, err := runSecretsCLI(t, c.opts, "", c.args...)
		if err == nil || !strings.HasSuffix(err.Error(), c.want) {
			t.Errorf("%v: got %v, want %s", c.args, err, c.want)
		}
	}
}

func TestSecretsSetOfANameNothingReadsFails(t *testing.T) {
	memorySecrets(t)
	_, opts := project(t, secretConfig)
	_, _, err := runSecretsCLI(t, opts, "x", "set", "NOPE")
	if err == nil || err.Error() != "No function or DNS declaration reads NOPE" {
		t.Fatalf("%v", err)
	}
}

func TestApplyRefusesWhileSecretsAreNotStored(t *testing.T) {
	memorySecrets(t)
	_, opts := project(t, secretConfig)
	opts.autoApprove = true
	var calls []string
	apply.Register("aws", func(context.Context, apply.Env) (apply.Drivers, error) {
		return apply.Drivers{"@aws.Lambda": recorder{&calls}}, nil
	})
	err := runApply(opts, "apply")
	want := "Secrets the functions need are not stored: /app/API, /app/STRIPE_KEY\nStore them with `cloudgear secrets set`. Pass --skip-env-check to deploy anyway."
	if err == nil || err.Error() != want || len(calls) != 0 {
		t.Fatalf("%v %v", err, calls)
	}
	opts.skipEnvCheck = true
	opts.skipDNSCheck = true
	if err := runApply(opts, "apply"); err != nil || !reflect.DeepEqual(calls, []string{"create f"}) {
		t.Fatalf("%v %v", err, calls)
	}
}

func TestApplyGoesOnOnceTheSecretsAreStored(t *testing.T) {
	memorySecrets(t)
	_, opts := project(t, secretConfig)
	opts.autoApprove, opts.skipDNSCheck = true, true
	for _, name := range []string{"/app/STRIPE_KEY", "/app/API"} {
		if err := (secrets.Memory{}).Put(context.Background(), name, "v"); err != nil {
			t.Fatal(err)
		}
	}
	var calls []string
	apply.Register("aws", func(context.Context, apply.Env) (apply.Drivers, error) {
		return apply.Drivers{"@aws.Lambda": recorder{&calls}}, nil
	})
	if err := runApply(opts, "apply"); err != nil || len(calls) != 1 {
		t.Fatalf("%v %v", err, calls)
	}
}

type fakeCDN struct {
	distributions.API
	invalidated *cloudfront.CreateInvalidationInput
	dump        []types.DistributionSummary
}

func (f *fakeCDN) CreateInvalidation(_ context.Context, in *cloudfront.CreateInvalidationInput, _ ...func(*cloudfront.Options)) (*cloudfront.CreateInvalidationOutput, error) {
	f.invalidated = in
	return &cloudfront.CreateInvalidationOutput{Invalidation: &types.Invalidation{Id: aws.String("I1")}}, nil
}

func (f *fakeCDN) ListDistributions(context.Context, *cloudfront.ListDistributionsInput, ...func(*cloudfront.Options)) (*cloudfront.ListDistributionsOutput, error) {
	return &cloudfront.ListDistributionsOutput{DistributionList: &types.DistributionList{Items: f.dump}}, nil
}

func (f *fakeCDN) GetDistribution(context.Context, *cloudfront.GetDistributionInput, ...func(*cloudfront.Options)) (*cloudfront.GetDistributionOutput, error) {
	return &cloudfront.GetDistributionOutput{Distribution: &types.Distribution{DomainName: aws.String("d1.cloudfront.net")}}, nil
}

func (f *fakeCDN) GetDistributionConfig(context.Context, *cloudfront.GetDistributionConfigInput, ...func(*cloudfront.Options)) (*cloudfront.GetDistributionConfigOutput, error) {
	return &cloudfront.GetDistributionConfigOutput{DistributionConfig: &types.DistributionConfig{CallerReference: aws.String("r")}}, nil
}

func useCloudFront(t *testing.T, fake *fakeCDN) {
	t.Helper()
	previous := newCloudFront
	t.Cleanup(func() { newCloudFront = previous })
	newCloudFront = func(context.Context) (distributions.API, error) { return fake, nil }
}

func writeState(t *testing.T, dir, entries string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Join(dir, ".cloudgear"), 0o755); err != nil {
		t.Fatal(err)
	}
	text := `{"version":1,"project":"p","provider":"aws","entries":{` + entries + `}}`
	if err := os.WriteFile(filepath.Join(dir, ".cloudgear", "state.json"), []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

const bareConfig = "project: \"p\"\nprovider: \"aws\"\n"

const cloudFrontEntry = `"@aws.CloudFront.www.example.com":{"kind":"resource","type":"@aws.CloudFront","name":"www.example.com","physical_name":"E1","spec":{},"outputs":{"id":"E1"}}`
const gcpEntry = `"@gcp.CloudCdn.cdn.example.com":{"kind":"resource","type":"@gcp.CloudCdn","name":"cdn.example.com","physical_name":"cdn","spec":{},"outputs":{"project":"proj","url_map":"map"}}`

func TestInvalidateCloudFrontDefaultsToEverything(t *testing.T) {
	dir, opts := project(t, bareConfig)
	writeState(t, dir, cloudFrontEntry)
	fake := &fakeCDN{}
	useCloudFront(t, fake)
	var out bytes.Buffer
	if err := runInvalidate(context.Background(), opts, nil, &out); err != nil {
		t.Fatal(err)
	}
	if out.String() != "cloudgear: invalidation I1 started for /*\n" || *fake.invalidated.DistributionId != "E1" {
		t.Fatalf("%q %+v", out.String(), fake.invalidated)
	}
	out.Reset()
	if err := runInvalidate(context.Background(), opts, []string{"/a", "/b/*"}, &out); err != nil {
		t.Fatal(err)
	}
	if out.String() != "cloudgear: invalidation I1 started for /a, /b/*\n" || !reflect.DeepEqual(fake.invalidated.InvalidationBatch.Paths.Items, []string{"/a", "/b/*"}) {
		t.Fatalf("%q", out.String())
	}
}

func TestInvalidateGCPCallsTheURLMap(t *testing.T) {
	dir, opts := project(t, bareConfig)
	writeState(t, dir, gcpEntry)
	var got []string
	previous := invalidateGCP
	t.Cleanup(func() { invalidateGCP = previous })
	invalidateGCP = func(_ context.Context, project, urlMap, host string, paths []string) error {
		got = append([]string{project, urlMap, host}, paths...)
		return nil
	}
	var out bytes.Buffer
	if err := runInvalidate(context.Background(), opts, []string{"/x"}, &out); err != nil {
		t.Fatal(err)
	}
	if out.String() != "cloudgear: invalidation requested for /x\n" || !reflect.DeepEqual(got, []string{"proj", "map", "cdn.example.com", "/x"}) {
		t.Fatalf("%q %v", out.String(), got)
	}
}

func TestInvalidateErrors(t *testing.T) {
	dir, opts := project(t, bareConfig)
	if err := runInvalidate(context.Background(), opts, nil, &bytes.Buffer{}); err == nil || err.Error() != "No CDN has been deployed; run `cloudgear apply` first" {
		t.Fatalf("%v", err)
	}
	writeState(t, dir, cloudFrontEntry+","+gcpEntry)
	if err := runInvalidate(context.Background(), opts, nil, &bytes.Buffer{}); err == nil || err.Error() != "Several CDNs are deployed; choose one with --domain (cdn.example.com, www.example.com)" {
		t.Fatalf("%v", err)
	}
	opts.domain = "www.example.com"
	useCloudFront(t, &fakeCDN{})
	err := runInvalidate(context.Background(), opts, []string{"nope"}, &bytes.Buffer{})
	if err == nil || err.Error() != `Invalidation path "nope" must start with "/"` {
		t.Fatalf("%v", err)
	}
}

func TestDumpDistributionsUsesTheConfigsCDNs(t *testing.T) {
	dir, opts := project(t, bareConfig+"cdn { provider: \"aws\" domain: \"www.example.com\" bucket: \"b\" }\napi { provider: \"aws\" domain: \"api.example.com\" via: cloudfront }\n")
	alias := func(id string, aliases ...string) types.DistributionSummary {
		return types.DistributionSummary{Id: aws.String(id), Aliases: &types.Aliases{Items: aliases}}
	}
	useCloudFront(t, &fakeCDN{dump: []types.DistributionSummary{alias("E1", "www.example.com")}})
	var out, errOut bytes.Buffer
	opts.dir, opts.hasDir = filepath.Join(dir, "dumps"), true
	err := runDumpDistributions(context.Background(), opts, nil, &out, &errOut)
	if err == nil || err.Error() != "Some domains have no distribution" {
		t.Fatalf("%v", err)
	}
	if errOut.String() != "warning: no distribution answers to api.example.com\n" || !strings.HasSuffix(strings.TrimSpace(out.String()), "www.example.com.json") || !strings.HasPrefix(out.String(), "cloudgear: wrote ") {
		t.Fatalf("%q %q", out.String(), errOut.String())
	}
	if _, err := os.Stat(filepath.Join(dir, "dumps", "www.example.com.json")); err != nil {
		t.Fatal(err)
	}
}

func TestDumpDistributionsErrors(t *testing.T) {
	dir, opts := project(t, bareConfig)
	opts.dir, opts.hasDir = filepath.Join(dir, "dumps"), true
	run := func(args ...string) error {
		return runDumpDistributions(context.Background(), opts, args, &bytes.Buffer{}, &bytes.Buffer{})
	}
	opts.all = true
	if err := run("x.example.com"); err == nil || err.Error() != "cloudgear dump-distributions --all takes no domain" {
		t.Fatalf("%v", err)
	}
	opts.all = false
	if err := run(); err == nil || err.Error() != "Name the domains to dump, or pass --all; the config has no CDN" {
		t.Fatalf("%v", err)
	}
	useCloudFront(t, &fakeCDN{})
	if err := run("none.example.com"); err == nil || err.Error() != "No distribution was written" {
		t.Fatalf("%v", err)
	}
}
