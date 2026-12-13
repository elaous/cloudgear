package blob

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"os"
	"strings"
	"testing"
)

type conformanceCase struct {
	Provider string `json:"provider"`
	In       string `json:"in"`
	Out      any    `json:"out"`
	Error    string `json:"error"`
}

func expect(t *testing.T, name string, c conformanceCase, got any, err error) {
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

func TestConformance(t *testing.T) {
	data, err := os.ReadFile("../../tests/conformance/blob.json")
	if err != nil {
		t.Fatal(err)
	}
	var cases map[string][]conformanceCase
	if err := json.Unmarshal(data, &cases); err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"parseBlobUri", "assertS3BucketName", "normalizeBlobPath"} {
		if len(cases[key]) == 0 {
			t.Fatalf("no %s cases", key)
		}
	}
	for _, c := range cases["parseBlobUri"] {
		got, err := ParseURI(c.Provider, c.In)
		expect(t, "ParseURI", c, got, err)
	}
	for _, c := range cases["assertS3BucketName"] {
		err := CheckS3BucketName(c.In)
		var got any
		if err == nil {
			got = true
		}
		expect(t, "CheckS3BucketName", c, got, err)
	}
	for _, c := range cases["normalizeBlobPath"] {
		got, err := NormalizePath(c.In)
		expect(t, "NormalizePath", c, got, err)
	}
}

func TestConformanceGetText(t *testing.T) {
	data, err := os.ReadFile("../../tests/conformance/blob.json")
	if err != nil {
		t.Fatal(err)
	}
	var cases struct {
		GetText []struct {
			InBase64 string `json:"inBase64"`
			Out      string `json:"out"`
		} `json:"getText"`
	}
	if err := json.Unmarshal(data, &cases); err != nil {
		t.Fatal(err)
	}
	if len(cases.GetText) == 0 {
		t.Fatal("no getText cases")
	}
	for _, c := range cases.GetText {
		raw, err := base64.StdEncoding.DecodeString(c.InBase64)
		if err != nil {
			t.Fatal(err)
		}
		s := memoryStore(t, "s3://my-bucket")
		if err := s.Put(context.Background(), "k", raw, ""); err != nil {
			t.Fatal(err)
		}
		if got, _, err := s.GetText(context.Background(), "k"); err != nil || got != c.Out {
			t.Errorf("GetText(%q) = %q %v, want %q", c.InBase64, got, err, c.Out)
		}
	}
}
