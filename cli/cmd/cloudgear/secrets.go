package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/elaous/cloudgear/cli/internal/envfile"
	"github.com/elaous/cloudgear/cli/internal/secrets"
)

var trailingNewline = regexp.MustCompile(`\r?\n$`)

// runSecrets is the `secrets` case of src/cli.ts.
func runSecrets(ctx context.Context, opts options, args []string, stdin io.Reader, stdout, stderr io.Writer) error {
	var sub, name string
	if len(args) > 0 {
		sub = args[0]
	}
	if len(args) > 1 {
		name = args[1]
	}
	configPath, err := filepath.Abs(opts.config)
	if err != nil {
		return err
	}
	cfg, err := readConfig(configPath)
	if err != nil {
		return err
	}
	region := secrets.Region(cfg, opts.region)
	if sub == "list" {
		statuses, err := secrets.Status(ctx, cfg, region)
		if err != nil {
			return err
		}
		for _, status := range statuses {
			all := ""
			if status.Group.All {
				all = " [all]"
			}
			fmt.Fprintf(stdout, "%s (%s)%s\n", status.Group.Path, status.Group.Service, all)
			for _, n := range status.Present {
				fmt.Fprintf(stdout, "  ok       %s\n", n)
			}
			for _, n := range status.Missing {
				fmt.Fprintf(stdout, "  missing  %s\n", n)
			}
			for _, n := range status.Unused {
				fmt.Fprintf(stdout, "  unused   %s\n", n)
			}
		}
		return nil
	}
	if sub != "set" {
		return errors.New("Usage: cloudgear secrets set|list")
	}
	var input map[string]string
	var keys []string
	switch {
	case opts.fromEnvfile != "":
		if name != "" {
			return errors.New("Pass either NAME or --from-envfile, not both")
		}
		if err := secrets.CheckEnvFileIgnored(opts.fromEnvfile, opts.allowUnignored); err != nil {
			return err
		}
		data, err := os.ReadFile(opts.fromEnvfile)
		if err != nil {
			return err
		}
		if input, keys, err = envfile.ParseOrdered(string(data), opts.fromEnvfile); err != nil {
			return err
		}
	case name != "":
		data, err := io.ReadAll(stdin)
		if err != nil {
			return err
		}
		input, keys = map[string]string{name: trailingNewline.ReplaceAllString(string(data), "")}, []string{name}
	default:
		return errors.New("Usage: cloudgear secrets set <NAME> (value on stdin) | --from-envfile <file>")
	}
	result, err := secrets.Set(ctx, cfg, input, keys, secrets.SetOptions{Region: region, Only: name, All: opts.all, Path: opts.path})
	if err != nil {
		return err
	}
	for _, w := range result.Written {
		fmt.Fprintf(stdout, "cloudgear: stored %s under %s\n", strings.Join(w.Names, ", "), w.Path)
	}
	if len(result.Written) == 0 {
		fmt.Fprintln(stdout, "cloudgear: nothing stored")
	}
	if len(result.Missing) > 0 {
		fmt.Fprintf(stderr, "warning: not provided: %s\n", strings.Join(result.Missing, ", "))
	}
	if len(result.Empty) > 0 {
		fmt.Fprintf(stderr, "warning: empty values skipped: %s\n", strings.Join(result.Empty, ", "))
	}
	if len(result.Undeclared) > 0 {
		fmt.Fprintf(stderr, "warning: declared nowhere, skipped (use --all to store): %s\n", strings.Join(result.Undeclared, ", "))
	}
	return nil
}
