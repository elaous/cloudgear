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
	"strings"
	"time"

	"github.com/elaous/cloudgear/cli/internal/confine"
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

// Spec says what to build and where the zip goes.
type Spec struct {
	// Root bounds every read and write of the project; Zip MUST be inside it.
	Root string
	// Dir is the package to build, inside Root.
	Dir          string
	Architecture string
	Zip          string
	// GoMod and GoSum are the verified module files the build uses instead of the ones on disk.
	GoMod, GoSum []byte
}

// physicalDirInside resolves every link in dir and requires the result inside root. The go command finds go.mod and
// resolves relative replace targets from its physical working directory, so that is where the build MUST run.
func physicalDirInside(root, dir string) (string, error) {
	realRoot, err := filepath.EvalSymlinks(root)
	if err != nil {
		return "", err
	}
	realDir, err := filepath.EvalSymlinks(dir)
	if err != nil {
		return "", err
	}
	rel, err := filepath.Rel(realRoot, realDir)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "", fmt.Errorf("the build directory %s is outside the project root", dir)
	}
	return realDir, nil
}

// Build compiles the package in spec.Dir as `bootstrap` for linux and writes it, alone, to spec.Zip. The build uses a
// private copy of the verified go.mod and go.sum, so a go.mod swapped on disk after the check is not read. The zip is
// reproducible only for one Go toolchain version: the compiled bytes change with the toolchain.
func Build(run Runner, spec Spec) error {
	goarch, err := GOARCH(spec.Architecture)
	if err != nil {
		return err
	}
	root, err := confine.Open(spec.Root)
	if err != nil {
		return err
	}
	defer root.Close()
	if _, err := root.Rel(spec.Zip); err != nil {
		return err
	}
	dir, err := physicalDirInside(spec.Root, spec.Dir)
	if err != nil {
		return err
	}
	work, err := os.MkdirTemp("", "cloudgear-go-build-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(work)
	modfilePath := filepath.Join(work, "go.mod")
	if err := os.WriteFile(modfilePath, spec.GoMod, 0o600); err != nil {
		return err
	}
	if spec.GoSum != nil {
		if err := os.WriteFile(filepath.Join(work, "go.sum"), spec.GoSum, 0o600); err != nil {
			return err
		}
	}
	binary := filepath.Join(work, "bootstrap")
	env := []string{"PWD=" + dir, "GOOS=linux", "GOARCH=" + goarch, "CGO_ENABLED=0", "GOENV=off", "GOFLAGS=", "GOWORK=off", "GOTOOLCHAIN=local", "GOAMD64=", "GOARM64="}
	if err := run(dir, env, "go", "build", "-mod=readonly", "-modfile="+modfilePath, "-buildvcs=false", "-tags", "lambda.norpc", "-trimpath", "-o", binary, "."); err != nil {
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
	return root.WriteFileAtomic(spec.Zip, buf.Bytes(), 0o644)
}
