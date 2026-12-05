package generate

import (
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/elaous/cloudgear/cli/internal/analyze/tsfront"
	"github.com/elaous/cloudgear/cli/internal/config"
	"github.com/elaous/cloudgear/cli/internal/plan"
	"github.com/elaous/cloudgear/cli/internal/prototxt"
	"github.com/elaous/cloudgear/cli/internal/state"
)

func generateForeign(t *testing.T, entry string) (string, string, error) {
	t.Helper()
	root, err := filepath.Abs("../../..")
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	p := tsfront.NewProject()
	p.Root = root
	project := "foreign"
	res, err := Generate(p, root, Options{
		Entry: entry, ConfigPath: filepath.Join(dir, "cloudgear.prototxt"), BuildDir: filepath.Join(dir, "build"), Project: &project,
		Bundle: func(name, outDir string, spec BundleSpec) (string, string, error) {
			return filepath.Join(outDir, name, "index.mjs"), "<hash>", nil
		},
	})
	if err != nil {
		return "", dir, err
	}
	return prototxt.Encode(res.Config, Header), dir, nil
}

func TestForeignGoZipIsAnArchiveFunction(t *testing.T) {
	root, _ := filepath.Abs("../../..")
	text, dir, err := generateForeign(t, filepath.Join(root, "cli/internal/generate/testdata/foreign/app.ts"))
	if err != nil {
		t.Fatal(err)
	}
	cfg, err := config.Decode(text)
	if err != nil {
		t.Fatalf("the TypeScript rules reject the config: %v\n%s", err, text)
	}
	var hook *config.Function
	for i := range cfg.Function {
		if cfg.Function[i].Name == "hook" {
			hook = &cfg.Function[i]
		}
	}
	if hook == nil {
		t.Fatalf("no hook function:\n%s", text)
	}
	data, _ := os.ReadFile("testdata/foreign/hook.zip")
	sum := sha256.Sum256(data)
	if !hook.Bundle.Archive || hook.Handler != "bootstrap" || hook.Architecture != "arm64" || hook.Runtime != "provided.al2023" || hook.Bundle.SHA256 != hex.EncodeToString(sum[:]) {
		t.Fatalf("hook: %+v", hook)
	}
	if len(hook.Route) != 2 {
		t.Fatalf("the two routes share one function: %+v", hook.Route)
	}
	if copied, _ := os.ReadFile(filepath.Join(dir, "build", "hook", "function.zip")); string(copied) != string(data) {
		t.Fatal("the zip was not copied into the build directory")
	}
	actions, err := plan.Plan(cfg, state.New("foreign", "aws"))
	if err != nil {
		t.Fatal(err)
	}
	if formatted := plan.Format(actions); !strings.Contains(formatted, "hook") {
		t.Fatalf("the plan has no hook function:\n%s", formatted)
	}
}

func TestForeignHandlerIsChecked(t *testing.T) {
	root, _ := filepath.Abs("../../..")
	header := "import { FunctionRouter } from \"@cloudgear/functions\";\nconst router = new FunctionRouter(\"aws\");\n"
	cases := map[string]struct{ body, want string }{
		"missing zip":      {`router.url("GET", "/x", { zip: "./nope.zip" });`, "not found"},
		"no zip":           {`router.url("GET", "/x", { handler: "bootstrap" });`, "needs a zip"},
		"unknown option":   {`router.url("GET", "/x", { zip: "./hook.zip", colour: "red" });`, "unknown foreign handler option"},
		"bad architecture": {`router.url("GET", "/x", { zip: "./hook.zip", architecture: "mips" });`, "architecture must be"},
		"not a zip":        {"router.url(\"GET\", \"/x\", { zip: \"./a.txt\" });", "not a zip"},
		"include":          {`router.url("GET", "/x", { zip: "./hook.zip" }, { include: ["./a.txt"] });`, "cannot have include"},
		"clash":            {"router.url(\"GET\", \"/x\", { zip: \"./hook.zip\" });\nrouter.url(\"GET\", \"/y\", { zip: \"./hook.zip\", handler: \"other\" });", "already declared with other settings"},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			dir, err := os.MkdirTemp(filepath.Join(root, "cli/internal/generate/testdata"), "tmp-foreign-")
			if err != nil {
				t.Fatal(err)
			}
			defer os.RemoveAll(dir)
			data, _ := os.ReadFile("testdata/foreign/hook.zip")
			os.WriteFile(filepath.Join(dir, "hook.zip"), data, 0o644)
			os.WriteFile(filepath.Join(dir, "a.txt"), []byte("a"), 0o644)
			entry := filepath.Join(dir, "app.ts")
			os.WriteFile(entry, []byte(header+c.body+"\n"), 0o644)
			if _, _, err := generateForeign(t, entry); err == nil || !strings.Contains(err.Error(), c.want) {
				t.Fatalf("got %v, want %q", err, c.want)
			}
		})
	}
}

func TestForeignHandlerRulesForTokensAndSecrets(t *testing.T) {
	root, _ := filepath.Abs("../../..")
	header := "import { FunctionRouter, jwtAuth } from \"@cloudgear/functions\";\nimport { SecretStore } from \"@cloudgear/secrets\";\nimport { DNS } from \"@cloudgear/dns\";\nimport { Cert } from \"@cloudgear/cdn\";\nconst dns = new DNS(\"aws\", \"api.example.com\");\nconst cert = new Cert(\"aws\", dns);\n"
	cases := map[string]struct{ body, want string }{
		"protected route": {`const router = new FunctionRouter("aws", { cert, authenticate: jwtAuth({ issuer: "https://i.example.com", jwksUri: "https://i.example.com/jwks" }) });
router.url("POST", "/hook", { zip: "./hook.zip" });`, "cannot verify them"},
		"secret as env": {`const store = new SecretStore("aws");
const app = store.path("/app");
const router = new FunctionRouter("aws");
router.url("POST", "/hook", { zip: "./hook.zip" }, { env: app(["DB_PASS"]) });`, "no wrapper that sets secrets"},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			dir, err := os.MkdirTemp(filepath.Join(root, "cli/internal/generate/testdata"), "tmp-foreign-")
			if err != nil {
				t.Fatal(err)
			}
			defer os.RemoveAll(dir)
			data, _ := os.ReadFile("testdata/foreign/hook.zip")
			os.WriteFile(filepath.Join(dir, "hook.zip"), data, 0o644)
			entry := filepath.Join(dir, "app.ts")
			os.WriteFile(entry, []byte(header+c.body+"\n"), 0o644)
			if _, _, err := generateForeign(t, entry); err == nil || !strings.Contains(err.Error(), c.want) {
				t.Fatalf("got %v, want %q", err, c.want)
			}
		})
	}
}
