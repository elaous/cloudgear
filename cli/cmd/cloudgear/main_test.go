package main

import (
	"bytes"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/elaous/cloudgear/cli/internal/cost"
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

// golden is what the recorded reference CLI produced for one invocation, with paths masked.
type golden struct {
	Failed   bool   `json:"failed"`
	Config   string `json:"config,omitempty"`
	LocalEnv string `json:"localEnv,omitempty"`
	Stdout   string `json:"stdout,omitempty"`
	Stderr   string `json:"stderr,omitempty"`
}

var bundleHash = regexp.MustCompile(`sha256: "[0-9a-f]{64}"`)

func (r result) golden(configPath, root string, stderr func(string) string) golden {
	dir := filepath.Dir(configPath)
	rel, err := filepath.Rel(root, dir)
	if err != nil {
		rel = dir
	}
	mask := func(s string) string {
		s = strings.ReplaceAll(strings.ReplaceAll(strings.ReplaceAll(s, rel, "<dir>"), dir, "<dir>"), root, "<repo>")
		s = strings.ReplaceAll(s, os.TempDir(), "<tmp>")
		// Bundles embed absolute dependency paths, so their hash varies by checkout.
		return bundleHash.ReplaceAllString(s, `sha256: "<hash>"`)
	}
	return golden{Failed: r.err != nil, Config: mask(r.config), LocalEnv: mask(r.localEnv), Stdout: mask(r.stdout), Stderr: mask(stderr(r.stderr))}
}

func loadGoldens(t *testing.T, name string) map[string]golden {
	raw, err := os.ReadFile(filepath.Join("testdata", name+".json"))
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]golden{}
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatalf("%s: %v", name, err)
	}
	return out
}

