package analyze

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/elaous/cloudgear/cli/internal/jsonx"
)

func TestDeclValidationWithoutSyntaxTree(t *testing.T) {
	policyDoc := jsonx.Object{
		{Key: "Version", Value: jsonx.String("2012-10-17")},
		{Key: "Statement", Value: jsonx.Array{jsonx.Object{
			{Key: "Effect", Value: jsonx.String("Allow")},
			{Key: "Action", Value: jsonx.String("s3:GetObject")},
			{Key: "Resource", Value: jsonx.String("*")},
		}}},
	}
	cases := []struct {
		name string
		run  func() error
		want string
	}{
		{"network provider", func() error {
			_, err := (&NetworkDecl{At: "a.ts:1: Network", Provider: "gcp"}).validate()
			return err
		}, `a.ts:1: Network provider must be "aws"`},
		{"network subnets need vpc", func() error {
			_, err := (&NetworkDecl{At: "a.ts:1: Network", Provider: "aws", Subnets: OptionalStrings{Values: []string{"subnet-0123456789abcdef0"}, Set: true}}).validate()
			return err
		}, "subnets and securityGroups need a vpc"},
		{"cache engine", func() error {
			_, err := (&CacheDecl{At: "a.ts:1", Name: "c", Engine: OptionalString{Value: "x", Set: true}}).validate(&Model{})
			return err
		}, `Unsupported cache engine "x"`},
		{"instance size", func() error {
			_, err := (&InstanceDecl{At: "a.ts:1", Name: "i", Size: OptionalString{Value: "huge", Set: true}}).validate(&Model{})
			return err
		}, `Unsupported instance size "huge"`},
		{"dns provider", func() error {
			_, err := (&DNSDecl{At: "a.ts:1", Provider: "other", Domain: "example.com"}).validate()
			return err
		}, `DNS provider must be "gandi", "aws" or "vercel"`},
		{"dns manage zone", func() error {
			_, err := (&DNSDecl{At: "a.ts:1", Provider: "gandi", Domain: "example.com", ManageZone: true}).validate()
			return err
		}, "manageZone is only supported for the aws DNS provider"},
		{"cert provider", func() error {
			_, err := (&CertDecl{At: "a.ts:1", Provider: "azure"}).validate(nil)
			return err
		}, `Cert provider must be "aws" or "gcp"`},
		{"cert gcp region", func() error {
			_, err := (&CertDecl{At: "a.ts:1", Provider: "gcp", Region: "us-east-1"}).validate(nil)
			return err
		}, "a gcp Cert is global"},
		{"policy name", func() error {
			_, err := (&PolicyDecl{At: "a.ts:1", Provider: "aws", Name: "cloudgear-x", Document: policyDoc}).validate(&Model{}, map[string]string{})
			return err
		}, "is reserved"},
		{"policy needs document", func() error {
			_, err := (&PolicyDecl{At: "a.ts:1", Provider: "aws", Name: "p"}).validate(&Model{}, map[string]string{})
			return err
		}, "a Policy needs a document"},
		{"web site provider", func() error {
			_, _, _, err := (&WebSiteDecl{At: "a.ts:1", Provider: "azure"}).validate(nil)
			return err
		}, `BlobStoreWebSite supports providers "aws" and "gcp"`},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			err := c.run()
			if err == nil || !strings.Contains(err.Error(), c.want) {
				t.Fatalf("got %v, want an error containing %q", err, c.want)
			}
		})
	}
}

func TestNetworkDeclOptions(t *testing.T) {
	d := &NetworkDecl{At: "a.ts:1: Network", Provider: "aws", VPC: OptionalString{Value: "vpc-0123456789abcdef0", Set: true}}
	got, err := d.validate()
	if err != nil || len(got) != 1 || got[0] != (Option{"vpc", "vpc-0123456789abcdef0"}) {
		t.Fatalf("got %v, %v", got, err)
	}
	if got, _ := (*NetworkDecl)(nil).options(); len(got) != 1 || got[0] != (Option{"vpc", "default"}) {
		t.Fatalf("no network must mean the default VPC, got %v", got)
	}
}

