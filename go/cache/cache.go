// Package cache locates a cache that cloudgear created: "host:port" in CLOUDGEAR_CACHE_<NAME>.
// The cache speaks the Redis protocol (valkey, redis) or memcached; use the client of your choice.
package cache

import (
	"fmt"
	"os"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// Engines and sizes a cache may declare.
var (
	Engines = []string{"valkey", "redis", "memcached"}
	Sizes   = []string{"micro", "small", "medium"}
)

var (
	cacheName       = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_-]{0,38}$`)
	nonAlphanumeric = regexp.MustCompile(`[^A-Z0-9]`)
	digitsOnly      = regexp.MustCompile(`^[0-9]+$`)
)

const maxPort = 65535

// Defaults of the declaration options.
const (
	DefaultEngine = "valkey"
	DefaultSize   = "micro"
)

// Option declares a cache option.
type Option func(*Cache)

// WithEngine sets the engine: valkey (default), redis or memcached.
func WithEngine(engine string) Option { return func(c *Cache) { c.engine = engine } }

// WithSize sets the node size: micro (default), small or medium.
func WithSize(size string) Option { return func(c *Cache) { c.size = size } }

// Cache is a handle on a cache; it does nothing until it is used.
type Cache struct {
	provider string
	name     string
	engine   string
	size     string
}

// Engine is the declared engine, valkey when none was given.
func (c *Cache) Engine() string { return c.engine }

// Size is the declared node size, micro when none was given.
func (c *Cache) Size() string { return c.size }

// New checks the declaration the way the TypeScript Cache does.
func New(provider, name string, options ...Option) (*Cache, error) {
	if provider != "aws" {
		return nil, fmt.Errorf("Cache provider %q is not supported yet (supported: aws)", provider)
	}
	if !cacheName.MatchString(name) {
		return nil, fmt.Errorf(`Invalid cache name %q; start with a letter and use up to 39 letters, digits, "_" or "-"`, name)
	}
	c := &Cache{provider: provider, name: name, engine: DefaultEngine, size: DefaultSize}
	for _, option := range options {
		option(c)
	}
	if !slices.Contains(Engines, c.engine) {
		return nil, fmt.Errorf("Unsupported cache engine %q (supported: %s)", c.engine, strings.Join(Engines, ", "))
	}
	if !slices.Contains(Sizes, c.size) {
		return nil, fmt.Errorf("Unsupported cache size %q (supported: %s)", c.size, strings.Join(Sizes, ", "))
	}
	return c, nil
}

// EnvVarFor is the variable that holds the address of a cache.
func EnvVarFor(name string) string {
	return "CLOUDGEAR_CACHE_" + nonAlphanumeric.ReplaceAllString(strings.ToUpper(name), "_")
}

// Location is "host:port"; cloudgear sets it in functions that use the cache.
func (c *Cache) Location() (string, error) {
	value := os.Getenv(EnvVarFor(c.name))
	if value == "" {
		return "", fmt.Errorf("%s is not set; cloudgear sets it in deployed functions that use cache %q", EnvVarFor(c.name), c.name)
	}
	return value, nil
}

// Host is the address without the port.
func (c *Cache) Host() (string, error) {
	host, _, err := c.split()
	return host, err
}

// Port is the port of the address.
func (c *Cache) Port() (int, error) {
	_, port, err := c.split()
	return port, err
}

func (c *Cache) split() (string, int, error) {
	location, err := c.Location()
	if err != nil {
		return "", 0, err
	}
	cut := strings.LastIndex(location, ":")
	if cut < 0 {
		return "", 0, fmt.Errorf("%s is %q; expected host:port", EnvVarFor(c.name), location)
	}
	port, err := strconv.Atoi(location[cut+1:])
	if err != nil || port < 0 || port > maxPort || !digitsOnly.MatchString(location[cut+1:]) {
		return "", 0, fmt.Errorf("%s is %q; expected host:port", EnvVarFor(c.name), location)
	}
	return location[:cut], port, nil
}
