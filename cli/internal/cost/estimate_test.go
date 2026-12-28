package cost

import (
	"reflect"
	"strings"
	"testing"

	"github.com/elaous/cloudgear/cli/internal/config"
	"github.com/elaous/cloudgear/cli/internal/graph"
)

func defaults(t *testing.T) Book {
	t.Helper()
	book, err := Default()
	if err != nil {
		t.Fatal(err)
	}
	return book
}

func estimate(t *testing.T, cfg *config.Config, data graph.Data) Report {
	t.Helper()
	report, err := Estimate(cfg, data, defaults(t), 100)
	if err != nil {
		t.Fatal(err)
	}
	return report
}

func lambda(name string) config.Function {
	return config.Function{Name: name, Type: "@aws.Lambda", Runtime: "nodejs22.x", MemoryMB: 256}
}

func counts(name string, calls ...graph.Call) graph.Data {
	return graph.Data{Functions: []graph.FunctionData{{Name: name, Calls: calls}}}
}

func TestTwoWritesDominateARoute(t *testing.T) {
	fn := lambda("foo")
	fn.Route = []config.Route{{Method: "POST", Path: "/foo"}}
	cfg := &config.Config{
		Resource: []config.Resource{{Name: "store", Type: "@aws.S3"}, {Name: "archive", Type: "@aws.S3"}},
		Function: []config.Function{fn},
	}
	report := estimate(t, cfg, counts("foo",
		graph.Call{Kind: "blob", Resource: "archive", Operation: "put", Count: 1},
		graph.Call{Kind: "blob", Resource: "store", Operation: "put", Count: 1},
	))
	got := report.PerMillion[0]
	if got.USD != 10.6167 {
		t.Errorf("per million %v, parts %+v", got.USD, got.Parts)
	}
	if !reflect.DeepEqual(got.InvokedBy, []string{"POST /foo"}) || got.AllSites {
		t.Errorf("got %+v", got)
	}
	if len(report.NotPriced) != 2 || report.FixedMonthlyTotal != 0 {
		t.Errorf("fixed %v, not priced %+v", report.FixedMonthlyTotal, report.NotPriced)
	}
}

func TestEachCallKindHasItsPrice(t *testing.T) {
	fn := lambda("f")
	fn.MemoryMB, fn.Architecture = 1024, "arm64"
	fn.Secret = []config.SecretBinding{
		{SecretRef: config.SecretRef{Service: "ssm", Path: "/a", Name: "X"}},
		{SecretRef: config.SecretRef{Service: "secretsmanager", Path: "/b"}, All: true},
	}
	cfg := &config.Config{
		Resource: []config.Resource{{Name: "data", Type: "@aws.S3"}, {Name: "remote", Type: "@gcp.GCS"}},
		Function: []config.Function{fn},
	}
	report := estimate(t, cfg, counts("f",
		graph.Call{Kind: "blob", Resource: "data", Operation: "delete", Count: 1},
		graph.Call{Kind: "blob", Resource: "data", Operation: "get", Count: 2, InLoop: 1, LoopSites: []string{"a.ts:3:5"}},
		graph.Call{Kind: "blob", Resource: "remote", Operation: "get", Count: 1},
		graph.Call{Kind: "secret", Resource: "/a/X", Operation: "get", Count: 1},
		graph.Call{Kind: "secret", Resource: "/b/Y", Operation: "get", Count: 1},
		graph.Call{Kind: "table", Resource: "orders", Operation: "put", Count: 1},
		graph.Call{Kind: "table", Resource: "orders", Operation: "query", Count: 1},
	))
	got := report.PerMillion[0]
	var prices []float64
	for _, p := range got.Parts {
		prices = append(prices, p.USD)
	}
	// requests, compute, S3 get ×2, KMS, write, read
	if want := []float64{0.2, 1.3333, 0.8, 3, 0.625, 0.125}; !reflect.DeepEqual(prices, want) {
		t.Errorf("got %v want %v: %+v", prices, want, got.Parts)
	}
	if want := []string{"blob get remote has no price"}; !reflect.DeepEqual(got.Uncounted, want) {
		t.Errorf("uncounted %q", got.Uncounted)
	}
	if want := []string{"blob get data: 1 of 2 call sites repeat (a.ts:3:5)"}; !reflect.DeepEqual(got.Loops, want) {
		t.Errorf("loops %q", got.Loops)
	}
}

func TestRoutesPayForWhatFrontsThem(t *testing.T) {
	fn := lambda("f")
	fn.Route = []config.Route{{Method: "GET", Path: "/a"}, {Method: "GET", Path: "/b"}}
	fn.Runtime = "provided.al2023"
	fn.Schedule = []string{"cron(0 3 * * ? *)"}
	for via, want := range map[string]string{"": "HTTP API requests", "cloudfront": "CloudFront HTTPS requests (US rate)"} {
		cfg := &config.Config{API: &config.API{Via: via}, Function: []config.Function{fn}}
		got := estimate(t, cfg, counts("f", graph.Call{Kind: "table", Resource: "t", Operation: "get", Count: 1})).PerMillion[0]
		if got.Parts[0].Item != want || got.Parts[0].USD != 1 || !got.AllSites {
			t.Errorf("via %q: %+v", via, got)
		}
	}
}

