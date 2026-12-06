package aws

import (
	"context"
	"errors"
	"strings"
	"testing"

	awssdk "github.com/aws/aws-sdk-go-v2/aws"
	"github.com/elaous/cloudgear/cli/internal/apply"
	"github.com/elaous/cloudgear/cli/internal/config"
)

func TestBaseTagsOrderAndValues(t *testing.T) {
	tags, err := baseTags(TagInput{Project: "shop", Version: Version, Env: "prod", Author: "ada", Extra: map[string]string{"team": "core", "cost center": "a/b"}})
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, tag := range tags {
		got = append(got, tag.Key+"="+tag.Value)
	}
	want := "cost center=a/b team=core cloudgear:managed-by=cloudgear cloudgear:version=0.1.0 cloudgear:project=shop cloudgear:env=prod cloudgear:author=ada"
	if strings.Join(got, " ") != want {
		t.Fatalf("got %v", got)
	}
}

func TestBaseTagsRejects(t *testing.T) {
	cases := map[string]map[string]string{
		`Tag "Cloudgear:x" is reserved; "cloudgear:" and "aws:" tags are set by cloudgear and AWS`: {"Cloudgear:x": "1"},
		`Tag "AWS:y" is reserved; "cloudgear:" and "aws:" tags are set by cloudgear and AWS`:       {"AWS:y": "1"},
		`Tag key "a#b" is invalid: use up to 128 letters, digits, spaces and + - = . _ : / @`:      {"a#b": "1"},
	}
	for want, extra := range cases {
		if _, err := baseTags(TagInput{Project: "p", Version: "1", Extra: extra}); err == nil || err.Error() != want {
			t.Errorf("want %q, got %v", want, err)
		}
	}
	many := map[string]string{}
	for i := 0; i < 48; i++ {
		many["k"+string(rune('a'+i%26))+string(rune('a'+i/26))] = "v"
	}
	if _, err := baseTags(TagInput{Project: "p", Version: "1", Extra: many}); err == nil || err.Error() != "Too many tags: AWS allows 50 per resource, cloudgear adds 6" {
		t.Fatalf("got %v", err)
	}
}

func TestTagValueSanitizes(t *testing.T) {
	if got := tagValue("a b#c\nd"); got != "a b_c_d" {
		t.Fatal(got)
	}
	if got := tagValue(strings.Repeat("é", 300)); len([]rune(got)) != 256 {
		t.Fatal(len([]rune(got)))
	}
}

func TestTaggerAddsResource(t *testing.T) {
	if taggerFor(nil) != nil {
		t.Fatal("no base tags, no tagger")
	}
	tags, _ := baseTags(TagInput{Project: "p", Version: "1"})
	tagger := taggerFor(tags)
	first, second := tagger("web"), tagger("db")
	if first.Map()["cloudgear:resource"] != "web" || second.Map()["cloudgear:resource"] != "db" || len(first) != len(tags)+1 {
		t.Fatalf("%v %v", first, second)
	}
}

func TestParseArn(t *testing.T) {
	a, ok := parseArn("arn:aws:lambda:eu-west-1:123456789012:function:web:live")
	if !ok || a.Service != "lambda" || a.Region != "eu-west-1" || a.Account != "123456789012" || a.Resource != "function:web:live" {
		t.Fatalf("%+v %v", a, ok)
	}
	if _, ok := parseArn("not-an-arn"); ok {
		t.Fatal("parsed")
	}
	if _, err := expectArn("arn:aws:s3:::bucket", "lambda", "a Lambda function"); err == nil || err.Error() != `"arn:aws:s3:::bucket" is not a Lambda function ARN` {
		t.Fatal(err)
	}
	if a, err := expectArn("arn:aws:s3:::bucket", "s3", "an S3 bucket"); err != nil || a.Resource != "bucket" {
		t.Fatal(a, err)
	}
}

func TestResolveRegionPrecedence(t *testing.T) {
	env := func(m map[string]string) func(string) string { return func(k string) string { return m[k] } }
	all := env(map[string]string{"AWS_REGION": "env-1", "AWS_DEFAULT_REGION": "env-2"})
	cases := []struct{ cfg, flag, want string }{{"cfg-1", "flag-1", "cfg-1"}, {"", "flag-1", "flag-1"}, {"", "", "env-1"}}
	for _, c := range cases {
		if got, err := resolveRegion(c.cfg, c.flag, all); err != nil || got != c.want {
			t.Errorf("%+v: %q %v", c, got, err)
		}
	}
	if got, _ := resolveRegion("", "", env(map[string]string{"AWS_DEFAULT_REGION": "env-2"})); got != "env-2" {
		t.Fatal(got)
	}
	if got, _ := resolveRegion("", "", env(map[string]string{"AWS_REGION": "", "AWS_DEFAULT_REGION": "env-2"})); got != "env-2" {
		t.Fatal(got)
	}
	_, err := resolveRegion("", "", env(nil))
	if err == nil || err.Error() != "Set the router's region option, --region or AWS_REGION to deploy" {
		t.Fatal(err)
	}
}

