package analyze

import (
	"archive/zip"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const goHeader = `package main

import (
	"context"
	"os"

	"github.com/elaous/cloudgear/go/blob"
	"github.com/elaous/cloudgear/go/functions"
)

var _ = os.Getenv
var _ = blob.New

var rt, _ = functions.New("aws", functions.WithArtifact("app.zip"))

func init() { _ = rt.URL("GET", "/x", handler) }

`

func goProject(t *testing.T, files map[string]string, withZip bool) (root string) {
	t.Helper()
	root = t.TempDir()
	files["go.mod"] = "module example.com/acme/shop/v2\n\ngo 1.26\n"
	for name, body := range files {
		path := filepath.Join(root, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if withZip {
		writeZip(t, filepath.Join(root, "app.zip"))
	}
	return root
}

func writeZip(t *testing.T, path string) {
	t.Helper()
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	zw := zip.NewWriter(f)
	w, _ := zw.Create("bootstrap")
	_, _ = w.Write([]byte("x"))
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	f.Close()
}

func analyzeGo(root string, in Input) (*Model, error) {
	in.Root, in.Entry = root, filepath.Join(root, "setup.go")
	return NewGo().Analyze(in)
}

func TestGoProjectNameIsTheModuleElement(t *testing.T) {
	root := goProject(t, map[string]string{"setup.go": "package main\n"}, false)
	name, err := NewGo().ProjectName(root)
	if err != nil || name != "shop" {
		t.Fatalf("%q %v", name, err)
	}
}

func TestGoStoresTrackedThroughAliasesAndShadowing(t *testing.T) {
	root := goProject(t, map[string]string{
		"setup.go": strings.Replace(goHeader, `"os"`, `"os"
	helper "example.com/acme/shop/v2/internal/helper"`, 1) + `func handler(ctx context.Context, req *functions.Request) (any, error) {
	return helper.Read(ctx)
}
`,
		"data.go": `package main

import "github.com/elaous/cloudgear/go/blob"

var data, _ = blob.New("aws", "s3://shop-data", blob.WithPath("/in/"))
`,
		"internal/helper/helper.go": `package helper

import (
	"context"
	"os"

	"example.com/acme/shop/v2/internal/store"
)

func Read(ctx context.Context) (any, error) {
	_ = os.Getenv("HELPER_VAR")
	return store.Data.Get(ctx, "k")
}
`,
		"internal/store/store.go": `package store

import "github.com/elaous/cloudgear/go/blob"

var Data, _ = blob.New("aws", "s3://shop-data", blob.WithPath("/in/"))
`,
	}, true)
	model, err := analyzeGo(root, Input{})
	if err != nil {
		t.Fatal(err)
	}
	fn := model.Functions[0]
	if len(model.Resources) != 1 || len(fn.Uses) != 1 || fn.Uses[0].Path != "in/" || strings.Join(fn.Uses[0].Accesses, ",") != "read" {
		t.Fatalf("resources %+v uses %+v", model.Resources, fn.Uses)
	}
	use := NewGo().EnvUse(fn)
	if v, ok := use.Variables["HELPER_VAR"]; !ok || !v.Required || v.Files[0] != "internal/helper/helper.go" {
		t.Fatalf("env: %+v", use)
	}
}

func TestGoUnknownCallsAreUnresolvedNeverAbsent(t *testing.T) {
	root := goProject(t, map[string]string{"setup.go": goHeader + `func handler(ctx context.Context, req *functions.Request) (any, error) {
	ghost()
	return nil, nil
}
`}, true)
	model, err := analyzeGo(root, Input{})
	if err != nil {
		t.Fatal(err)
	}
	use := NewGo().EnvUse(model.Functions[0])
	if len(use.Unresolved) != 1 || !strings.HasSuffix(use.Unresolved[0], ": ghost (identifier)") {
		t.Fatalf("unresolved: %v", use.Unresolved)
	}
}

func TestGoDeclinesWhatItCannotRead(t *testing.T) {
	cases := map[string]struct{ source, want string }{
		"dot import": {`package main

import . "os"
`, "a dot import of os"},
		"gcp":       {strings.Replace(goHeader, `"aws", functions`, `"gcp", functions`, 1) + "func handler(ctx context.Context, req *functions.Request) (any, error) { return nil, nil }\n", `provider "gcp"`},
		"no router": {"package main\n", "No functions.New(...) found"},
		"router in function": {`package main

import "github.com/elaous/cloudgear/go/functions"

func build() { functions.New("aws") }
`, "assign functions.New(...) to a package-level var"},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			root := goProject(t, map[string]string{"setup.go": c.source}, true)
			_, err := analyzeGo(root, Input{})
			if err == nil || !strings.Contains(err.Error(), c.want) {
				t.Fatalf("error: %v", err)
			}
		})
	}
}

func TestGoBuildHookRunsBeforeTheArtifactIsRead(t *testing.T) {
	root := goProject(t, map[string]string{"setup.go": goHeader + "func handler(ctx context.Context, req *functions.Request) (any, error) { return nil, nil }\n"}, false)
	var got ArtifactBuild
	model, err := analyzeGo(root, Input{BuildArtifact: func(b ArtifactBuild) error {
		got = b
		writeZip(t, b.Zip)
		return nil
	}})
	if err != nil {
		t.Fatal(err)
	}
	if got.Dir != root || got.Zip != filepath.Join(root, "app.zip") || model.Functions[0].Foreign == nil {
		t.Fatalf("build %+v", got)
	}
	if _, err := analyzeGo(root, Input{BuildArtifact: func(ArtifactBuild) error { return os.ErrPermission }}); err == nil || !strings.Contains(err.Error(), `building artifact "app.zip"`) {
		t.Fatalf("error: %v", err)
	}
}
