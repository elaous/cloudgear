package main

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/elaous/cloudgear/cli/internal/config"
	"github.com/elaous/cloudgear/cli/internal/dnscheck"
	"github.com/elaous/cloudgear/cli/internal/permissions"
	"github.com/elaous/cloudgear/cli/internal/plan"
	"github.com/elaous/cloudgear/cli/internal/state"
	"github.com/elaous/cloudgear/cli/internal/statestore"
)

// readConfig is readConfig in src/cli.ts.
func readConfig(configPath string) (*config.Config, error) {
	raw, err := os.ReadFile(configPath)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, err
	}
	if err != nil {
		shown := configPath
		if cwd, err := os.Getwd(); err == nil {
			if rel, err := filepath.Rel(cwd, configPath); err == nil {
				shown = rel
			}
		}
		return nil, fmt.Errorf("%s not found; run `cloudgear generate <entry.ts>` first", shown)
	}
	return config.Decode(string(raw))
}

// stateLocation is the remote state a run uses: the flag, then $CLOUDGEAR_STATE, else none.
func stateLocation(flag string) string {
	if flag != "" {
		return flag
	}
	return os.Getenv("CLOUDGEAR_STATE")
}

// openS3Store opens the remote state at url; the local state.json mirrors it.
func openS3Store(ctx context.Context, url, localFile string) (*statestore.S3Store, error) {
	location, err := statestore.ParseS3Location(url)
	if err != nil {
		return nil, err
	}
	sdk, err := statestore.NewSDK(ctx, location, statestore.SDKOptions{})
	if err != nil {
		return nil, err
	}
	return statestore.NewS3Store(location, sdk, statestore.S3Options{CachePath: localFile, Warn: func(message string) { fmt.Fprintf(os.Stderr, "warning: %s\n", message) }}), nil
}

// loadState reads the state of a project from S3 or from the local file.
func loadState(ctx context.Context, url, localFile, project, provider string) (*state.State, error) {
	if url == "" {
		return statestore.LocalStore{File: localFile}.Load(project, provider)
	}
	store, err := openS3Store(ctx, url, localFile)
	if err != nil {
		return nil, err
	}
	st, _, err := store.Load(ctx, project, provider)
	return st, err
}

func runPlan(opts options) error {
	configPath, err := filepath.Abs(opts.config)
	if err != nil {
		return err
	}
	cfg, err := readConfig(configPath)
	if err != nil {
		return err
	}
	localFile := filepath.Join(filepath.Dir(configPath), ".cloudgear", "state.json")
	st, err := loadState(context.Background(), stateLocation(opts.state), localFile, cfg.Project, cfg.Provider)
	if err != nil {
		return err
	}
	actions, err := plan.Plan(cfg, st)
	if err == nil {
		actions, err = plan.WithSiteChanges(actions, filepath.Dir(configPath))
	}
	var unsupported *plan.Unsupported
	if errors.As(err, &unsupported) {
		return fmt.Errorf("this config needs something the Go CLI's planner does not support yet (%s); use the TypeScript CLI", unsupported.What)
	}
	if err != nil {
		return err
	}
	fmt.Println(plan.Format(actions))
	if opts.permissions {
		text, err := permissions.Format(actions)
		var cannot *permissions.Unsupported
		if errors.As(err, &cannot) {
			return fmt.Errorf("the permissions need something the Go CLI does not support yet (%s); use the TypeScript CLI", cannot.What)
		}
		if err != nil {
			return err
		}
		if text != "" {
			fmt.Printf("\n%s\n", text)
		}
	}
	return nil
}

// fakeDrivers says a test driver replaces the real DNS, certificate or CDN calls.
func fakeDrivers() bool {
	for _, name := range []string{"CLOUDGEAR_DNS_DRIVER", "CLOUDGEAR_CERT_DRIVER", "CLOUDGEAR_CDN_DRIVER"} {
		if os.Getenv(name) != "" {
			return true
		}
	}
	return false
}

func runCheckDNS(opts options) error {
	configPath, err := filepath.Abs(opts.config)
	if err != nil {
		return err
	}
	cfg, err := readConfig(configPath)
	if err != nil {
		return err
	}
	localFile := filepath.Join(filepath.Dir(configPath), ".cloudgear", "state.json")
	st, err := loadState(context.Background(), stateLocation(opts.state), localFile, cfg.Project, cfg.Provider)
	if err != nil {
		return err
	}
	if fakeDrivers() {
		fmt.Println("cloudgear: a CLOUDGEAR_*_DRIVER is set; the DNS check is skipped")
		return nil
	}
	actions, err := plan.Plan(cfg, st)
	var unsupported *plan.Unsupported
	if errors.As(err, &unsupported) {
		return fmt.Errorf("this config needs something the Go CLI's planner does not support yet (%s); use the TypeScript CLI", unsupported.What)
	}
	if err != nil {
		return err
	}
	check := dnscheck.Run(context.Background(), actions, dnscheck.SystemLookup(opts.dnsServer))
	if len(check.Problems) > 0 || len(check.Unchecked) > 0 {
		fmt.Println(dnscheck.Format(check))
	}
	if len(check.Problems) > 0 {
		return errors.New("The DNS check found problems")
	}
	if len(check.Unchecked) > 0 {
		fmt.Println("cloudgear: DNS could not be fully checked")
	} else {
		fmt.Println("cloudgear: DNS looks ready")
	}
	return nil
}
