package main

import (
	"archive/zip"
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestInitCreatesSetupTSByDefault(t *testing.T) {
	t.Chdir(t.TempDir())
	var out bytes.Buffer
	if err := runInit(nil, &out); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile("setup.ts")
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != typeScriptStarter {
		t.Errorf("setup.ts:\n%s", got)
	}
	if !strings.Contains(out.String(), "cloudgear generate setup.ts\n  cloudgear plan\n") {
		t.Errorf("output:\n%s", out.String())
	}
}

func TestInitNeverOverwrites(t *testing.T) {
	for _, name := range []string{"setup.ts", "setup.go", "setup.py"} {
		t.Chdir(t.TempDir())
		if err := os.WriteFile(name, []byte("mine"), 0o600); err != nil {
			t.Fatal(err)
		}
		var out bytes.Buffer
		err := runInit([]string{name}, &out)
		if err == nil || !strings.Contains(err.Error(), "already exists") {
			t.Errorf("%s: %v", name, err)
		}
		if got, _ := os.ReadFile(name); string(got) != "mine" || out.Len() != 0 {
			t.Errorf("%s: content %q, output %q", name, got, out.String())
		}
	}
}

func TestInitDoesNotFollowADanglingSymlink(t *testing.T) {
	t.Chdir(t.TempDir())
	target := filepath.Join(t.TempDir(), "target.ts")
	if err := os.Symlink(target, "setup.ts"); err != nil {
		t.Skip(err)
	}
	if err := runInit(nil, &bytes.Buffer{}); err == nil {
		t.Error("init followed the link")
	}
	if _, err := os.Lstat(target); !os.IsNotExist(err) {
		t.Errorf("target was created: %v", err)
	}
}

func TestInitRejectsBadArguments(t *testing.T) {
	t.Chdir(t.TempDir())
	for _, args := range [][]string{{"setup"}, {"main.ts"}, {"my-app.py"}, {"app/setup.ts"}, {"../setup.py"}, {"setup.ts", "setup.go"}} {
		if err := runInit(args, &bytes.Buffer{}); err == nil {
			t.Errorf("%v succeeded", args)
		}
	}
	if entries, _ := os.ReadDir("."); len(entries) != 0 {
		t.Errorf("files written: %v", entries)
	}
}

func TestInitStartersGenerate(t *testing.T) {
	binary := build(t)
	testdata, err := filepath.Abs("testdata")
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"setup.ts", "setup.go", "setup.py"} {
		t.Run(name, func(t *testing.T) {
			// Under the repository, so @cloudgear/functions resolves.
			dir, err := os.MkdirTemp(testdata, "tmp-init-")
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { os.RemoveAll(dir) })
			if out, err := command(dir, binary, "init", name); err != nil {
				t.Fatalf("init: %v\n%s", err, out)
			}
			entry := "bootstrap"
			if name == "setup.py" {
				entry = name
			}
			writeArtifact(t, filepath.Join(dir, "build", "app.zip"), entry)
			if name == "setup.go" {
				mod := []byte("module example.com/starter\n\ngo 1.26\n")
				if err := os.WriteFile(filepath.Join(dir, "go.mod"), mod, 0o644); err != nil {
					t.Fatal(err)
				}
			}
			out, err := command(dir, binary, "generate", name)
			if err != nil || !strings.Contains(out, "1 function(s)") {
				t.Fatalf("generate: %v\n%s", err, out)
			}
		})
	}
}

func TestInitGoStarterCompiles(t *testing.T) {
	runtime, err := filepath.Abs("../../../go")
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	t.Chdir(dir)
	if err := runInit([]string{"setup.go"}, &bytes.Buffer{}); err != nil {
		t.Fatal(err)
	}
	mod := "module example.com/starter\n\ngo 1.26.0\n\n" +
		"require (\n\tgithub.com/aws/aws-lambda-go v1.55.1\n\tgithub.com/elaous/cloudgear/go v0.0.0\n)\n\n" +
		"replace github.com/elaous/cloudgear/go => " + filepath.ToSlash(runtime) + "\n"
	if err := os.WriteFile("go.mod", []byte(mod), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{{"mod", "tidy"}, {"vet", "."}} {
		if out, err := command(dir, "go", args...); err != nil {
			t.Fatalf("go %v: %v\n%s", args, err, out)
		}
	}
}

func command(dir, name string, args ...string) (string, error) {
	cmd := exec.Command(name, args...)
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	return string(out), err
}

func writeArtifact(t *testing.T, path, entry string) {
	t.Helper()
	var data bytes.Buffer
	archive := zip.NewWriter(&data)
	header := &zip.FileHeader{Name: entry}
	header.SetMode(0o755)
	if _, err := archive.CreateHeader(header); err != nil {
		t.Fatal(err)
	}
	if err := archive.Close(); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, data.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
}
