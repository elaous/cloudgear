package tsfront

import (
	"os"
	"path/filepath"
	"testing"
)

func write(t *testing.T, root, name, text string) string {
	t.Helper()
	path := filepath.Join(root, name)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

func resolves(t *testing.T, p *Project, from, spec, want string) {
	t.Helper()
	if got := p.Resolve(from, spec); got != want {
		t.Errorf("Resolve(%q) = %q, want %q", spec, got, want)
	}
}

// These shapes are not in the recorded corpus; the expectations are what the TypeScript compiler does.
func TestPackageExportsShapes(t *testing.T) {
	root := t.TempDir()
	app := write(t, root, "app/main.ts", "")
	pkg := func(name, json string) {
		write(t, root, "app/node_modules/"+name+"/package.json", json)
	}
	src := func(name, file string) string { return write(t, root, "app/node_modules/"+name+"/"+file, "export {}") }

	pkg("conditions", `{"exports": {"types": "./src/index.ts", "default": "./dist/index.js"}}`)
	conditions := src("conditions", "src/index.ts")
	pkg("array", `{"exports": {".": ["./missing.ts", "./src/index.ts"]}}`)
	array := src("array", "src/index.ts")
	pkg("pattern", `{"exports": {".": "./src/index.ts", "./*": "./src/*.ts"}}`)
	src("pattern", "src/index.ts")
	feature := src("pattern", "src/feature.ts")
	pkg("order", `{"exports": {".": {"default": "./a.ts", "types": "./b.ts"}}}`)
	first := src("order", "a.ts")
	src("order", "b.ts")
	pkg("nested", `{"exports": {".": {"import": {"types": "./t.ts"}}}}`)
	nested := src("nested", "t.ts")
	pkg("blocked", `{"exports": {".": "./index.ts"}}`)
	src("blocked", "index.ts")
	src("blocked", "internal.ts")
	pkg("legacy", `{"main": "./lib/main.js", "types": "./lib/main.ts"}`)
	legacy := src("legacy", "lib/main.ts")

	p := NewProject()
	resolves(t, p, app, "conditions", conditions)
	resolves(t, p, app, "array", array)
	resolves(t, p, app, "pattern/feature", feature)
	resolves(t, p, app, "order", first)
	resolves(t, p, app, "nested", nested)
	resolves(t, p, app, "blocked/internal", "")
	resolves(t, p, app, "legacy", legacy)
	resolves(t, p, app, "missing", "")
}

func TestTsconfigExtendsMergesParents(t *testing.T) {
	root := t.TempDir()
	write(t, root, "node_modules/@base/tsconfig/tsconfig.json", `{"compilerOptions": {"baseUrl": ".", "paths": {"shared/*": ["../../../shared/*"]}}}`)
	write(t, root, "a.json", `{"compilerOptions": {"baseUrl": "src", "paths": {"one/*": ["one/*"]}}}`)
	write(t, root, "b.json", `{"compilerOptions": {"strict": true}}`)
	write(t, root, "tsconfig.json", `{
  // later parents override only what they set
  "extends": ["./a.json", "./b.json"],
}`)
	main := write(t, root, "src/main.ts", "")
	one := write(t, root, "src/one/x.ts", "")
	plain := write(t, root, "src/plain.ts", "")
	p := NewProject()
	resolves(t, p, main, "one/x", one)
	resolves(t, p, main, "plain", plain)

	bare := t.TempDir()
	write(t, bare, "tsconfig.json", `{"extends": "@base/tsconfig/tsconfig.json"}`)
	write(t, bare, "node_modules/@base/tsconfig/tsconfig.json", `{"compilerOptions": {"baseUrl": "../../../lib"}}`)
	bareMain := write(t, bare, "main.ts", "")
	util := write(t, bare, "lib/util.ts", "")
	resolves(t, p, bareMain, "util", util)
}

func TestRelativeDirectoryWithPackageJSON(t *testing.T) {
	root := t.TempDir()
	main := write(t, root, "main.ts", "")
	write(t, root, "lib/package.json", `{"main": "./entry.ts"}`)
	entry := write(t, root, "lib/entry.ts", "")
	resolves(t, NewProject(), main, "./lib", entry)
}

func TestJSExtensionsMapToTypeScript(t *testing.T) {
	root := t.TempDir()
	main := write(t, root, "main.ts", "")
	x := write(t, root, "x.ts", "")
	y := write(t, root, "y.tsx", "")
	p := NewProject()
	resolves(t, p, main, "./x.js", x)
	resolves(t, p, main, "./y.js", y)
	resolves(t, p, main, "./x", x)
}
