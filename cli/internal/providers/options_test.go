package providers

import (
	"strings"
	"testing"

	"github.com/elaous/cloudgear/cli/internal/config"
)

// The TypeScript walks an object's entries, integer-like keys first, so its first complaint can be about one of them.
func TestValidateOptionsWalksIntegerKeysFirst(t *testing.T) {
	err := ValidateOne("@aws.Lambda", []KV{{"tracing", "bad"}, {"1", "x"}}, `@aws.Lambda "f"`)
	if err == nil || !strings.Contains(err.Error(), `unknown option "1"`) {
		t.Fatalf("got %v", err)
	}
}

func TestObjectLockOptionIsAnAwsBucketOption(t *testing.T) {
	if err := ValidateOne("@aws.S3", []KV{{"object_lock", "true"}}, `@aws.S3 "data"`); err != nil {
		t.Fatal(err)
	}
	err := ValidateOne("@aws.S3", []KV{{"object_lock", "false"}}, `@aws.S3 "data"`)
	if err == nil || !strings.Contains(err.Error(), `option "object_lock" must be one of true`) {
		t.Fatalf("got %v", err)
	}
	err = ValidateOne("@gcp.GCS", []KV{{"object_lock", "true"}}, `@gcp.GCS "data"`)
	if err == nil || !strings.Contains(err.Error(), `unknown option "object_lock"`) {
		t.Fatalf("got %v", err)
	}
}

func TestResponseHeadersPolicyMustBeAPolicyID(t *testing.T) {
	valid := []KV{{"response_headers_policy", "67f7725c-6f97-4210-82d7-5512b31e9d03"}}
	if err := ValidateOne("@aws.CloudFront", valid, `@aws.CloudFront "a"`); err != nil {
		t.Fatal(err)
	}
	err := ValidateOne("@aws.CloudFront", []KV{{"response_headers_policy", "SecurityHeadersPolicy"}}, `@aws.CloudFront "a"`)
	if err == nil || !strings.Contains(err.Error(), "response headers policy") {
		t.Fatalf("got %v", err)
	}
}

func TestObjectLockNeedsVersioning(t *testing.T) {
	bucket := func(options ...config.KV) *config.Config {
		return &config.Config{Resource: []config.Resource{{Name: "data", Type: "@aws.S3", Options: options}}}
	}
	if err := ValidateConfig(bucket(config.KV{Key: "object_lock", Value: "true"})); err != nil {
		t.Fatal(err)
	}
	if err := ValidateConfig(bucket(config.KV{Key: "object_lock", Value: "true"}, config.KV{Key: "versioning", Value: "true"})); err != nil {
		t.Fatal(err)
	}
	err := ValidateConfig(bucket(config.KV{Key: "object_lock", Value: "true"}, config.KV{Key: "versioning", Value: "false"}))
	if err == nil || !strings.Contains(err.Error(), "object_lock needs versioning") {
		t.Fatalf("got %v", err)
	}
}
