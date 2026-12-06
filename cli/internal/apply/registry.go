package apply

import (
	"context"
	"fmt"
	"sync"

	"github.com/elaous/cloudgear/cli/internal/config"
)

// Env is what a provider needs to build drivers.
type Env struct {
	Config *config.Config
	// ConfigDir anchors site directories and bundle paths.
	ConfigDir string
	// Region is the --region flag.
	Region              string
	Environment, Author string
	ExtraTags           map[string]string
	Log                 func(string)
}

// Factory builds one provider's drivers.
type Factory func(ctx context.Context, env Env) (Drivers, error)

var (
	mu        sync.Mutex
	factories = map[string]Factory{}
)

// Register makes a provider's drivers available to apply and destroy.
func Register(provider string, factory Factory) {
	mu.Lock()
	defer mu.Unlock()
	factories[provider] = factory
}

// BuildDrivers collects the drivers of the given providers.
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
