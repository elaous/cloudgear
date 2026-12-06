package distributions

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/cloudfront"
	"github.com/aws/aws-sdk-go-v2/service/cloudfront/types"

	"github.com/elaous/cloudgear/cli/internal/config"
	"github.com/elaous/cloudgear/cli/internal/jsonx"
	"github.com/elaous/cloudgear/cli/internal/state"
)

func entry(typ, name string, outputs, spec jsonx.Object) state.Entry {
	return state.Entry{Key: typ + "." + name, Kind: "resource", Type: typ, Name: name, Outputs: outputs, Spec: spec}
}

func str(key, value string) jsonx.Object { return jsonx.Object{{Key: key, Value: jsonx.String(value)}} }

func TestSitesKeepDeployedDeclaredNonRouterDistributions(t *testing.T) {
	st := &state.State{Entries: []state.Entry{
		entry("@aws.CloudFront", "www.example.com", str("id", "E1"), nil),
		entry("@aws.CloudFront", "api.example.com", str("id", "E2"), nil),
		entry("@aws.CloudFront", "undeployed.example.com", nil, nil),
		entry("@gcp.CloudCdn", "cdn.example.com", str("url_map", "map"), nil),
		entry("@gcp.CloudCdn", "nomap.example.com", nil, nil),
		entry("@aws.CloudFront", "router.example.com", str("id", "E3"), str("bucket", "")),
		entry("@aws.S3", "bucket", str("id", "x"), nil),
	}}
	names := func(cfg *config.Config) []string {
		var out []string
		for _, e := range Sites(cfg, st) {
			out = append(out, e.Name)
		}
		return out
	}
	cfg := &config.Config{API: &config.API{Domain: "api.example.com"}}
	if got := names(cfg); !reflect.DeepEqual(got, []string{"www.example.com", "cdn.example.com"}) {
		t.Fatalf("%v", got)
	}
	cfg.CDN = []config.CDN{{Domain: "cdn.example.com"}}
	if got := names(cfg); !reflect.DeepEqual(got, []string{"cdn.example.com"}) {
		t.Fatalf("%v", got)
	}
}

func TestPickExplainsEachFailure(t *testing.T) {
	a, b := entry("@aws.CloudFront", "b.example.com", nil, nil), entry("@aws.CloudFront", "a.example.com", nil, nil)
	cases := []struct {
		sites  []state.Entry
		domain string
		want   string
	}{
		{nil, "", "No CDN has been deployed; run `cloudgear apply` first"},
		{[]state.Entry{a, b}, "", "Several CDNs are deployed; choose one with --domain (a.example.com, b.example.com)"},
		{[]state.Entry{a, b}, "c.example.com", `No site CDN is deployed on "c.example.com" (deployed: a.example.com, b.example.com); the router's distribution cannot be invalidated here`},
	}
	for _, c := range cases {
		if _, err := Pick(c.sites, c.domain); err == nil || err.Error() != c.want {
			t.Errorf("got %v, want %s", err, c.want)
		}
	}
	if got, err := Pick([]state.Entry{a}, ""); err != nil || got.Name != a.Name {
		t.Fatalf("%v %v", got, err)
	}
	if got, err := Pick([]state.Entry{a, b}, "a.example.com"); err != nil || got.Name != "a.example.com" {
		t.Fatalf("%v %v", got, err)
	}
}

type fakeCloudFront struct {
	pages        []*cloudfront.ListDistributionsOutput
	markers      []*string
	invalidation *cloudfront.CreateInvalidationInput
	distribution *types.Distribution
	config       *types.DistributionConfig
	fetched      []string
	failInvalid  error
}

func (f *fakeCloudFront) CreateInvalidation(_ context.Context, in *cloudfront.CreateInvalidationInput, _ ...func(*cloudfront.Options)) (*cloudfront.CreateInvalidationOutput, error) {
	f.invalidation = in
	if f.failInvalid != nil {
		return nil, f.failInvalid
	}
	return &cloudfront.CreateInvalidationOutput{Invalidation: &types.Invalidation{Id: aws.String("I123")}}, nil
}

