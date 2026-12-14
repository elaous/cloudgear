package aws

import (
	"context"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	awshttp "github.com/aws/aws-sdk-go-v2/aws/transport/http"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/aws/aws-sdk-go-v2/service/s3/types"
	smithyhttp "github.com/aws/smithy-go/transport/http"
	"github.com/elaous/cloudgear/cli/internal/apply"
	"github.com/elaous/cloudgear/cli/internal/drivers/sitesync"
	"github.com/elaous/cloudgear/cli/internal/jsonx"
	"github.com/elaous/cloudgear/cli/internal/plan"
	"github.com/elaous/cloudgear/cli/internal/site"
	"github.com/elaous/cloudgear/cli/internal/state"
)

func bucketEntry(region string, options jsonx.Object) plan.DesiredEntry {
	spec := obj("physical_name", str("data"), "region", str(region))
	if options != nil {
		spec = spec.Set("options", options)
	}
	return plan.DesiredEntry{Kind: "resource", Type: "@aws.S3", Name: "data", PhysicalName: "data", Spec: spec}
}

func bucketState(entry plan.DesiredEntry, outputs apply.Outputs) state.Entry {
	return state.Entry{Key: "@aws.S3.data", Kind: "resource", Type: "@aws.S3", Name: "data", PhysicalName: "data", Spec: entry.Spec, Outputs: outputs}
}

