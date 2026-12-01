package main

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func build(t *testing.T) string {
	binary := filepath.Join(t.TempDir(), "cloudgear")
	cmd := exec.Command("go", "build", "-o", binary, ".")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("go build: %v\n%s", err, out)
	}
	return binary
}

type result struct {
	config, localEnv, stdout, stderr string
	err                              error
}

func runCLI(t *testing.T, name string, argv []string, configPath, root string, env []string) result {
	cmd := exec.Command(name, argv...)
	cmd.Dir = root
	cmd.Env = append(os.Environ(), env...)
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	err := cmd.Run()
	config, _ := os.ReadFile(configPath)
	local, _ := os.ReadFile(filepath.Join(filepath.Dir(configPath), "local.env"))
	_ = os.Remove(configPath)
	_ = os.Remove(filepath.Join(filepath.Dir(configPath), "local.env"))
	return result{string(config), string(local), stdout.String(), stderr.String(), err}
}

// The Go CLI writes what the TypeScript CLI writes, and says the same things.
func TestGenerateMatchesTheTypeScriptCLI(t *testing.T) {
	bun, err := exec.LookPath("bun")
	if err != nil {
		t.Skip("bun is not installed")
	}
	root, err := filepath.Abs("../../..")
	if err != nil {
		t.Fatal(err)
	}
	binary := build(t)
	dir := t.TempDir()
	configPath := filepath.Join(dir, "cloudgear.prototxt")
	for _, setup := range []struct {
		entry string
		extra []string
	}{
		{"tests/fixtures/router/secretflow/use-helper.ts", nil},
		{"tests/fixtures/router/routes/jwt-audience-list.ts", []string{"--invoker", "123456789012"}},
		{"tests/fixtures/router/gcpflow/cdn-ok.ts", []string{"--reserved-concurrency", "3"}},
		{"tests/fixtures/router/numflow/pol-exp.ts", nil},
		{"tests/fixtures/router/scheduleflow/dec-routed.ts", nil},
	} {
		t.Run(setup.entry, func(t *testing.T) {
			args := append([]string{"generate", setup.entry, "--config", configPath, "--project", "oracle", "--no-local-env", "--allow-missing-env"}, setup.extra...)
			want := runCLI(t, bun, append([]string{"src/cli.ts"}, args...), configPath, root, nil)
			got := runCLI(t, binary, args, configPath, root, nil)
			if (want.err == nil) != (got.err == nil) {
				t.Fatalf("exit: TypeScript %v, Go %v\nGo stderr: %s", want.err, got.err, got.stderr)
			}
			if got.config != want.config {
				t.Errorf("config differs:\n%s\nTypeScript:\n%s", got.config, want.config)
			}
			if got.stdout != want.stdout {
				t.Errorf("stdout %q, TypeScript %q", got.stdout, want.stdout)
			}
			if gw, ww := warnings(got.stderr), warnings(want.stderr); gw != ww {
				t.Errorf("warnings %q, TypeScript %q", gw, ww)
			}
		})
	}
}

func warnings(stderr string) string {
	var out []string
	for _, line := range strings.Split(stderr, "\n") {
		if strings.HasPrefix(line, "warning: ") || strings.HasPrefix(line, "cloudgear: ") {
			out = append(out, line)
		}
	}
	return strings.Join(out, "\n")
}

func withoutNotices(stderr string) string {
	var out []string
	for _, line := range strings.Split(stderr, "\n") {
		if !strings.HasPrefix(line, "notice: ") {
			out = append(out, line)
		}
	}
	return strings.Join(out, "\n")
}

