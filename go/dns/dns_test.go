package dns

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/route53"
	"github.com/aws/aws-sdk-go-v2/service/route53/types"
)

func TestNormalization(t *testing.T) {
	if got, err := NormalizeHostname("  WWW.Example.COM. "); err != nil || got != "www.example.com" {
		t.Fatalf("%q %v", got, err)
	}
	for _, bad := range []string{"", "localhost", "a..b.com", "-a.com", "a.c", "x.1com"} {
		if _, err := NormalizeHostname(bad); err == nil || !strings.Contains(err.Error(), "Invalid domain name") {
			t.Errorf("%q accepted", bad)
		}
	}
	if got, _ := NormalizeCertDomain("*.Example.com"); got != "*.example.com" {
		t.Fatal(got)
	}
	if got, err := NormalizeRecordName("_acme-challenge.Example.com."); err != nil || got != "_acme-challenge.example.com" {
		t.Fatalf("%q %v", got, err)
	}
	if _, err := NormalizeRecordName("bad name.example.com"); err == nil || !strings.Contains(err.Error(), "Invalid record name") {
		t.Fatal(err)
	}
	if !WildcardCovers("*.a.com", "x.a.com") || WildcardCovers("*.a.com", "x.y.a.com") || WildcardCovers("*.a.com", "a.com") || WildcardCovers("a.com", "b.a.com") {
		t.Fatal("wildcard rules")
	}
	if rel, _ := RelativeName("a.b.example.com", "example.com"); rel != "a.b" {
		t.Fatal(rel)
	}
	if rel, _ := RelativeName("example.com", "example.com"); rel != "@" {
		t.Fatal(rel)
	}
	if _, err := RelativeName("other.org", "example.com"); err == nil {
		t.Fatal("outside zone accepted")
	}
}

func TestNewZoneRules(t *testing.T) {
	cases := []struct{ domain, zone, want string }{
		{"www.example.com", "", "example.com"},
		{"www.example.co.uk", "", "example.co.uk"},
		{"*.example.com", "", "example.com"},
		{"a.b.example.com", "b.example.com", "b.example.com"},
	}
	for _, c := range cases {
		var options []Option
		if c.zone != "" {
			options = append(options, WithZone(c.zone))
		}
		d, err := New("aws", c.domain, options...)
		if err != nil || d.Zone != c.want {
			t.Errorf("%s: %v %v", c.domain, d, err)
		}
	}
	if _, err := New("aws", "a.example.com", WithZone("other.com")); err == nil || !strings.Contains(err.Error(), `is not inside zone "other.com"`) {
		t.Fatal(err)
	}
	if _, err := New("gandi", "a.example.com", WithManageZone(true)); err == nil || !strings.Contains(err.Error(), "manageZone is only supported for the aws DNS provider") {
		t.Fatal(err)
	}
}

func TestMemoryDriverThroughDNS(t *testing.T) {
	t.Setenv("CLOUDGEAR_DNS_DRIVER", "memory")
	ResetMemory()
	ctx := context.Background()
	d, _ := New("aws", "www.example.com")
	if err := d.Upsert(ctx, Record{Name: "WWW.example.com.", Type: CNAME, Values: []string{"x.net"}, TTL: 60}); err != nil {
		t.Fatal(err)
	}
	other, _ := New("gandi", "api.example.com")
	got, err := other.Get(ctx, "www.example.com", CNAME)
	if err != nil || got == nil || got.Values[0] != "x.net" || got.TTL != 60 {
		t.Fatalf("%+v %v", got, err)
	}
	if err := d.Remove(ctx, "www.example.com", CNAME); err != nil {
		t.Fatal(err)
	}
	if got, _ := d.Get(ctx, "www.example.com", CNAME); got != nil {
		t.Fatal("not removed")
	}
	if err := d.Remove(ctx, "missing.example.com", A); err != nil {
		t.Fatal(err)
	}
	if err := d.Upsert(ctx, Record{Name: "x.other.org", Type: A, Values: []string{"1.1.1.1"}}); err == nil || !strings.Contains(err.Error(), `is not inside zone "example.com"`) {
		t.Fatal(err)
	}
}

