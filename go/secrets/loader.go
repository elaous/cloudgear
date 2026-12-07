package secrets

import (
	"context"
	"fmt"
	"os"
	"sort"
	"strings"
	"sync"
)

// Binding maps a stored secret, or every secret under a path, to an environment variable.
type Binding struct {
	Provider string
	Service  string
	Region   string
	Path     string
	Name     string
	Env      string
	All      bool
}

var (
	hydratedMu sync.Mutex
	hydrated   = map[string]string{}
)

func markHydrated(env, full string) {
	hydratedMu.Lock()
	defer hydratedMu.Unlock()
	hydrated[env] = full
}

// hydratedMatches is true unless the variable was filled from another stored name.
func hydratedMatches(env, full string) bool {
	hydratedMu.Lock()
	defer hydratedMu.Unlock()
	from, ok := hydrated[env]
	return !ok || from == full
}

// Env names the environment variables a path fills: variable name to secret name.
func (p *Path) Env(names map[string]string) ([]Binding, error) {
	keys := make([]string, 0, len(names))
	for env := range names {
		keys = append(keys, env)
	}
	sort.Strings(keys)
	bindings := make([]Binding, 0, len(keys))
	for _, env := range keys {
		if err := CheckEnvName(env); err != nil {
			return nil, err
		}
		if err := CheckName(names[env]); err != nil {
			return nil, err
		}
		bindings = append(bindings, Binding{Provider: p.store.provider, Service: p.store.service, Region: p.store.region, Path: p.prefix, Name: names[env], Env: env, All: p.all})
	}
	return bindings, nil
}

// Loader fills the environment from the bindings without overwriting variables already set.
// The returned function runs once; a failure is retried on the next call.
// Factories override the driver of a service.
func Loader(bindings []Binding, factories map[string]DriverFactory) func(context.Context) error {
	var (
		mu   sync.Mutex
		done bool
	)
	return func(ctx context.Context) error {
		mu.Lock()
		defer mu.Unlock()
		if done {
			return nil
		}
		if err := hydrate(ctx, bindings, factories); err != nil {
			return err
		}
		done = true
		return nil
	}
}

func hydrate(ctx context.Context, bindings []Binding, factories map[string]DriverFactory) error {
	var order []string
	groups := map[string][]Binding{}
	for _, binding := range bindings {
		key := binding.Provider + "/" + binding.Service + "/" + binding.Region
		if _, seen := groups[key]; !seen {
			order = append(order, key)
		}
		groups[key] = append(groups[key], binding)
	}
	var missing []string
	for _, key := range order {
		group := groups[key]
		first := group[0]
		options := DriverOptions{Service: first.Service, Region: first.Region}
		var (
			driver Driver
			err    error
		)
		if factory := factories[first.Service]; factory != nil {
			driver, err = factory(ctx, options)
		} else {
			driver, err = createDriver(ctx, first.Provider, options)
		}
		if err != nil {
			return err
		}
		var wanted []Binding
		var names []string
		seen := map[string]bool{}
		for _, binding := range group {
			if _, set := os.LookupEnv(binding.Env); binding.All || set {
				continue
			}
			wanted = append(wanted, binding)
			if full := binding.Path + "/" + binding.Name; !seen[full] {
				seen[full] = true
				names = append(names, full)
			}
		}
		found := map[string]string{}
		if len(names) > 0 {
			if found, err = driver.GetMany(ctx, names); err != nil {
				return err
			}
		}
		for _, binding := range wanted {
			full := binding.Path + "/" + binding.Name
			value, ok := found[full]
			if !ok {
				missing = append(missing, full)
				continue
			}
			markHydrated(binding.Env, full)
			if err := os.Setenv(binding.Env, value); err != nil {
				return err
			}
		}
		listed := map[string]bool{}
		for _, binding := range group {
			if !binding.All || listed[binding.Path] {
				continue
			}
			listed[binding.Path] = true
			values, err := driver.List(ctx, binding.Path)
			if err != nil {
				return err
			}
			for name, value := range values {
				env := strings.TrimPrefix(name, binding.Path+"/")
				if _, set := os.LookupEnv(env); envName.MatchString(env) && !set {
					markHydrated(env, name)
					if err := os.Setenv(env, value); err != nil {
						return err
					}
				}
			}
		}
	}
	if len(missing) > 0 {
		return fmt.Errorf("Secrets not found: %s; set them with `cloudgear secrets set`", strings.Join(missing, ", "))
	}
	return nil
}
