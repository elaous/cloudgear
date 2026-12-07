package functions

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writeFile(t *testing.T, path, content string) {
	t.Helper()
	must(t, os.MkdirAll(filepath.Dir(path), 0o755))
	must(t, os.WriteFile(path, []byte(content), 0o644))
}

func TestLoadEndpointsFromEnvironment(t *testing.T) {
	t.Setenv("CLOUDGEAR_ENDPOINTS", `{"GET /a":"https://f/a"}`)
	e, err := LoadEndpoints("aws", "")
	if err != nil || e.Routes["GET /a"] != "https://f/a" {
		t.Fatalf("%+v %v", e, err)
	}
	t.Setenv("CLOUDGEAR_ENDPOINTS", `{}`)
	if e, err := LoadEndpoints("aws", ""); e != nil || err != nil {
		t.Fatalf("%+v %v", e, err)
	}
}

func TestLoadEndpointsFile(t *testing.T) {
	t.Setenv("CLOUDGEAR_ENDPOINTS", "")
	dir := t.TempDir()
	file := filepath.Join(dir, "e.json")
	writeFile(t, file, `{"provider":"aws","routes":{"GET /a":"u"},"auth":"iam","api":{"domain":"api.x.com","url":"https://d.cloudfront.net","via":"cloudfront"}}`)
	e, err := LoadEndpoints("aws", file)
	if err != nil || e.Auth != "iam" || e.API == nil || e.API.Domain != "api.x.com" || e.API.Via != "cloudfront" {
		t.Fatalf("%+v %v", e, err)
	}
	if _, err := LoadEndpoints("gcp", file); err == nil || !strings.Contains(err.Error(), `deployed for provider "aws", router uses "gcp"`) {
		t.Fatal(err)
	}
	writeFile(t, file, `{"provider":"aws","routes":{}}`)
	if e, err := LoadEndpoints("aws", file); e != nil || err != nil {
		t.Fatalf("%+v %v", e, err)
	}
	if e, err := LoadEndpoints("aws", filepath.Join(dir, "missing.json")); e != nil || err != nil {
		t.Fatalf("%+v %v", e, err)
	}
}

func TestLoadEndpointsFindsNearestFileAndStopsAtProjectRoot(t *testing.T) {
	t.Setenv("CLOUDGEAR_ENDPOINTS", "")
	t.Setenv("CLOUDGEAR_ENDPOINTS_FILE", "")
	root := t.TempDir()
	writeFile(t, filepath.Join(root, DefaultEndpointsFile), `{"provider":"aws","routes":{"GET /a":"u"}}`)
	nested := filepath.Join(root, "app", "cmd")
	must(t, os.MkdirAll(nested, 0o755))
	t.Chdir(nested)
	if e, err := LoadEndpoints("aws", ""); e == nil || err != nil {
		t.Fatalf("%+v %v", e, err)
	}
	writeFile(t, filepath.Join(root, "app", "go.mod"), "module x\n")
	if e, err := LoadEndpoints("aws", ""); e != nil || err != nil {
		t.Fatalf("parent endpoints used: %+v %v", e, err)
	}
}
