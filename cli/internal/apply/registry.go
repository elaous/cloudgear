package apply

import (
	"context"
	"fmt"
	"sync"

	"github.com/elaous/cloudgear/cli/internal/config"
)

// Env is what a provider needs to build its drivers.
type Env struct {
	Config *config.Config
	// ConfigDir is the directory of the config file; site directories and bundles are relative to it.
	ConfigDir string
	// Region is the --region flag; the provider falls back to its own environment variables.
	Region string
	// Environment, Author and ExtraTags feed the tags or labels a driver puts on what it creates.
	Environment, Author string
	ExtraTags           map[string]string
	Log                 func(string)
}

// Factory builds the drivers of one provider. Credentials are read when the first call is made.
type Factory func(ctx context.Context, env Env) (Drivers, error)

var (
	mu        sync.Mutex
	factories = map[string]Factory{}
)

// Register makes a provider's drivers available to the apply and destroy commands.
func Register(provider string, factory Factory) {
	mu.Lock()
	defer mu.Unlock()
	factories[provider] = factory
}

// BuildDrivers collects the drivers of every provider the actions need.
func BuildDrivers(ctx context.Context, providers []string, env Env) (Drivers, error) {
	all := Drivers{}
	for _, provider := range providers {
		mu.Lock()
		factory := factories[provider]
		mu.Unlock()
		if factory == nil {
			return nil, fmt.Errorf(`Provider "%s" has no deploy drivers yet; the config can be planned but not applied`, provider)
		}
		drivers, err := factory(ctx, env)
		if err != nil {
			return nil, err
		}
		for typ, d := range drivers {
			all[typ] = d
		}
	}
	return all, nil
}