func TestAlwaysOnResourcesCostAMonth(t *testing.T) {
	kv := func(pairs ...string) (out []config.KV) {
		for i := 0; i < len(pairs); i += 2 {
			out = append(out, config.KV{Key: pairs[i], Value: pairs[i+1]})
		}
		return out
	}
	secret := config.SecretBinding{SecretRef: config.SecretRef{Service: "secretsmanager", Path: "/a", Name: "X"}}
	fn, again := lambda("f"), lambda("g")
	fn.Secret, again.Secret = []config.SecretBinding{secret}, []config.SecretBinding{secret}
	cfg := &config.Config{
		Region: "eu-west-1",
		Resource: []config.Resource{
			{Name: "cache.a", Type: "@aws.ElastiCache"},
			{Name: "cache.b", Type: "@aws.ElastiCache", Options: kv("engine", "redis", "size", "small")},
			{Name: "instance.a", Type: "@aws.EC2"},
			{Name: "instance.b", Type: "@aws.EC2", Options: kv("size", "medium", "disk_gb", "100", "image", "ami-0123456789abcdef0")},
			{Name: "db.a", Type: "@aws.RDS"},
			{Name: "stream.a", Type: "@aws.Kinesis", Options: kv("shards", "3", "retention_hours", "48")},
			{Name: "stream.b", Type: "@aws.Kinesis", Options: kv("mode", "on-demand")},
			{Name: "cache.dry", Type: "@aws.ElastiCache", Dry: true},
			{Name: "db.neon", Type: "@neon.Database"},
		},
		DNSZone:  []config.DNSZone{{Provider: "aws", Name: "example.com"}},
		Function: []config.Function{fn, again},
	}
	data := graph.Data{Functions: []graph.FunctionData{{Name: "f"}, {Name: "g"}}}
	report := estimate(t, cfg, data)
	got := map[string]float64{}
	for _, l := range report.FixedMonthly {
		got[l.Resource] = l.USD
	}
	want := map[string]float64{
		"cache.a": 9.344, "cache.b": 23.36,
		"instance.a": 6.772, "instance.b": 32.528,
		"db.a": 14.38, "stream.a": 32.85, "stream.b": 29.2,
		"zone example.com": 0.5, "secret /a/X": 0.4,
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %v\nwant %v", got, want)
	}
	if report.FixedMonthlyTotal != 149.334 {
		t.Errorf("total %v", report.FixedMonthlyTotal)
	}
	if len(report.Warnings) != 1 || !strings.Contains(report.Warnings[0], "eu-west-1") {
		t.Errorf("warnings %q", report.Warnings)
	}
}

func TestAStaleGraphIsRefused(t *testing.T) {
	_, err := Estimate(&config.Config{Function: []config.Function{lambda("new")}}, counts("old"), defaults(t), 100)
	if err == nil || !strings.Contains(err.Error(), `"new"`) {
		t.Errorf("got %v", err)
	}
}

func TestABookMustPriceEverything(t *testing.T) {
	_, err := Parse([]byte(`{"region":"us-east-1","effective":"2026-01-01","usd":{"lambda.request":1}}`))
	if err == nil || !strings.Contains(err.Error(), "s3.write") {
		t.Errorf("got %v", err)
	}
	if _, err := Parse([]byte(`{}`)); err == nil {
		t.Error("an empty book parsed")
	}
}

func TestOnlyASecretReadFromTheStoreIsPriced(t *testing.T) {
	ref := func(service, path, name string) config.SecretRef {
		return config.SecretRef{Service: service, Path: path, Name: name}
	}
	fn := lambda("f")
	fn.Secret = []config.SecretBinding{
		{SecretRef: ref("secretsmanager", "/a", "SAME"), Env: "SAME"},
		{SecretRef: ref("secretsmanager", "/a", "RENAMED"), Env: "OTHER"},
		{SecretRef: ref("ssm", "/all", ""), All: true},
	}
	token := ref("secretsmanager", "/dns", "TOKEN")
	cfg := &config.Config{
		Function:    []config.Function{fn},
		Certificate: []config.Certificate{{DNS: config.DNS{Token: &token}}},
		Mailer:      []config.Mailer{{DNS: config.DNS{Token: &token}}},
	}
	get := func(resource string) graph.Call {
		return graph.Call{Kind: "secret", Resource: resource, Operation: "get", Count: 1}
	}
	report := estimate(t, cfg, counts("f", get("/a/SAME"), get("/a/RENAMED"), get("/all/X")))
	got := report.PerMillion[0]
	if len(got.Parts) != 3 || got.Parts[2].USD != 5 || len(got.Uncounted) != 0 {
		t.Errorf("parts %+v uncounted %q", got.Parts, got.Uncounted)
	}
	var secrets []string
	for _, l := range report.FixedMonthly {
		secrets = append(secrets, l.Resource)
	}
	if want := []string{"secret /a/RENAMED", "secret /a/SAME", "secret /dns/TOKEN"}; !reflect.DeepEqual(secrets, want) {
		t.Errorf("got %q", secrets)
	}
}

func TestMethodRoutingRunsACloudFrontFunction(t *testing.T) {
	fn := lambda("f")
	fn.Route = []config.Route{{Method: "GET", Path: "/a"}}
	fn.Options = []config.KV{{Key: "tracing", Value: "Active"}, {Key: "ephemeral_storage_mb", Value: "1024"}}
	cfg := &config.Config{API: &config.API{Via: "cloudfront", MethodRouting: true}, Function: []config.Function{fn}}
	report := estimate(t, cfg, counts("f"))
	if got := report.PerMillion[0].Parts[1]; got.Item != "CloudFront Function executions" || got.USD != 0.1 {
		t.Errorf("got %+v", got)
	}
	if len(report.NotPriced) != 2 {
		t.Errorf("not priced %+v", report.NotPriced)
	}
}
