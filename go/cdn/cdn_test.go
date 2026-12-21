package cdn

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/acm"
	acmtypes "github.com/aws/aws-sdk-go-v2/service/acm/types"
	"github.com/aws/aws-sdk-go-v2/service/cloudfront"
	cftypes "github.com/aws/aws-sdk-go-v2/service/cloudfront/types"
	"github.com/elaous/cloudgear/go/blob"
	"github.com/elaous/cloudgear/go/dns"
	"github.com/elaous/cloudgear/go/functions"
)

func newCert(t *testing.T, provider, domain string) *Cert {
	t.Helper()
	d, err := dns.New(provider, domain)
	if err != nil {
		t.Fatal(err)
	}
	c, err := NewCert(provider, d)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func isolate(t *testing.T) {
	t.Setenv("CLOUDGEAR_CERT_DRIVER", "memory")
	t.Setenv("CLOUDGEAR_CDN_DRIVER", "memory")
	t.Setenv("CLOUDGEAR_ENDPOINTS_FILE", filepath.Join(t.TempDir(), "none.json"))
	ResetMemory()
}

func TestValidation(t *testing.T) {
	isolate(t)
	bucket, _ := blob.New("aws", "s3://my-bucket")
	gcsBucket, _ := blob.New("gcp", "gs://my-bucket")
	router, _ := functions.New("aws")
	cert := newCert(t, "aws", "www.example.com")
	wild := newCert(t, "aws", "*.example.com")
	cases := []struct {
		name    string
		cert    *Cert
		options Options
		want    string
	}{
		{"neither", cert, Options{}, "exactly one of `Bucket` and `Router`"},
		{"both", cert, Options{Bucket: bucket, Router: router}, "exactly one of"},
		{"bucket provider", cert, Options{Bucket: gcsBucket}, `its bucket uses "gcp"`},
		{"wildcard needs domain", wild, Options{Bucket: bucket}, "needs the hostname it serves"},
		{"wildcard two labels", wild, Options{Bucket: bucket, Domain: "a.b.example.com"}, "exactly one label"},
		{"domain mismatch", cert, Options{Bucket: bucket, Domain: "other.example.com"}, "use a wildcard Cert"},
		{"resolver on bucket", cert, Options{Bucket: bucket, Resolver: "pnm"}, "only applies to a CDN that serves a router"},
		{"unknown resolver", cert, Options{Router: router, Resolver: "x"}, `must be "path" or "pnm"`},
	}
	for _, c := range cases {
		if _, err := New("aws", c.cert, c.options); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: %v", c.name, err)
		}
	}
	if _, err := New("gcp", cert, Options{Bucket: gcsBucket}); err == nil || !strings.Contains(err.Error(), `its certificate uses "aws"`) {
		t.Fatal(err)
	}
	gcpCert := newCert(t, "gcp", "www.example.com")
	gcpRouter, _ := functions.New("gcp")
	if _, err := New("gcp", gcpCert, Options{Router: gcpRouter}); err == nil || !strings.Contains(err.Error(), "bucket only") {
		t.Fatal(err)
	}
	if _, err := New("gcp", gcpCert, Options{Bucket: gcsBucket, PriceClass: PriceClass100, WebACL: KeepWebACL}); err == nil || !strings.Contains(err.Error(), "PriceClass, WebACL only apply to a CloudFront CDN") {
		t.Fatal(err)
	}
	if _, err := New("azure", cert, Options{Bucket: bucket}); err == nil || !strings.Contains(err.Error(), "not supported yet") {
		t.Fatal(err)
	}
	ok, err := New("aws", wild, Options{Bucket: bucket, Domain: "Files.Example.com"})
	if err != nil || ok.Domain() != "files.example.com" {
		t.Fatalf("%v %v", ok, err)
	}
}

