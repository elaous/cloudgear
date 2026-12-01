// Package bundle builds a function's deployable bundle: through a Bun subprocess that runs the same code as the
// TypeScript CLI, or through a bundler command the project names.
package bundle

import (
	"bytes"
	"crypto/sha256"
	"embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"unicode/utf16"

	"github.com/elaous/cloudgear/cli/internal/jsonx"
)

//go:embed bundle.ts run.ts
var runnerFiles embed.FS

// IncludedDir is the directory next to a bundle that holds the files the function includes.
const IncludedDir = "files"

type Route struct{ Method, Path, Name string }

type Include struct{ Rel, Abs string }

// Secrets are the bindings filled into the environment when the function starts.
type Secrets struct {
	Bindings jsonx.Array
	Services []string
}

// Request is BundleRequest in bundle.ts.
type Request struct {
	Name         string
	SourceFile   string // absolute
	ExportName   string
	Member       string
	Routes       []Route
	Provider     string
	TrustContext bool
	// JWT is the settings object of jwtAuth, keys in the order the TypeScript keeps them; nil when the router has none.
	JWT          jsonx.Object
	Anonymous    bool
	Include      []Include
	PassRequest  bool
	ResponseKind string
	Secrets      *Secrets
	OutDir       string
}

type Result struct{ File, SHA256 string }

// Options say how to bundle.
type Options struct {
	// Bundler is a shell command that bundles an entry file; empty means Bun.
	Bundler string
	// Root is the project root, where the bundler command runs.
	Root   string
	Stderr io.Writer
}

// ErrNoBundler says neither Bun nor a bundler command is available.
var ErrNoBundler = errors.New("bundling needs Bun (https://bun.sh) on the PATH, or a bundler command: pass --bundler <command>")

func (r Request) json() []byte {
	routes := jsonx.Array{}
	for _, route := range r.Routes {
		routes = append(routes, jsonx.Object{{Key: "method", Value: jsonx.String(route.Method)}, {Key: "path", Value: jsonx.String(route.Path)}, {Key: "name", Value: jsonx.String(route.Name)}})
	}
	includes := jsonx.Array{}
	for _, f := range r.Include {
		includes = append(includes, jsonx.Object{{Key: "rel", Value: jsonx.String(f.Rel)}, {Key: "abs", Value: jsonx.String(f.Abs)}})
	}
	req := jsonx.Object{
		{Key: "name", Value: jsonx.String(r.Name)},
		{Key: "sourceFile", Value: jsonx.String(r.SourceFile)},
		{Key: "exportName", Value: jsonx.String(r.ExportName)},
	}
	if r.Member != "" {
		req = append(req, jsonx.Member{Key: "member", Value: jsonx.String(r.Member)})
	}
	req = append(req,
		jsonx.Member{Key: "routes", Value: routes},
		jsonx.Member{Key: "provider", Value: jsonx.String(r.Provider)},
		jsonx.Member{Key: "trustContext", Value: jsonx.Bool(r.TrustContext)},
	)
	if r.JWT != nil {
		req = append(req, jsonx.Member{Key: "jwt", Value: jsonx.Object{{Key: "settings", Value: r.JWT}, {Key: "anonymous", Value: jsonx.Bool(r.Anonymous)}}})
	}
	req = append(req, jsonx.Member{Key: "include", Value: includes})
	if r.PassRequest {
		req = append(req, jsonx.Member{Key: "passRequest", Value: jsonx.Bool(true)})
	}
	if r.ResponseKind != "" {
		req = append(req, jsonx.Member{Key: "responseKind", Value: jsonx.String(r.ResponseKind)})
	}
	if r.Secrets != nil {
		services := jsonx.Array{}
		for _, s := range r.Secrets.Services {
			services = append(services, jsonx.String(s))
		}
		req = append(req, jsonx.Member{Key: "secrets", Value: jsonx.Object{{Key: "bindings", Value: r.Secrets.Bindings}, {Key: "services", Value: services}}})
	}
	req = append(req, jsonx.Member{Key: "outDir", Value: jsonx.String(r.OutDir)})
	return []byte(jsonx.MarshalCompact(req))
}

// Run bundles one function.
func Run(req Request, opts Options) (Result, error) {
	if out, err := filepath.Abs(req.OutDir); err == nil {
		req.OutDir = out
	}
	if opts.Bundler != "" {
		return runCommand(req, opts)
	}
	return runBun(req, opts)
}