func (f *fakeCloudFront) ListDistributions(_ context.Context, in *cloudfront.ListDistributionsInput, _ ...func(*cloudfront.Options)) (*cloudfront.ListDistributionsOutput, error) {
	f.markers = append(f.markers, in.Marker)
	page := f.pages[0]
	f.pages = f.pages[1:]
	return page, nil
}

func (f *fakeCloudFront) GetDistribution(_ context.Context, in *cloudfront.GetDistributionInput, _ ...func(*cloudfront.Options)) (*cloudfront.GetDistributionOutput, error) {
	f.fetched = append(f.fetched, *in.Id)
	return &cloudfront.GetDistributionOutput{Distribution: f.distribution}, nil
}

func (f *fakeCloudFront) GetDistributionConfig(_ context.Context, _ *cloudfront.GetDistributionConfigInput, _ ...func(*cloudfront.Options)) (*cloudfront.GetDistributionConfigOutput, error) {
	return &cloudfront.GetDistributionConfigOutput{DistributionConfig: f.config}, nil
}

func summary(id string, aliases ...string) types.DistributionSummary {
	s := types.DistributionSummary{Id: aws.String(id)}
	if aliases != nil {
		s.Aliases = &types.Aliases{Quantity: aws.Int32(int32(len(aliases))), Items: aliases}
	}
	return s
}

func page(items ...types.DistributionSummary) *cloudfront.ListDistributionsOutput {
	return &cloudfront.ListDistributionsOutput{DistributionList: &types.DistributionList{Items: items}}
}

func newFake(pages ...*cloudfront.ListDistributionsOutput) *fakeCloudFront {
	return &fakeCloudFront{
		pages: pages,
		distribution: &types.Distribution{
			ARN: aws.String("arn:aws:cloudfront::1:distribution/E1"), DomainName: aws.String("d1.cloudfront.net"), Status: aws.String("Deployed"),
		},
		config: &types.DistributionConfig{
			CallerReference: aws.String("ref"),
			WebACLId:        aws.String("arn:aws:wafv2:us-east-1:1:global/webacl/x/1"),
			Origins: &types.Origins{Quantity: aws.Int32(1), Items: []types.Origin{{
				Id: aws.String("o"), DomainName: aws.String("origin.example.org"),
				CustomHeaders: &types.CustomHeaders{Quantity: aws.Int32(1), Items: []types.OriginCustomHeader{{HeaderName: aws.String("x-verify"), HeaderValue: aws.String("secret-token")}}},
			}}},
		},
	}
}

func TestInvalidateSendsOneBatchAndReturnsItsID(t *testing.T) {
	fake := newFake()
	id, err := Invalidate(context.Background(), fake, "E1", []string{"/a", "/b/*"})
	if err != nil || id != "I123" {
		t.Fatalf("%q %v", id, err)
	}
	in := fake.invalidation
	if *in.DistributionId != "E1" || !strings.HasPrefix(*in.InvalidationBatch.CallerReference, "cloudgear-") {
		t.Fatalf("%+v", in)
	}
	paths := in.InvalidationBatch.Paths
	if *paths.Quantity != 2 || !reflect.DeepEqual(paths.Items, []string{"/a", "/b/*"}) {
		t.Fatalf("%+v", paths)
	}
	fake.failInvalid = errors.New("denied")
	if _, err := Invalidate(context.Background(), fake, "E1", []string{"/*"}); err == nil || err.Error() != "denied" {
		t.Fatalf("%v", err)
	}
}