func TestStatusAndURLThroughMemory(t *testing.T) {
	isolate(t)
	bucket, _ := blob.New("aws", "s3://my-bucket")
	c, _ := New("aws", newCert(t, "aws", "www.example.com"), Options{Bucket: bucket})
	ctx := context.Background()
	if _, err := c.URL(ctx); err == nil || !strings.Contains(err.Error(), "is not deployed") {
		t.Fatal(err)
	}
	NewMemoryDriver().Set("www.example.com", Info{State: StateDeployed, URL: "https://d1.cloudfront.net"})
	if url, err := c.URL(ctx); err != nil || url != "https://d1.cloudfront.net" {
		t.Fatalf("%q %v", url, err)
	}
	NewMemoryCertDriver().Set("www.example.com", CertInfo{State: CertIssued, ID: "arn"})
	if info, _ := c.Cert.Status(ctx); info.State != CertIssued || info.ID != "arn" {
		t.Fatalf("%+v", info)
	}
}

func TestDeployedEndpointsFile(t *testing.T) {
	isolate(t)
	file := filepath.Join(t.TempDir(), "endpoints.json")
	write := func(body string) {
		if err := os.WriteFile(file, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("CLOUDGEAR_ENDPOINTS_FILE", file)
	write(`{"cdns":{"a.example.com":{"url":"https://own"}},"cdn":{"domain":"b.example.com","url":"https://legacy"},"api":{"domain":"c.example.com","via":"cloudfront"}}`)
	for domain, want := range map[string]string{"a.example.com": "https://own", "b.example.com": "https://legacy", "c.example.com": "https://c.example.com", "d.example.com": ""} {
		if got := readDeployedCDN(domain); got != want {
			t.Errorf("%s: %q", domain, got)
		}
	}
	write(`{"api":{"domain":"c.example.com","url":"https://d1.CloudFront.net"}}`)
	if readDeployedCDN("c.example.com") != "https://c.example.com" {
		t.Fatal("distribution url")
	}
	write(`{"api":{"domain":"c.example.com","url":"https://execute-api.amazonaws.com"}}`)
	if readDeployedCDN("c.example.com") != "" {
		t.Fatal("api gateway url")
	}
	write(`not json`)
	if readDeployedCDN("c.example.com") != "" {
		t.Fatal("bad json")
	}
}

func TestObjectPath(t *testing.T) {
	good := map[string]string{
		"a/b.txt":   "/a/b.txt",
		"/a b":      "/a%20b",
		"/é":        "/%C3%A9",
		"/a/../b":   "/b",
		"/x?q=1 2":  "/x?q=1%202",
		"/a%2eb":    "/a%2eb",
		"/a#frag":   "/a",
		"/a/%2e/b":  "/a/b",
		"/a\t/b":    "/a/b",
		"/a/.%2e/b": "/b",
		"/a/%2e./b": "/b",
		"/100%":     "/100%25",
		"/%zz":      "/%25zz",
		"/x?y=\\z":  "/x?y=\\z",
		"/x?a='":    "/x?a=%27",
	}
	for input, want := range good {
		if got, err := objectPath(input); err != nil || got != want {
			t.Errorf("%q: %q %v", input, got, err)
		}
	}
	for _, bad := range []string{"https://evil.com/x", "//evil.com", `\\evil.com`, "/../x", "/a/%2e%2e/%2E%2e/x", "ftp://x", "\\dir\\file"} {
		if _, err := objectPath(bad); err == nil {
			t.Errorf("%q accepted", bad)
		}
	}
}

func TestFetchBucketObject(t *testing.T) {
	isolate(t)
	var method, path string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		method, path = r.Method, r.URL.RequestURI()
		if r.URL.Path == "/moved" {
			http.Redirect(w, r, "/elsewhere", http.StatusFound)
			return
		}
		_, _ = w.Write([]byte("ok"))
	}))
	defer server.Close()
	bucket, _ := blob.New("aws", "s3://my-bucket")
	c, _ := New("aws", newCert(t, "aws", "www.example.com"), Options{Bucket: bucket})
	NewMemoryDriver().Set("www.example.com", Info{State: StateDeployed, URL: server.URL + "/"})
	ctx := context.Background()
	res, err := c.Fetch(ctx, "index.html?v=1", functions.FetchOptions{})
	if err != nil || res.StatusCode != 200 || method != "GET" || path != "/index.html?v=1" {
		t.Fatalf("%v %v %s %s", res, err, method, path)
	}
	res.Body.Close()
	res, _ = c.Fetch(ctx, "/moved", functions.FetchOptions{Method: "head"})
	if res.StatusCode != http.StatusFound || method != "HEAD" {
		t.Fatalf("%d %s", res.StatusCode, method)
	}
	res.Body.Close()
	if _, err := c.Fetch(ctx, "x", functions.FetchOptions{Method: "POST"}); err == nil || !strings.Contains(err.Error(), "read-only") {
		t.Fatal(err)
	}
	if _, err := c.Fetch(ctx, "x", functions.FetchOptions{Body: "b"}); err == nil || !strings.Contains(err.Error(), "cannot have a body") {
		t.Fatal(err)
	}
	if _, err := c.Fetch(ctx, "https://evil.com", functions.FetchOptions{}); err == nil {
		t.Fatal("host accepted")
	}
}