func runBun(req Request, opts Options) (Result, error) {
	bun, err := exec.LookPath("bun")
	if err != nil {
		return Result{}, ErrNoBundler
	}
	dir, err := os.MkdirTemp("", "cloudgear-bundle-")
	if err != nil {
		return Result{}, err
	}
	defer os.RemoveAll(dir)
	for _, name := range []string{"bundle.ts", "run.ts"} {
		data, err := runnerFiles.ReadFile(name)
		if err != nil {
			return Result{}, err
		}
		if err := os.WriteFile(filepath.Join(dir, name), data, 0o600); err != nil {
			return Result{}, err
		}
	}
	cmd := exec.Command(bun, "run", filepath.Join(dir, "run.ts"))
	cmd.Dir = dir
	cmd.Stdin = bytes.NewReader(req.json())
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	if err := cmd.Run(); err != nil {
		if message := strings.TrimSpace(stderr.String()); message != "" {
			return Result{}, errors.New(message)
		}
		return Result{}, fmt.Errorf("bundling %q failed: %w", req.Name, err)
	}
	var out struct{ File, Sha256 string }
	if err := json.Unmarshal(stdout.Bytes(), &out); err != nil {
		return Result{}, fmt.Errorf("bundling %q: unreadable result %q", req.Name, strings.TrimSpace(stdout.String()))
	}
	return Result{File: out.File, SHA256: out.Sha256}, nil
}

var driverFactories = map[string]string{"ssm": "createSsmDriver", "secretsmanager": "createSecretsManagerDriver"}

var adapters = map[string]string{"aws": "@cloudgear/functions/drivers/aws", "gcp": "@cloudgear/functions/drivers/gcp"}

func quote(s string) string { return jsonx.MarshalCompact(jsonx.String(s)) }

// entrySource is the entry file bundle.ts writes, with bare package specifiers that resolve from the source file.
func entrySource(req Request) (string, error) {
	adapter, ok := adapters[req.Provider]
	if !ok {
		return "", fmt.Errorf("No function adapter for provider %q", req.Provider)
	}
	routes := jsonx.Array{}
	for _, route := range req.Routes {
		routes = append(routes, jsonx.Object{{Key: "method", Value: jsonx.String(route.Method)}, {Key: "path", Value: jsonx.String(route.Path)}, {Key: "name", Value: jsonx.String(route.Name)}})
	}
	options := fmt.Sprintf("{ trustContext: %t", req.TrustContext)
	if req.JWT != nil {
		options += fmt.Sprintf(", authenticate: jwtAuth(%s), anonymous: %t", jsonx.MarshalCompact(req.JWT), req.Anonymous)
	}
	if req.PassRequest {
		options += ", request: true"
	}
	if req.ResponseKind != "" {
		options += ", response: " + quote(req.ResponseKind)
	}
	if req.Secrets != nil {
		options += ", prepare"
	}
	options += " }"
	lines := []string{fmt.Sprintf("import { createHandler } from %s;", quote(adapter))}
	if req.JWT != nil {
		lines = append(lines, fmt.Sprintf("import { jwtAuth } from %s;", quote("@cloudgear/functions/auth")))
	}
	if req.Secrets != nil {
		lines = append(lines, fmt.Sprintf("import { secretsLoader } from %s;", quote("@cloudgear/secrets")))
		var drivers []string
		for _, service := range req.Secrets.Services {
			factory, ok := driverFactories[service]
			if !ok {
				return "", fmt.Errorf("No secrets driver for service %q", service)
			}
			lines = append(lines, fmt.Sprintf("import { %s } from %s;", factory, quote("@cloudgear/secrets/drivers/"+service)))
			drivers = append(drivers, fmt.Sprintf("%s: %s", service, factory))
		}
		lines = append(lines, fmt.Sprintf("const prepare = secretsLoader(%s, { %s });", jsonx.MarshalCompact(req.Secrets.Bindings), strings.Join(drivers, ", ")))
	}
	if req.Member != "" {
		lines = append(lines, fmt.Sprintf("import { %s as root } from %s;", req.ExportName, quote(req.SourceFile)), fmt.Sprintf("const fn = root[%s].bind(root);", quote(req.Member)))
	} else {
		lines = append(lines, fmt.Sprintf("import { %s as fn } from %s;", req.ExportName, quote(req.SourceFile)))
	}
	lines = append(lines, fmt.Sprintf("export const handler = createHandler(fn, %s, %s);", jsonx.MarshalCompact(routes), options), "")
	return strings.Join(lines, "\n"), nil
}

