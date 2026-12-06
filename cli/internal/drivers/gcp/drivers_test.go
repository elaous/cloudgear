package gcp

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/elaous/cloudgear/cli/internal/apply"
	"github.com/elaous/cloudgear/cli/internal/config"
	"github.com/elaous/cloudgear/cli/internal/drivers/bundles"
	"github.com/elaous/cloudgear/cli/internal/drivers/dns"
	"github.com/elaous/cloudgear/cli/internal/jsonx"
	"github.com/elaous/cloudgear/cli/internal/plan"
	"github.com/elaous/cloudgear/cli/internal/state"
)

type noContext struct{ entries map[string]state.Entry }

func (n noContext) Entry(key string) (state.Entry, bool) { e, ok := n.entries[key]; return e, ok }
func (n noContext) Entries() []state.Entry               { return nil }

func str(s string) jsonx.Value { return jsonx.String(s) }

func options(pairs ...string) jsonx.Object { return fromMap(pairs...) }

func gcsEntry(opts jsonx.Object) plan.DesiredEntry {
	spec := jsonx.Object{}.Set("physical_name", str("my-bucket")).Set("region", str("eu"))
	if opts != nil {
		spec = spec.Set("options", opts)
	}
	return plan.DesiredEntry{Kind: "resource", Type: "@gcp.GCS", Name: "assets", PhysicalName: "my-bucket", Spec: spec}
}

func baseDeps(store Storage) Deps {
	return Deps{
		Storage:        func(string) Storage { return store },
		DefaultProject: func(context.Context) (string, error) { return "proj", nil },
		Getenv:         func(string) string { return "" },
		Labels:         []Tag{{"cloudgear:managed-by", "cloudgear"}},
	}
}

func TestGCSCreateSendsPrivateBucketWithLabels(t *testing.T) {
	store := newMemoryStorage()
	driver := &gcsDriver{deps: baseDeps(store)}
	out, err := driver.Create(context.Background(), gcsEntry(options("versioning", "true", "storage_class", "NEARLINE", "index_document", "home.html")), noContext{})
	if err != nil {
		t.Fatal(err)
	}
	if got := outputMap(out); got["name"] != "my-bucket" || got["location"] != "EU" || got["project"] != "proj" {
		t.Fatalf("outputs %v", got)
	}
	body := store.created["my-bucket"]
	if body["location"] != "EU" || body["storageClass"] != "NEARLINE" {
		t.Fatalf("body %v", body)
	}
	if iam := body["iamConfiguration"].(map[string]any); iam["publicAccessPrevention"] != "enforced" {
		t.Fatalf("iam %v", iam)
	}
	if body["versioning"].(map[string]any)["enabled"] != true {
		t.Fatal("versioning should start enabled without files")
	}
	if site := body["website"].(map[string]any); site["mainPageSuffix"] != "home.html" || len(site) != 1 {
		t.Fatalf("website %v (null fields must be dropped)", site)
	}
	if body["labels"].(map[string]string)["cloudgear_resource"] != "assets" {
		t.Fatalf("labels %v", body["labels"])
	}
}

func TestGCSCreateExistingBucketNameIsExplained(t *testing.T) {
	store := newMemoryStorage()
	store.created["my-bucket"] = map[string]any{}
	_, err := (&gcsDriver{deps: baseDeps(store)}).Create(context.Background(), gcsEntry(nil), noContext{})
	if err == nil || !strings.Contains(err.Error(), `Bucket "my-bucket" already exists (bucket names are global)`) {
		t.Fatalf("got %v", err)
	}
}

func TestGCSUpdateRefusesMovingAndPatchesChanges(t *testing.T) {
	store := newMemoryStorage()
	driver := &gcsDriver{deps: baseDeps(store)}
	current := state.Entry{PhysicalName: "my-bucket", Spec: gcsEntry(nil).Spec, Outputs: fromMap("name", "my-bucket", "location", "EU", "project", "proj")}
	moved := gcsEntry(options("location", "us"))
	if _, err := driver.Update(context.Background(), moved, current, nil, noContext{}); err == nil || !strings.Contains(err.Error(), "cannot move from EU to US") {
		t.Fatalf("got %v", err)
	}
	wanted := gcsEntry(options("public_read", "true", "versioning", "true"))
	if _, err := driver.Update(context.Background(), wanted, current, nil, noContext{}); err != nil {
		t.Fatal(err)
	}
	patch := store.bucket("my-bucket").patches[0]
	if patch["versioning"].(map[string]any)["enabled"] != true || patch["iamConfiguration"].(map[string]any)["publicAccessPrevention"] != "inherited" {
		t.Fatalf("patch %v", patch)
	}
}

