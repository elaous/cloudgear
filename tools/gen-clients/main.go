// Command gen-clients writes the clients defined under clients/.
package main

import (
	"fmt"
	"log"
	"os"
	"path/filepath"

	"github.com/elaous/polymorph/fn/compile"
)

const root = "../.."

var targets = map[string]string{
	"go/cloudgearawsv1/events.go":       "go/events/internal/cloudgearawsv1/events.go",
	"python/cloudgear_aws_v1/events.py": "python/src/cloudgear/_events_aws.py",
	"typescript/events.ts":              "ts/packages/events/aws.gen.ts",
}

// generate returns the content of each file, keyed by path.
func generate() (map[string]string, error) {
	sources, err := compile.File(filepath.Join(root, "clients/aws/events.proto"), "go", "python", "typescript")
	if err != nil {
		return nil, err
	}
	if len(sources) != len(targets) {
		return nil, fmt.Errorf("got %d outputs for %d targets", len(sources), len(targets))
	}
	files := map[string]string{}
	for name, source := range sources {
		target, ok := targets[name]
		if !ok {
			return nil, fmt.Errorf("no target for %s", name)
		}
		files[filepath.Join(root, target)] = source
	}
	return files, nil
}

func main() {
	files, err := generate()
	if err != nil {
		log.Fatal(err)
	}
	for path, source := range files {
		if err := os.WriteFile(path, []byte(source), 0o644); err != nil {
			log.Fatal(err)
		}
	}
}
