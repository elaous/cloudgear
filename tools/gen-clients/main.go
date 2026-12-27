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

// targets maps each definition's outputs to repository paths.
var targets = map[string]map[string]string{
	"clients/aws/events.proto": {
		"go/cloudgearawsv1/events.go":       "go/events/internal/cloudgearawsv1/events.go",
		"python/cloudgear_aws_v1/events.py": "python/src/cloudgear/_events_aws.py",
		"typescript/events.ts":              "ts/packages/events/aws.gen.ts",
	},
	"clients/blob/blob.proto": {
		"go/cloudgearblobv1/blob.go":       "go/blob/internal/cloudgearblobv1/blob.go",
		"python/cloudgear_blob_v1/blob.py": "python/src/cloudgear/_blob_checks.py",
		"typescript/blob.ts":               "ts/packages/blob/blob.gen.ts",
	},
	"clients/mail/mail.proto": {
		"go/cloudgearmailv1/mail.go":       "go/mail/internal/cloudgearmailv1/mail.go",
		"python/cloudgear_mail_v1/mail.py": "python/src/cloudgear/_mail_checks.py",
		"typescript/mail.ts":               "ts/packages/mail/mail.gen.ts",
	},
	"clients/secrets/secrets.proto": {
		"go/cloudgearsecretsv1/secrets.go":       "go/secrets/internal/cloudgearsecretsv1/secrets.go",
		"python/cloudgear_secrets_v1/secrets.py": "python/src/cloudgear/_secrets_checks.py",
		"typescript/secrets.ts":                  "ts/packages/secrets/secrets.gen.ts",
	},
	"clients/table/table.proto": {
		"go/cloudgeartablev1/table.go":       "go/table/internal/cloudgeartablev1/table.go",
		"python/cloudgear_table_v1/table.py": "python/src/cloudgear/_table_checks.py",
		"typescript/table.ts":                "ts/packages/table/table.gen.ts",
	},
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
	files := map[string]string{}
	for definition, outputs := range targets {
		sources, err := compile.File(filepath.Join(root, definition), wanted...)
		if err != nil {
			return nil, err
		}
		for name, source := range sources {
			target, ok := outputs[name]
			if !ok {
				return nil, fmt.Errorf("no target for %s", name)
			}
			files[filepath.Join(root, target)] = source
		}
		for name := range outputs {
			language, _, _ := strings.Cut(name, "/")
			if _, ok := sources[name]; !ok && slices.Contains(wanted, language) {
				return nil, fmt.Errorf("nothing generated for %s", name)
			}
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
