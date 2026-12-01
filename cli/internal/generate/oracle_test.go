package generate

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"testing"

	"github.com/elaous/cloudgear/cli/internal/analyze"
	"github.com/elaous/cloudgear/cli/internal/analyze/tsfront"
	"github.com/elaous/cloudgear/cli/internal/prototxt"
)

const (
	oracleDir   = "../../../tests/oracle"
	passingList = "testdata/passing.txt"
)

// The environment the corpus recorder gives the setups that read variables.
var environments = map[string]map[string]string{
	"tests/fixtures/router/env-domain.ts":  {"ENV_DOMAIN": "staging.example.com", "ENV_ZONE": "example.com"},
	"tests/fixtures/router/env-forms.ts":   {"D1": "one.example.com", "D2": "two.example.com", "D3": "three.example.com", "D6": "six.example.com", "D7": "zone.example.com", "D9": "nine.example.com", "BUCKET": "assets", "PREFIX": "img"},
	"tests/fixtures/router/network/env.ts": {"VPC_ID": "vpc-0abc5678"},
	"tests/fixtures/router/site/ok.ts":     {"ENV_DOMAIN": "example.com"},
}

type outcome int

const (
	matches outcome = iota
	unsupported
	differs
)

func readIf(path string) (string, bool) {
	b, err := os.ReadFile(path)
	if err != nil {
		return "", false
	}
	return string(b), true
}

// run generates one setup the way the corpus recorder did and compares it with what the TypeScript wrote.
func run(t *testing.T, root string, p *tsfront.Project, rel string) (outcome, string) {
	golden := filepath.Join(root, "tests/oracle", rel)
	wantConfig, hasConfig := readIf(golden + ".prototxt")
	wantError, hasError := readIf(golden + ".error")
	wantWarnings, _ := readIf(golden + ".warnings")

	configDir := filepath.Join(root, ".oracle-tmp/g")
	project := "oracle"
	res, err := Generate(p, root, Options{
		Entry:      filepath.Join(root, rel),
		ConfigPath: filepath.Join(configDir, "cloudgear.prototxt"),
		BuildDir:   filepath.Join(configDir, "build"),
		Project:    &project,
		Env:        environments[rel],
		// The goldens mask the bundle hash; the Go port does not bundle.
		Bundle: func(name, outDir string, spec BundleSpec) (string, string, error) {
			return filepath.Join(outDir, name, "index.mjs"), "<hash>", nil
		},
	})
	var u *analyze.Unsupported
	if errors.As(err, &u) {
		return unsupported, u.What
	}
	switch {
	case hasError:
		if err == nil {
			return differs, "expected the error: " + strings.TrimSpace(wantError)
		}
		got := strings.ReplaceAll(err.Error(), root, "<repo>") + "\n"
		if got != wantError {
			return differs, "error:\n  got  " + strings.TrimSpace(got) + "\n  want " + strings.TrimSpace(wantError)
		}
		return matches, ""
	case hasConfig:
		if err != nil {
			return differs, "unexpected error: " + err.Error()
		}
		text := siteHash.ReplaceAllString(prototxt.Encode(res.Config, Header), `${1}<hash>"`)
		if text != wantConfig {
			return differs, "config differs:\n" + firstDifference(text, wantConfig)
		}
		got := ""
		if len(res.Warnings) > 0 {
			got = strings.Join(res.Warnings, "\n") + "\n"
		}
		if got != wantWarnings {
			return differs, "warnings:\n  got  " + strings.TrimSpace(got) + "\n  want " + strings.TrimSpace(wantWarnings)
		}
		return matches, ""
	}
	t.Fatalf("%s has no golden", rel)
	return differs, ""
}

func firstDifference(got, want string) string {
	g, w := strings.Split(got, "\n"), strings.Split(want, "\n")
	for i := 0; i < len(g) || i < len(w); i++ {
		var a, b string
		if i < len(g) {
			a = g[i]
		}
		if i < len(w) {
			b = w[i]
		}
		if a != b {
			return "  line " + itoa(i+1) + "\n  got  " + a + "\n  want " + b
		}
	}
	return ""
}

func itoa(n int) string { return strconv.Itoa(n) }