func TestGCSDeleteExplainsNonEmptyAndIgnoresMissing(t *testing.T) {
	store := newMemoryStorage("my-bucket")
	current := state.Entry{PhysicalName: "my-bucket", Spec: gcsEntry(nil).Spec, Outputs: fromMap("project", "proj")}
	if err := (&gcsDriver{deps: baseDeps(store)}).Delete(context.Background(), current, noContext{}); err != nil || !store.bucket("my-bucket").deleted {
		t.Fatalf("%v", err)
	}
	failing := &failingStorage{Storage: store, err: &APIError{Status: 409, Message: "not empty (HTTP 409)"}}
	err := (&gcsDriver{deps: baseDeps(failing)}).Delete(context.Background(), current, noContext{})
	if err == nil || !strings.Contains(err.Error(), "is not empty; empty it") {
		t.Fatalf("got %v", err)
	}
	failing.err = &APIError{Status: 404, Message: "gone (HTTP 404)"}
	if err := (&gcsDriver{deps: baseDeps(failing)}).Delete(context.Background(), current, noContext{}); err != nil {
		t.Fatalf("got %v", err)
	}
}

type failingStorage struct {
	Storage
	err error
}

func (f *failingStorage) Bucket(name string) Bucket {
	return failingBucket{Bucket: f.Storage.Bucket(name), err: f.err}
}

type failingBucket struct {
	Bucket
	err error
}

func (b failingBucket) Delete(context.Context) error { return b.err }

type fakeBundles struct{}

func (fakeBundles) ReadBundle(*config.Function) ([]byte, error) { return []byte("code"), nil }
func (fakeBundles) ReadIncluded(*config.Function) ([]bundles.File, error) {
	return nil, nil
}

func functionEntry(auth string, permissions jsonx.Array) plan.DesiredEntry {
	spec := jsonx.Object{}.
		Set("physical_name", str("proj-fn")).Set("runtime", str("nodejs22")).
		Set("memory_mb", jsonx.Number("256")).Set("timeout_s", jsonx.Number("30")).
		Set("auth", str(auth)).Set("env", options("A", "1")).Set("permissions", permissions)
	return plan.DesiredEntry{Kind: "function", Type: "@gcp.CloudFunction", Name: "fn", PhysicalName: "proj-fn", Spec: spec, Source: &config.Function{PhysicalName: "proj-fn"}}
}

const fnName = "projects/proj/locations/europe-west1/functions/proj-fn"

func functionFake(t *testing.T, buildError bool) (*fakeGoogle, *functionDriver, *memoryStorage) {
	deployed := false
	var policyPosts int
	fake, h := newFake(t, router(
		route{"GET cloudfunctions.googleapis.com/v2/" + fnName + ":getIamPolicy", fixed(ok(map[string]any{"etag": "x"}))},
		route{"POST cloudfunctions.googleapis.com/v2/" + fnName + ":setIamPolicy", func(call) reply { policyPosts++; return ok(map[string]any{}) }},
		route{"GET run.googleapis.com/v2/projects/proj/locations/europe-west1/services/proj-fn:getIamPolicy", fixed(ok(map[string]any{}))},
		route{"POST run.googleapis.com/v2/projects/proj/locations/europe-west1/services/proj-fn:setIamPolicy", fixed(ok(map[string]any{}))},
		route{"GET cloudfunctions.googleapis.com/v2/" + fnName, func(call) reply {
			if !deployed {
				return failure(404, "not found")
			}
			return ok(map[string]any{"state": "ACTIVE", "url": "https://fn.example", "serviceConfig": map[string]any{"service": "projects/proj/locations/europe-west1/services/proj-fn", "serviceAccountEmail": "cg-proj-fn@proj.iam.gserviceaccount.com"}})
		}},
		route{"POST iam.googleapis.com/v1/projects/proj/serviceAccounts", fixed(ok(map[string]any{}))},
		route{"DELETE iam.googleapis.com/v1/projects/proj/serviceAccounts/", fixed(ok(map[string]any{}))},
		route{"POST cloudfunctions.googleapis.com/v2/projects/proj/locations/europe-west1/functions:generateUploadUrl", fixed(ok(map[string]any{"uploadUrl": "https://upload.example/signed", "storageSource": map[string]any{"bucket": "gcf", "object": "o.zip"}}))},
		route{"PUT upload.example/signed", fixed(ok(nil))},
		route{"POST cloudfunctions.googleapis.com/v2/projects/proj/locations/europe-west1/functions?functionId=proj-fn", func(call) reply {
			deployed = true
			return ok(map[string]any{"name": "operations/op1", "done": false})
		}},
		route{"GET cloudfunctions.googleapis.com/v2/operations/op1", func(call) reply {
			if buildError {
				return ok(map[string]any{"name": "operations/op1", "done": true, "error": map[string]any{"message": "build failed"}})
			}
			return ok(map[string]any{"name": "operations/op1", "done": true})
		}},
		route{"DELETE cloudfunctions.googleapis.com/v2/" + fnName, fixed(ok(map[string]any{"name": "operations/del", "done": true}))},
	))
	store := newMemoryStorage("data")
	var slept time.Duration
	deps := baseDeps(store)
	driver := newFunctionDriver(deps, FunctionDeps{HTTP: h, Region: "europe-west1", Bundles: fakeBundles{}, Sleep: noSleep(&slept)})
	return fake, driver, store
}

