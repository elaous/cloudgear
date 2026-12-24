package main

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/elaous/cloudgear/cli/internal/apply"
	"github.com/elaous/cloudgear/cli/internal/config"
	"github.com/elaous/cloudgear/cli/internal/debuglog"
	"github.com/elaous/cloudgear/cli/internal/dnscheck"
	"github.com/elaous/cloudgear/cli/internal/jsonx"
	"github.com/elaous/cloudgear/cli/internal/permissions"
	"github.com/elaous/cloudgear/cli/internal/plan"
	"github.com/elaous/cloudgear/cli/internal/providers"
	"github.com/elaous/cloudgear/cli/internal/secrets"
	"github.com/elaous/cloudgear/cli/internal/state"
	"github.com/elaous/cloudgear/cli/internal/statestore"
)

const unsavedPrefix = "state.json.unsaved"

func findUnsavedStates(dir string) []string {
	entries, _ := os.ReadDir(dir)
	var found []string
	for _, e := range entries {
		name := e.Name()
		if strings.HasPrefix(name, unsavedPrefix+".") && !strings.HasSuffix(name, ".tmp") {
			found = append(found, filepath.Join(dir, name))
		}
	}
	sort.Strings(found)
	return found
}

func assertNoUnsavedState(dir string, ignore bool) error {
	found := findUnsavedStates(dir)
	if len(found) == 0 || ignore {
		return nil
	}
	return fmt.Errorf("%s holds state that was never stored. Run `cloudgear state push --force --from %s` (it is removed once pushed), or pass --ignore-unsaved to go on without it", shown(found[0]), shown(found[0]))
}

func shown(path string) string {
	if cwd, err := os.Getwd(); err == nil {
		if rel, err := filepath.Rel(cwd, path); err == nil && !strings.HasPrefix(rel, "..") {
			return rel
		}
	}
	return path
}

func uniqueUnsavedFile(dir string) string {
	stamp := strings.NewReplacer("-", "", ":", "", ".", "").Replace(time.Now().UTC().Format("2006-01-02T15:04:05.000Z"))
	target := filepath.Join(dir, unsavedPrefix+"."+stamp)
	for n := 1; ; n++ {
		if _, err := os.Stat(target); err != nil {
			return target
		}
		target = filepath.Join(dir, fmt.Sprintf("%s.%s-%d", unsavedPrefix, stamp, n))
	}
}

// saver falls back to a local unsaved file when the remote save fails.
func saver(ctx context.Context, remote *statestore.S3Store, local statestore.LocalStore, dir string) func(*state.State) error {
	return func(st *state.State) error {
		if remote == nil {
			return local.Save(st)
		}
		err := remote.Save(context.WithoutCancel(ctx), st)
		if err == nil {
			return nil
		}
		file := uniqueUnsavedFile(dir)
		if os.MkdirAll(dir, 0o755) == nil && state.WriteFileAtomic(file, state.Serialize(st)) == nil {
			return fmt.Errorf("%w\nThe state could not be saved to %s. What this run recorded so far is in %s. Inspect it, then run `cloudgear state push --force --from %s` with the same --state. Do NOT run apply again before that: resources created by this run are missing from the remote state", err, remote.Describe(), shown(file), shown(file))
		}
		return fmt.Errorf("%w\nThe state could not be saved to %s and %s could not be written either", err, remote.Describe(), shown(file))
	}
}

func ask(ctx context.Context, question string) bool {
	if ctx.Err() != nil {
		return false
	}
	fmt.Print(question)
	line, _ := bufio.NewReader(os.Stdin).ReadString('\n')
	return ctx.Err() == nil && strings.HasPrefix(strings.ToLower(strings.TrimSpace(line)), "y")
}

func gitUserName(dir string) string {
	cmd := exec.Command("git", "-c", "core.fsmonitor=", "config", "user.name")
	cmd.Dir = dir
	out, err := cmd.Output()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
}

func parseExtraTags(pairs []string) (map[string]string, error) {
	extra := map[string]string{}
	for _, pair := range pairs {
		at := strings.Index(pair, "=")
		if at < 1 {
			return nil, fmt.Errorf(`--tag expects key=value, got "%s"`, pair)
		}
		extra[pair[:at]] = pair[at+1:]
	}
	return extra, nil
}

func writeEndpoints(cfg *config.Config, st *state.State, workDir string, remote *statestore.S3Store) error {
	file := filepath.Join(workDir, "endpoints.json")
	doc := apply.Endpoints(cfg, st)
	var text *string
	if doc != nil {
		s := jsonx.Marshal(doc) + "\n"
		text = &s
		if err := os.MkdirAll(workDir, 0o755); err != nil {
			return err
		}
		if err := os.WriteFile(file, []byte(s), 0o644); err != nil {
			return err
		}
		fmt.Printf("cloudgear: endpoints -> %s\n", shown(file))
	} else {
		_ = os.Remove(file)
		fmt.Println("cloudgear: no deployed endpoints")
	}
	if remote != nil {
		if err := remote.SaveEndpoints(context.Background(), text); err != nil {
			fmt.Fprintf(os.Stderr, "warning: endpoints were not stored at %s: %s\n", remote.Describe(), err)
		}
	}
	return nil
}

