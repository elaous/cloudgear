package main

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

const installDocs = "https://github.com/elaous/cloudgear/blob/main/docs/install.md"

type starter struct {
	source string
	steps  func(path string) []string
}

var starters = map[string]starter{
	".ts": {typeScriptStarter, func(path string) []string {
		return []string{
			"add @cloudgear/functions: " + installDocs + "#typescript",
			"cloudgear generate " + path,
		}
	}},
	".go": {goStarter, func(path string) []string {
		return []string{
			"go get github.com/elaous/cloudgear/go@vX.Y.Z && go mod tidy (in a Go module)",
			"cloudgear generate " + path + " --build",
		}
	}},
	".py": {pythonStarter, func(path string) []string {
		return []string{
			"add the cloudgear package: " + installDocs + "#python",
			"zip the app and its packages into " + filepath.Join(filepath.Dir(path), "build", "app.zip"),
			"cloudgear generate " + path,
		}
	}},
}

const typeScriptStarter = `import { FunctionRouter } from "@cloudgear/functions";

export function health() {
  return { ok: true };
}

export const api = new FunctionRouter("aws", { authenticated: "iam" }).url("GET", "/health", health);
`

const goStarter = `package main

import (
	"context"
	"log"

	"github.com/aws/aws-lambda-go/lambda"
	"github.com/elaous/cloudgear/go/functions"
)

var router, err = functions.New("aws", functions.WithArtifact("build/app.zip"))

func init() {
	if err == nil {
		err = router.URL("GET", "/health", health)
	}
}

func health(ctx context.Context, req *functions.Request) (any, error) {
	return map[string]bool{"ok": true}, nil
}

func main() {
	if err != nil {
		log.Fatal(err)
	}
	lambda.Start(router.LambdaHandler())
}
`

const pythonStarter = `from cloudgear import functions

router = functions.Router("aws", artifact="build/app.zip")


@router.url("GET", "/health")
def health(data, context):
    return {"ok": True}


handler = router.lambda_handler()
`

func runInit(args []string, out io.Writer) error {
	if len(args) > 1 {
		return errors.New("Usage: cloudgear init [setup.ts|setup.go|setup.py]")
	}
	path := "setup.ts"
	if len(args) == 1 {
		path = args[0]
	}
	chosen, ok := starters[filepath.Ext(path)]
	if !ok {
		return fmt.Errorf("init writes a .ts, .go or .py file, not %q", path)
	}
	if err := writeNew(path, chosen.source); err != nil {
		return err
	}
	steps := append(chosen.steps(path), "cloudgear plan")
	_, err := fmt.Fprintf(out, "cloudgear: created %s\nNext:\n  %s\n", path, strings.Join(steps, "\n  "))
	return err
}

func writeNew(path, content string) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	// O_EXCL also refuses symlinks, dangling ones included.
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if errors.Is(err, fs.ErrExist) {
		return fmt.Errorf("%s already exists; init never overwrites it", path)
	}
	if err != nil {
		return err
	}
	_, err = f.WriteString(content)
	if err = errors.Join(err, f.Close()); err != nil {
		return errors.Join(err, os.Remove(path))
	}
	return nil
}