func TestFunctionCreateDeploysGrantsAndOpensAccess(t *testing.T) {
	fake, driver, store := functionFake(t, false)
	permissions := jsonx.Array{jsonx.Object{{Key: "type", Value: str("@gcp.GCS")}, {Key: "physical_name", Value: str("data")}, {Key: "path", Value: str("")}, {Key: "actions", Value: jsonx.Array{str("storage.objects.get")}}}}
	out, err := driver.Create(context.Background(), functionEntry("none", permissions), noContext{})
	if err != nil {
		t.Fatal(err)
	}
	got := outputMap(out)
	if got["url"] != "https://fn.example" || got["name"] != fnName || got["region"] != "europe-west1" || got["service_account"] != "cg-proj-fn@proj.iam.gserviceaccount.com" || got["service_account_created"] != "true" || got["bucket_grants"] != `["data|roles/storage.objectViewer|"]` {
		t.Fatalf("outputs %v", got)
	}
	var keys []string
	for _, m := range out {
		keys = append(keys, m.Key)
	}
	if strings.Join(keys, ",") != "name,url,project,region,service_account,service_account_created,bucket_grants" {
		t.Fatalf("output order %v", keys)
	}
	seq := fake.sequence()
	order := []string{"GET cloudfunctions.googleapis.com/v2/" + fnName, "POST iam.googleapis.com/v1/projects/proj/serviceAccounts", "POST cloudfunctions.googleapis.com/v2/projects/proj/locations/europe-west1/functions:generateUploadUrl", "PUT upload.example/signed", "POST cloudfunctions.googleapis.com/v2/projects/proj/locations/europe-west1/functions?functionId=proj-fn"}
	at := 0
	for _, want := range order {
		found := false
		for ; at < len(seq); at++ {
			if strings.HasPrefix(seq[at], want) {
				found, at = true, at+1
				break
			}
		}
		if !found {
			t.Fatalf("missing %s in order:\n%s", want, strings.Join(seq, "\n"))
		}
	}
	body := fake.find("POST cloudfunctions.googleapis.com/v2/projects/proj/locations/europe-west1/functions?functionId")[0].json(t)
	labels := body["labels"].(map[string]any)
	if labels["cloudgear_service_account"] != "created" || labels["cloudgear_resource"] != "fn" || body["environment"] != "GEN_2" {
		t.Fatalf("body %s", fake.find("POST cloudfunctions.googleapis.com/v2/projects/proj/locations/europe-west1/functions?functionId")[0].body)
	}
	cfg := body["serviceConfig"].(map[string]any)
	if cfg["availableMemory"] != "256Mi" || cfg["serviceAccountEmail"] != "cg-proj-fn@proj.iam.gserviceaccount.com" || cfg["ingressSettings"] != "ALLOW_ALL" {
		t.Fatalf("serviceConfig %v", cfg)
	}
	if fake.count("POST cloudfunctions.googleapis.com/v2/"+fnName+":setIamPolicy") != 1 || fake.count("POST run.googleapis.com/v2/") != 1 {
		t.Fatalf("access not opened on both resources:\n%s", strings.Join(seq, "\n"))
	}
	if members := store.bucket("data").members("roles/storage.objectViewer"); len(members) != 1 || members[0] != "serviceAccount:cg-proj-fn@proj.iam.gserviceaccount.com" {
		t.Fatalf("bucket members %v", members)
	}
}