func printDeployed(st *state.State) {
	for _, e := range st.Entries {
		out := func(key string) string { s, _ := e.Outputs.MustGet(key).(jsonx.String); return string(s) }
		switch {
		case e.Type == "@aws.ApiGateway" && out("url") != "":
			fmt.Printf("cloudgear: api %s (%s)\n", out("url"), out("domain_name"))
		case e.Type == "@gcp.ApiGateway" && out("url") != "":
			fmt.Printf("cloudgear: api %s (gateway %s)\n", out("url"), out("gateway_id"))
		case e.Type == "@gcp.CloudCdn" && out("address") != "":
			fmt.Printf("cloudgear: site %s (address %s; HTTPS works once the certificate is active and the load balancer has propagated)\n", out("url"), out("address"))
		case e.Type == "@aws.CloudFront" && out("domain_name") != "":
			status := "still deploying"
			if out("status") == "Deployed" {
				status = "live"
			}
			fmt.Printf("cloudgear: site https://%s (%s; distribution %s, %s)\n", e.Name, status, out("id"), out("domain_name"))
		}
	}
}

// driverEnv is what providers need to build drivers: the tags, region and logging of a run.
func driverEnv(opts options, cfg *config.Config, configPath string) (apply.Env, error) {
	extra, err := parseExtraTags(opts.tags)
	if err != nil {
		return apply.Env{}, err
	}
	author := opts.author
	if author == "" {
		if author = gitUserName(filepath.Dir(configPath)); author == "" {
			author = os.Getenv("USER")
		}
	}
	logf := func(message string) { fmt.Printf("cloudgear: %s\n", message) }
	return apply.Env{Config: cfg, ConfigDir: filepath.Dir(configPath), Region: opts.region, Environment: opts.envName, Author: author, ExtraTags: extra, Log: logf}, nil
}

func runApply(opts options, command string) (err error) {
	configPath, err := filepath.Abs(opts.config)
	if err != nil {
		return err
	}
	workDir := filepath.Join(filepath.Dir(configPath), ".cloudgear")
	statePath := filepath.Join(workDir, "state.json")
	var remote *statestore.S3Store
	ctx := context.Background()
	if url := stateLocation(opts.state); url != "" {
		if remote, err = openS3Store(ctx, url, statePath); err != nil {
			return err
		}
	}
	handle, err := statestore.Hold(remote, statestore.LockRequest{Command: command}, statestore.HoldOptions{})
	if err != nil {
		return err
	}
	defer handle.Release()
	cfg, err := readConfig(configPath)
	if err != nil {
		return err
	}
	local := statestore.LocalStore{File: statePath}
	var st *state.State
	if remote != nil {
		if st, _, err = remote.Load(ctx, cfg.Project, cfg.Provider); err != nil {
			return err
		}
		if remote.UnpushedLocalEntries > 0 && !opts.allowEmptyRemote {
			return fmt.Errorf("The local state holds %d entries but %s holds none, so this would plan to create everything again. Run `cloudgear state push` to upload the local state, or pass --allow-empty-remote to start from an empty state", remote.UnpushedLocalEntries, remote.Describe())
		}
	} else if st, err = local.Load(cfg.Project, cfg.Provider); err != nil {
		return err
	}
	if err := assertNoUnsavedState(workDir, opts.ignoreUnsaved); err != nil {
		return err
	}
	target := cfg
	if command == "destroy" {
		cleared := *cfg
		cleared.Resource, cleared.Function, cleared.Certificate, cleared.CDN, cleared.API = nil, nil, nil, nil, nil
		target = &cleared
	}
	actions, err := plan.Plan(target, st)
	if err == nil {
		actions, err = plan.WithSiteChanges(actions, filepath.Dir(configPath))
	}
	var unsupported *plan.Unsupported
	if errors.As(err, &unsupported) {
		return fmt.Errorf("this config needs something the Go CLI's planner does not support yet (%s)", unsupported.What)
	}
	if err != nil {
		return err
	}
	fmt.Println(plan.Format(actions))
	if opts.permissions {
		text, err := permissions.Format(actions)
		if err != nil {
			return err
		}
		if text != "" {
			fmt.Printf("\n%s\n", text)
		}
	}
	if command == "apply" && len(cfg.Function) > 0 && !opts.skipEnvCheck {
		if err := secrets.CheckEnvironment(ctx, cfg, opts.region); err != nil {
			return err
		}
	}
	changes := plan.HasChanges(actions)
	if command == "apply" && changes && !opts.skipDNSCheck && !fakeDrivers() {
		check := dnscheck.Run(ctx, actions, dnscheck.SystemLookup(opts.dnsServer))
		for _, u := range check.Unchecked {
			fmt.Fprintf(os.Stderr, "warning: %s\n", u)
		}
		if len(check.Problems) > 0 {
			lines := make([]string, len(check.Problems))
			for i, p := range check.Problems {
				lines[i] = "  - " + p
			}
			return fmt.Errorf("The DNS check found problems:\n%s\nPass --skip-dns-check to deploy anyway.", strings.Join(lines, "\n"))
		}
	}
	if !changes {
		fmt.Println("\nNo changes.")
		return writeEndpoints(cfg, st, workDir, remote)
	}
	if !opts.autoApprove && !ask(handle.Context, fmt.Sprintf("\nDo you want to %s? [y/N] ", command)) {
		fmt.Println("Cancelled.")
		return nil
	}
	defer func() {
		if werr := writeEndpoints(cfg, st, workDir, remote); err == nil {
			err = werr
		}
	}()
	needed, err := apply.ProvidersNeeded(actions, providers.ProviderOfType)
	if err != nil {
		return err
	}
	env, err := driverEnv(opts, cfg, configPath)
	if err != nil {
		return err
	}
	drivers, err := apply.BuildDrivers(handle.Context, needed, env)
	if err != nil {
		return err
	}
	if err := apply.Run(handle.Context, actions, st, drivers, apply.Options{Save: saver(handle.Context, remote, local, workDir), Log: env.Log, Debug: debuglog.Stderr()}); err != nil {
		return err
	}
	fmt.Printf("cloudgear: %s complete\n", command)
	if command == "apply" {
		printDeployed(st)
	}
	return nil
}