func TestTokenSourceIsReadOnceAndRetriedAfterFailure(t *testing.T) {
	t.Setenv("CLOUDGEAR_DNS_DRIVER", "")
	var seen string
	t.Cleanup(func() { RegisterDriver("gandi", newGandiDriver) })
	RegisterDriver("gandi", func(_ context.Context, zone string, o DriverOptions) (Driver, error) {
		seen = o.Token
		return NewMemoryDriver("token-test"), nil
	})
	calls, fail := 0, true
	d, _ := New("gandi", "x.example.com", WithTokenSource(func(context.Context) (string, error) {
		calls++
		if fail {
			return "", io.ErrUnexpectedEOF
		}
		return "tok", nil
	}))
	if _, err := d.Get(context.Background(), "x.example.com", A); err == nil {
		t.Fatal("expected token error")
	}
	fail = false
	d.Get(context.Background(), "x.example.com", A)
	d.Get(context.Background(), "x.example.com", A)
	if calls != 2 || seen != "tok" {
		t.Fatalf("%d %q", calls, seen)
	}
}

func TestConcurrentFirstUseOpensOnce(t *testing.T) {
	t.Setenv("CLOUDGEAR_DNS_DRIVER", "")
	var tokens, opens atomic.Int32
	t.Cleanup(func() { RegisterDriver("gandi", newGandiDriver) })
	RegisterDriver("gandi", func(context.Context, string, DriverOptions) (Driver, error) {
		opens.Add(1)
		return NewMemoryDriver("concurrent-test"), nil
	})
	d, _ := New("gandi", "x.example.com", WithTokenSource(func(context.Context) (string, error) {
		tokens.Add(1)
		return "tok", nil
	}))
	var wg sync.WaitGroup
	for i := 0; i < 50; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, _ = d.Get(context.Background(), "x.example.com", A)
		}()
	}
	wg.Wait()
	if tokens.Load() != 1 || opens.Load() != 1 {
		t.Fatalf("tokens %d opens %d", tokens.Load(), opens.Load())
	}
}

func TestOutsideZoneGetAndRemove(t *testing.T) {
	t.Setenv("CLOUDGEAR_DNS_DRIVER", "memory")
	d, _ := New("aws", "www.example.com")
	if _, err := d.Get(context.Background(), "x.other.org", A); err == nil {
		t.Fatal("get accepted")
	}
	if err := d.Remove(context.Background(), "x.other.org", A); err == nil {
		t.Fatal("remove accepted")
	}
}

func TestUnknownProvider(t *testing.T) {
	t.Setenv("CLOUDGEAR_DNS_DRIVER", "")
	d, _ := New("azure", "x.example.com")
	if _, err := d.Get(context.Background(), "x.example.com", A); err == nil || !strings.Contains(err.Error(), `No DNS driver for provider "azure"`) {
		t.Fatal(err)
	}
}