func TestFunctionCreateRemovesWhatAFailedBuildLeft(t *testing.T) {
	fake, driver, _ := functionFake(t, true)
	_, err := driver.Create(context.Background(), functionEntry("iam", jsonx.Array{}), noContext{})
	if err == nil || err.Error() != "deploying proj-fn failed: build failed" {
		t.Fatalf("got %v", err)
	}
	if fake.count("DELETE cloudfunctions.googleapis.com/v2/"+fnName) != 1 || fake.count("DELETE iam.googleapis.com/v1/projects/proj/serviceAccounts/cg-proj-fn@proj.iam.gserviceaccount.com") != 1 {
		t.Fatalf("no cleanup:\n%s", strings.Join(fake.sequence(), "\n"))
	}
}

func TestFunctionCreateNeedsARegion(t *testing.T) {
	_, driver, _ := functionFake(t, false)
	driver.fns.Region = ""
	_, err := driver.Create(context.Background(), functionEntry("iam", jsonx.Array{}), noContext{})
	if err == nil || err.Error() != "Set the router's region option, --region or GOOGLE_CLOUD_REGION to deploy to GCP" {
		t.Fatalf("got %v", err)
	}
}

func TestFunctionDeleteRemovesGrantsBeforeAccount(t *testing.T) {
	fake, driver, store := functionFake(t, false)
	email := "cg-proj-fn@proj.iam.gserviceaccount.com"
	store.bucket("data").policy.Bindings = []Binding{{Role: "roles/storage.objectViewer", Members: []string{"serviceAccount:" + email}}}
	current := state.Entry{PhysicalName: "proj-fn", Spec: functionEntry("iam", nil).Spec, Outputs: fromMap("name", fnName, "project", "proj", "service_account", email, "service_account_created", "true", "bucket_grants", `["data|roles/storage.objectViewer|"]`)}
	if err := driver.Delete(context.Background(), current, noContext{}); err != nil {
		t.Fatal(err)
	}
	if len(store.bucket("data").policy.Bindings) != 0 {
		t.Fatal("grant not removed")
	}
	seq := fake.sequence()
	if len(seq) != 2 || !strings.HasPrefix(seq[0], "DELETE cloudfunctions") || !strings.HasPrefix(seq[1], "DELETE iam.googleapis.com") {
		t.Fatalf("calls %v", seq)
	}
}

func TestFunctionUpdatePatchesWithMaskAndKeepsOutputsOnGrantFailure(t *testing.T) {
	fake, driver, store := functionFake(t, false)
	email := "cg-proj-fn@proj.iam.gserviceaccount.com"
	current := state.Entry{PhysicalName: "proj-fn", Spec: functionEntry("iam", nil).Spec, Outputs: fromMap("name", fnName, "url", "https://old", "project", "proj", "region", "europe-west1", "service_account", email)}
	deployedBefore := false
	_ = deployedBefore
	// The function must exist: create it through the fake first.
	if _, err := driver.Create(context.Background(), functionEntry("iam", jsonx.Array{}), noContext{}); err != nil {
		t.Fatal(err)
	}
	fake.mu.Lock()
	fake.calls = nil
	fake.mu.Unlock()
	fake.respond = router(
		route{"GET cloudfunctions.googleapis.com/v2/" + fnName, fixed(ok(map[string]any{"state": "ACTIVE", "url": "https://new"}))},
		route{"POST cloudfunctions.googleapis.com/v2/projects/proj/locations/europe-west1/functions:generateUploadUrl", fixed(ok(map[string]any{"uploadUrl": "https://upload.example/signed", "storageSource": map[string]any{"bucket": "gcf", "object": "o.zip"}}))},
		route{"PUT upload.example/signed", fixed(ok(nil))},
		route{"PATCH cloudfunctions.googleapis.com/v2/" + fnName, fixed(ok(map[string]any{"name": "operations/p", "done": true}))},
	)
	permissions := jsonx.Array{jsonx.Object{{Key: "type", Value: str("@gcp.GCS")}, {Key: "physical_name", Value: str("data")}, {Key: "path", Value: str("")}, {Key: "actions", Value: jsonx.Array{str("storage.objects.get")}}}}
	store.bucket("data").conflict = 5
	_, err := driver.Update(context.Background(), functionEntry("iam", permissions), current, []string{"code", "config"}, noContext{})
	var partial *apply.PartialError
	if !errors.As(err, &partial) {
		t.Fatalf("want a partial error, got %v", err)
	}
	if got := outputMap(partial.Outputs); got["url"] != "https://new" || got["bucket_grants"] != "[]" || got["project"] != "proj" {
		t.Fatalf("partial outputs %v", got)
	}
	patch := fake.find("PATCH ")[0]
	if !strings.HasSuffix(patch.url, "?updateMask=buildConfig.source,serviceConfig.availableMemory,serviceConfig.timeoutSeconds,serviceConfig.environmentVariables") {
		t.Fatal(patch.url)
	}
}