// The local env file and the missing-variable error are the TypeScript CLI's too.
func TestLocalEnvAndMissingEnvMatchTheTypeScriptCLI(t *testing.T) {
	bun, err := exec.LookPath("bun")
	if err != nil {
		t.Skip("bun is not installed")
	}
	root, _ := filepath.Abs("../../..")
	binary := build(t)
	dir := t.TempDir()
	configPath := filepath.Join(dir, "cloudgear.prototxt")
	for _, entry := range []string{"main", "forms", "optional", "secret-bound", "dynamic", "wildcard"} {
		for _, extra := range [][]string{nil, {"--allow-missing-env"}} {
			name := entry + strings.Join(extra, "")
			t.Run(name, func(t *testing.T) {
				args := append([]string{"generate", "tests/fixtures/router/envvars/" + entry + ".ts", "--config", configPath, "--project", "oracle"}, extra...)
				want := runCLI(t, bun, append([]string{"src/cli.ts"}, args...), configPath, root, nil)
				got := runCLI(t, binary, args, configPath, root, nil)
				if (want.err == nil) != (got.err == nil) {
					t.Fatalf("exit: TypeScript %v, Go %v\n%s", want.err, got.err, got.stderr)
				}
				if got.config != want.config || got.localEnv != want.localEnv || got.stdout != want.stdout {
					t.Errorf("output differs:\nconfig equal %v, local.env %q vs %q, stdout %q vs %q", got.config == want.config, got.localEnv, want.localEnv, got.stdout, want.stdout)
				}
				if g, w := withoutNotices(got.stderr), withoutNotices(want.stderr); g != w {
					t.Errorf("stderr:\n%s\nTypeScript:\n%s", g, w)
				}
			})
		}
	}
}

func TestUnknownCommandsAndOptionsFail(t *testing.T) {
	binary := build(t)
	for _, argv := range [][]string{{"plan"}, {"generate"}, {"generate", "x.ts", "--nope"}, {"generate", "x.ts", "--reserved-concurrency", "abc"}, {"generate", "x.ts", "--env-file", "/does/not/exist"}} {
		cmd := exec.Command(binary, argv...)
		if out, err := cmd.CombinedOutput(); err == nil {
			t.Errorf("%v succeeded: %s", argv, out)
		}
	}
}

// Command-line mistakes get the TypeScript CLI's messages, and the reserved concurrency is judged as a JavaScript number.
func TestCommandLineErrorsMatchTheTypeScriptCLI(t *testing.T) {
	bun, err := exec.LookPath("bun")
	if err != nil {
		t.Skip("bun is not installed")
	}
	root, _ := filepath.Abs("../../..")
	binary := build(t)
	entry := "tests/fixtures/router/gcpflow/cdn-ok.ts"
	for _, extra := range [][]string{
		{"--config"}, {"--config", "-x"}, {"--no-build=foo"}, {"--nope"}, {"--reserved-concurrency", "Infinity"},
		{"--reserved-concurrency", "abc"}, {"--reserved-concurrency", "1.5"}, {"--reserved-concurrency=-1"}, {"--reserved-concurrency", "-0"},
		{"--reserved-concurrency", "0x10", "--no-local-env"}, {"--reserved-concurrency", "1e3", "--no-local-env"}, {"--reserved-concurrency", "017", "--no-local-env"},
		{"--reserved-concurrency", "1_0"}, {"--reserved-concurrency", " 5 ", "--no-local-env"}, {"--invoker", "bad", "--reserved-concurrency", "x"},
		{"--env-file", "/does/not/exist"},
	} {
		t.Run(strings.Join(extra, " "), func(t *testing.T) {
			configPath := filepath.Join(t.TempDir(), "cloudgear.prototxt")
			args := append([]string{"generate", entry, "--config", configPath, "--project", "oracle"}, extra...)
			want := runCLI(t, bun, append([]string{"src/cli.ts"}, args...), configPath, root, nil)
			got := runCLI(t, binary, args, configPath, root, nil)
			if (want.err == nil) != (got.err == nil) {
				t.Fatalf("exit: TypeScript %v, Go %v\nGo: %s\nTypeScript: %s", want.err, got.err, got.stderr, want.stderr)
			}
			if g, w := withoutNotices(got.stderr), withoutNotices(want.stderr); g != w {
				t.Errorf("stderr:\n%s\nTypeScript:\n%s", g, w)
			}
			if got.config != want.config {
				t.Errorf("config differs")
			}
		})
	}
}
