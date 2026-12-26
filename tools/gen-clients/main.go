// Command gen-clients writes the clients in the languages named.
package main

import (
	"fmt"
	"log"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/elaous/polymorph/fn/compile"
)

const root = "../.."

var targets = map[string]string{
	"go/cloudgearawsv1/events.go":       "go/events/internal/cloudgearawsv1/events.go",
	"python/cloudgear_aws_v1/events.py": "python/src/cloudgear/_events_aws.py",
	"typescript/events.ts":              "ts/packages/events/aws.gen.ts",
}

var languages = []string{"go", "python", "typescript"}

// generate returns file contents by path; no names means all languages.
func generate(wanted ...string) (map[string]string, error) {
	if len(wanted) == 0 {
		wanted = languages
	}
	for _, language := range wanted {
		if !slices.Contains(languages, language) {
			return nil, fmt.Errorf("no client for %q; choose from %s", language, strings.Join(languages, ", "))
		}
	}
	sources, err := compile.File(filepath.Join(root, "clients/aws/events.proto"), wanted...)
	if err != nil {
		return nil, err
	}
	files := map[string]string{}
	for name, source := range sources {
		target, ok := targets[name]
		if !ok {
			return nil, fmt.Errorf("no target for %s", name)
		}
		files[filepath.Join(root, target)] = source
	}
	for name := range targets {
		language, _, _ := strings.Cut(name, "/")
		if _, ok := sources[name]; !ok && slices.Contains(wanted, language) {
			return nil, fmt.Errorf("nothing generated for %s", name)
		}
	}
	return files, nil
}

func main() {
	files, err := generate(os.Args[1:]...)
	if err != nil {
		log.Fatal(err)
	}
	for path, source := range files {
		if err := os.WriteFile(path, []byte(source), 0o644); err != nil {
			log.Fatal(err)
		}
	}
}
