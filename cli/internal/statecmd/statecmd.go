// Package statecmd is `cloudgear state`: look at, pull, push and unlock the remote state.
package statecmd

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/elaous/cloudgear/cli/internal/jsonx"
	"github.com/elaous/cloudgear/cli/internal/state"
	"github.com/elaous/cloudgear/cli/internal/statestore"
)

// Options are the flags and paths a state command uses.
type Options struct {
	Force   bool
	WorkDir string
	// StatePath is the local state.json.
	StatePath string
	From      string
	// Project and Provider are read from the config for `push`.
	Project, Provider string
}

const usage = "Usage: cloudgear state pull | push [--force] | unlock --force | show"

// UnsavedPrefix names the state files a run leaves when it could not store its state.
const UnsavedPrefix = "state.json.unsaved"

func relative(file string) string {
	if cwd, err := os.Getwd(); err == nil {
		if rel, err := filepath.Rel(cwd, file); err == nil && rel != "" {
			return rel
		}
	}
	return file
}

// entryCount is Object.keys(JSON.parse(text).entries ?? {}).length.
func entryCount(text string) int {
	v, err := jsonx.Parse(text)
	if err != nil {
		return 0
	}
	root, _ := v.(jsonx.Object)
	entries, _ := root.MustGet("entries").(jsonx.Object)
	return len(entries)
}

// Run is stateCommand; a nil store means no remote state is configured.
func Run(ctx context.Context, sub string, store *statestore.S3Store, options Options, out io.Writer) error {
	if sub != "pull" && sub != "push" && sub != "unlock" && sub != "show" {
		return errors.New(usage)
	}
	if store == nil {
		return errors.New("No remote state is configured; pass --state s3://<bucket>/<prefix> or set CLOUDGEAR_STATE")
	}
	say := func(format string, args ...any) { fmt.Fprintf(out, format+"\n", args...) }
	switch sub {
	case "pull":
		endpoints, err := store.Pull(ctx, options.WorkDir)
		if err != nil {
			return err
		}
		say("cloudgear: pulled state from %s -> %s", store.Describe(), relative(filepath.Join(options.WorkDir, "state.json")))
		if endpoints {
			say("cloudgear: pulled endpoints -> %s", relative(filepath.Join(options.WorkDir, "endpoints.json")))
		} else {
			say("cloudgear: the remote has no endpoints.json; the local one was removed")
		}
	case "push":
		source := options.From
		if source == "" {
			source = options.StatePath
		}
		raw, err := os.ReadFile(source)
		if errors.Is(err, os.ErrNotExist) {
			return fmt.Errorf("%s not found; there is no local state to push", relative(source))
		}
		if err != nil {
			return err
		}
		local, err := state.Parse(string(raw), relative(source), options.Project, options.Provider)
		if err != nil {
			return err
		}
		existing, err := store.ReadRemote(ctx)
		if err != nil {
			return err
		}
		if existing != nil && !options.Force {
			return fmt.Errorf("%s already holds state (%d entries); pass --force to overwrite it", store.Describe(), entryCount(existing.Text))
		}
		if err := store.Save(ctx, local); err != nil {
			return err
		}
		replaced := ""
		if existing != nil {
			replaced = " (replaced the existing remote state)"
		}
		say("cloudgear: pushed %d entries to %s%s", len(local.Entries), store.Describe(), replaced)
		endpointsFile := filepath.Join(options.WorkDir, "endpoints.json")
		if data, err := os.ReadFile(endpointsFile); err == nil {
			text := string(data)
			if err := store.SaveEndpoints(ctx, &text); err != nil {
				return err
			}
			say("cloudgear: pushed endpoints.json")
		}
		if options.From != "" && sameDir(filepath.Dir(options.From), options.WorkDir) && strings.HasPrefix(filepath.Base(options.From), UnsavedPrefix+".") {
			_ = os.Remove(options.From)
			say("cloudgear: removed %s", relative(options.From))
		}
	case "unlock":
		info, held, err := store.ReadLock(ctx)
		if err != nil {
			return err
		}
		if !held {
			say("cloudgear: %s is not locked", store.Describe())
			return nil
		}
		say("cloudgear: lock held by %s", statestore.DescribeLock(info))
		if !options.Force {
			return errors.New("Refusing to remove the lock without --force; make sure that run is no longer running, then run cloudgear state unlock --force")
		}
		if _, err := store.ForceUnlock(ctx); err != nil {
			return err
		}
		say("cloudgear: lock removed")
	case "show":
		say("location: %s", store.Describe())
		remote, err := store.ReadRemote(ctx)
		if err != nil {
			return err
		}
		if remote != nil {
			say("entries:  %d", entryCount(remote.Text))
			say("version:  %s", remote.ETag)
		} else {
			say("state:    none yet")
		}
		info, held, err := store.ReadLock(ctx)
		if err != nil {
			return err
		}
		if held {
			say("locked:   yes, by %s", statestore.DescribeLock(info))
		} else {
			say("locked:   no")
		}
	}
	return nil
}

func sameDir(a, b string) bool {
	x, err1 := filepath.Abs(a)
	y, err2 := filepath.Abs(b)
	return err1 == nil && err2 == nil && x == y
}