func TestDumpWritesTheAliasWithCustomHeaderValuesRemoved(t *testing.T) {
	fake := newFake(page(summary("E1", "www.example.com")))
	dir := filepath.Join(t.TempDir(), "out")
	result, err := Dump(context.Background(), fake, []string{"www.example.com", "missing.example.com"}, false, dir)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(result.Missing, []string{"missing.example.com"}) || !reflect.DeepEqual(result.Written, []string{filepath.Join(dir, "www.example.com.json")}) {
		t.Fatalf("%+v", result)
	}
	data, err := os.ReadFile(result.Written[0])
	if err != nil {
		t.Fatal(err)
	}
	text := string(data)
	if strings.Contains(text, "secret-token") || !strings.Contains(text, `"HeaderValue": "<redacted>"`) || !strings.Contains(text, `"HeaderName": "x-verify"`) {
		t.Fatalf("custom header not redacted:\n%s", text)
	}
	for _, want := range []string{`"id": "E1"`, `"arn": "arn:aws:cloudfront::1:distribution/E1"`, `"domain_name": "d1.cloudfront.net"`, `"status": "Deployed"`, `"WebACLId": "arn:aws:wafv2:us-east-1:1:global/webacl/x/1"`} {
		if !strings.Contains(text, want) {
			t.Errorf("missing %s in:\n%s", want, text)
		}
	}
	if !strings.HasPrefix(text, "{\n  \"id\": \"E1\",\n  \"arn\"") || !strings.HasSuffix(text, "}\n") {
		t.Fatalf("format:\n%s", text)
	}
	if strings.Contains(text, "null") {
		t.Fatalf("unset fields must be left out:\n%s", text)
	}
}

func TestDumpAllListsEveryAliasedDistributionAcrossPages(t *testing.T) {
	first := page(summary("E1", "www.example.com"))
	first.DistributionList.IsTruncated = aws.Bool(true)
	first.DistributionList.NextMarker = aws.String("m")
	fake := newFake(first, page(summary("E2", "api.example.com")))
	dir := t.TempDir()
	result, err := Dump(context.Background(), fake, nil, true, dir)
	if err != nil {
		t.Fatal(err)
	}
	var base []string
	for _, f := range result.Written {
		base = append(base, filepath.Base(f))
	}
	if !reflect.DeepEqual(base, []string{"api.example.com.json", "www.example.com.json"}) {
		t.Fatalf("%v", base)
	}
	if fake.markers[0] != nil || *fake.markers[1] != "m" {
		t.Fatalf("markers %v", fake.markers)
	}
}

func TestDumpLookupIsCaseInsensitiveSkipsUnaliasedItemsAndWritesEachDistributionOnce(t *testing.T) {
	first := page(summary("E9"))
	first.DistributionList.IsTruncated = aws.Bool(true)
	first.DistributionList.NextMarker = aws.String("m")
	fake := newFake(first, page(summary("E2", "a.example.com", "b.example.com")))
	result, err := Dump(context.Background(), fake, []string{"A.Example.com", "b.example.com"}, false, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Written) != 1 || filepath.Base(result.Written[0]) != "a.example.com.json" || len(result.Missing) != 0 {
		t.Fatalf("%+v", result)
	}
	if !reflect.DeepEqual(fake.fetched, []string{"E2"}) {
		t.Fatalf("%v", fake.fetched)
	}
}

func TestDumpOddDomainNamesCannotLeaveTheDirectory(t *testing.T) {
	fake := newFake(page(summary("E1", "../x", "*.example.com")))
	dir := t.TempDir()
	result, err := Dump(context.Background(), fake, []string{"../x", "*.example.com"}, false, dir)
	if err != nil || len(result.Written) != 1 {
		t.Fatalf("%+v %v", result, err)
	}
	for _, f := range result.Written {
		if filepath.Dir(f) != dir {
			t.Fatalf("%s is outside %s", f, dir)
		}
	}
	if got := FileName("../x"); got != ".._x.json" {
		t.Fatal(got)
	}
	if got := FileName("*.example.com"); got != "_.example.com.json" {
		t.Fatal(got)
	}
	if got := FileName("ü😀"); got != "___.json" {
		t.Fatal(got)
	}
}

func TestRedactLeavesAConfigWithoutCustomHeadersAlone(t *testing.T) {
	doc, _ := jsonx.Parse(`{"Origins":{"Items":[{"Id":"a"}]}}`)
	Redact(doc)
	if got := jsonx.MarshalCompact(doc); got != `{"Origins":{"Items":[{"Id":"a"}]}}` {
		t.Fatal(got)
	}
	Redact(jsonx.Null{})
}