// siteOptions writes the files into a site directory under root and returns the options a plan would hold.
func siteOptions(t *testing.T, root string, files map[string]string, extra ...any) jsonx.Object {
	t.Helper()
	dir := filepath.Join(root, "site")
	if err := os.RemoveAll(dir); err != nil {
		t.Fatal(err)
	}
	for name, content := range files {
		path := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	options := obj("site_dir", str("site"))
	for i := 0; i+1 < len(extra); i += 2 {
		options = options.Set(extra[i].(string), extra[i+1].(jsonx.Value))
	}
	listed, err := site.List(dir, rulesOf(t, options), root)
	if err != nil {
		t.Fatal(err)
	}
	return options.Set("site_files_hash", str(site.Hash(listed)))
}

func rulesOf(t *testing.T, options jsonx.Object) site.Rules {
	rules := site.Rules{}
	if raw := specString(options, "site_cache_control"); raw != "" {
		parsed, _ := jsonx.Parse(raw)
		for _, item := range parsed.(jsonx.Array) {
			r := item.(jsonx.Object)
			rules.CacheControl = append(rules.CacheControl, site.CacheRule{Match: specString(r, "match"), Value: specString(r, "value")})
		}
	}
	return rules
}

func TestS3CreateInOwnRegionWithTags(t *testing.T) {
	h := newHarness(t, t.TempDir())
	out, err := s3Driver{h.c}.Create(context.Background(), bucketEntry("us-west-2", nil), fakeContext{})
	if err != nil {
		t.Fatal(err)
	}
	if got := h.cloud.callList(); got != "HeadBucket,CreateBucket,PutBucketTagging" {
		t.Fatal(got)
	}
	create := h.cloud.input("CreateBucket", 0).(*s3.CreateBucketInput)
	if *create.Bucket != "data" || create.CreateBucketConfiguration.LocationConstraint != "us-west-2" {
		t.Fatalf("%+v", create)
	}
	tagging := h.cloud.input("PutBucketTagging", 0).(*s3.PutBucketTaggingInput)
	if len(tagging.Tagging.TagSet) != 6 || *tagging.Tagging.TagSet[5].Key != "cloudgear:resource" || *tagging.Tagging.TagSet[5].Value != "data" {
		t.Fatalf("%+v", tagging.Tagging.TagSet)
	}
	if got := outputsMap(out); got["arn"] != "arn:aws:s3:::data" || got["region"] != "us-west-2" || len(out) != 2 {
		t.Fatal(out)
	}
}

func TestS3CreateInDeployRegionOrUsEast1(t *testing.T) {
	h := newHarness(t, t.TempDir())
	if _, err := (s3Driver{h.c}).Create(context.Background(), bucketEntry("", nil), fakeContext{}); err != nil {
		t.Fatal(err)
	}
	if lc := h.cloud.input("CreateBucket", 0).(*s3.CreateBucketInput).CreateBucketConfiguration.LocationConstraint; lc != "eu-west-1" {
		t.Fatal(lc)
	}
	h = newHarness(t, t.TempDir())
	if _, err := (s3Driver{h.c}).Create(context.Background(), bucketEntry("us-east-1", nil), fakeContext{}); err != nil {
		t.Fatal(err)
	}
	if h.cloud.input("CreateBucket", 0).(*s3.CreateBucketInput).CreateBucketConfiguration != nil {
		t.Fatal("us-east-1 takes no location constraint")
	}
}

func TestS3CreateWebsiteCorsAndVersioning(t *testing.T) {
	h := newHarness(t, t.TempDir())
	cors := `[{"origins":["https://a.example"],"methods":["GET"],"headers":["x-a"],"max_age_seconds":60}]`
	options := obj("index_document", str("home.html"), "error_document", str("404.html"), "cors", str(cors), "versioning", str("true"))
	if _, err := (s3Driver{h.c}).Create(context.Background(), bucketEntry("eu-west-1", options), fakeContext{}); err != nil {
		t.Fatal(err)
	}
	if got := h.cloud.callList(); got != "HeadBucket,CreateBucket,PutBucketTagging,PutBucketWebsite,PutBucketCors,PutBucketVersioning" {
		t.Fatal(got)
	}
	website := h.cloud.input("PutBucketWebsite", 0).(*s3.PutBucketWebsiteInput).WebsiteConfiguration
	if *website.IndexDocument.Suffix != "home.html" || *website.ErrorDocument.Key != "404.html" {
		t.Fatalf("%+v", website)
	}
	rule := h.cloud.input("PutBucketCors", 0).(*s3.PutBucketCorsInput).CORSConfiguration.CORSRules[0]
	if rule.AllowedOrigins[0] != "https://a.example" || rule.AllowedMethods[0] != "GET" || rule.AllowedHeaders[0] != "x-a" || *rule.MaxAgeSeconds != 60 || rule.ExposeHeaders != nil {
		t.Fatalf("%+v", rule)
	}
	if h.cloud.input("PutBucketVersioning", 0).(*s3.PutBucketVersioningInput).VersioningConfiguration.Status != types.BucketVersioningStatusEnabled {
		t.Fatal("versioning")
	}
}

func TestS3WebsiteWithoutIndexDefaultsToIndexHTML(t *testing.T) {
	h := newHarness(t, t.TempDir())
	if err := applySite(context.Background(), h.c.s3(""), "data", siteSettings{errorDocument: awsString("e.html")}, siteSettings{}); err != nil {
		t.Fatal(err)
	}
	if *h.cloud.input("PutBucketWebsite", 0).(*s3.PutBucketWebsiteInput).WebsiteConfiguration.IndexDocument.Suffix != "index.html" {
		t.Fatal("default index document")
	}
}

func TestS3CreateUploadsSiteFiles(t *testing.T) {
	root := t.TempDir()
	h := newHarness(t, root)
	options := siteOptions(t, root, map[string]string{"index.html": "<h1>hi</h1>", "assets/app.js": "1"}, "site_cache_control", str(`[{"match":"assets/**","value":"max-age=31536000"}]`))
	out, err := s3Driver{h.c}.Create(context.Background(), bucketEntry("eu-west-1", options), fakeContext{})
	if err != nil {
		t.Fatal(err)
	}
	if h.cloud.count("PutObject") != 2 {
		t.Fatal(h.cloud.callList())
	}
	byKey := map[string]*s3.PutObjectInput{}
	for i := 0; i < 2; i++ {
		in := h.cloud.input("PutObject", i).(*s3.PutObjectInput)
		byKey[*in.Key] = in
	}
	index, app := byKey["index.html"], byKey["assets/app.js"]
	if index == nil || app == nil || *index.ContentType != "text/html; charset=utf-8" || index.CacheControl != nil || *app.CacheControl != "max-age=31536000" || len(index.Metadata["sha256"]) != 64 {
		t.Fatalf("%+v %+v", index, app)
	}
	manifest, err := sitesync.ReadManifest(outputsMap(out)["site_manifest"])
	if err != nil || len(manifest) != 2 {
		t.Fatal(manifest, err)
	}
	if out[len(out)-1].Key != "site_manifest" {
		t.Fatal("manifest should come last", out)
	}
	raw := outputsMap(out)["site_manifest"]
	if strings.Index(raw, "assets/app.js") > strings.Index(raw, "index.html") {
		t.Fatal("manifest keys should be sorted", raw)
	}
}

func TestS3CreateFailureRemovesWhatWasUploaded(t *testing.T) {
	root := t.TempDir()
	h := newHarness(t, root)
	options := siteOptions(t, root, map[string]string{"a.txt": "a", "b.txt": "b"})
	h.cloud.on["PutObject"] = func(in any) (any, error) {
		if *in.(*s3.PutObjectInput).Key == "b.txt" {
			return nil, apiErr("AccessDenied", "denied")
		}
		return nil, nil
	}
	_, err := s3Driver{h.c}.Create(context.Background(), bucketEntry("eu-west-1", options), fakeContext{})
	if err == nil || !strings.Contains(err.Error(), "denied") {
		t.Fatal(err)
	}
	if got := h.cloud.callList(); !strings.HasSuffix(got, "DeleteObjects,DeleteBucket") {
		t.Fatal(got)
	}
	deleted := h.cloud.input("DeleteObjects", 0).(*s3.DeleteObjectsInput).Delete.Objects
	if len(deleted) != 2 || *deleted[0].Key != "a.txt" || *deleted[1].Key != "b.txt" {
		t.Fatalf("a failed Put may have stored its object, so every site key goes: %+v", deleted)
	}
}

func TestS3CreateFailureLogsALeakedBucket(t *testing.T) {
	root := t.TempDir()
	h := newHarness(t, root)
	var logs []string
	h.c.log = func(m string) { logs = append(logs, m) }
	options := siteOptions(t, root, map[string]string{"a.txt": "a"})
	h.cloud.on["PutObject"] = func(any) (any, error) { return nil, apiErr("AccessDenied", "denied") }
	h.cloud.on["DeleteBucket"] = func(any) (any, error) { return nil, apiErr("BucketNotEmpty", "not empty") }
	if _, err := (s3Driver{h.c}).Create(context.Background(), bucketEntry("eu-west-1", options), fakeContext{}); err == nil {
		t.Fatal("create must fail")
	}
	if len(logs) != 1 || !strings.Contains(logs[0], "could not delete bucket") {
		t.Fatalf("%v", logs)
	}
}

func TestS3CreateRefusesAChangedSiteBeforeCreatingTheBucket(t *testing.T) {
	root := t.TempDir()
	h := newHarness(t, root)
	options := siteOptions(t, root, map[string]string{"a.txt": "a"})
	if err := os.WriteFile(filepath.Join(root, "site", "a.txt"), []byte("changed"), 0o644); err != nil {
		t.Fatal(err)
	}
	_, err := s3Driver{h.c}.Create(context.Background(), bucketEntry("eu-west-1", options), fakeContext{})
	if err == nil || !strings.Contains(err.Error(), "changed since the config was generated") || h.cloud.callList() != "" {
		t.Fatal(err, h.cloud.callList())
	}
}

func TestS3UpdateUploadsChangedFilesAndPrunes(t *testing.T) {
	root := t.TempDir()
	h := newHarness(t, root)
	d := s3Driver{h.c}
	before := siteOptions(t, root, map[string]string{"a.txt": "a", "b.txt": "b", "c.txt": "c"}, "site_prune", str("true"))
	created, err := d.Create(context.Background(), bucketEntry("eu-west-1", before), fakeContext{})
	if err != nil {
		t.Fatal(err)
	}
	current := bucketState(bucketEntry("eu-west-1", before), created)

	h2 := newHarness(t, root)
	after := siteOptions(t, root, map[string]string{"a.txt": "a", "b.txt": "changed", "d.txt": "d"}, "site_prune", str("true"))
	out, err := s3Driver{h2.c}.Update(context.Background(), bucketEntry("eu-west-1", after), current, nil, fakeContext{})
	if err != nil {
		t.Fatal(err)
	}
	var keys []string
	for i := 0; i < h2.cloud.count("PutObject"); i++ {
		keys = append(keys, *h2.cloud.input("PutObject", i).(*s3.PutObjectInput).Key)
	}
	sort.Strings(keys)
	if strings.Join(keys, ",") != "b.txt,d.txt" {
		t.Fatal(keys)
	}
	deleted := h2.cloud.input("DeleteObjects", 0).(*s3.DeleteObjectsInput).Delete
	if len(deleted.Objects) != 1 || *deleted.Objects[0].Key != "c.txt" || !*deleted.Quiet {
		t.Fatalf("%+v", deleted)
	}
	manifest, _ := sitesync.ReadManifest(outputsMap(out)["site_manifest"])
	if len(manifest) != 3 || manifest["c.txt"] != "" {
		t.Fatal(manifest)
	}
}

func TestS3UpdateKeepsRemovedFilesWithoutPrune(t *testing.T) {
	root := t.TempDir()
	h := newHarness(t, root)
	before := siteOptions(t, root, map[string]string{"a.txt": "a", "b.txt": "b"})
	created, _ := s3Driver{h.c}.Create(context.Background(), bucketEntry("eu-west-1", before), fakeContext{})
	after := siteOptions(t, root, map[string]string{"a.txt": "a"})
	h2 := newHarness(t, root)
	out, err := s3Driver{h2.c}.Update(context.Background(), bucketEntry("eu-west-1", after), bucketState(bucketEntry("eu-west-1", before), created), nil, fakeContext{})
	if err != nil || h2.cloud.count("DeleteObjects") != 0 || h2.cloud.count("PutObject") != 0 {
		t.Fatal(err, h2.cloud.callList())
	}
	if manifest, _ := sitesync.ReadManifest(outputsMap(out)["site_manifest"]); len(manifest) != 2 {
		t.Fatal(manifest)
	}
}

func TestS3UpdateFailureKeepsProgressAsPartial(t *testing.T) {
	root := t.TempDir()
	h := newHarness(t, root)
	current := bucketState(bucketEntry("eu-west-1", nil), apply.Out("arn", "arn:aws:s3:::data", "region", "eu-west-1"))
	options := siteOptions(t, root, map[string]string{"a.txt": "a"})
	h.cloud.on["PutObject"] = func(any) (any, error) { return nil, errors.New("network down") }
	_, err := s3Driver{h.c}.Update(context.Background(), bucketEntry("eu-west-1", options), current, nil, fakeContext{})
	var partial *apply.PartialError
	if !errors.As(err, &partial) || partial.Cause.Error() != "network down" {
		t.Fatal(err)
	}
	if got := outputsMap(partial.Outputs); got["arn"] != "arn:aws:s3:::data" || got["region"] != "eu-west-1" {
		t.Fatal(got)
	}
}

func TestS3UpdateTogglesVersioningAndSettings(t *testing.T) {
	h := newHarness(t, t.TempDir())
	currentOptions := obj("versioning", str("true"), "index_document", str("index.html"), "cors", str(`[{"origins":["*"],"methods":["GET"]}]`))
	current := bucketState(bucketEntry("eu-west-1", currentOptions), apply.Out("arn", "arn:aws:s3:::data", "region", "eu-west-1"))
	if _, err := (s3Driver{h.c}).Update(context.Background(), bucketEntry("eu-west-1", obj()), current, nil, fakeContext{}); err != nil {
		t.Fatal(err)
	}
	if got := h.cloud.callList(); got != "PutBucketVersioning,DeleteBucketWebsite,DeleteBucketCors" {
		t.Fatal(got)
	}
	if h.cloud.input("PutBucketVersioning", 0).(*s3.PutBucketVersioningInput).VersioningConfiguration.Status != types.BucketVersioningStatusSuspended {
		t.Fatal("suspended")
	}
}

func TestS3UpdateUnchangedCorsIsNotRewritten(t *testing.T) {
	h := newHarness(t, t.TempDir())
	opts := obj("cors", str(`[{"origins":["*"],"methods":["GET"],"headers":[]}]`))
	same := obj("cors", str(`[{"origins":["*"],"methods":["GET"]}]`))
	current := bucketState(bucketEntry("eu-west-1", opts), apply.Out("region", "eu-west-1"))
	if _, err := (s3Driver{h.c}).Update(context.Background(), bucketEntry("eu-west-1", same), current, nil, fakeContext{}); err != nil {
		t.Fatal(err)
	}
	if h.cloud.callList() != "" {
		t.Fatal(h.cloud.callList())
	}
}

func TestS3CannotMoveRegion(t *testing.T) {
	h := newHarness(t, t.TempDir())
	current := bucketState(bucketEntry("eu-west-1", nil), apply.Out("region", "eu-west-1"))
	_, err := s3Driver{h.c}.Update(context.Background(), bucketEntry("us-west-2", nil), current, nil, fakeContext{})
	want := `Bucket "data" cannot move from region "eu-west-1" to "us-west-2"; destroy it (after emptying it) and apply again`
	if err == nil || err.Error() != want {
		t.Fatal(err)
	}
	if _, err := (s3Driver{h.c}).Update(context.Background(), bucketEntry("eu-west-1", nil), current, nil, fakeContext{}); err != nil {
		t.Fatal("naming the region the bucket is in is not a move", err)
	}
}

func TestS3Delete(t *testing.T) {
	h := newHarness(t, t.TempDir())
	current := bucketState(bucketEntry("eu-west-1", nil), apply.Out("region", "eu-west-1"))
	if err := (s3Driver{h.c}).Delete(context.Background(), current, fakeContext{}); err != nil || h.cloud.callList() != "DeleteBucket" {
		t.Fatal(err, h.cloud.callList())
	}

	h.cloud.on["DeleteBucket"] = func(any) (any, error) { return nil, apiErr("BucketNotEmpty", "x") }
	err := s3Driver{h.c}.Delete(context.Background(), current, fakeContext{})
	if err == nil || err.Error() != `Bucket "data" is not empty; empty it, or run cloudgear import to keep it, then retry` {
		t.Fatal(err)
	}
	h.cloud.on["DeleteBucket"] = func(any) (any, error) { return nil, apiErr("NoSuchBucket", "x") }
	if err := (s3Driver{h.c}).Delete(context.Background(), current, fakeContext{}); err != nil {
		t.Fatal(err)
	}
	h.cloud.on["DeleteBucket"] = func(any) (any, error) { return nil, apiErr("AccessDenied", "x") }
	if err := (s3Driver{h.c}).Delete(context.Background(), current, fakeContext{}); err == nil || errCode(err) != "AccessDenied" {
		t.Fatal(err)
	}
}

func TestS3DeleteRemovesSiteFilesFirst(t *testing.T) {
	h := newHarness(t, t.TempDir())
	manifest := manifestOutput(sitesync.Manifest{"a.txt": "f1", "b.txt": "f2"}, false)
	current := bucketState(bucketEntry("eu-west-1", nil), mergeOutputs(apply.Out("region", "eu-west-1"), manifest))
	if err := (s3Driver{h.c}).Delete(context.Background(), current, fakeContext{}); err != nil {
		t.Fatal(err)
	}
	if got := h.cloud.callList(); got != "DeleteObjects,DeleteBucket" {
		t.Fatal(got)
	}
}

func TestS3DeleteRefusesVersionedSiteBuckets(t *testing.T) {
	h := newHarness(t, t.TempDir())
	manifest := manifestOutput(sitesync.Manifest{"a.txt": "f1"}, false)
	current := bucketState(bucketEntry("eu-west-1", obj("versioning", str("true"))), mergeOutputs(apply.Out("region", "eu-west-1"), manifest))
	err := s3Driver{h.c}.Delete(context.Background(), current, fakeContext{})
	if err == nil || !strings.Contains(err.Error(), "is versioned and holds site files") || h.cloud.callList() != "" {
		t.Fatal(err)
	}
}

func TestS3DeleteRefusesObjectLockedSiteBuckets(t *testing.T) {
	h := newHarness(t, t.TempDir())
	manifest := manifestOutput(sitesync.Manifest{"a.txt": "f1"}, false)
	current := bucketState(bucketEntry("eu-west-1", obj("object_lock", str("true"))), mergeOutputs(apply.Out("region", "eu-west-1"), manifest))
	err := s3Driver{h.c}.Delete(context.Background(), current, fakeContext{})
	if err == nil || !strings.Contains(err.Error(), "is versioned and holds site files") || h.cloud.callList() != "" {
		t.Fatal(err)
	}
}

func TestDeleteKeysBatchesAndReportsFailures(t *testing.T) {
	h := newHarness(t, t.TempDir())
	keys := make([]string, 2500)
	for i := range keys {
		keys[i] = "k" + string(rune('a'+i%26)) + strings.Repeat("x", i%7) + string(rune('0'+i%10)) + string(rune('A'+i/100%26))
	}
	target := s3Target{h.c.s3(""), "data"}
	if err := target.DeleteKeys(context.Background(), keys); err != nil {
		t.Fatal(err)
	}
	if h.cloud.count("DeleteObjects") != 3 || len(h.cloud.input("DeleteObjects", 2).(*s3.DeleteObjectsInput).Delete.Objects) != 500 {
		t.Fatal(h.cloud.callList())
	}
	h.cloud.on["DeleteObjects"] = func(any) (any, error) {
		return &s3.DeleteObjectsOutput{Errors: []types.Error{{Key: awsString("a"), Message: awsString("locked")}, {Key: awsString("b")}}}, nil
	}
	err := target.DeleteKeys(context.Background(), []string{"a", "b"})
	if err == nil || err.Error() != "could not delete a, b: locked" {
		t.Fatal(err)
	}
	h.cloud.on["DeleteObjects"] = func(any) (any, error) {
		return &s3.DeleteObjectsOutput{Errors: []types.Error{{Key: awsString("a")}}}, nil
	}
	if err := target.DeleteKeys(context.Background(), []string{"a"}); err == nil || err.Error() != "could not delete a: denied" {
		t.Fatal(err)
	}
}

func TestReadSiteManifestRejectsDamagedOutput(t *testing.T) {
	for _, raw := range []string{"not json", "[]", `{"a":1}`, "null"} {
		if _, err := sitesync.ReadManifest(raw); err == nil || !strings.Contains(err.Error(), "is damaged") {
			t.Errorf("%q: %v", raw, err)
		}
	}
	if m, err := sitesync.ReadManifest(""); err != nil || len(m) != 0 {
		t.Fatal(m, err)
	}
	if out := manifestOutput(sitesync.Manifest{}, true); outputsMap(out)["site_manifest"] != "" || len(out) != 1 {
		t.Fatal("an emptied manifest clears the output")
	}
	if out := manifestOutput(sitesync.Manifest{}, false); len(out) != 0 {
		t.Fatal("nothing to record")
	}
}

func TestS3CreateRefusesAnExistingBucketWithoutTouchingIt(t *testing.T) {
	root := t.TempDir()
	h := newHarness(t, root)
	options := siteOptions(t, root, map[string]string{"a.txt": "a"})
	h.cloud.on["HeadBucket"] = func(any) (any, error) { return nil, nil }
	_, err := s3Driver{h.c}.Create(context.Background(), bucketEntry("us-east-1", options), fakeContext{})
	if err == nil || !strings.Contains(err.Error(), "cloudgear import") {
		t.Fatal(err)
	}
	if got := h.cloud.callList(); got != "HeadBucket" {
		t.Fatalf("an existing bucket must not be written or deleted: %s", got)
	}
}

func TestS3CreateRefusesABucketAlreadyOwned(t *testing.T) {
	root := t.TempDir()
	h := newHarness(t, root)
	h.cloud.on["CreateBucket"] = func(any) (any, error) { return nil, apiErr("BucketAlreadyOwnedByYou", "yours") }
	_, err := s3Driver{h.c}.Create(context.Background(), bucketEntry("eu-west-1", nil), fakeContext{})
	if err == nil || !strings.Contains(err.Error(), "cloudgear import") {
		t.Fatal(err)
	}
	if got := h.cloud.callList(); got != "HeadBucket,CreateBucket" {
		t.Fatal(got)
	}
}

func statusErr(status int, code string) error {
	return &awshttp.ResponseError{ResponseError: &smithyhttp.ResponseError{
		Response: &smithyhttp.Response{Response: &http.Response{StatusCode: status}},
		Err:      apiErr(code, "x"),
	}}
}

func TestS3CreateBucketNameChecks(t *testing.T) {
	cases := []struct {
		name    string
		on      string
		err     error
		want    string
		calls   string
		succeed bool
	}{
		{"forbidden", "HeadBucket", statusErr(403, "Forbidden"), "not accessible to these credentials", "HeadBucket", false},
		{"redirect", "HeadBucket", statusErr(301, "PermanentRedirect"), "exists in another region", "HeadBucket", false},
		{"not found", "HeadBucket", statusErr(404, "NotFound"), "", "HeadBucket,CreateBucket,PutBucketTagging", true},
		{"already exists", "CreateBucket", apiErr("BucketAlreadyExists", "x"), "not accessible to these credentials", "HeadBucket,CreateBucket", false},
		{"owned by you", "CreateBucket", apiErr("BucketAlreadyOwnedByYou", "x"), "cloudgear import", "HeadBucket,CreateBucket", false},
		{"operation aborted", "CreateBucket", apiErr("OperationAborted", "x"), "retry", "HeadBucket,CreateBucket", false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			h := newHarness(t, t.TempDir())
			h.cloud.on[tc.on] = func(any) (any, error) { return nil, tc.err }
			_, err := s3Driver{h.c}.Create(context.Background(), bucketEntry("eu-west-1", nil), fakeContext{})
			if tc.succeed != (err == nil) || (tc.want != "" && (err == nil || !strings.Contains(err.Error(), tc.want))) {
				t.Fatalf("got %v", err)
			}
			if got := h.cloud.callList(); got != tc.calls {
				t.Fatal(got)
			}
		})
	}
}

