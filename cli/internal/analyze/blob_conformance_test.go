package analyze

import (
	"encoding/json"
	"os"
	"strings"
	"testing"
)

type blobCase struct {
	Provider string `json:"provider"`
	In       string `json:"in"`
	Out      any    `json:"out"`
	Error    string `json:"error"`
}

func expectBlob(t *testing.T, name string, c blobCase, got any, err error) {
	t.Helper()
	if c.Error != "" {
		if err == nil || !strings.Contains(err.Error(), c.Error) {
			t.Errorf("%s(%q): want error %q, got %v %v", name, c.In, c.Error, got, err)
		}
		return
	}
	if err != nil || got != c.Out {
		t.Errorf("%s(%q): want %v, got %v %v", name, c.In, c.Out, got, err)
	}
}

func TestBlobMatchesConformanceFixture(t *testing.T) {
	data, err := os.ReadFile("../../../tests/conformance/blob.json")
	if err != nil {
		t.Fatal(err)
	}
	var cases map[string][]blobCase
	if err := json.Unmarshal(data, &cases); err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"parseBlobUri", "assertS3BucketName", "normalizeBlobPath"} {
		if len(cases[key]) == 0 {
			t.Fatalf("no %s cases", key)
		}
	}
	for _, c := range cases["parseBlobUri"] {
		got, err := parseBlobURI(c.Provider, c.In)
		expectBlob(t, "parseBlobURI", c, got, err)
	}
	for _, c := range cases["assertS3BucketName"] {
		if want := c.Error == ""; s3Bucket.MatchString(c.In) != want {
			t.Errorf("s3Bucket(%q): want match %v", c.In, want)
		}
	}
	for _, c := range cases["normalizeBlobPath"] {
		got, err := normalizeBlobPath(c.In)
		expectBlob(t, "normalizeBlobPath", c, got, err)
	}
}
