package gobuild

import (
	"archive/zip"
	"bytes"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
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

func project(t *testing.T) (root string, spec Spec) {
	t.Helper()
	root = t.TempDir()
	gomod := []byte("module example.com/tiny\n\ngo 1.21\n")
	if err := os.WriteFile(filepath.Join(root, "go.mod"), gomod, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "main.go"), []byte("package main\n\nfunc main() {}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	return root, Spec{Root: root, Dir: root, Zip: filepath.Join(root, "build", "app.zip"), GoMod: gomod}
}

func needGo(t *testing.T) {
	t.Helper()
	if _, err := exec.LookPath("go"); err != nil {
		t.Skip("go is not on the PATH")
	}
}

func TestBuildRunsGoBuildForLinuxAndZipsBootstrap(t *testing.T) {
	var calls []call
	_, spec := project(t)
	spec.Architecture = "arm64"
	spec.GoSum = []byte("sum")
	if err := Build(fake(&calls, "binary"), spec); err != nil {
		t.Fatal(err)
	}
	if len(calls) != 1 {
		t.Fatalf("calls: %v", calls)
	}
	c := calls[0]
	if c.dir != spec.Dir || c.name != "go" || !reflect.DeepEqual(c.env, []string{"PWD=" + spec.Dir, "GOOS=linux", "GOARCH=arm64", "CGO_ENABLED=0", "GOENV=off", "GOFLAGS=", "GOWORK=off", "GOTOOLCHAIN=local", "GOAMD64=", "GOARM64="}) {
		t.Fatalf("call: %+v", c)
	}
	n := len(c.args)
	wantTail := []string{"-buildvcs=false", "-tags", "lambda.norpc", "-trimpath", "-o"}
	if c.args[0] != "build" || c.args[1] != "-mod=readonly" || !strings.HasPrefix(c.args[2], "-modfile=") || !reflect.DeepEqual(c.args[3:8], wantTail) || filepath.Base(c.args[8]) != "bootstrap" || c.args[n-1] != "." {
		t.Fatalf("args: %v", c.args)
	}
	r, err := zip.OpenReader(spec.Zip)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	if len(r.File) != 1 || r.File[0].Name != "bootstrap" || r.File[0].Mode()&0o111 == 0 || !r.File[0].Modified.Equal(zipTime) {
		t.Fatalf("zip entries: %+v", r.File)
	}
}

func TestBuildHandsTheVerifiedModuleFilesToTheBuild(t *testing.T) {
	root, spec := project(t)
	spec.GoSum = []byte("verified sum")
	var gotMod, gotSum []byte
	run := func(dir string, env []string, name string, args ...string) error {
		path := strings.TrimPrefix(args[2], "-modfile=")
		gotMod, _ = os.ReadFile(path)
		gotSum, _ = os.ReadFile(filepath.Join(filepath.Dir(path), "go.sum"))
		return os.WriteFile(args[len(args)-2], []byte("x"), 0o755)
	}
	if err := os.WriteFile(filepath.Join(root, "go.mod"), []byte("module swapped\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := Build(run, spec); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(gotMod, spec.GoMod) || string(gotSum) != "verified sum" {
		t.Fatalf("the build read %q and %q", gotMod, gotSum)
	}
}

func TestBuildIsDeterministicAndDefaultsToAmd64(t *testing.T) {
	_, spec := project(t)
	var first, second []call
	a, b := spec, spec
	a.Zip = filepath.Join(spec.Root, "a.zip")
	b.Zip, b.Architecture = filepath.Join(spec.Root, "b.zip"), "x86_64"
	if err := Build(fake(&first, "same"), a); err != nil {
		t.Fatal(err)
	}
	if err := Build(fake(&second, "same"), b); err != nil {
		t.Fatal(err)
	}
	ab, _ := os.ReadFile(a.Zip)
	bb, _ := os.ReadFile(b.Zip)
	if !bytes.Equal(ab, bb) {
		t.Fatal("zip bytes differ between runs")
	}
	if first[0].env[2] != "GOARCH=amd64" {
		t.Fatalf("env: %v", first[0].env)
	}
}

func TestBuildReportsFailures(t *testing.T) {
	failing := func(string, []string, string, ...string) error { return errors.New("boom") }
	_, spec := project(t)
	spec.Architecture = "arm64"
	if err := Build(failing, spec); err == nil || err.Error() != "go build: boom" {
		t.Fatalf("error: %v", err)
	}
	spec.Architecture = "mips"
	if err := Build(failing, spec); err == nil {
		t.Fatal("an unknown architecture was accepted")
	}
}

func TestBuildRefusesAZipOutsideTheRoot(t *testing.T) {
	_, spec := project(t)
	spec.Zip = filepath.Join(t.TempDir(), "app.zip")
	var calls []call
	if err := Build(fake(&calls, "x"), spec); err == nil || len(calls) != 0 {
		t.Fatalf("a zip outside the root was accepted: %v", err)
	}
	outside := t.TempDir()
	root, spec := project(t)
	if err := os.Symlink(outside, filepath.Join(root, "out")); err != nil {
		t.Skip("symbolic links are not available")
	}
	spec.Zip = filepath.Join(root, "out", "app.zip")
	if err := Build(fake(&calls, "x"), spec); err == nil {
		t.Fatal("wrote through a directory link")
	}
	if entries, _ := os.ReadDir(outside); len(entries) != 0 {
		t.Fatalf("the outside directory was written: %v", entries)
	}
}

func TestBuildRefusesASymlinkTarget(t *testing.T) {
	root, spec := project(t)
	target := filepath.Join(t.TempDir(), "victim")
	if err := os.WriteFile(target, []byte("keep"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, filepath.Join(root, "app.zip")); err != nil {
		t.Skip("symbolic links are not available")
	}
	spec.Zip = filepath.Join(root, "app.zip")
	var calls []call
	if err := Build(fake(&calls, "x"), spec); err == nil {
		t.Fatal("wrote through a symbolic link")
	}
	if got, _ := os.ReadFile(target); string(got) != "keep" {
		t.Fatalf("the target was changed: %q", got)
	}
}

func TestBuildWithTheRealToolchain(t *testing.T) {
	needGo(t)
	_, spec := project(t)
	spec.Architecture = "arm64"
	if err := Build(Exec(os.Stderr), spec); err != nil {
		t.Fatal(err)
	}
	r, err := zip.OpenReader(spec.Zip)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	if len(r.File) != 1 || r.File[0].Name != "bootstrap" || r.File[0].UncompressedSize64 == 0 {
		t.Fatalf("zip entries: %+v", r.File)
	}
}

func TestBuildIgnoresAGoModSwappedAfterTheCheck(t *testing.T) {
	needGo(t)
	root, spec := project(t)
	if err := os.MkdirAll(filepath.Join(root, "util"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "util", "util.go"), []byte("package util\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "main.go"), []byte("package main\n\nimport _ \"example.com/tiny/util\"\n\nfunc main() {}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	swapped := func(dir string, env []string, name string, args ...string) error {
		broken := "module example.com/other\n\ngo 1.21\n"
		if err := os.WriteFile(filepath.Join(root, "go.mod"), []byte(broken), 0o644); err != nil {
			t.Fatal(err)
		}
		return Exec(os.Stderr)(dir, env, name, args...)
	}
	if err := Build(swapped, spec); err != nil {
		t.Fatalf("the swapped go.mod reached the build: %v", err)
	}
	if _, err := os.Stat(spec.Zip); err != nil {
		t.Fatal(err)
	}
}

func TestBuildResolvesAReplaceInsideTheRootWithTheCopiedModfile(t *testing.T) {
	needGo(t)
	root := t.TempDir()
	write := func(rel, content string) {
		path := filepath.Join(root, rel)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	gomod := "module example.com/app\n\ngo 1.21\n\nrequire example.com/dep v0.0.0\n\nreplace example.com/dep => ./dep\n"
	write("go.mod", gomod)
	write("dep/go.mod", "module example.com/dep\n\ngo 1.21\n")
	write("dep/dep.go", "package dep\n\nconst Name = \"dep\"\n")
	write("main.go", "package main\n\nimport \"example.com/dep\"\n\nfunc main() { println(dep.Name) }\n")
	spec := Spec{Root: root, Dir: root, Zip: filepath.Join(root, "app.zip"), GoMod: []byte(gomod)}
	if err := Build(Exec(os.Stderr), spec); err != nil {
		t.Fatalf("a replace inside the root failed with -modfile: %v", err)
	}
}

func TestGoEmbedCannotReachOutsideTheProject(t *testing.T) {
	needGo(t)
	outside := t.TempDir()
	secret := filepath.Join(outside, "secret.txt")
	if err := os.WriteFile(secret, []byte("secret"), 0o644); err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		name, pattern string
		setup         func(root string) error
	}{
		{"parent directory", "../" + filepath.Base(outside) + "/secret.txt", nil},
		{"absolute path", secret, nil},
		{"linked file", "link.txt", func(root string) error { return os.Symlink(secret, filepath.Join(root, "link.txt")) }},
		{"link inside an embedded directory", "all:data", func(root string) error {
			if err := os.Mkdir(filepath.Join(root, "data"), 0o755); err != nil {
				return err
			}
			return os.Symlink(secret, filepath.Join(root, "data", "s.txt"))
		}},
		{"linked directory", "all:linkdir", func(root string) error { return os.Symlink(outside, filepath.Join(root, "linkdir")) }},
		{"path through a linked directory", "linkdir/secret.txt", func(root string) error { return os.Symlink(outside, filepath.Join(root, "linkdir")) }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, spec := project(t)
			source := "package main\n\nimport _ \"embed\"\n\n//go:embed " + tc.pattern + "\nvar s string\n\nfunc main() { println(s) }\n"
			if err := os.WriteFile(filepath.Join(spec.Root, "main.go"), []byte(source), 0o644); err != nil {
				t.Fatal(err)
			}
			if tc.setup != nil {
				if err := tc.setup(spec.Root); err != nil {
					t.Skip("symbolic links are not available")
				}
			}
			var out bytes.Buffer
			if err := Build(Exec(&out), spec); err == nil {
				t.Fatal("go build embedded a file from outside the project")
			}
			if !strings.Contains(out.String(), "pattern") {
				t.Fatalf("the build failed for another reason: %s", out.String())
			}
			if _, err := os.Stat(spec.Zip); err == nil {
				t.Fatal("a zip was written")
			}
		})
	}
}

func TestBuildIgnoresUserLevelGoSettings(t *testing.T) {
	needGo(t)
	_, spec := project(t)
	envFile := filepath.Join(t.TempDir(), "goenv")
	if err := os.WriteFile(envFile, []byte("GOFLAGS=-toolexec=/nonexistent/cloudgear-tool\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("GOENV", envFile)
	t.Setenv("GOFLAGS", "-toolexec=/nonexistent/cloudgear-tool")
	if err := Build(Exec(os.Stderr), spec); err != nil {
		t.Fatalf("a user-level GOFLAGS reached the build: %v", err)
	}
}

func TestBuildRefusesADirectoryOutsideTheRoot(t *testing.T) {
	_, spec := project(t)
	spec.Dir = t.TempDir()
	var calls []call
	if err := Build(fake(&calls, "x"), spec); err == nil || len(calls) != 0 {
		t.Fatalf("a build directory outside the root was accepted: %v", err)
	}
	outside := t.TempDir()
	root, spec := project(t)
	if err := os.Symlink(outside, filepath.Join(root, "out")); err != nil {
		t.Skip("symbolic links are not available")
	}
	spec.Dir = filepath.Join(root, "out")
	if err := Build(fake(&calls, "x"), spec); err == nil || len(calls) != 0 {
		t.Fatalf("a build directory that links outside the root was accepted: %v", err)
	}
}

func TestBuildRunsInThePhysicalDirectoryWithPWDSet(t *testing.T) {
	root, spec := project(t)
	if err := os.MkdirAll(filepath.Join(root, "a", "b"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("../..", filepath.Join(root, "a", "b", "L")); err != nil {
		t.Skip("symbolic links are not available")
	}
	spec.Dir = filepath.Join(root, "a", "b", "L")
	var calls []call
	if err := Build(fake(&calls, "x"), spec); err != nil {
		t.Fatal(err)
	}
	want, _ := filepath.EvalSymlinks(root)
	if calls[0].dir != want || calls[0].env[0] != "PWD="+want {
		t.Fatalf("ran in %q with %q, want %q", calls[0].dir, calls[0].env[0], want)
	}
}

func TestBuildThroughALinkedDirectoryWithTheRealToolchain(t *testing.T) {
	needGo(t)
	root, spec := project(t)
	if err := os.MkdirAll(filepath.Join(root, "a", "b"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("../..", filepath.Join(root, "a", "b", "L")); err != nil {
		t.Skip("symbolic links are not available")
	}
	spec.Dir = filepath.Join(root, "a", "b", "L")
	if err := Build(Exec(os.Stderr), spec); err != nil {
		t.Fatal(err)
	}
}

func TestBuildKeepsProxySettingsFromTheProcessAndIgnoresTheGoEnvFile(t *testing.T) {
	needGo(t)
	_, spec := project(t)
	envFile := filepath.Join(t.TempDir(), "goenv")
	content := "GOPROXY=https://file.example.test\nGOFLAGS=-toolexec=/nonexistent/cloudgear-tool\nGOPRIVATE=file.example.test\n"
	if err := os.WriteFile(envFile, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("GOENV", envFile)
	t.Setenv("GOFLAGS", "")
	t.Setenv("GOPROXY", "https://process.example.test")
	t.Setenv("GOPRIVATE", "")
	var out bytes.Buffer
	probe := func(dir string, env []string, name string, args ...string) error {
		return Exec(&out)(dir, env, "go", "env", "GOPROXY", "GOFLAGS", "GOPRIVATE")
	}
	_ = Build(probe, spec)
	lines := strings.Split(strings.TrimSuffix(out.String(), "\n"), "\n")
	if len(lines) != 3 || lines[0] != "https://process.example.test" || lines[1] != "" || lines[2] != "" {
		t.Fatalf("go env: %q", out.String())
	}
}