func TestGandiDriver(t *testing.T) {
	var method, path, auth, body string
	status := 200
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		data, _ := io.ReadAll(r.Body)
		method, path, auth, body = r.Method, r.URL.Path, r.Header.Get("Authorization"), string(data)
		w.WriteHeader(status)
		_, _ = io.WriteString(w, `{"rrset_values":["x.net."],"rrset_ttl":600}`)
	}))
	defer server.Close()
	g := &gandiDriver{zone: "example.com", token: "tok", api: server.URL, client: server.Client()}
	ctx := context.Background()
	if err := g.Upsert(ctx, Record{Name: "www.example.com", Type: CNAME, Values: []string{"x.net"}, TTL: 10}); err != nil {
		t.Fatal(err)
	}
	if method != "PUT" || path != "/domains/example.com/records/www/CNAME" || auth != "Bearer tok" || body != `{"rrset_ttl":300,"rrset_values":["x.net."]}` {
		t.Fatalf("%s %s %s %s", method, path, auth, body)
	}
	if err := g.Upsert(ctx, Record{Name: "example.com", Type: TXT, Values: []string{`v=spf1`}, TTL: 99_999_999}); err != nil {
		t.Fatal(err)
	}
	if path != "/domains/example.com/records/@/TXT" || body != `{"rrset_ttl":2592000,"rrset_values":["\"v=spf1\""]}` {
		t.Fatalf("%s %s", path, body)
	}
	got, err := g.Get(ctx, "www.example.com", CNAME)
	if err != nil || got.TTL != 600 || got.Values[0] != "x.net." {
		t.Fatalf("%+v %v", got, err)
	}
	status = 404
	if got, err := g.Get(ctx, "www.example.com", A); got != nil || err != nil {
		t.Fatalf("%+v %v", got, err)
	}
	if err := g.Remove(ctx, "www.example.com", A); err != nil {
		t.Fatal(err)
	}
	status = 500
	if err := g.Upsert(ctx, Record{Name: "www.example.com", Type: A, Values: []string{"1.1.1.1"}}); err == nil || !strings.Contains(err.Error(), "Gandi PUT /domains/example.com/records/www/A failed: 500") {
		t.Fatal(err)
	}
	t.Setenv("GANDI_TOKEN", "")
	t.Setenv("GANDI_API_KEY", "")
	if err := (&gandiDriver{zone: "example.com", api: server.URL, client: server.Client()}).Remove(ctx, "www.example.com", A); err == nil || !strings.Contains(err.Error(), "Gandi credentials missing") {
		t.Fatal(err)
	}
	t.Setenv("GANDI_API_KEY", "k")
	status = 200
	_ = (&gandiDriver{zone: "example.com", api: server.URL, client: server.Client()}).Remove(ctx, "www.example.com", A)
	if auth != "Apikey k" {
		t.Fatal(auth)
	}
}

type fakeRoute53 struct {
	zones   []types.HostedZone
	sets    []types.ResourceRecordSet
	changes []types.Change
	listed  int
}

func (f *fakeRoute53) ListHostedZonesByName(context.Context, *route53.ListHostedZonesByNameInput, ...func(*route53.Options)) (*route53.ListHostedZonesByNameOutput, error) {
	f.listed++
	return &route53.ListHostedZonesByNameOutput{HostedZones: f.zones}, nil
}
func (f *fakeRoute53) ListResourceRecordSets(context.Context, *route53.ListResourceRecordSetsInput, ...func(*route53.Options)) (*route53.ListResourceRecordSetsOutput, error) {
	return &route53.ListResourceRecordSetsOutput{ResourceRecordSets: f.sets}, nil
}
func (f *fakeRoute53) ChangeResourceRecordSets(_ context.Context, in *route53.ChangeResourceRecordSetsInput, _ ...func(*route53.Options)) (*route53.ChangeResourceRecordSetsOutput, error) {
	f.changes = append(f.changes, in.ChangeBatch.Changes...)
	return &route53.ChangeResourceRecordSetsOutput{}, nil
}