var entryNameChars = strings.NewReplacer("/", "_", "\\", "_", " ", "_")

// runCommand writes the entry file beside the function's source, so the bare package names in it resolve as the source's
// own imports do, runs the project's bundler on it and packages the result.
func runCommand(req Request, opts Options) (Result, error) {
	source, err := entrySource(req)
	if err != nil {
		return Result{}, err
	}
	dir := filepath.Join(req.OutDir, req.Name)
	if err := os.RemoveAll(dir); err != nil {
		return Result{}, err
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return Result{}, err
	}
	entry := filepath.Join(filepath.Dir(req.SourceFile), ".cloudgear-"+entryNameChars.Replace(req.Name)+".entry.ts")
	if err := os.WriteFile(entry, []byte(source), 0o644); err != nil {
		return Result{}, err
	}
	defer os.Remove(entry)
	file := filepath.Join(dir, "index.mjs")
	var cmd *exec.Cmd
	if runtime.GOOS == "windows" {
		cmd = exec.Command("cmd", "/C", opts.Bundler)
	} else {
		cmd = exec.Command("sh", "-c", opts.Bundler)
	}
	cmd.Dir = opts.Root
	cmd.Env = append(os.Environ(), "CLOUDGEAR_ENTRY="+entry, "CLOUDGEAR_OUTFILE="+file, "CLOUDGEAR_NAME="+req.Name, "CLOUDGEAR_PROVIDER="+req.Provider)
	var output bytes.Buffer
	cmd.Stdout, cmd.Stderr = &output, &output
	if err := cmd.Run(); err != nil {
		return Result{}, fmt.Errorf("Bundling %q failed (%s):\n%s", req.Name, opts.Bundler, strings.TrimSpace(output.String()))
	}
	if opts.Stderr != nil && output.Len() > 0 {
		_, _ = opts.Stderr.Write(output.Bytes())
	}
	if info, err := os.Stat(file); err != nil || info.Size() == 0 {
		return Result{}, fmt.Errorf("Bundling %q failed: %s did not write CLOUDGEAR_OUTFILE (%s)", req.Name, opts.Bundler, file)
	}
	filesDir := filepath.Join(dir, IncludedDir)
	rels := make([]string, 0, len(req.Include))
	for _, f := range req.Include {
		target, err := includedPath(filesDir, f.Rel)
		if err != nil {
			return Result{}, err
		}
		data, err := os.ReadFile(f.Abs)
		if err != nil {
			return Result{}, err
		}
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return Result{}, err
		}
		if err := os.WriteFile(target, data, 0o644); err != nil {
			return Result{}, err
		}
		rels = append(rels, f.Rel)
	}
	sum, err := HashBundle(file, filesDir, rels)
	if err != nil {
		return Result{}, err
	}
	return Result{File: file, SHA256: sum}, nil
}

func includedPath(filesDir, rel string) (string, error) {
	resolved := filepath.Join(filesDir, rel)
	within, err := filepath.Rel(filesDir, resolved)
	if err != nil || within == "." || within == ".." || strings.HasPrefix(within, ".."+string(filepath.Separator)) || filepath.IsAbs(within) {
		return "", fmt.Errorf("Included file %q is outside the function's files", rel)
	}
	return resolved, nil
}

func utf16Less(a, b string) bool {
	x, y := utf16.Encode([]rune(a)), utf16.Encode([]rune(b))
	for i := 0; i < len(x) && i < len(y); i++ {
		if x[i] != y[i] {
			return x[i] < y[i]
		}
	}
	return len(x) < len(y)
}

// HashBundle is hashBundle in bundle.ts: the SHA-256 of the bundle and the included files, in path order.
func HashBundle(file, filesDir string, rels []string) (string, error) {
	index, err := os.ReadFile(file)
	if err != nil {
		return "", err
	}
	h := sha256.New()
	h.Write(index)
	sorted := append([]string{}, rels...)
	sort.SliceStable(sorted, func(i, j int) bool { return utf16Less(sorted[i], sorted[j]) })
	for _, rel := range sorted {
		path, err := includedPath(filesDir, rel)
		if err != nil {
			return "", err
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return "", err
		}
		h.Write([]byte("\x00" + rel + "\x00"))
		h.Write(data)
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}
