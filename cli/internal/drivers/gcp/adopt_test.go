package gcp

import (
	"context"
	"strings"
	"testing"

	"github.com/elaous/cloudgear/cli/internal/apply"
)

type missingBucket struct {
	Bucket
	status int
}

func (b missingBucket) Metadata(context.Context) (map[string]any, error) {
	return nil, &APIError{Status: b.status, Message: "gcs"}
}

type missingStorage struct {
	Storage
	status int
}

func (s missingStorage) Bucket(string) Bucket { return missingBucket{status: s.status} }

func TestGCSAdoptRecordsAnExistingBucket(t *testing.T) {
	store := newMemoryStorage("my-bucket")
	store.bucket("my-bucket").metadata = map[string]any{"location": "EU"}
	driver := &gcsDriver{deps: baseDeps(store)}
	got, err := driver.Adopt(context.Background(), gcsEntry(options("index_document", "home.html", "site_dir", "dist")), noContext{}, apply.AdoptHint{})
	if err != nil || got == nil {
		t.Fatal(got, err)
	}
	if out := outputMap(got.Outputs); out["name"] != "my-bucket" || out["location"] != "EU" || out["project"] != "proj" {
		t.Fatal(out)
	}
	if len(got.Notes) != 2 || !strings.Contains(got.Notes[0], "website and CORS") || !strings.Contains(got.Notes[1], "site files") {
		t.Fatal(got.Notes)
	}
}

func TestGCSAdoptIsNilWhenMissingAndExplainsAForbiddenBucket(t *testing.T) {
	driver := &gcsDriver{deps: baseDeps(missingStorage{status: 404})}
	got, err := driver.Adopt(context.Background(), gcsEntry(nil), noContext{}, apply.AdoptHint{})
	if err != nil || got != nil {
		t.Fatal(got, err)
	}
	driver = &gcsDriver{deps: baseDeps(missingStorage{status: 403})}
	_, err = driver.Adopt(context.Background(), gcsEntry(nil), noContext{}, apply.AdoptHint{})
	if err == nil || !strings.Contains(err.Error(), "cannot read it") {
		t.Fatal(err)
	}
}

func functionAdopter(t *testing.T, answer reply) *functionDriver {
	_, h := newFake(t, router(route{"GET cloudfunctions.googleapis.com/v2/" + fnName, fixed(answer)}))
	return newFunctionDriver(baseDeps(newMemoryStorage()), FunctionDeps{HTTP: h, Region: "europe-west1", Bundles: fakeBundles{}})
}

func TestFunctionAdoptRecordsAnActiveFunction(t *testing.T) {
	driver := functionAdopter(t, ok(map[string]any{"state": "ACTIVE", "url": "https://fn.example", "serviceConfig": map[string]any{"serviceAccountEmail": "sa@proj.iam.gserviceaccount.com"}}))
	got, err := driver.Adopt(context.Background(), functionEntry("iam", nil), noContext{}, apply.AdoptHint{})
	if err != nil || got == nil {
		t.Fatal(got, err)
	}
	out := outputMap(got.Outputs)
	if out["name"] != fnName || out["url"] != "https://fn.example" || out["service_account_created"] != "false" || len(got.Notes) != 1 {
		t.Fatalf("%v %v", out, got.Notes)
	}
}

func TestFunctionAdoptIsNilWhenMissingAndRefusesAFailedFunction(t *testing.T) {
	got, err := functionAdopter(t, failure(404, "not found")).Adopt(context.Background(), functionEntry("iam", nil), noContext{}, apply.AdoptHint{})
	if err != nil || got != nil {
		t.Fatal(got, err)
	}
	failed := ok(map[string]any{"state": "FAILED", "stateMessages": []map[string]any{{"message": "build broke"}}})
	_, err = functionAdopter(t, failed).Adopt(context.Background(), functionEntry("iam", nil), noContext{}, apply.AdoptHint{})
	if err == nil || !strings.Contains(err.Error(), "is FAILED: build broke") {
		t.Fatal(err)
	}
}
