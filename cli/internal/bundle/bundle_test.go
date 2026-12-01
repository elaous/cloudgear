package bundle

import (
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/elaous/cloudgear/cli/internal/jsonx"
)

func repoRoot(t *testing.T) string {
	t.Helper()
	root, err := filepath.Abs("../../..")
	if err != nil {
		t.Fatal(err)
	}
	return root
}

func request(t *testing.T) Request {
	root := repoRoot(t)
	return Request{
		Name:         "ping",
		SourceFile:   filepath.Join(root, "tests/fixtures/router/site/ok.ts"),
		ExportName:   "ping",
		Routes:       []Route{{Method: "GET", Path: "/ping", Name: "ping"}},
		Provider:     "aws",
		TrustContext: true,
		JWT:          jsonx.Object{{Key: "issuer", Value: jsonx.String("https://login.example.com")}, {Key: "header", Value: jsonx.String("authorization")}, {Key: "clockToleranceSeconds", Value: jsonx.Number("5")}},
		Include:      []Include{{Rel: "data/b.txt", Abs: filepath.Join(root, "package.json")}, {Rel: "a.txt", Abs: filepath.Join(root, "package.json")}},
		OutDir:       t.TempDir(),
	}
}

func needBun(t *testing.T) {
	if _, err := exec.LookPath("bun"); err != nil {
		t.Skip("bun is not installed")
	}
}

var importPath = regexp.MustCompile(`from "[^"]*"`)

func TestBunRunnerBundlesAndHashesLikeTheTypeScript(t *testing.T) {
	needBun(t)
	req := request(t)
	res, err := Run(req, Options{Root: repoRoot(t)})
	if err != nil {
		t.Fatal(err)
	}
	filesDir := filepath.Join(req.OutDir, req.Name, IncludedDir)
	sum, err := HashBundle(res.File, filesDir, []string{"data/b.txt", "a.txt"})
	if err != nil {
		t.Fatal(err)
	}
	if sum != res.SHA256 {
		t.Fatalf("the Go hash %s differs from the runner's %s", sum, res.SHA256)
	}
	typescriptEntry, err := os.ReadFile(filepath.Join(req.OutDir, req.Name, "entry.ts"))
	if err != nil {
		t.Fatal(err)
	}
	goEntry, err := entrySource(req)
	if err != nil {
		t.Fatal(err)
	}
	normalize := func(s string) string { return importPath.ReplaceAllString(s, `from "X"`) }
	if normalize(string(typescriptEntry)) != normalize(goEntry) {
		t.Fatalf("entry differs:\nTypeScript:\n%s\nGo:\n%s", typescriptEntry, goEntry)
	}
}

func TestCommandBundlerReceivesTheEntryAndPackagesTheResult(t *testing.T) {
	req := request(t)
	res, err := Run(req, Options{Bundler: `cp "$CLOUDGEAR_ENTRY" "$CLOUDGEAR_OUTFILE"`, Root: repoRoot(t)})
	if err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(res.File)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), `import { createHandler } from "@cloudgear/functions/drivers/aws";`) {
		t.Fatalf("unexpected entry:\n%s", data)
	}
	if _, err := os.Stat(filepath.Join(filepath.Dir(req.SourceFile), ".cloudgear-ping.entry.ts")); err == nil {
		t.Fatal("the entry file was left beside the source")
	}
	filesDir := filepath.Join(req.OutDir, req.Name, IncludedDir)
	if sum, _ := HashBundle(res.File, filesDir, []string{"a.txt", "data/b.txt"}); sum != res.SHA256 {
		t.Fatalf("hash mismatch %s %s", sum, res.SHA256)
	}
}

func TestCommandBundlerFailureNamesTheCommandAndOutput(t *testing.T) {
	_, err := Run(request(t), Options{Bundler: "echo broken >&2; exit 4", Root: repoRoot(t)})
	if err == nil || !strings.Contains(err.Error(), "broken") || !strings.Contains(err.Error(), "exit 4") {
		t.Fatalf("got %v", err)
	}
}

func TestCommandBundlerMustWriteTheOutputFile(t *testing.T) {
	_, err := Run(request(t), Options{Bundler: "true", Root: repoRoot(t)})
	if err == nil || !strings.Contains(err.Error(), "did not write CLOUDGEAR_OUTFILE") {
		t.Fatalf("got %v", err)
	}
}

func TestNoBunAndNoBundlerIsAClearError(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	_, err := Run(request(t), Options{Root: repoRoot(t)})
	if err != ErrNoBundler {
		t.Fatalf("got %v", err)
	}
}

func TestIncludedFilesStayInsideTheFilesDirectory(t *testing.T) {
	req := request(t)
	req.Include = []Include{{Rel: "../escape.txt", Abs: filepath.Join(repoRoot(t), "package.json")}}
	_, err := Run(req, Options{Bundler: `cp "$CLOUDGEAR_ENTRY" "$CLOUDGEAR_OUTFILE"`, Root: repoRoot(t)})
	if err == nil || !strings.Contains(err.Error(), "outside the function's files") {
		t.Fatalf("got %v", err)
	}
}

func TestRelativeOutDirIsResolvedBeforeRunningElsewhere(t *testing.T) {
	req := request(t)
	cwd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	rel, err := filepath.Rel(cwd, req.OutDir)
	if err != nil {
		t.Fatal(err)
	}
	req.OutDir = rel
	res, err := Run(req, Options{Bundler: `cp "$CLOUDGEAR_ENTRY" "$CLOUDGEAR_OUTFILE"`, Root: repoRoot(t)})
	if err != nil {
		t.Fatal(err)
	}
	if !filepath.IsAbs(res.File) {
		t.Fatalf("result path %q is not absolute", res.File)
	}
}
