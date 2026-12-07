// Package gobuild compiles a Go program for Lambda and zips it deterministically.
package gobuild

import (
	"archive/zip"
	"bytes"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"time"
)

// Runner runs a command in a directory with extra environment variables.
type Runner func(dir string, env []string, name string, args ...string) error

// Exec is the Runner that starts the real command and passes its output to stderr.
func Exec(stderr io.Writer) Runner {
	return func(dir string, env []string, name string, args ...string) error {
		cmd := exec.Command(name, args...)
		cmd.Dir = dir
		cmd.Env = append(os.Environ(), env...)
		cmd.Stdout, cmd.Stderr = stderr, stderr
		return cmd.Run()
	}
}

// GOARCH maps a Lambda architecture to the Go one; empty is Lambda's default, x86_64.
func GOARCH(architecture string) (string, error) {
	switch architecture {
	case "", "x86_64":
		return "amd64", nil
	case "arm64":
		return "arm64", nil
	}
	return "", fmt.Errorf(`architecture must be "x86_64" or "arm64", got "%s"`, architecture)
}

var zipTime = time.Date(1980, time.January, 1, 0, 0, 0, 0, time.UTC)

// Build compiles the package in dir as `bootstrap` for linux and writes it, alone, to zipPath. The zip is reproducible
// only for one Go toolchain version: the compiled bytes change with the toolchain.
func Build(run Runner, dir, architecture, zipPath string) error {
	goarch, err := GOARCH(architecture)
	if err != nil {
		return err
	}
	work, err := os.MkdirTemp("", "cloudgear-go-build-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(work)
	binary := filepath.Join(work, "bootstrap")
	env := []string{"GOOS=linux", "GOARCH=" + goarch, "CGO_ENABLED=0", "GOENV=off", "GOFLAGS=", "GOWORK=off", "GOTOOLCHAIN=local", "GOAMD64=", "GOARM64="}
	if err := run(dir, env, "go", "build", "-buildvcs=false", "-tags", "lambda.norpc", "-trimpath", "-o", binary, "."); err != nil {
		return fmt.Errorf("go build: %w", err)
	}
	data, err := os.ReadFile(binary)
	if err != nil {
		return fmt.Errorf("go build wrote no bootstrap: %w", err)
	}
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	header := &zip.FileHeader{Name: "bootstrap", Method: zip.Deflate, Modified: zipTime}
	header.SetMode(0o755)
	w, err := zw.CreateHeader(header)
	if err != nil {
		return err
	}
	if _, err := w.Write(data); err != nil {
		return err
	}
	if err := zw.Close(); err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(zipPath), 0o755); err != nil {
		return err
	}
	if info, err := os.Lstat(zipPath); err == nil && info.Mode()&os.ModeSymlink != 0 {
		return fmt.Errorf("%s is a symbolic link; refusing to write through it", zipPath)
	}
	tmp, err := os.CreateTemp(filepath.Dir(zipPath), ".cloudgear-zip-")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if _, err := tmp.Write(buf.Bytes()); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Chmod(tmp.Name(), 0o644); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), zipPath)
}