func wantError(t *testing.T, err error, want string) {
	t.Helper()
	if err == nil || !strings.Contains(err.Error(), want) {
		t.Fatalf("got %v, want an error containing %q", err, want)
	}
}

func newEdgeValidator(model *Model) *edgeValidator {
	return &edgeValidator{model: model, hostnames: map[string]string{}, cdnCerts: map[*Certificate]bool{}}
}

func awsCert(domain, zone string) *Certificate {
	return &Certificate{Provider: "aws", Domain: domain, DNS: Dns{Domain: domain, Zone: zone}}
}

func TestEdgeClaims(t *testing.T) {
	v := newEdgeValidator(&Model{})
	if err := v.claimHost("a.example.com", "x.ts:1"); err != nil {
		t.Fatal(err)
	}
	wantError(t, v.claimHost("a.example.com", "x.ts:2"), `"a.example.com" is already served by the CDN at x.ts:1`)

	exact, wild := awsCert("a.example.com", "example.com"), awsCert("*.example.com", "example.com")
	for _, cert := range []*Certificate{exact, wild} {
		if err := v.claimCert(cert, "x.ts:1"); err != nil {
			t.Fatal(err)
		}
	}
	wantError(t, v.claimCert(exact, "x.ts:2"), "two CDNs cannot share a Cert")
	if err := v.claimCert(wild, "x.ts:2"); err != nil {
		t.Fatalf("a wildcard Cert may be shared: %v", err)
	}
}

func TestServedHost(t *testing.T) {
	exact, wild := awsCert("a.example.com", "example.com"), awsCert("*.example.com", "example.com")
	given := func(v string) OptionalString { return OptionalString{Value: v, Set: true} }
	if host, err := servedHost(exact, OptionalString{}, "x"); err != nil || host != "a.example.com" {
		t.Fatalf("got %q, %v", host, err)
	}
	if host, err := servedHost(wild, given("Files.Example.com"), "x"); err != nil || host != "files.example.com" {
		t.Fatalf("got %q, %v", host, err)
	}
	_, err := servedHost(wild, OptionalString{}, "x")
	wantError(t, err, "the CDN needs the hostname it serves")
	_, err = servedHost(wild, given("a.b.example.com"), "x")
	wantError(t, err, "a wildcard covers exactly one label")
	_, err = servedHost(exact, given("b.example.com"), "x")
	wantError(t, err, "use a wildcard Cert")
	wantError(t, subdomain("example.com", exact, "x", "the site"), "is the zone apex")
}

func TestCertDeclDuplicateAndSuccess(t *testing.T) {
	d := &CertDecl{At: "a.ts:1", Provider: "aws", DNS: Dns{Domain: "a.example.com", Zone: "example.com"}, Region: "us-east-1"}
	cert, err := d.validate(nil)
	if err != nil || cert.Domain != "a.example.com" || cert.Region != "us-east-1" {
		t.Fatalf("got %+v, %v", cert, err)
	}
	_, err = d.validate([]*Certificate{cert})
	wantError(t, err, `a certificate for "a.example.com" is already declared`)
}

func bucketStore(provider, name string, options ...Option) *Store {
	return &Store{Resource: &Resource{Name: name, Provider: provider, Options: options}}
}