func TestEdgeID(t *testing.T) {
	a := EdgeID("*.Example.com", "-https-rule", 0)
	if len(a) > 63 || !strings.HasPrefix(a, "cg-wildcard-example-com-") || !strings.HasSuffix(a, "-https-rule") {
		t.Fatal(a)
	}
	if EdgeID("a-b.com", "", 0) == EdgeID("a.b.com", "", 0) {
		t.Fatal("sanitised names collide")
	}
	if long := EdgeID(strings.Repeat("a", 80)+".com", "-https-rule", 0); len(long) > 63 {
		t.Fatal(len(long))
	}
}

type fakeACM struct{ pages []*acm.ListCertificatesOutput }

func (f *fakeACM) ListCertificates(_ context.Context, in *acm.ListCertificatesInput, _ ...func(*acm.Options)) (*acm.ListCertificatesOutput, error) {
	if in.NextToken == nil {
		return f.pages[0], nil
	}
	return f.pages[1], nil
}

func TestACMPrefersIssuedThenNewest(t *testing.T) {
	old, newer := time.Unix(100, 0), time.Unix(200, 0)
	summary := func(arn string, status acmtypes.CertificateStatus, created time.Time, domain string) acmtypes.CertificateSummary {
		return acmtypes.CertificateSummary{CertificateArn: aws.String(arn), DomainName: aws.String(domain), Status: status, CreatedAt: &created}
	}
	d := &acmDriver{client: &fakeACM{pages: []*acm.ListCertificatesOutput{
		{NextToken: aws.String("n"), CertificateSummaryList: []acmtypes.CertificateSummary{
			summary("failed-new", acmtypes.CertificateStatusFailed, newer, "a.com"),
			summary("issued-old", acmtypes.CertificateStatusIssued, old, "a.com"),
			summary("other", acmtypes.CertificateStatusIssued, newer, "b.com"),
		}},
		{CertificateSummaryList: []acmtypes.CertificateSummary{
			summary("issued-new", acmtypes.CertificateStatusIssued, newer, "a.com"),
			summary("pending", acmtypes.CertificateStatusPendingValidation, newer, "c.com"),
		}},
	}}}
	ctx := context.Background()
	if got, _ := d.Describe(ctx, "a.com"); got.ID != "issued-new" || got.State != CertIssued {
		t.Fatalf("%+v", got)
	}
	if got, _ := d.Describe(ctx, "c.com"); got.State != CertPending {
		t.Fatalf("%+v", got)
	}
	if got, _ := d.Describe(ctx, "none.com"); got.State != CertNone {
		t.Fatalf("%+v", got)
	}
}

type fakeCloudFront struct {
	pages []*cloudfront.ListDistributionsOutput
}

func (f *fakeCloudFront) ListDistributions(_ context.Context, in *cloudfront.ListDistributionsInput, _ ...func(*cloudfront.Options)) (*cloudfront.ListDistributionsOutput, error) {
	if in.Marker == nil {
		return f.pages[0], nil
	}
	return f.pages[1], nil
}

