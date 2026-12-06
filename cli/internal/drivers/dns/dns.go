// Package dns is the small DNS client the cloud drivers use to write validation and alias records.
package dns

import (
	"context"
	"fmt"
	"os"
	"strings"
	"sync"
)

// DefaultTTL is the record TTL when none is given.
const DefaultTTL = 300

type RecordType string

const (
	CNAME RecordType = "CNAME"
	TXT   RecordType = "TXT"
	A     RecordType = "A"
	AAAA  RecordType = "AAAA"
)

// Record is a DNS record; Name is fully qualified without a trailing dot.
type Record struct {
	Name   string
	Type   RecordType
	Values []string
	// TTL in seconds; zero means DefaultTTL.
	TTL int
}

// Driver talks to one DNS provider for one zone.
type Driver interface {
	Upsert(ctx context.Context, record Record) error
	// Remove does nothing for a record that does not exist.
	Remove(ctx context.Context, name string, recordType RecordType) error
	// Get returns nil for a record that does not exist.
	Get(ctx context.Context, name string, recordType RecordType) (*Record, error)
}

// Options carry provider credentials to a Factory.
type Options struct {
	Token string
}

type Factory func(ctx context.Context, zone string, options Options) (Driver, error)

var (
	mu        sync.RWMutex
	factories = map[string]Factory{
		"aws":   newRoute53Driver,
		"gandi": newGandiDriver,
	}
)

// Register replaces the driver factory of a provider.
func Register(provider string, factory Factory) {
	mu.Lock()
	defer mu.Unlock()
	factories[provider] = factory
}

// Create builds the driver of a provider for a zone; CLOUDGEAR_DNS_DRIVER=memory selects an in-memory one.
func Create(ctx context.Context, provider, zone string, options Options) (Driver, error) {
	if os.Getenv("CLOUDGEAR_DNS_DRIVER") == "memory" {
		return NewMemoryDriver(zone), nil
	}
	mu.RLock()
	factory := factories[provider]
	mu.RUnlock()
	if factory == nil {
		return nil, fmt.Errorf("No DNS driver for provider %q; register one with Register()", provider)
	}
	return factory(ctx, zone, options)
}

// RelativeName returns the name relative to the zone, "@" for the apex.
func RelativeName(name, zone string) (string, error) {
	if name == zone {
		return "@", nil
	}
	if !strings.HasSuffix(name, "."+zone) {
		return "", fmt.Errorf("%q is not inside zone %q", name, zone)
	}
	return name[:len(name)-(len(zone)+1)], nil
}

func withTrailingDot(value string) string {
	if strings.HasSuffix(value, ".") {
		return value
	}
	return value + "."
}

func quoteTXT(value string) string {
	if len(value) >= 2 && strings.HasPrefix(value, `"`) && strings.HasSuffix(value, `"`) {
		return value
	}
	return `"` + strings.ReplaceAll(value, `"`, `\"`) + `"`
}
