package gobuild

import (
	"archive/zip"
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

type call struct {
	dir  string
	env  []string
	name string
	args []string
}

func fake(calls *[]call, payload string) Runner {
	return func(dir string, env []string, name string, args ...string) error {
		*calls = append(*calls, call{dir, env, name, args})
		out := args[len(args)-2]
		return os.WriteFile(out, []byte(payload), 0o755)
	}
}

func TestBuildRunsGoBuildForLinuxAndZipsBootstrap(t *testing.T) {
	var calls []call
	zipPath := filepath.Join(t.TempDir(), "out", "app.zip")
	if err := Build(fake(&calls, "binary"), "/proj", "arm64", zipPath); err != nil {
		t.Fatal(err)
	}
	if len(calls) != 1 {
		t.Fatalf("calls: %v", calls)
	}
	c := calls[0]
	if c.dir != "/proj" || c.name != "go" || !reflect.DeepEqual(c.env, []string{"GOOS=linux", "GOARCH=arm64", "CGO_ENABLED=0"}) {
		t.Fatalf("call: %+v", c)
	}
	wantArgs := []string{"build", "-tags", "lambda.norpc", "-trimpath", "-o"}
	if !reflect.DeepEqual(c.args[:5], wantArgs) || filepath.Base(c.args[5]) != "bootstrap" || c.args[6] != "." {
		t.Fatalf("args: %v", c.args)
	}
	r, err := zip.OpenReader(zipPath)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	if len(r.File) != 1 || r.File[0].Name != "bootstrap" || r.File[0].Mode()&0o111 == 0 || !r.File[0].Modified.Equal(zipTime) {
		t.Fatalf("zip entries: %+v", r.File)
	}
}

func TestBuildIsDeterministicAndDefaultsToAmd64(t *testing.T) {
	dir := t.TempDir()
	var first, second []call
	if err := Build(fake(&first, "same"), "/p", "", filepath.Join(dir, "a.zip")); err != nil {
		t.Fatal(err)
	}
	if err := Build(fake(&second, "same"), "/p", "x86_64", filepath.Join(dir, "b.zip")); err != nil {
		t.Fatal(err)
	}
	a, _ := os.ReadFile(filepath.Join(dir, "a.zip"))
	b, _ := os.ReadFile(filepath.Join(dir, "b.zip"))
	if !bytes.Equal(a, b) {
		t.Fatal("zip bytes differ between runs")
	}
	if first[0].env[1] != "GOARCH=amd64" {
		t.Fatalf("env: %v", first[0].env)
	}
}

func TestBuildReportsFailures(t *testing.T) {
	failing := func(string, []string, string, ...string) error { return errors.New("boom") }
	if err := Build(failing, "/p", "arm64", filepath.Join(t.TempDir(), "x.zip")); err == nil || err.Error() != "go build: boom" {
		t.Fatalf("error: %v", err)
	}
	if err := Build(failing, "/p", "mips", "x.zip"); err == nil {
		t.Fatal("an unknown architecture was accepted")
	}
}