func certificateFake(t *testing.T, state string) (*fakeGoogle, *certificateDriver, dns.Driver) {
	base := "certificatemanager.googleapis.com/v1/projects/proj/locations/global"
	id := edgeID("www.example.com", "")
	fake, h := newFake(t, router(
		route{"POST " + base + "/dnsAuthorizations?dnsAuthorizationId=" + id, fixed(ok(map[string]any{"done": true}))},
		route{"GET " + base + "/dnsAuthorizations/" + id, fixed(ok(map[string]any{"domain": "www.example.com", "dnsResourceRecord": map[string]any{"name": "_acme-challenge.www.example.com.", "data": "token.authorize.certificatemanager.goog."}}))},
		route{"POST " + base + "/certificates?certificateId=" + id, fixed(ok(map[string]any{"done": true}))},
		route{"GET " + base + "/certificates/" + id, fixed(ok(map[string]any{"managed": map[string]any{"state": state, "provisioningIssue": map[string]any{"details": "CNAME missing"}}}))},
		route{"DELETE " + base + "/certificates/" + id, fixed(ok(map[string]any{"done": true}))},
	))
	dns.ResetMemory()
	driver, _ := dns.Create(context.Background(), "memory-not-set", "x", dns.Options{})
	_ = driver
	records := dns.NewMemoryDriver("example.com")
	var slept time.Duration
	edge := EdgeDeps{HTTP: h, Sleep: noSleep(&slept), DNS: func(context.Context, string, string, *config.SecretRef) (dns.Driver, error) { return records, nil }}
	return fake, &certificateDriver{deps: baseDeps(nil), edge: edge}, records
}

func certificateEntry() plan.DesiredEntry {
	spec := jsonx.Object{}.Set("domain", str("www.example.com")).Set("for_endpoint", jsonx.Bool(true)).Set("project", str("")).Set("dns_provider", str("gandi")).Set("dns_zone", str("example.com"))
	return plan.DesiredEntry{Type: "@gcp.Certificate", Name: "www.example.com", PhysicalName: "www.example.com", Spec: spec}
}

func TestCertificateCreateWritesValidationRecordAndWaitsForIssue(t *testing.T) {
	_, driver, records := certificateFake(t, "ACTIVE")
	out, err := driver.Create(context.Background(), certificateEntry(), noContext{})
	if err != nil {
		t.Fatal(err)
	}
	id := edgeID("www.example.com", "")
	got := outputMap(out)
	if got["certificate"] != "projects/proj/locations/global/certificates/"+id || got["validation_name"] != "_acme-challenge.www.example.com" || got["project"] != "proj" {
		t.Fatalf("outputs %v", got)
	}
	record, _ := records.Get(context.Background(), "_acme-challenge.www.example.com", dns.CNAME)
	if record == nil || record.Values[0] != "token.authorize.certificatemanager.goog." || record.TTL != 300 {
		t.Fatalf("record %+v", record)
	}
}

func TestCertificateCreateRefusesATakenName(t *testing.T) {
	_, driver, records := certificateFake(t, "ACTIVE")
	_ = records.Upsert(context.Background(), dns.Record{Name: "www.example.com", Type: dns.A, Values: []string{"1.2.3.4"}})
	_, err := driver.Create(context.Background(), certificateEntry(), noContext{})
	if err == nil || err.Error() != "DNS record www.example.com already exists (A 1.2.3.4); remove it or serve the site from another name" {
		t.Fatalf("got %v", err)
	}
}

func TestCertificateFailureDeletesCertificateAndKeepsProgress(t *testing.T) {
	fake, driver, _ := certificateFake(t, "FAILED")
	_, err := driver.Create(context.Background(), certificateEntry(), noContext{})
	var partial *apply.PartialError
	if !errors.As(err, &partial) || !strings.Contains(err.Error(), "failed: CNAME missing. It was deleted") {
		t.Fatalf("got %v", err)
	}
	got := outputMap(partial.Outputs)
	if got["certificate"] != "" || got["validation_name"] == "" || got["dns_authorization"] == "" {
		t.Fatalf("partial outputs %v", got)
	}
	if fake.count("DELETE certificatemanager") != 1 {
		t.Fatal("certificate not deleted")
	}
}