func compare(t *testing.T, want, got golden) {
	t.Helper()
	if want.Failed != got.Failed {
		t.Fatalf("failed: want %v, got %v\nstderr: %s", want.Failed, got.Failed, got.Stderr)
	}
	if got.Config != want.Config {
		t.Errorf("config differs:\n%s\nwant:\n%s", got.Config, want.Config)
	}
	if got.LocalEnv != want.LocalEnv {
		t.Errorf("local.env %q, want %q", got.LocalEnv, want.LocalEnv)
	}
	if got.Stdout != want.Stdout {
		t.Errorf("stdout %q, want %q", got.Stdout, want.Stdout)
	}
	if got.Stderr != want.Stderr {
		t.Errorf("stderr:\n%s\nwant:\n%s", got.Stderr, want.Stderr)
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

func withConfig(t *testing.T, root, configPath string) {
	text, err := os.ReadFile(filepath.Join(root, "tests/oracle/examples/router-app/main.ts.prototxt"))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(configPath, []byte(strings.ReplaceAll(string(text), "<hash>", strings.Repeat("0", 64))), 0o644); err != nil {
		t.Fatal(err)
	}
}

var generateCases = []struct {
	entry string
	extra []string
}{
	{"tests/fixtures/router/secretflow/use-helper.ts", nil},
	{"tests/fixtures/router/routes/jwt-audience-list.ts", []string{"--invoker", "123456789012"}},
	{"tests/fixtures/router/gcpflow/cdn-ok.ts", []string{"--reserved-concurrency", "3"}},
	{"tests/fixtures/router/numflow/pol-exp.ts", nil},
	{"tests/fixtures/router/scheduleflow/dec-routed.ts", nil},
}

func TestGenerateMatchesTheRecordedOutput(t *testing.T) {
	root, err := filepath.Abs("../../..")
	if err != nil {
		t.Fatal(err)
	}
	binary := build(t)
	wants := loadGoldens(t, "generate")
	configPath := filepath.Join(t.TempDir(), "cloudgear.prototxt")
	for _, c := range generateCases {
		t.Run(c.entry, func(t *testing.T) {
			args := append([]string{"generate", c.entry, "--config", configPath, "--project", "oracle", "--no-local-env", "--allow-missing-env"}, c.extra...)
			got := runCLI(t, binary, args, configPath, root, nil).golden(configPath, root, warnings)
			got.LocalEnv = ""
			compare(t, wants[c.entry], got)
		})
	}
}

var envCaseEntries = []string{"main", "forms", "optional", "secret-bound", "dynamic", "wildcard"}

func TestLocalEnvAndMissingEnvMatchTheRecordedOutput(t *testing.T) {
	root, _ := filepath.Abs("../../..")
	binary := build(t)
	wants := loadGoldens(t, "localenv")
	configPath := filepath.Join(t.TempDir(), "cloudgear.prototxt")
	for _, entry := range envCaseEntries {
		for _, extra := range [][]string{nil, {"--allow-missing-env"}} {
			name := entry + strings.Join(extra, "")
			t.Run(name, func(t *testing.T) {
				args := append([]string{"generate", "tests/fixtures/router/envvars/" + entry + ".ts", "--config", configPath, "--project", "oracle"}, extra...)
				got := runCLI(t, binary, args, configPath, root, nil).golden(configPath, root, withoutNotices)
				compare(t, wants[name], got)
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

var commandLineErrorExtras = [][]string{
	{"--config"}, {"--config", "-x"}, {"--no-build=foo"}, {"--nope"}, {"--reserved-concurrency", "Infinity"},
	{"--reserved-concurrency", "abc"}, {"--reserved-concurrency", "1.5"}, {"--reserved-concurrency=-1"}, {"--reserved-concurrency", "-0"},
	{"--reserved-concurrency", "0x10", "--no-local-env"}, {"--reserved-concurrency", "1e3", "--no-local-env"}, {"--reserved-concurrency", "017", "--no-local-env"},
	{"--reserved-concurrency", "1_0"}, {"--reserved-concurrency", " 5 ", "--no-local-env"}, {"--invoker", "bad", "--reserved-concurrency", "x"},
	{"--env-file", "/does/not/exist"},
}

// The reserved concurrency is judged as a JavaScript number.
func TestCommandLineErrorsMatchTheRecordedOutput(t *testing.T) {
	root, _ := filepath.Abs("../../..")
	binary := build(t)
	wants := loadGoldens(t, "cli-errors")
	entry := "tests/fixtures/router/gcpflow/cdn-ok.ts"
	for _, extra := range commandLineErrorExtras {
		name := strings.Join(extra, " ")
		t.Run(name, func(t *testing.T) {
			configPath := filepath.Join(t.TempDir(), "cloudgear.prototxt")
			args := append([]string{"generate", entry, "--config", configPath, "--project", "oracle"}, extra...)
			got := runCLI(t, binary, args, configPath, root, nil).golden(configPath, root, withoutNotices)
			got.Stdout, got.LocalEnv = "", ""
			compare(t, wants[name], got)
		})
	}
}

var (
	planSetups = []string{
		"examples/cdn-app/main.ts", "examples/router-app/main.ts", "tests/fixtures/router/gcpflow/cdn-ok.ts",
		"tests/fixtures/router/siteflow/files-include.ts", "tests/fixtures/router/eventflow/ok.ts",
	}
	planScenarios = []string{"", "drifted", "imported", "changed-code", "replaced-resources", "incomplete", "missing-functions"}
)

// plan prints the recorded text against the configs and states the planner oracle recorded.
func TestPlanMatchesTheRecordedOutput(t *testing.T) {
	root, _ := filepath.Abs("../../..")
	binary := build(t)
	wants := loadGoldens(t, "plan")
	for _, setup := range planSetups {
		text, err := os.ReadFile(filepath.Join(root, "tests/oracle", setup+".prototxt"))
		if err != nil {
			continue
		}
		for _, scenario := range planScenarios {
			name := setup + " " + scenario
			t.Run(name, func(t *testing.T) {
				dir := t.TempDir()
				configPath := filepath.Join(dir, "cloudgear.prototxt")
				var recorded []byte
				if scenario != "" {
					var err error
					if recorded, err = os.ReadFile(filepath.Join(root, "tests/oracle-plan", setup, scenario+"-state.json")); err != nil {
						t.Skip("no such scenario recorded")
					}
				}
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
				want, ok := wants[name]
				if !ok {
					t.Fatalf("no recorded output for %q", name)
				}
				got := runCLI(t, binary, []string{"plan", "--permissions", "--config", configPath}, configPath, root, nil).golden(configPath, root, withoutNotices)
				got.Config, got.LocalEnv = "", ""
				compare(t, want, got)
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

// check-dns says the recorded text where no lookup is needed: with a fake driver set, and for a config that uses no DNS.
func TestCheckDNSMatchesTheRecordedOutput(t *testing.T) {
	root, _ := filepath.Abs("../../..")
	binary := build(t)
	wants := loadGoldens(t, "check-dns")
	for name, env := range map[string][]string{"default": nil, "fake": {"CLOUDGEAR_DNS_DRIVER=fake"}} {
		t.Run(name, func(t *testing.T) {
			configPath := filepath.Join(t.TempDir(), "cloudgear.prototxt")
			withConfig(t, root, configPath)
			got := runCLI(t, binary, []string{"check-dns", "--config", configPath}, configPath, root, env).golden(configPath, root, func(string) string { return "" })
			got.Config, got.LocalEnv = "", ""
			want := wants[name]
			if want.Failed != got.Failed || want.Stdout != got.Stdout {
				t.Errorf("stdout %q (failed %v), want %q (failed %v)", got.Stdout, got.Failed, want.Stdout, want.Failed)
			}
		})
	}
}

var stateCases = []struct {
	args   []string
	config bool
}{
	{[]string{"state"}, true}, {[]string{"state", "nope"}, true}, {[]string{"state", "show"}, true}, {[]string{"state", "pull"}, true},
	{[]string{"state", "unlock", "--force"}, true}, {[]string{"state", "push"}, false}, {[]string{"state", "push"}, true},
	{[]string{"state", "show", "--state", "nonsense"}, true},
}

func stateCaseName(args []string, config bool) string {
	name := strings.Join(args, " ")
	if !config {
		name += " (no config)"
	}
	return name
}

// state answers the recorded text where no remote is reachable.
func TestStateErrorsMatchTheRecordedOutput(t *testing.T) {
	root, _ := filepath.Abs("../../..")
	binary := build(t)
	wants := loadGoldens(t, "state")
	for _, c := range stateCases {
		name := stateCaseName(c.args, c.config)
		t.Run(name, func(t *testing.T) {
			configPath := filepath.Join(t.TempDir(), "cloudgear.prototxt")
			if c.config {
				withConfig(t, root, configPath)
			}
			args := append(append([]string{}, c.args...), "--config", configPath)
			got := runCLI(t, binary, args, configPath, root, nil).golden(configPath, root, withoutNotices)
			got.Config, got.LocalEnv = "", ""
			compare(t, wants[name], got)
		})
	}
}

func TestVersionFlagPrintsInjectedVersion(t *testing.T) {
	binary := filepath.Join(t.TempDir(), "cloudgear")
	build := exec.Command("go", "build", "-ldflags", "-X main.version=1.2.3", "-o", binary, ".")
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("go build: %v\n%s", err, out)
	}
	out, err := exec.Command(binary, "--version").Output()
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.TrimSpace(string(out)); got != "cloudgear 1.2.3" {
		t.Fatalf("got %q", got)
	}
}

func TestResolvedVersionKeepsInjectedValue(t *testing.T) {
	if got := resolvedVersion("1.2.3"); got != "1.2.3" {
		t.Fatalf("got %q", got)
	}
}

func TestResolvedVersionDefaultsToDev(t *testing.T) {
	if got := resolvedVersion("dev"); got != "dev" {
		t.Fatalf("got %q", got)
	}
}

func TestGenerateWritesTheResourceGraphBesideTheConfig(t *testing.T) {
	root, _ := filepath.Abs("../../..")
	binary := build(t)
	configPath := filepath.Join(t.TempDir(), "app.prototxt")
	res := runCLI(t, binary, []string{"generate", "examples/router-app/main.ts", "--config", configPath, "--no-local-env"}, configPath, root, nil)
	if res.err != nil {
		t.Fatalf("%v\n%s", res.err, res.stderr)
	}
	svg, err := os.ReadFile(filepath.Join(filepath.Dir(configPath), "app.graph.svg"))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{`<svg xmlns="http://www.w3.org/2000/svg"`, `<title>getFoo</title>`, `>getJson ×1</text>`} {
		if !strings.Contains(string(svg), want) {
			t.Errorf("graph is missing %q", want)
		}
	}
}

func TestCostPricesAGeneratedApp(t *testing.T) {
	root, _ := filepath.Abs("../../..")
	binary := build(t)
	configPath := filepath.Join(t.TempDir(), "app.prototxt")
	generate := exec.Command(binary, "generate", "examples/router-app/main.ts", "--config", configPath, "--no-local-env")
	generate.Dir = root
	if out, err := generate.CombinedOutput(); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	out, err := exec.Command(binary, "cost", "--config", configPath, "--duration-ms", "200").CombinedOutput()
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	var report cost.Report
	if err := json.Unmarshal(out, &report); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	if report.Assumptions.DurationMs != 200 || len(report.PerMillion) == 0 || report.PerMillion[0].USD <= 0 {
		t.Errorf("report %s", out)
	}

	for _, bad := range [][]string{{"--duration-ms", "0"}, {"--duration-ms", "fast"}, {"--prices", "/does/not/exist"}} {
		if out, err := exec.Command(binary, append([]string{"cost", "--config", configPath}, bad...)...).CombinedOutput(); err == nil {
			t.Errorf("%v passed: %s", bad, out)
		}
	}
	if err := os.Remove(filepath.Join(filepath.Dir(configPath), "app.graph.json")); err != nil {
		t.Fatal(err)
	}
	out, err = exec.Command(binary, "cost", "--config", configPath).CombinedOutput()
	if err == nil || !strings.Contains(string(out), "run `cloudgear generate <entry.ts>` first") {
		t.Errorf("without a graph: %v %s", err, out)
	}
}