func TestCDNDeclValidate(t *testing.T) {
	cert := awsCert("cdn.example.com", "example.com")
	decl := func(provider string, store *Store) *CDNDecl {
		return &CDNDecl{At: "a.ts:1", Provider: provider, Cert: cert, Bucket: store, Options: []Option{{"price_class", "x"}}}
	}
	model := &Model{}
	cdn, err := decl("aws", bucketStore("aws", "assets")).validate(newEdgeValidator(model))
	if err != nil || cdn.Domain != "cdn.example.com" || cdn.Bucket != "assets" || cert.Usage != "cdn" {
		t.Fatalf("got %+v, %v, usage %q", cdn, err, cert.Usage)
	}
	_, err = decl("aws", bucketStore("gcp", "assets")).validate(newEdgeValidator(model))
	wantError(t, err, `the CDN's bucket must use provider "aws"`)
	_, err = decl("azure", bucketStore("aws", "assets")).validate(newEdgeValidator(model))
	wantError(t, err, `CDN provider must be "aws" or "gcp"`)
	_, err = decl("gcp", bucketStore("gcp", "assets")).validate(newEdgeValidator(model))
	wantError(t, err, "the CDN uses provider")

	gcpCert := &Certificate{Provider: "gcp", Domain: "g.example.com", DNS: Dns{Zone: "example.com"}}
	private := &CDNDecl{At: "a.ts:1", Provider: "gcp", Cert: gcpCert, Bucket: bucketStore("gcp", "assets")}
	_, err = private.validate(newEdgeValidator(model))
	wantError(t, err, `options: { public_read: "true" }`)

	dotted := &Model{}
	if _, err = decl("aws", bucketStore("aws", "a.b")).validate(newEdgeValidator(dotted)); err != nil {
		t.Fatal(err)
	}
	if len(dotted.Warnings) != 1 || !strings.Contains(dotted.Warnings[0], "contains dots") {
		t.Fatalf("got warnings %v", dotted.Warnings)
	}
	cert.Region = "eu-west-1"
	_, err = decl("aws", bucketStore("aws", "assets")).validate(newEdgeValidator(model))
	wantError(t, err, "a CDN needs its certificate in us-east-1")
}

func TestRouterCDNDeclValidate(t *testing.T) {
	cert := awsCert("api.example.com", "example.com")
	decl := func() *RouterCDNDecl {
		return &RouterCDNDecl{At: "a.ts:1", Provider: "aws", Cert: cert, ServesAppRouter: true}
	}
	iam := func() *Model { return &Model{Authenticated: "iam"} }

	api, err := decl().validate(newEdgeValidator(iam()), "a.ts:9")
	if err != nil || api.Via != "cloudfront" || api.Domain != "api.example.com" || api.Certificate != "" {
		t.Fatalf("got %+v, %v", api, err)
	}
	d := decl()
	d.Provider = "gcp"
	_, err = d.validate(newEdgeValidator(iam()), "a.ts:9")
	wantError(t, err, "a gcp CDN serves a bucket only")
	d = decl()
	d.NamesBucket = true
	_, err = d.validate(newEdgeValidator(iam()), "a.ts:9")
	wantError(t, err, "either a bucket or a router")
	d = decl()
	d.ServesAppRouter = false
	_, err = d.validate(newEdgeValidator(iam()), "a.ts:9")
	wantError(t, err, "the CDN's router must be the app's FunctionRouter")
	_, err = decl().validate(newEdgeValidator(&Model{Authenticated: "none"}), "a.ts:9")
	wantError(t, err, `needs authenticated: "iam"`)
}