func TestCDNCreateBuildsTheLoadBalancerAndDeleteUndoesIt(t *testing.T) {
	cm := "certificatemanager.googleapis.com/v1/projects/proj/locations/global"
	cp := "compute.googleapis.com/compute/v1/projects/proj/global"
	done := fixed(ok(map[string]any{"name": "op", "status": "DONE"}))
	fake, h := newFake(t, router(
		route{"POST " + cm, fixed(ok(map[string]any{"done": true}))},
		route{"DELETE " + cm, fixed(ok(map[string]any{"done": true}))},
		route{"GET " + cp + "/addresses/", fixed(ok(map[string]any{"address": "34.1.2.3"}))},
		route{"POST " + cp, done},
		route{"DELETE " + cp, done},
	))
	store := newMemoryStorage("site")
	records := dns.NewMemoryDriver("cdn-example.com")
	var slept time.Duration
	edge := EdgeDeps{HTTP: h, Sleep: noSleep(&slept), DNS: func(context.Context, string, string, *config.SecretRef) (dns.Driver, error) { return records, nil }}
	driver := &cdnDriver{deps: baseDeps(store), edge: edge}
	spec := jsonx.Object{}.Set("domain", str("cdn-example.com")).Set("bucket", str("site")).Set("project", str("")).Set("dns_provider", str("gandi")).Set("dns_zone", str("cdn-example.com"))
	entry := plan.DesiredEntry{Type: "@gcp.CloudCdn", Name: "cdn-example.com", PhysicalName: "cdn-example.com", Spec: spec}
	certificate := state.Entry{Outputs: fromMap("certificate", "projects/proj/locations/global/certificates/c1")}
	dc := noContext{entries: map[string]state.Entry{state.Key("@gcp.Certificate", "cdn-example.com"): certificate}}

	if _, err := driver.Create(context.Background(), entry, noContext{}); err == nil || !strings.Contains(err.Error(), `has no Certificate Manager certificate yet; apply it first`) {
		t.Fatalf("got %v", err)
	}
	out, err := driver.Create(context.Background(), entry, dc)
	if err != nil {
		t.Fatal(err)
	}
	got := outputMap(out)
	if got["address"] != "34.1.2.3" || got["url"] != "https://cdn-example.com" || got["public_binding"] != "added" || got["a_record"] != "cdn-example.com" || got["https_rule"] == "" || got["certificate_map"] == "" {
		t.Fatalf("outputs %v", got)
	}
	if members := store.bucket("site").members(publicRole); len(members) != 1 || members[0] != "allUsers" {
		t.Fatalf("bucket not public: %v", members)
	}
	if record, _ := records.Get(context.Background(), "cdn-example.com", dns.A); record == nil || record.Values[0] != "34.1.2.3" {
		t.Fatalf("A record %+v", record)
	}
	httpsRule := fake.find("POST " + cp + "/forwardingRules")[0].json(t)
	if httpsRule["portRange"] != "443" || httpsRule["IPAddress"] != "34.1.2.3" || httpsRule["loadBalancingScheme"] != "EXTERNAL_MANAGED" {
		t.Fatalf("https rule %v", httpsRule)
	}

	fake.mu.Lock()
	fake.calls = nil
	fake.mu.Unlock()
	if err := driver.Delete(context.Background(), state.Entry{PhysicalName: "cdn-example.com", Spec: spec, Outputs: out}, noContext{}); err != nil {
		t.Fatal(err)
	}
	var deleted []string
	for _, c := range fake.find("DELETE ") {
		deleted = append(deleted, c.url[strings.LastIndex(c.url, "/global/")+1:])
	}
	kinds := ""
	for _, d := range deleted {
		kinds += strings.Split(d, "/")[0] + ","
	}
	if !strings.HasPrefix(deleted[0], "forwardingRules") && !strings.Contains(deleted[0], "forwardingRules") {
		t.Fatalf("forwarding rules must go first: %v", deleted)
	}
	if r, _ := records.Get(context.Background(), "cdn-example.com", dns.A); r != nil {
		t.Fatal("A record left behind")
	}
	if members := store.bucket("site").members(publicRole); len(members) != 0 {
		t.Fatalf("public read left: %v", members)
	}
	last := deleted[len(deleted)-1]
	if !strings.Contains(last, "addresses") {
		t.Fatalf("the address goes last: %v", deleted)
	}
}
