package main

import (
	"context"
	"os"
	"path/filepath"
	"strings"

	"github.com/elaous/cloudgear/cli/internal/statecmd"
	"github.com/elaous/cloudgear/cli/internal/statestore"
)

// runState is the `state` case of src/cli.ts: `push` holds the state lock for its length, and reads the project and
// provider from the config.
func runState(opts options, args []string) error {
	configPath, err := filepath.Abs(opts.config)
	if err != nil {
		return err
	}
	workDir := filepath.Join(filepath.Dir(configPath), ".cloudgear")
	statePath := filepath.Join(workDir, "state.json")
	ctx := context.Background()
	var store *statestore.S3Store
	if url := stateLocation(opts.state); url != "" {
		if store, err = openS3Store(ctx, url, statePath); err != nil {
			return err
		}
	}
	sub := ""
	if len(args) > 0 {
		sub = args[0]
	}
	options := statecmd.Options{Force: opts.force, WorkDir: workDir, StatePath: statePath, From: opts.from}
	if sub == "push" {
		handle, err := statestore.Hold(store, statestore.LockRequest{Command: strings.Join(append([]string{"state"}, args...), " ")}, statestore.HoldOptions{})
		if err != nil {
			return err
		}
		defer handle.Release()
		cfg, err := readConfig(configPath)
		if err != nil {
			return err
		}
		options.Project, options.Provider = cfg.Project, cfg.Provider
		return statecmd.Run(ctx, sub, store, options, os.Stdout)
	}
	return statecmd.Run(ctx, sub, store, options, os.Stdout)
}