func TestCloudFrontPaginatesAndMapsStatus(t *testing.T) {
	item := func(id, status string, aliases ...string) cftypes.DistributionSummary {
		return cftypes.DistributionSummary{Id: aws.String(id), Status: aws.String(status), DomainName: aws.String(id + ".cloudfront.net"), Aliases: &cftypes.Aliases{Items: aliases}}
	}
	d := &cloudFrontDriver{client: &fakeCloudFront{pages: []*cloudfront.ListDistributionsOutput{
		{DistributionList: &cftypes.DistributionList{IsTruncated: aws.Bool(true), NextMarker: aws.String("m"), Items: []cftypes.DistributionSummary{item("d0", "Deployed", "x.com")}}},
		{DistributionList: &cftypes.DistributionList{Items: []cftypes.DistributionSummary{item("d1", "InProgress", "a.com")}}},
	}}}
	ctx := context.Background()
	if got, _ := d.Describe(ctx, "a.com"); got.State != StateDeploying || got.ID != "d1" || got.URL != "https://d1.cloudfront.net" {
		t.Fatalf("%+v", got)
	}
	if got, _ := d.Describe(ctx, "x.com"); got.State != StateDeployed {
		t.Fatalf("%+v", got)
	}
	if got, _ := d.Describe(ctx, "none.com"); got.State != StateNone {
		t.Fatalf("%+v", got)
	}
}

type fakeRequester map[string]string

func (f fakeRequester) project(context.Context) (string, error) { return "proj", nil }
func (f fakeRequester) get(_ context.Context, url string) ([]byte, error) {
	if body, ok := f[url]; ok {
		return []byte(body), nil
	}
	return nil, nil
}

func TestGCPDrivers(t *testing.T) {
	ctx := context.Background()
	rule := "https://compute.googleapis.com/compute/v1/projects/proj/global/forwardingRules/" + EdgeID("a.com", "-https-rule", 0)
	cdn := &gcpCDNDriver{auth: fakeRequester{rule: `{"name":"r1"}`}}
	if got, _ := cdn.Describe(ctx, "a.com"); got.State != StateDeployed || got.ID != "r1" || got.URL != "https://a.com" {
		t.Fatalf("%+v", got)
	}
	if got, _ := cdn.Describe(ctx, "b.com"); got.State != StateNone {
		t.Fatalf("%+v", got)
	}
	certURL := "https://certificatemanager.googleapis.com/v1/projects/proj/locations/global/certificates/" + EdgeID("a.com", "", 0)
	cert := &gcpCertDriver{auth: fakeRequester{certURL: `{"name":"c1","managed":{"state":"PROVISIONING"}}`}}
	if got, _ := cert.Describe(ctx, "a.com"); got.State != CertPending || got.ID != "c1" {
		t.Fatalf("%+v", got)
	}
	if got, _ := cert.Describe(ctx, "b.com"); got.State != CertNone {
		t.Fatalf("%+v", got)
	}
}

func TestUnknownProviderDrivers(t *testing.T) {
	t.Setenv("CLOUDGEAR_CERT_DRIVER", "")
	t.Setenv("CLOUDGEAR_CDN_DRIVER", "")
	if _, err := createCertDriver(context.Background(), "azure", CertDriverOptions{}); err == nil || !strings.Contains(err.Error(), "No certificate driver") {
		t.Fatal(err)
	}
	if _, err := createDriver(context.Background(), "azure"); err == nil || !strings.Contains(err.Error(), "No CDN driver") {
		t.Fatal(err)
	}
}

type failingRequester struct{}

func (failingRequester) project(context.Context) (string, error) { return "proj", nil }
func (failingRequester) get(context.Context, string) ([]byte, error) {
	return []byte("not json"), nil
}

func TestGCPBadBodyIsAnError(t *testing.T) {
	if _, err := (&gcpCDNDriver{auth: failingRequester{}}).Describe(context.Background(), "a.com"); err == nil {
		t.Fatal("bad body accepted")
	}
	if _, err := (&gcpCertDriver{auth: failingRequester{}}).Describe(context.Background(), "a.com"); err == nil {
		t.Fatal("bad body accepted")
	}
}