func TestRouterCDNResolver(t *testing.T) {
	cert := awsCert("api.example.com", "example.com")
	shared := func() *Model {
		return &Model{Authenticated: "iam", Functions: []*Function{
			{Name: "reads", Routes: []Route{{"GET", "/items", "reads"}}},
			{Name: "writes", Routes: []Route{{"POST", "/items", "writes"}}},
		}}
	}
	decl := func(resolver string) *RouterCDNDecl {
		d := &RouterCDNDecl{At: "a.ts:1", Provider: "aws", Cert: cert, ServesAppRouter: true}
		if resolver != "" {
			d.Resolver = OptionalString{Value: resolver, Set: true}
		}
		return d
	}
	for _, resolver := range []string{"", "pnm"} {
		api, err := decl(resolver).validate(newEdgeValidator(shared()), "a.ts:9")
		if err != nil || !api.MethodRouting {
			t.Fatalf("resolver %q: got %+v, %v", resolver, api, err)
		}
	}
	_, err := decl("path").validate(newEdgeValidator(shared()), "a.ts:9")
	wantError(t, err, `resolver "path" routes by path only`)
	one := &Model{Authenticated: "iam", Functions: []*Function{{Name: "all", Routes: []Route{{"*", "/items", "all"}}}}}
	api, err := decl("path").validate(newEdgeValidator(one), "a.ts:9")
	if err != nil || api.MethodRouting {
		t.Fatalf("got %+v, %v", api, err)
	}
	_, err = decl("other").validate(newEdgeValidator(shared()), "a.ts:9")
	wantError(t, err, `resolver must be "path" or "pnm"`)
	many := &Model{Authenticated: "iam"}
	for i := 0; i < 26; i++ {
		name := fmt.Sprintf("f%d", i)
		many.Functions = append(many.Functions, &Function{Name: name, Routes: []Route{{"GET", "/" + name, name}}})
	}
	if _, err = decl("").validate(newEdgeValidator(many), "a.ts:9"); err != nil {
		t.Fatal(err)
	}
	if len(many.Warnings) != 1 || !strings.Contains(many.Warnings[0], "26 origins") {
		t.Fatalf("got warnings %v", many.Warnings)
	}
}

func TestValidateRouterCert(t *testing.T) {
	model := &Model{Provider: "aws", Region: "eu-west-1"}
	cert := awsCert("api.example.com", "example.com")
	api, err := newEdgeValidator(model).validateRouterCert(cert, "a.ts:9")
	if err != nil || api.Domain != "api.example.com" || cert.Usage != "api" {
		t.Fatalf("got %+v, %v", api, err)
	}
	_, err = newEdgeValidator(model).validateRouterCert(awsCert("*.example.com", "example.com"), "a.ts:9")
	wantError(t, err, "a wildcard Cert cannot serve the router")
	_, err = newEdgeValidator(model).validateRouterCert(awsCert("example.com", "example.com"), "a.ts:9")
	wantError(t, err, "is the zone apex")
	other := awsCert("b.example.com", "example.com")
	other.Region = "us-east-1"
	_, err = newEdgeValidator(model).validateRouterCert(other, "a.ts:9")
	wantError(t, err, "must be in the function region (eu-west-1)")
	_, err = newEdgeValidator(&Model{Provider: "gcp"}).validateRouterCert(awsCert("c.example.com", "example.com"), "a.ts:9")
	wantError(t, err, "needs provider \"aws\"")
	v := newEdgeValidator(model)
	shared := awsCert("d.example.com", "example.com")
	v.cdnCerts[shared] = true
	_, err = v.validateRouterCert(shared, "a.ts:9")
	wantError(t, err, "cannot share a Cert")
}

func TestCacheAndInstanceDuplicatesAgainstModel(t *testing.T) {
	model := &Model{Caches: []*Cache{{Name: "c", File: "a.ts", Line: 3}}, Instances: []*Instance{{Name: "i", File: "a.ts", Line: 4}}}
	_, err := (&CacheDecl{At: "b.ts:1", Name: "c"}).validate(model)
	wantError(t, err, `Cache "c" is also declared at a.ts:3`)
	_, err = (&InstanceDecl{At: "b.ts:1", Name: "i"}).validate(model)
	wantError(t, err, `Instance "i" is also declared at a.ts:4`)

	cache, err := (&CacheDecl{At: "b.ts:1", Name: "d", Engine: OptionalString{Value: "redis", Set: true}}).validate(model)
	if err != nil || cache.Engine != "redis" || len(cache.Network) != 1 || cache.Network[0] != (Option{"vpc", "default"}) {
		t.Fatalf("got %+v, %v", cache, err)
	}
	disk := OptionalNumber{Text: "20", Value: 20, Set: true}
	instance, err := (&InstanceDecl{At: "b.ts:1", Name: "j", DiskGB: disk}).validate(model)
	if err != nil || instance.DiskGB != "20" {
		t.Fatalf("got %+v, %v", instance, err)
	}
}

