package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/elaous/cloudgear/cli/internal/distributions"
	"github.com/elaous/cloudgear/cli/internal/drivers/gcp"
)

// The cloud clients are variables so tests run without a cloud.
var (
	newCloudFront = distributions.NewClient

	invalidateGCP = func(ctx context.Context, project, urlMap, host string, paths []string) error {
		return gcp.InvalidateCache(ctx, gcp.EdgeDeps{HTTP: gcp.DefaultHTTP(ctx)}, project, urlMap, host, paths)
	}
)

// runInvalidate is the `invalidate` case of src/cli.ts.
func runInvalidate(ctx context.Context, opts options, args []string, stdout io.Writer) error {
	configPath, err := filepath.Abs(opts.config)
	if err != nil {
		return err
	}
	cfg, err := readConfig(configPath)
	if err != nil {
		return err
	}
	localFile := filepath.Join(filepath.Dir(configPath), ".cloudgear", "state.json")
	st, err := loadState(ctx, stateLocation(opts.state), localFile, cfg.Project, cfg.Provider)
	if err != nil {
		return err
	}
	distribution, err := distributions.Pick(distributions.Sites(cfg, st), opts.domain)
	if err != nil {
		return err
	}
	paths := args
	if len(paths) == 0 {
		paths = []string{"/*"}
	}
	for _, p := range paths {
		if !strings.HasPrefix(p, "/") {
			return fmt.Errorf(`Invalidation path "%s" must start with "/"`, p)
		}
	}
	if distribution.Type == "@gcp.CloudCdn" {
		if err := invalidateGCP(ctx, distributions.Output(distribution, "project"), distributions.Output(distribution, "url_map"), distribution.Name, paths); err != nil {
			return err
		}
		fmt.Fprintf(stdout, "cloudgear: invalidation requested for %s\n", strings.Join(paths, ", "))
		return nil
	}
	client, err := newCloudFront(ctx)
	if err != nil {
		return err
	}
	id, err := distributions.Invalidate(ctx, client, distributions.Output(distribution, "id"), paths)
	if err != nil {
		return err
	}
	fmt.Fprintf(stdout, "cloudgear: invalidation %s started for %s\n", id, strings.Join(paths, ", "))
	return nil
}

// runDumpDistributions is the `dump-distributions` case of src/cli.ts.
func runDumpDistributions(ctx context.Context, opts options, args []string, stdout, stderr io.Writer) error {
	if opts.all && len(args) > 0 {
		return errors.New("cloudgear dump-distributions --all takes no domain")
	}
	configPath, err := filepath.Abs(opts.config)
	if err != nil {
		return err
	}
	domains := args
	if !opts.all && len(args) == 0 {
		cfg, err := readConfig(configPath)
		if err != nil {
			return err
		}
		for _, cdn := range cfg.CDN {
			domains = append(domains, cdn.Domain)
		}
		if cfg.API != nil && cfg.API.Via == "cloudfront" {
			domains = append(domains, cfg.API.Domain)
		}
		if len(domains) == 0 {
			return errors.New("Name the domains to dump, or pass --all; the config has no CDN")
		}
	}
	dir := opts.dir
	if dir == "" {
		dir = filepath.Join(filepath.Dir(configPath), ".cloudgear", "distributions")
	}
	if dir, err = filepath.Abs(dir); err != nil {
		return err
	}
	client, err := newCloudFront(ctx)
	if err != nil {
		return err
	}
	dumped, err := distributions.Dump(ctx, client, domains, opts.all, dir)
	if err != nil {
		return err
	}
	cwd, _ := os.Getwd()
	for _, file := range dumped.Written {
		shownFile := file
		if rel, err := filepath.Rel(cwd, file); err == nil {
			shownFile = rel
		}
		fmt.Fprintf(stdout, "cloudgear: wrote %s\n", shownFile)
	}
	for _, domain := range dumped.Missing {
		fmt.Fprintf(stderr, "warning: no distribution answers to %s\n", domain)
	}
	if len(dumped.Written) == 0 || len(dumped.Missing) > 0 {
		if len(dumped.Written) > 0 {
			return errors.New("Some domains have no distribution")
		}
		return errors.New("No distribution was written")
	}
	return nil
}
