package gobuild

import (
	"archive/zip"
	"bytes"
	"errors"
	"os"
	"os/exec"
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
	if c.dir != "/proj" || c.name != "go" || !reflect.DeepEqual(c.env, []string{"GOOS=linux", "GOARCH=arm64", "CGO_ENABLED=0", "GOENV=off", "GOFLAGS=", "GOWORK=off", "GOTOOLCHAIN=local", "GOAMD64=", "GOARM64="}) {
		t.Fatalf("call: %+v", c)
	}
	wantArgs := []string{"build", "-buildvcs=false", "-tags", "lambda.norpc", "-trimpath", "-o"}
	if !reflect.DeepEqual(c.args[:6], wantArgs) || filepath.Base(c.args[6]) != "bootstrap" || c.args[7] != "." {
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

func TestBuildRefusesASymlinkTarget(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "victim")
	if err := os.WriteFile(target, []byte("keep"), 0o644); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(dir, "app.zip")
	if err := os.Symlink(target, link); err != nil {
		t.Skip("symbolic links are not available")
	}
	var calls []call
	if err := Build(fake(&calls, "x"), "/p", "", link); err == nil {
		t.Fatal("wrote through a symbolic link")
	}
	if got, _ := os.ReadFile(target); string(got) != "keep" {
		t.Fatalf("the target was changed: %q", got)
	}
}

func TestBuildWithTheRealToolchain(t *testing.T) {
	if _, err := exec.LookPath("go"); err != nil {
		t.Skip("go is not on the PATH")
	}
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "go.mod"), []byte("module example.com/tiny\n\ngo 1.21\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "main.go"), []byte("package main\n\nfunc main() {}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(dir, "build", "app.zip")
	if err := Build(Exec(os.Stderr), dir, "arm64", out); err != nil {
		t.Fatal(err)
	}
	r, err := zip.OpenReader(out)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	if len(r.File) != 1 || r.File[0].Name != "bootstrap" || r.File[0].UncompressedSize64 == 0 {
		t.Fatalf("zip entries: %+v", r.File)
	}
}

func TestBuildIgnoresUserLevelGoSettings(t *testing.T) {
	if _, err := exec.LookPath("go"); err != nil {
		t.Skip("go is not on the PATH")
	}
	dir := t.TempDir()
	envFile := filepath.Join(dir, "goenv")
	if err := os.WriteFile(envFile, []byte("GOFLAGS=-toolexec=/nonexistent/cloudgear-tool\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("GOENV", envFile)
	t.Setenv("GOFLAGS", "-toolexec=/nonexistent/cloudgear-tool")
	proj := filepath.Join(dir, "proj")
	if err := os.MkdirAll(proj, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(proj, "go.mod"), []byte("module example.com/tiny\n\ngo 1.21\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(proj, "main.go"), []byte("package main\n\nfunc main() {}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := Build(Exec(os.Stderr), proj, "", filepath.Join(dir, "app.zip")); err != nil {
		t.Fatalf("a user-level GOFLAGS reached the build: %v", err)
	}
}
