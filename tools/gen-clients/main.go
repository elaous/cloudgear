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

// client is one set of definitions compiled together.
type client struct {
	sources []string
	// outputs maps generated names to repository paths.
	outputs map[string]string
}

// clients holds one Go and Python package per provider; TypeScript stays per service.
var clients = []client{
	{
		sources: []string{"clients/aws/cdn.proto", "clients/aws/dns.proto", "clients/aws/events.proto"},
		outputs: map[string]string{
			"go/cloudgearawsv1/aws.go":       "go/internal/cloudgearawsv1/aws.go",
			"python/cloudgear_aws_v1/aws.py": "python/src/cloudgear/_aws.py",
		},
	},
	{
		sources: []string{"clients/gandi/dns.proto"},
		outputs: map[string]string{
			"go/cloudgeargandiv1/dns.go":       "go/internal/cloudgeargandiv1/dns.go",
			"python/cloudgear_gandi_v1/dns.py": "python/src/cloudgear/_gandi.py",
		},
	},
	{
		sources: []string{"clients/gcp/cdn.proto"},
		outputs: map[string]string{
			"go/cloudgeargcpv1/cdn.go":       "go/internal/cloudgeargcpv1/cdn.go",
			"python/cloudgear_gcp_v1/cdn.py": "python/src/cloudgear/_gcp.py",
		},
	},
	{
		sources: []string{"clients/aws/cdn.proto"},
		outputs: map[string]string{
			"typescript/cdn.ts": "ts/packages/cdn/aws.gen.ts",
		},
	},
	{
		sources: []string{"clients/aws/dns.proto"},
		outputs: map[string]string{
			"typescript/dns.ts": "ts/packages/dns/aws.gen.ts",
		},
	},
	{
		sources: []string{"clients/aws/events.proto"},
		outputs: map[string]string{
			"typescript/events.ts": "ts/packages/events/aws.gen.ts",
		},
	},
	{
		sources: []string{"clients/gandi/dns.proto"},
		outputs: map[string]string{
			"typescript/dns.ts": "ts/packages/dns/gandi.gen.ts",
		},
	},
	{
		sources: []string{"clients/gcp/cdn.proto"},
		outputs: map[string]string{
			"typescript/cdn.ts": "ts/packages/cdn/gcp.gen.ts",
		},
	},
	{
		sources: []string{"clients/blob/blob.proto"},
		outputs: map[string]string{
			"go/cloudgearblobv1/blob.go":       "go/blob/internal/cloudgearblobv1/blob.go",
			"python/cloudgear_blob_v1/blob.py": "python/src/cloudgear/_blob_checks.py",
			"typescript/blob.ts":               "ts/packages/blob/blob.gen.ts",
		},
	},
	{
		sources: []string{"clients/cdn/cdn.proto"},
		outputs: map[string]string{
			"go/cloudgearcdnv1/cdn.go":       "go/cdn/internal/cloudgearcdnv1/cdn.go",
			"python/cloudgear_cdn_v1/cdn.py": "python/src/cloudgear/_cdn_checks.py",
			"typescript/cdn.ts":              "ts/packages/cdn/cdn.gen.ts",
		},
	},
	{
		sources: []string{"clients/dns/dns.proto"},
		outputs: map[string]string{
			"go/cloudgeardnsv1/dns.go":       "go/dns/internal/cloudgeardnsv1/dns.go",
			"python/cloudgear_dns_v1/dns.py": "python/src/cloudgear/_dns_checks.py",
			"typescript/dns.ts":              "ts/packages/dns/dns.gen.ts",
		},
	},
	{
		sources: []string{"clients/mail/mail.proto"},
		outputs: map[string]string{
			"go/cloudgearmailv1/mail.go":       "go/mail/internal/cloudgearmailv1/mail.go",
			"python/cloudgear_mail_v1/mail.py": "python/src/cloudgear/_mail_checks.py",
			"typescript/mail.ts":               "ts/packages/mail/mail.gen.ts",
		},
	},
	{
		sources: []string{"clients/secrets/secrets.proto"},
		outputs: map[string]string{
			"go/cloudgearsecretsv1/secrets.go":       "go/secrets/internal/cloudgearsecretsv1/secrets.go",
			"python/cloudgear_secrets_v1/secrets.py": "python/src/cloudgear/_secrets_checks.py",
			"typescript/secrets.ts":                  "ts/packages/secrets/secrets.gen.ts",
		},
	},
	{
		sources: []string{"clients/table/table.proto"},
		outputs: map[string]string{
			"go/cloudgeartablev1/table.go":       "go/table/internal/cloudgeartablev1/table.go",
			"python/cloudgear_table_v1/table.py": "python/src/cloudgear/_table_checks.py",
			"typescript/table.ts":                "ts/packages/table/table.gen.ts",
		},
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
	for _, c := range clients {
		if err := c.generate(wanted, files); err != nil {
			return nil, err
		}
	}
	return files, nil
}

func (c client) generate(wanted []string, files map[string]string) error {
	var mine []string
	for name := range c.outputs {
		language, _, _ := strings.Cut(name, "/")
		if slices.Contains(wanted, language) && !slices.Contains(mine, language) {
			mine = append(mine, language)
		}
	}
	if len(mine) == 0 {
		return nil
	}
	paths := make([]string, len(c.sources))
	for i, source := range c.sources {
		paths[i] = filepath.Join(root, source)
	}
	sources, err := compile.Files(paths, mine...)
	if err != nil {
		return err
	}
	for name, source := range sources {
		target, ok := c.outputs[name]
		if !ok {
			return fmt.Errorf("no target for %s", name)
		}
		files[filepath.Join(root, target)] = source
	}
	for name := range c.outputs {
		language, _, _ := strings.Cut(name, "/")
		if _, ok := sources[name]; !ok && slices.Contains(mine, language) {
			return fmt.Errorf("nothing generated for %s", name)
		}
	}
	return nil
}

func main() {
	files, err := generate(os.Args[1:]...)
	if err != nil {
		log.Fatal(err)
	}
	for path, source := range files {
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			log.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(source), 0o644); err != nil {
			log.Fatal(err)
		}
	}
}
