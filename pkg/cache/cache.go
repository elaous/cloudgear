// Package cache locates a cache that cloudgear created: "host:port" in CLOUDGEAR_CACHE_<NAME>.
// The cache speaks the Redis protocol (valkey, redis) or memcached; use the client of your choice.
package cache

import (
	"fmt"
	"os"
	"regexp"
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
)

// Cache is a handle on a cache; it does nothing until it is used.
type Cache struct {
	provider string
	name     string
}

// New checks the declaration the way the TypeScript Cache does.
func New(provider, name string) (*Cache, error) {
	if provider != "aws" {
		return nil, fmt.Errorf("Cache provider %q is not supported yet (supported: aws)", provider)
	}
	if !cacheName.MatchString(name) {
		return nil, fmt.Errorf(`Invalid cache name %q; start with a letter and use up to 39 letters, digits, "_" or "-"`, name)
	}
	return &Cache{provider: provider, name: name}, nil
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
	if err != nil {
		return "", 0, fmt.Errorf("%s is %q; expected host:port", EnvVarFor(c.name), location)
	}
	return location[:cut], port, nil
}
