package generate

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/elaous/cloudgear/cli/internal/analyze"
	"github.com/elaous/cloudgear/cli/internal/analyze/tsfront"
)

const vercelNodeTypes = `import type { IncomingMessage, ServerResponse } from "http";

export type VercelRequestQuery = { [key: string]: string | string[] };
export type VercelRequest = IncomingMessage & { query: VercelRequestQuery; cookies: { [key: string]: string }; body: any };
export type VercelResponse = ServerResponse & {
  send: (body: any) => VercelResponse;
  json: (jsonBody: any) => VercelResponse;
  status: (statusCode: number) => VercelResponse;
  redirect: (statusOrUrl: string | number, url?: string) => VercelResponse;
};
`

func TestHandlersTypedByAnInstalledPackage(t *testing.T) {
	repo, err := filepath.Abs("../../..")
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		name  string
		files map[string]string
	}{
		{"with declarations", map[string]string{
			"node_modules/@vercel/node/package.json":    `{ "name": "@vercel/node", "main": "./dist/index.js", "types": "./dist/index.d.ts" }`,
			"node_modules/@vercel/node/dist/index.d.ts": vercelNodeTypes,
		}},
		{"without declarations", map[string]string{
			"node_modules/@vercel/node/package.json": `{ "name": "@vercel/node", "main": "./dist/index.js" }`,
		}},
	} {
		t.Run(c.name, func(t *testing.T) {
			dir, err := os.MkdirTemp(filepath.Join(repo, "cli/internal/generate/testdata"), "tmp-library-")
			if err != nil {
				t.Fatal(err)
			}
			defer os.RemoveAll(dir)
			copyTree(t, filepath.Join(repo, "tests/fixtures/router/vercel-library"), dir)
			for name, text := range c.files {
				path := filepath.Join(dir, name)
				if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			p := tsfront.NewProject()
			p.Root = repo
			model, err := analyze.NewTypeScript(p).Analyze(analyze.Input{Root: repo, Entry: filepath.Join(dir, "setup.ts")})
			if err != nil {
				t.Fatal(err)
			}
			if len(model.Functions) != 1 {
				t.Fatalf("%d functions, want the two routes in one", len(model.Functions))
			}
		})
	}
}
