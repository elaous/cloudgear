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

// plan prints what the TypeScript CLI prints, against configs and states the planner oracle recorded.
func TestPlanMatchesTheTypeScriptCLI(t *testing.T) {
	bun, err := exec.LookPath("bun")
	if err != nil {
		t.Skip("bun is not installed")
	}
	root, _ := filepath.Abs("../../..")
	binary := build(t)
	setups := []string{
		"examples/cdn-app/main.ts", "examples/router-app/main.ts", "tests/fixtures/router/gcpflow/cdn-ok.ts",
		"tests/fixtures/router/siteflow/files-include.ts", "tests/fixtures/router/eventflow/ok.ts",
	}
	scenarios := []string{"", "drifted", "imported", "changed-code", "replaced-resources", "incomplete", "missing-functions"}
	for _, setup := range setups {
		text, err := os.ReadFile(filepath.Join(root, "tests/oracle", setup+".prototxt"))
		if err != nil {
			continue
		}
		for _, scenario := range scenarios {
			t.Run(setup+" "+scenario, func(t *testing.T) {
				dir := t.TempDir()
				configPath := filepath.Join(dir, "cloudgear.prototxt")
				var recorded []byte
				if scenario != "" {
					var err error
					if recorded, err = os.ReadFile(filepath.Join(root, "tests/oracle-plan", setup, scenario+"-state.json")); err != nil {
						t.Skip("no such scenario recorded")
					}
				}
				prepare := func() {
					if err := os.WriteFile(configPath, []byte(strings.ReplaceAll(string(text), "<hash>", strings.Repeat("0", 64))), 0o644); err != nil {
						t.Fatal(err)
					}
					if recorded != nil {
						if err := os.MkdirAll(filepath.Join(dir, ".cloudgear"), 0o755); err != nil {
							t.Fatal(err)
						}
						if err := os.WriteFile(filepath.Join(dir, ".cloudgear", "state.json"), recorded, 0o644); err != nil {
							t.Fatal(err)
						}
					}
				}
				args := []string{"plan", "--permissions", "--config", configPath}
				prepare()
				want := runCLI(t, bun, append([]string{"src/cli.ts"}, args...), configPath, root, nil)
				prepare()
				got := runCLI(t, binary, args, configPath, root, nil)
				if (want.err == nil) != (got.err == nil) {
					t.Fatalf("exit: TypeScript %v, Go %v\nGo: %s\nTypeScript: %s", want.err, got.err, got.stderr, want.stderr)
				}
				if got.stdout != want.stdout {
					t.Errorf("stdout:\n%s\nTypeScript:\n%s", got.stdout, want.stdout)
				}
				if g, w := withoutNotices(got.stderr), withoutNotices(want.stderr); g != w {
					t.Errorf("stderr:\n%s\nTypeScript:\n%s", g, w)
				}
			})
		}
	}
}

func TestPlanWithoutAConfigSaysSo(t *testing.T) {
	binary := build(t)
	cmd := exec.Command(binary, "plan", "--config", filepath.Join(t.TempDir(), "cloudgear.prototxt"))
	out, err := cmd.CombinedOutput()
	if err == nil || !strings.Contains(string(out), "not found; run `cloudgear generate <entry.ts>` first") {
		t.Fatalf("%v: %s", err, out)
	}
}

// check-dns says what the TypeScript CLI says where no lookup is needed: with a fake driver set, and for a config that
// uses no DNS.
func TestCheckDNSMatchesTheTypeScriptCLI(t *testing.T) {
	bun, err := exec.LookPath("bun")
	if err != nil {
		t.Skip("bun is not installed")
	}
	root, _ := filepath.Abs("../../..")
	binary := build(t)
	text, err := os.ReadFile(filepath.Join(root, "tests/oracle/examples/router-app/main.ts.prototxt"))
	if err != nil {
		t.Fatal(err)
	}
	for _, env := range [][]string{nil, {"CLOUDGEAR_DNS_DRIVER=fake"}} {
		dir := t.TempDir()
		configPath := filepath.Join(dir, "cloudgear.prototxt")
		prepare := func() {
			if err := os.WriteFile(configPath, []byte(strings.ReplaceAll(string(text), "<hash>", strings.Repeat("0", 64))), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		args := []string{"check-dns", "--config", configPath}
		prepare()
		want := runCLI(t, bun, append([]string{"src/cli.ts"}, args...), configPath, root, env)
		prepare()
		got := runCLI(t, binary, args, configPath, root, env)
		if (want.err == nil) != (got.err == nil) || got.stdout != want.stdout {
			t.Errorf("env %v: stdout %q (exit %v), TypeScript %q (exit %v)", env, got.stdout, got.err, want.stdout, want.err)
		}
	}
}

// state answers what the TypeScript CLI answers where no remote is reachable.
func TestStateErrorsMatchTheTypeScriptCLI(t *testing.T) {
	bun, err := exec.LookPath("bun")
	if err != nil {
		t.Skip("bun is not installed")
	}
	root, _ := filepath.Abs("../../..")
	binary := build(t)
	text, err := os.ReadFile(filepath.Join(root, "tests/oracle/examples/router-app/main.ts.prototxt"))
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		args   []string
		config bool
	}{
		{[]string{"state"}, true}, {[]string{"state", "nope"}, true}, {[]string{"state", "show"}, true}, {[]string{"state", "pull"}, true},
		{[]string{"state", "unlock", "--force"}, true}, {[]string{"state", "push"}, false}, {[]string{"state", "push"}, true},
		{[]string{"state", "show", "--state", "nonsense"}, true},
	} {
		t.Run(strings.Join(c.args, " "), func(t *testing.T) {
			configPath := filepath.Join(t.TempDir(), "cloudgear.prototxt")
			prepare := func() {
				if c.config {
					if err := os.WriteFile(configPath, []byte(strings.ReplaceAll(string(text), "<hash>", strings.Repeat("0", 64))), 0o644); err != nil {
						t.Fatal(err)
					}
				}
			}
			args := append(append([]string{}, c.args...), "--config", configPath)
			prepare()
			want := runCLI(t, bun, append([]string{"src/cli.ts"}, args...), configPath, root, nil)
			prepare()
			got := runCLI(t, binary, args, configPath, root, nil)
			if (want.err == nil) != (got.err == nil) || got.stdout != want.stdout || withoutNotices(got.stderr) != withoutNotices(want.stderr) {
				t.Errorf("Go: %v %q %q\nTypeScript: %v %q %q", got.err, got.stdout, got.stderr, want.err, want.stdout, want.stderr)
			}
		})
	}
}
