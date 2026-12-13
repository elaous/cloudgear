package secrets

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"

	"github.com/elaous/cloudgear/cli/internal/config"
)

// Group is the secrets that share a service, region, key and path.
type Group struct {
	Key, Service, Region, KMSKey, Path string
	// Names is in the order the config declares them.
	Names   []string
	Aliases map[string]string
	All     bool
}

func (g *Group) hasName(name string) bool {
	for _, n := range g.Names {
		if n == name {
			return true
		}
	}
	return false
}

func (g *Group) addName(name string) {
	if !g.hasName(name) {
		g.Names = append(g.Names, name)
	}
}

var limits = map[string]int{"ssm": 4096, "secretsmanager": 65536}

// Groups lists the secrets the functions and DNS tokens read, sorted by group key.
func Groups(cfg *config.Config) []*Group {
	found := map[string]*Group{}
	var order []*Group
	group := func(ref config.SecretRef) *Group {
		key := fmt.Sprintf("%s|%s|%s|%s", ref.Service, ref.Region, ref.KMSKey, ref.Path)
		if g, ok := found[key]; ok {
			return g
		}
		g := &Group{Key: key, Service: ref.Service, Region: ref.Region, KMSKey: ref.KMSKey, Path: ref.Path, Aliases: map[string]string{}}
		found[key] = g
		order = append(order, g)
		return g
	}
	for _, fn := range cfg.Function {
		for _, binding := range fn.Secret {
			g := group(binding.SecretRef)
			if binding.All {
				g.All = true
				continue
			}
			g.addName(binding.Name)
			if binding.Env != "" && binding.Env != binding.Name {
				g.Aliases[binding.Name] = binding.Env
			}
		}
	}
	for _, certificate := range cfg.Certificate {
		if token := certificate.DNS.Token; token != nil {
			group(*token).addName(token.Name)
		}
	}
	sort.SliceStable(order, func(i, j int) bool { return order[i].Key < order[j].Key })
	return order
}

// Region is the region secrets are read in: the config's, the flag, then the environment.
func Region(cfg *config.Config, flag string) string {
	for _, region := range []string{cfg.Region, flag, os.Getenv("AWS_REGION"), os.Getenv("AWS_DEFAULT_REGION")} {
		if region != "" {
			return region
		}
	}
	return ""
}

func open(ctx context.Context, g *Group, region string) (Store, error) {
	if g.Region != "" {
		region = g.Region
	}
	return Open(ctx, g.Service, region, g.KMSKey)
}

// SetOptions narrows what Set stores.
type SetOptions struct {
	Region string
	// Only is the one secret to store.
	Only string
	// All also stores undeclared names under the only declared path, or under Path.
	All  bool
	Path string
}

type Written struct {
	Path  string
	Names []string
}

type SetResult struct {
	Written    []Written
	Missing    []string
	Undeclared []string
	Empty      []string
}

// Set stores the declared secrets found in values. keys is the order values were read in.
func Set(ctx context.Context, cfg *config.Config, values map[string]string, keys []string, options SetOptions) (SetResult, error) {
	var groups []*Group
	for _, g := range Groups(cfg) {
		if options.Path == "" || g.Path == options.Path {
			groups = append(groups, g)
		}
	}
	if options.Path != "" && len(groups) == 0 {
		return SetResult{}, fmt.Errorf("No secrets are declared under %s", options.Path)
	}
	var result SetResult
	declared := map[string]bool{}
	wanted := map[string][]*Group{}
	var wantedOrder []string
	for _, g := range groups {
		for _, name := range g.Names {
			if _, seen := wanted[name]; !seen {
				wantedOrder = append(wantedOrder, name)
			}
			wanted[name] = append(wanted[name], g)
		}
	}
	for _, name := range wantedOrder {
		declared[name] = true
		for _, g := range wanted[name] {
			if alias, ok := g.Aliases[name]; ok {
				declared[alias] = true
			}
		}
	}

	valueFor := func(g *Group, name string) (string, bool) {
		if v, ok := values[name]; ok {
			return v, true
		}
		v, ok := values[g.Aliases[name]]
		return v, ok && g.Aliases[name] != ""
	}
	writes := map[*Group][]string{}
	var writeOrder []*Group
	queue := func(g *Group, name string) error {
		value, ok := valueFor(g, name)
		if !ok {
			result.Missing = append(result.Missing, g.Path+"/"+name)
			return nil
		}
		if value == "" {
			result.Empty = append(result.Empty, name)
			return nil
		}
		if limit, known := limits[g.Service]; known && len(value) > limit {
			return fmt.Errorf("%s is longer than the %d bytes %s stores", name, limit, g.Service)
		}
		if _, seen := writes[g]; !seen {
			writeOrder = append(writeOrder, g)
		}
		writes[g] = append(writes[g], name)
		return nil
	}
	for _, name := range wantedOrder {
		if options.Only != "" && name != options.Only {
			continue
		}
		for _, g := range wanted[name] {
			if err := queue(g, name); err != nil {
				return SetResult{}, err
			}
		}
	}
	if options.Only != "" {
		if _, ok := wanted[options.Only]; !ok {
			return SetResult{}, fmt.Errorf("No function or DNS declaration reads %s", options.Only)
		}
	} else {
		var rest []string
		for _, name := range keys {
			if !declared[name] {
				rest = append(rest, name)
			}
		}
		if options.All {
			var target *Group
			if len(groups) == 1 {
				target = groups[0]
			} else {
				for _, g := range groups {
					if g.Path == options.Path {
						target = g
						break
					}
				}
			}
			if target == nil {
				return SetResult{}, errors.New("--all needs --path when the app declares more than one path")
			}
			for _, name := range rest {
				if err := queue(target, name); err != nil {
					return SetResult{}, err
				}
			}
		} else {
			result.Undeclared = append(result.Undeclared, rest...)
		}
	}
	for _, g := range writeOrder {
		store, err := open(ctx, g, options.Region)
		if err != nil {
			return SetResult{}, err
		}
		names := writes[g]
		for _, name := range names {
			value, _ := valueFor(g, name)
			if err := store.Put(ctx, g.Path+"/"+name, value); err != nil {
				return SetResult{}, err
			}
		}
		sorted := append([]string(nil), names...)
		sort.Strings(sorted)
		result.Written = append(result.Written, Written{Path: g.Path, Names: sorted})
	}
	if options.Only != "" {
		var kept []string
		for _, m := range result.Missing {
			if strings.HasSuffix(m, "/"+options.Only) {
				kept = append(kept, m)
			}
		}
		result.Missing = kept
	}
	return result, nil
}