func TestS3CreateWithObjectLock(t *testing.T) {
	h := newHarness(t, t.TempDir())
	if _, err := (s3Driver{h.c}).Create(context.Background(), bucketEntry("eu-west-1", obj("object_lock", str("true"))), fakeContext{}); err != nil {
		t.Fatal(err)
	}
	if got := h.cloud.callList(); got != "HeadBucket,CreateBucket,PutBucketTagging" {
		t.Fatal(got)
	}
	input := h.cloud.input("CreateBucket", 0).(*s3.CreateBucketInput)
	if input.ObjectLockEnabledForBucket == nil || !*input.ObjectLockEnabledForBucket {
		t.Fatalf("object lock not requested: %+v", input)
	}
}

func TestS3CreateWithoutObjectLockLeavesItUnset(t *testing.T) {
	h := newHarness(t, t.TempDir())
	if _, err := (s3Driver{h.c}).Create(context.Background(), bucketEntry("eu-west-1", nil), fakeContext{}); err != nil {
		t.Fatal(err)
	}
	if h.cloud.input("CreateBucket", 0).(*s3.CreateBucketInput).ObjectLockEnabledForBucket != nil {
		t.Fatal("object lock set on a plain bucket")
	}
}

func TestS3UpdateEnablesObjectLockOnAnExistingBucket(t *testing.T) {
	h := newHarness(t, t.TempDir())
	current := bucketState(bucketEntry("eu-west-1", obj()), apply.Out("arn", "arn:aws:s3:::data", "region", "eu-west-1"))
	if _, err := (s3Driver{h.c}).Update(context.Background(), bucketEntry("eu-west-1", obj("object_lock", str("true"))), current, nil, fakeContext{}); err != nil {
		t.Fatal(err)
	}
	if got := h.cloud.callList(); got != "PutBucketVersioning,PutObjectLockConfiguration" {
		t.Fatal(got)
	}
	if h.cloud.input("PutBucketVersioning", 0).(*s3.PutBucketVersioningInput).VersioningConfiguration.Status != types.BucketVersioningStatusEnabled {
		t.Fatal("versioning must be enabled before object lock")
	}
	config := h.cloud.input("PutObjectLockConfiguration", 0).(*s3.PutObjectLockConfigurationInput).ObjectLockConfiguration
	if config.ObjectLockEnabled != types.ObjectLockEnabledEnabled {
		t.Fatalf("%+v", config)
	}
}

