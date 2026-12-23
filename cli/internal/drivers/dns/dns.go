// Package dns is the small DNS client the cloud drivers use to write validation and alias records.
package dns

import (
	"context"
	"fmt"
	"os"
	"strings"
	"sync"
)

const DefaultTTL = 300

type RecordType string

const (
	CNAME RecordType = "CNAME"
	TXT   RecordType = "TXT"
	A     RecordType = "A"
	AAAA  RecordType = "AAAA"
)

type Record struct {
	Name   string
	Type   RecordType
	Values []string
	TTL    int
}

type Driver interface {
	Upsert(ctx context.Context, record Record) error
	Remove(ctx context.Context, name string, recordType RecordType) error
	Get(ctx context.Context, name string, recordType RecordType) (*Record, error)
}

type Options struct {
	Token string
}

type Factory func(ctx context.Context, zone string, options Options) (Driver, error)

var (
	mu        sync.RWMutex
	factories = map[string]Factory{
		"aws":    newRoute53Driver,
		"gandi":  newGandiDriver,
		"vercel": newVercelDriver,
	}
)

func Register(provider string, factory Factory) {
	mu.Lock()
	defer mu.Unlock()
	factories[provider] = factory
}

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

func SameTarget(a, b string) bool {
	normalize := func(v string) string { return strings.TrimSuffix(strings.ToLower(strings.TrimSpace(v)), ".") }
	return normalize(a) == normalize(b)
}