// setups lists the corpus files the recorder ran.
func setups(t *testing.T) []string {
	var out []string
	err := filepath.WalkDir(oracleDir, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		for _, suffix := range []string{".prototxt", ".error"} {
			if strings.HasSuffix(path, suffix) {
				rel, _ := filepath.Rel(oracleDir, strings.TrimSuffix(path, suffix))
				out = append(out, filepath.ToSlash(rel))
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	sort.Strings(out)
	return out
}

// Every setup the Go port produces the exact output of is listed in testdata/passing.txt, and none may leave it.
func TestGenerateMatchesTheTypeScriptOutput(t *testing.T) {
	root, err := filepath.Abs("../../..")
	if err != nil {
		t.Fatal(err)
	}
	p := tsfront.NewProject()
	p.Root = root
	all := setups(t)
	var matched, notYet []string
	failures := map[string]string{}
	counts := map[outcome]int{}
	for _, rel := range all {
		oc, detail := run(t, root, p, rel)
		counts[oc]++
		switch oc {
		case matches:
			matched = append(matched, rel)
		case unsupported:
			notYet = append(notYet, rel+": "+detail)
		default:
			failures[rel] = detail
		}
	}
	configs, errorGoldens, trivial := 0, 0, 0
	for _, rel := range matched {
		if _, ok := readIf(filepath.Join(root, "tests/oracle", rel+".prototxt")); ok {
			configs++
			continue
		}
		errorGoldens++
		if text, _ := readIf(filepath.Join(root, "tests/oracle", rel+".error")); strings.HasPrefix(text, "No new FunctionRouter(...) found in ") {
			trivial++
		}
	}
	t.Logf("%d setups: %d match (%d configs, %d error cases of which %d are only \"no router found\"), %d use constructs not ported yet, %d differ",
		len(all), counts[matches], configs, errorGoldens, trivial, counts[unsupported], counts[differs])
	if os.Getenv("SHOW_DECLINED") != "" {
		for _, line := range notYet {
			t.Log(line)
		}
	}
	// Producing a different result is a bug; declining with *Unsupported is how the port says it is not done.
	for rel, detail := range failures {
		t.Errorf("DIFFERS %s: %s", rel, detail)
	}

	if os.Getenv("UPDATE_PASSING") != "" {
		if err := os.WriteFile(passingList, []byte(strings.Join(matched, "\n")+"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	raw, _ := os.ReadFile(passingList)
	listed := map[string]bool{}
	for _, line := range strings.Split(strings.TrimSpace(string(raw)), "\n") {
		if line != "" {
			listed[line] = true
		}
	}
	got := map[string]bool{}
	for _, m := range matched {
		got[m] = true
	}
	for rel := range listed {
		if !got[rel] {
			detail := failures[rel]
			if detail == "" {
				detail = "not supported any more"
			}
			t.Errorf("%s matched before and no longer does: %s", rel, detail)
		}
	}
	var fresh []string
	for _, m := range matched {
		if !listed[m] {
			fresh = append(fresh, m)
		}
	}
	if len(fresh) > 0 {
		t.Errorf("%d setups newly match; run UPDATE_PASSING=1 go test ./internal/generate to list them:\n%s", len(fresh), strings.Join(fresh, "\n"))
	}
}

// The environments the test gives setups must be the ones the recorder gave them.
func TestEnvironmentsMatchTheRecorder(t *testing.T) {
	script, err := os.ReadFile("../../../scripts/oracle-corpus.ts")
	if err != nil {
		t.Fatal(err)
	}
	for rel, env := range environments {
		if !strings.Contains(string(script), `"`+rel+`"`) {
			t.Errorf("%s is not in scripts/oracle-corpus.ts", rel)
		}
		for key, value := range env {
			if !strings.Contains(string(script), key+`: "`+value+`"`) {
				t.Errorf("%s: %s=%s is not in scripts/oracle-corpus.ts", rel, key, value)
			}
		}
	}
}

// siteHash masks a site's files hash the way the recorder does.
var siteHash = regexp.MustCompile(`(key: "site_files_hash"\n\s+value: ")[0-9a-f]{64}"`)