func TestS3UpdateRefusesToTurnObjectLockOff(t *testing.T) {
	h := newHarness(t, t.TempDir())
	current := bucketState(bucketEntry("eu-west-1", obj("object_lock", str("true"))), apply.Out("arn", "arn:aws:s3:::data", "region", "eu-west-1"))
	_, err := (s3Driver{h.c}).Update(context.Background(), bucketEntry("eu-west-1", obj()), current, nil, fakeContext{})
	if err == nil || !strings.Contains(err.Error(), "Object Lock, which cannot be turned off") {
		t.Fatalf("got %v", err)
	}
	if got := h.cloud.callList(); got != "" {
		t.Fatalf("calls made before refusing: %s", got)
	}
}

func TestS3UpdateNeverSuspendsVersioningUnderObjectLock(t *testing.T) {
	h := newHarness(t, t.TempDir())
	current := bucketState(bucketEntry("eu-west-1", obj("object_lock", str("true"), "versioning", str("true"))), apply.Out("arn", "arn:aws:s3:::data", "region", "eu-west-1"))
	if _, err := (s3Driver{h.c}).Update(context.Background(), bucketEntry("eu-west-1", obj("object_lock", str("true"))), current, nil, fakeContext{}); err != nil {
		t.Fatal(err)
	}
	if got := h.cloud.callList(); got != "" {
		t.Fatalf("unexpected calls: %s", got)
	}
}