func TestRoute53Driver(t *testing.T) {
	fake := &fakeRoute53{
		zones: []types.HostedZone{
			{Name: aws.String("example.com."), Id: aws.String("/hostedzone/PRIVATE"), Config: &types.HostedZoneConfig{PrivateZone: true}},
			{Name: aws.String("example.com."), Id: aws.String("/hostedzone/PUBLIC")},
		},
		sets: []types.ResourceRecordSet{{
			Name: aws.String(`\052.example.com.`), Type: types.RRTypeTxt, TTL: aws.Int64(120),
			ResourceRecords: []types.ResourceRecord{{Value: aws.String(`"v"`)}},
		}},
	}
	d := &route53Driver{zone: "example.com", client: fake}
	ctx := context.Background()
	if err := d.Upsert(ctx, Record{Name: "www.example.com", Type: TXT, Values: []string{"hello"}}); err != nil {
		t.Fatal(err)
	}
	change := fake.changes[0]
	if change.Action != types.ChangeActionUpsert || aws.ToString(change.ResourceRecordSet.Name) != "www.example.com." ||
		*change.ResourceRecordSet.TTL != DefaultTTL || aws.ToString(change.ResourceRecordSet.ResourceRecords[0].Value) != `"hello"` {
		t.Fatalf("%+v", change)
	}
	got, err := d.Get(ctx, "*.example.com", TXT)
	if err != nil || got == nil || got.TTL != 120 || got.Values[0] != `"v"` {
		t.Fatalf("%+v %v", got, err)
	}
	if got, _ := d.Get(ctx, "other.example.com", TXT); got != nil {
		t.Fatal("matched a different name")
	}
	if err := d.Remove(ctx, "*.example.com", TXT); err != nil || fake.changes[1].Action != types.ChangeActionDelete {
		t.Fatalf("%v %+v", err, fake.changes)
	}
	if fake.listed != 1 {
		t.Fatalf("zone listed %d times", fake.listed)
	}
	none := &route53Driver{zone: "example.com", client: &fakeRoute53{}}
	if err := none.Upsert(ctx, Record{Name: "a.example.com", Type: A, Values: []string{"1.1.1.1"}}); err == nil || !strings.Contains(err.Error(), `No public Route 53 hosted zone named "example.com"`) {
		t.Fatal(err)
	}
}

type pagingRoute53 struct {
	fakeRoute53
	pageSize int
}

func (f *pagingRoute53) ListResourceRecordSets(_ context.Context, in *route53.ListResourceRecordSetsInput, _ ...func(*route53.Options)) (*route53.ListResourceRecordSetsOutput, error) {
	start := aws.ToString(in.StartRecordName)
	if strings.Contains(start, "*") {
		return &route53.ListResourceRecordSetsOutput{}, nil
	}
	var rest []types.ResourceRecordSet
	for _, set := range f.sets {
		name := aws.ToString(set.Name)
		if name > start || (name == start && string(set.Type) >= string(in.StartRecordType)) {
			rest = append(rest, set)
		}
	}
	out := &route53.ListResourceRecordSetsOutput{ResourceRecordSets: rest}
	if len(rest) > f.pageSize {
		out.ResourceRecordSets = rest[:f.pageSize]
		out.IsTruncated = true
		out.NextRecordName, out.NextRecordType = rest[f.pageSize].Name, rest[f.pageSize].Type
	}
	return out, nil
}

func TestRoute53FindEscapesWildcardsAndPaginates(t *testing.T) {
	record := func(name string, kind types.RRType) types.ResourceRecordSet {
		return types.ResourceRecordSet{Name: aws.String(name), Type: kind, TTL: aws.Int64(60), ResourceRecords: []types.ResourceRecord{{Value: aws.String("v")}}}
	}
	fake := &pagingRoute53{pageSize: 1, fakeRoute53: fakeRoute53{
		zones: []types.HostedZone{{Name: aws.String("example.com."), Id: aws.String("/hostedzone/Z")}},
		sets: []types.ResourceRecordSet{
			record(`\052.example.com.`, types.RRTypeA),
			record(`\052.example.com.`, types.RRTypeCname),
			record(`\052.example.com.`, types.RRTypeTxt),
			record("www.example.com.", types.RRTypeA),
		},
	}}
	d := &route53Driver{zone: "example.com", client: fake}
	ctx := context.Background()
	if err := d.Remove(ctx, "*.example.com", TXT); err != nil || len(fake.changes) != 1 || aws.ToString(fake.changes[0].ResourceRecordSet.Name) != `\052.example.com.` || fake.changes[0].ResourceRecordSet.Type != types.RRTypeTxt {
		t.Fatalf("%v %+v", err, fake.changes)
	}
	if got, err := d.Get(ctx, "*.example.com", AAAA); err != nil || got != nil {
		t.Fatalf("%+v %v", got, err)
	}
	if got, err := d.Get(ctx, "www.example.com", A); err != nil || got == nil {
		t.Fatalf("%+v %v", got, err)
	}
}