type countingCert struct{ calls *int }

func (c countingCert) Describe(context.Context, string) (CertInfo, error) {
	*c.calls++
	return CertInfo{State: CertIssued}, nil
}

func TestInjectedAndRegisteredDrivers(t *testing.T) {
	t.Setenv("CLOUDGEAR_CERT_DRIVER", "")
	t.Setenv("CLOUDGEAR_CDN_DRIVER", "")
	calls := 0
	d, _ := dns.New("aws", "www.example.com")
	cert, _ := NewCert("aws", d, WithCertDriver(countingCert{&calls}))
	if info, _ := cert.Status(context.Background()); info.State != CertIssued || calls != 1 {
		t.Fatal(info, calls)
	}
	RegisterDriver("aws", func(context.Context) (Driver, error) { return NewMemoryDriver(), nil })
	defer RegisterDriver("aws", newCloudFrontDriver)
	ResetMemory()
	bucket, _ := blob.New("aws", "s3://my-bucket")
	site, _ := New("aws", cert, Options{Bucket: bucket})
	if info, err := site.Status(context.Background()); err != nil || info.State != StateNone {
		t.Fatal(info, err)
	}
	if _, err := New("aws", nil, Options{}); err == nil {
		t.Fatal("nil cert accepted")
	}
	if _, err := NewCert("aws", nil); err == nil {
		t.Fatal("nil dns accepted")
	}
}

func TestFetchBucketObjectTimeoutCoversHeadersNotBody(t *testing.T) {
	isolate(t)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/slow-headers" {
			time.Sleep(300 * time.Millisecond)
		}
		w.WriteHeader(http.StatusOK)
		w.(http.Flusher).Flush()
		time.Sleep(150 * time.Millisecond)
		_, _ = w.Write([]byte("late"))
	}))
	defer server.Close()
	bucket, _ := blob.New("aws", "s3://my-bucket")
	c, _ := New("aws", newCert(t, "aws", "www.example.com"), Options{Bucket: bucket})
	NewMemoryDriver().Set("www.example.com", Info{State: StateDeployed, URL: server.URL + "/"})
	ctx := context.Background()
	if _, err := c.Fetch(ctx, "slow-headers", functions.FetchOptions{Timeout: 50 * time.Millisecond}); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("headers should time out: %v", err)
	}
	res, err := c.Fetch(ctx, "slow-body", functions.FetchOptions{Timeout: 100 * time.Millisecond})
	if err != nil {
		t.Fatal(err)
	}
	body, err := io.ReadAll(res.Body)
	_ = res.Body.Close()
	if err != nil || string(body) != "late" {
		t.Fatalf("%q %v", body, err)
	}
	if _, err := c.Fetch(ctx, "x", functions.FetchOptions{Timeout: -time.Second}); err == nil {
		t.Fatal("negative timeout accepted")
	}
}

func TestResolverBuildsThePathAndQuery(t *testing.T) {
	router, err := functions.New("aws")
	if err != nil {
		t.Fatal(err)
	}
	c, err := New("aws", newCert(t, "aws", "api.example.com"), Options{Router: router})
	if err != nil {
		t.Fatal(err)
	}
	if got := c.Resolver().Name; got != "pnm" {
		t.Fatalf("got %q", got)
	}
	got, err := c.Resolver().URLFor("/api/items?z=1", url.Values{"a": {"2"}})
	if err != nil || got != "/api/items?z=1&a=2" {
		t.Fatalf("got %q, %v", got, err)
	}
	if _, err := c.Resolver().URLFor("https://evil.example/x", nil); err == nil || !strings.Contains(err.Error(), "the CDN owns the host") {
		t.Fatal(err)
	}
	p, err := New("aws", newCert(t, "aws", "api.example.com"), Options{Router: router, Resolver: "path"})
	if err != nil || p.Resolver().Name != "path" {
		t.Fatalf("got %v, %v", p, err)
	}
}