// GroupStatus says which of a group's secrets are stored.
type GroupStatus struct {
	Group                    *Group
	Present, Missing, Unused []string
}

// Status looks each group up in its store.
func Status(ctx context.Context, cfg *config.Config, region string) ([]GroupStatus, error) {
	groups := Groups(cfg)
	var statuses []GroupStatus
	for _, group := range groups {
		declaredHere := map[string]bool{}
		allHere := false
		for _, g := range groups {
			if g.Path != group.Path {
				continue
			}
			allHere = allHere || g.All
			for _, name := range g.Names {
				declaredHere[name] = true
			}
		}
		store, err := open(ctx, group, region)
		if err != nil {
			return nil, err
		}
		full, err := store.Names(ctx, group.Path)
		if err != nil {
			return nil, err
		}
		stored := map[string]bool{}
		var storedNames []string
		for _, name := range full {
			short := name[min(len(name), len(group.Path)+1):]
			stored[short] = true
			storedNames = append(storedNames, short)
		}
		status := GroupStatus{Group: group}
		if group.All {
			status.Present = append(status.Present, storedNames...)
		}
		for _, name := range group.Names {
			switch {
			case stored[name]:
				if !group.All {
					status.Present = append(status.Present, name)
				}
			default:
				status.Missing = append(status.Missing, name)
			}
		}
		if !allHere {
			for _, name := range storedNames {
				if !declaredHere[name] {
					status.Unused = append(status.Unused, name)
				}
			}
		}
		sort.Strings(status.Present)
		sort.Strings(status.Missing)
		sort.Strings(status.Unused)
		statuses = append(statuses, status)
	}
	return statuses, nil
}

const skipHint = "Pass --skip-env-check to deploy anyway."

// CheckEnvironment refuses a deploy while a secret the functions need is not stored.
func CheckEnvironment(ctx context.Context, cfg *config.Config, flagRegion string) error {
	if len(Groups(cfg)) == 0 {
		return nil
	}
	fromEnvironment := map[string]bool{}
	for _, certificate := range cfg.Certificate {
		if token := certificate.DNS.Token; token != nil {
			if _, set := os.LookupEnv(token.Name); set {
				fromEnvironment[token.Path+"/"+token.Name] = true
			}
		}
	}
	statuses, err := Status(ctx, cfg, Region(cfg, flagRegion))
	if err != nil {
		return fmt.Errorf("Could not check that the secrets are stored (%s); the deploying identity needs list access to the secret store.\n%s", err, skipHint)
	}
	var absent []string
	for _, status := range statuses {
		for _, name := range status.Missing {
			if full := status.Group.Path + "/" + name; !fromEnvironment[full] {
				absent = append(absent, full)
			}
		}
	}
	if len(absent) > 0 {
		return fmt.Errorf("Secrets the functions need are not stored: %s\nStore them with `cloudgear secrets set`. %s", strings.Join(absent, ", "), skipHint)
	}
	return nil
}

// CheckEnvFileIgnored refuses env files that git tracks or does not ignore.
func CheckEnvFileIgnored(file string, allowUnignored bool) error {
	abs, err := filepath.Abs(file)
	if err != nil {
		return err
	}
	dir, name := filepath.Dir(abs), filepath.Base(abs)
	git := func(args ...string) *exec.Cmd {
		cmd := exec.Command("git", append([]string{"-c", "core.fsmonitor="}, args...)...)
		cmd.Dir = dir
		return cmd
	}
	var exit *exec.ExitError
	err = git("ls-files", "--error-unmatch", "--", name).Run()
	if err == nil {
		return fmt.Errorf("%s is tracked by git; remove it from the repository (git rm --cached) before loading secrets from it", file)
	}
	if !errors.As(err, &exit) {
		return fmt.Errorf("could not ask git about %s: %w", file, err)
	}
	exit = nil
	err = git("check-ignore", "-q", "--", name).Run()
	if err != nil && !errors.As(err, &exit) {
		return fmt.Errorf("could not ask git about %s: %w", file, err)
	}
	if exit != nil && exit.ExitCode() == 1 && !allowUnignored {
		return fmt.Errorf("%s is not ignored by git; add it to .gitignore (for example `.env*`), or pass --allow-unignored", file)
	}
	return nil
}