func TestPolicyDeclDuplicatesAndWarnings(t *testing.T) {
	doc := jsonx.Object{
		{Key: "Version", Value: jsonx.String("2012-10-17")},
		{Key: "Statement", Value: jsonx.Array{jsonx.Object{
			{Key: "Effect", Value: jsonx.String("Allow")},
			{Key: "Action", Value: jsonx.String("*")},
			{Key: "Resource", Value: jsonx.String("*")},
		}}},
	}
	model, names := &Model{}, map[string]string{}
	policy, err := (&PolicyDecl{At: "a.ts:1", Provider: "aws", Name: "p", Document: doc}).validate(model, names)
	if err != nil || policy.Name != "p" || !strings.Contains(policy.Document, `"Version":"2012-10-17"`) {
		t.Fatalf("got %+v, %v", policy, err)
	}
	if len(model.Warnings) != 2 {
		t.Fatalf("got warnings %v", model.Warnings)
	}
	_, err = (&PolicyDecl{At: "b.ts:2", Provider: "aws", Name: "p", Document: doc}).validate(model, names)
	wantError(t, err, `a policy named "p" is also declared at a.ts:1`)
}

func TestDNSDeclSuccess(t *testing.T) {
	token := &SecretBinding{Name: "TOKEN"}
	dns, err := (&DNSDecl{At: "a.ts:1", Provider: "aws", Domain: "Www.Example.com", Token: token, ManageZone: true}).validate()
	if err != nil || dns.Domain != "www.example.com" || dns.Zone != "example.com" || dns.Provider != "aws" || dns.Token != token || !dns.ManageZone {
		t.Fatalf("got %+v, %v", dns, err)
	}
	_, err = (&DNSDecl{At: "a.ts:1", Provider: "aws", Domain: "a.example.com", Zone: OptionalString{Value: "other.org", Set: true}}).validate()
	wantError(t, err, `a.ts:1: Domain "a.example.com" is not inside zone "other.org"`)
}

func TestWebSiteDeclWithCorsAndFiles(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "index.html"), []byte("<p>hi</p>"), 0o644); err != nil {
		t.Fatal(err)
	}
	d := &WebSiteDecl{
		At: "a.ts:1", Provider: "aws",
		ErrorDocument: OptionalString{Value: "404.html", Set: true},
		HasCors:       true,
		Cors: []CorsRuleDecl{{
			Origins:       OptionalStrings{Values: []string{"https://example.com"}, Set: true},
			Methods:       OptionalStrings{Values: []string{"GET"}, Set: true},
			MaxAgeSeconds: OptionalString{Value: "60", Set: true},
		}},
		Files: &SiteFilesDecl{DirText: "./dist", Dir: dir, Root: dir, Prune: true, BuildCommand: OptionalString{Value: "make", Set: true}},
	}
	var built []string
	opts, siteDir, hasDir, err := d.validate(func(command, root string) error {
		built = append(built, command, root)
		return nil
	})
	if err != nil || !hasDir || siteDir != dir {
		t.Fatalf("got %v, %q, %v, %v", opts, siteDir, hasDir, err)
	}
	if len(built) != 2 || built[0] != "make" || built[1] != dir {
		t.Fatalf("got build calls %v", built)
	}
	got := map[string]string{}
	for _, o := range opts {
		got[o.Key] = o.Value
	}
	for key, want := range map[string]string{"index_document": "index.html", "error_document": "404.html", "site_files_count": "1", "site_prune": "true", "site_build_command": "make"} {
		if got[key] != want {
			t.Errorf("option %s: got %q, want %q", key, got[key], want)
		}
	}
	if !strings.Contains(got["cors"], `"max_age_seconds":60`) {
		t.Errorf("cors: got %q", got["cors"])
	}

	d.Files.Dir = filepath.Join(dir, "..")
	_, _, _, err = d.validate(nil)
	wantError(t, err, "is outside the project")
}