func load(context.Context) (awssdk.Config, error) { return awssdk.Config{}, nil }

func TestBuildWiresEveryDriver(t *testing.T) {
	cfg := &config.Config{Project: "shop", Region: "eu-west-1"}
	env := apply.Env{Config: cfg, ConfigDir: t.TempDir()}
	drivers, err := build(context.Background(), env, func(string) string { return "" }, load, nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, typ := range []string{"@aws.S3", "@aws.Lambda", "@aws.ApiGateway", "@aws.Schedule", "@aws.EventBus", "@aws.EventRule"} {
		if drivers[typ] == nil {
			t.Errorf("no driver for %s", typ)
		}
	}
}

func TestBuildErrors(t *testing.T) {
	noEnv := func(string) string { return "" }
	_, err := build(context.Background(), apply.Env{Config: &config.Config{Project: "shop"}}, noEnv, load, nil)
	if err == nil || err.Error() != "Set the router's region option, --region or AWS_REGION to deploy" {
		t.Fatal(err)
	}
	_, err = build(context.Background(), apply.Env{Config: &config.Config{Region: "r-1-1"}, ExtraTags: map[string]string{"aws:x": "1"}}, noEnv, load, nil)
	if err == nil || !strings.Contains(err.Error(), "is reserved") {
		t.Fatal(err)
	}
	failing := func(context.Context) (awssdk.Config, error) { return awssdk.Config{}, errors.New("bad profile") }
	if _, err = build(context.Background(), apply.Env{Config: &config.Config{Region: "r-1-1"}}, noEnv, failing, nil); err == nil || err.Error() != "bad profile" {
		t.Fatal(err)
	}
}

type stubDriver struct{ apply.Driver }

func TestExtraDriversAreRegistered(t *testing.T) {
	saved := extra
	defer func() { extra = saved }()
	var seen *clients
	extra = append(extra, func(c *clients) apply.Drivers {
		seen = c
		return apply.Drivers{"@aws.CloudFront": stubDriver{}, "@aws.S3": stubDriver{}}
	})
	c := &clients{region: "eu-west-1"}
	drivers := driversOf(c)
	if seen != c {
		t.Fatal("the hook did not get the shared clients")
	}
	if _, ok := drivers["@aws.CloudFront"].(stubDriver); !ok {
		t.Fatal("extra driver missing")
	}
	if _, ok := drivers["@aws.S3"].(stubDriver); !ok {
		t.Fatal("a later driver of the same type should win")
	}
	if drivers["@aws.Lambda"] == nil {
		t.Fatal("core driver missing")
	}
}

func TestClientOfCachesPerRegion(t *testing.T) {
	c := &clients{region: "eu-west-1"}
	builds := 0
	build := func(awssdk.Config) *int { builds++; n := builds; return &n }
	a, b, other := clientOf(c, "x", "", build), clientOf(c, "x", "eu-west-1", build), clientOf(c, "x", "us-east-1", build)
	if a != b || a == other || builds != 2 {
		t.Fatalf("builds=%d", builds)
	}
	c.fakes = map[string]any{"x": new(int)}
	if clientOf(c, "x", "ap-1-1", build) == other {
		t.Fatal("a fake should replace the client")
	}
}

func TestDNSForRequiresFactory(t *testing.T) {
	c := &clients{}
	if _, err := c.dnsFor(context.Background(), "aws", "example.com", nil); err == nil || err.Error() != "A DNS driver is required for the certificate and CDN, but none was configured" {
		t.Fatal(err)
	}
	calls := 0
	c.dnsFactory = func(context.Context, string, string, *config.SecretRef) (DNSDriver, error) {
		calls++
		return &fakeDNS{}, nil
	}
	a, _ := c.dnsFor(context.Background(), "aws", "example.com", nil)
	b, _ := c.dnsFor(context.Background(), "aws", "example.com", nil)
	if a != b || calls != 1 {
		t.Fatal("the zone's driver should be built once")
	}
}

func TestSameTarget(t *testing.T) {
	if !sameTarget(" Foo.Example.com. ", "foo.example.com") || sameTarget("a.example.com", "b.example.com") {
		t.Fatal("sameTarget")
	}
}

func TestFitName(t *testing.T) {
	if fitName("short", 64) != "short" {
		t.Fatal("kept as is")
	}
	long := strings.Repeat("a", 80)
	got := fitName(long, 64)
	if len(got) != 64 || !strings.HasPrefix(got, strings.Repeat("a", 55)+"-") {
		t.Fatal(got, len(got))
	}
}
