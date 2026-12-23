// Package dns manages DNS records for a domain; it behaves like the TypeScript @cloudgear/dns DNS class.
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

// RecordType is a DNS record type.
type RecordType string

// The record types a Driver handles.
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
	Get(ctx context.Context, name string, recordType RecordType) (*Record, error)
}

// DriverOptions carry provider credentials to a DriverFactory.
type DriverOptions struct {
	Token string
}

// DriverFactory builds a Driver for a zone.
type DriverFactory func(ctx context.Context, zone string, options DriverOptions) (Driver, error)

var (
	factoryMu sync.RWMutex
	factories = map[string]DriverFactory{
		"aws":    newRoute53Driver,
		"gandi":  newGandiDriver,
		"vercel": newVercelDriver,
	}
)

// RegisterDriver replaces the driver factory of a provider.
func RegisterDriver(provider string, factory DriverFactory) {
	factoryMu.Lock()
	defer factoryMu.Unlock()
	factories[provider] = factory
}

func createDriver(ctx context.Context, provider, zone string, options DriverOptions) (Driver, error) {
	if os.Getenv("CLOUDGEAR_DNS_DRIVER") == "memory" {
		return NewMemoryDriver(zone), nil
	}
	factoryMu.RLock()
	factory := factories[provider]
	factoryMu.RUnlock()
	if factory == nil {
		return nil, fmt.Errorf("No DNS driver for provider %q; register one with RegisterDriver()", provider)
	}
	return factory(ctx, zone, options)
}

// TokenSource supplies a secret, such as a Gandi token, when the driver is first needed.
type TokenSource func(ctx context.Context) (string, error)

// Option configures New.
type Option func(*DNS)

// WithZone sets the zone; the default is the last two labels, three for co.uk-style suffixes.
func WithZone(zone string) Option { return func(d *DNS) { d.zoneOption = zone } }

// WithToken sets a literal provider token.
func WithToken(token string) Option {
	return func(d *DNS) { d.token = func(context.Context) (string, error) { return token, nil } }
}

// WithTokenSource sets a token read from a secret store when the driver is first needed.
func WithTokenSource(source TokenSource) Option { return func(d *DNS) { d.token = source } }

// WithManageZone lets cloudgear create the hosted zone; aws only.
func WithManageZone(manage bool) Option { return func(d *DNS) { d.ManageZone = manage } }

// WithDriver uses a driver instead of the provider's.
func WithDriver(driver Driver) Option { return func(d *DNS) { d.driver = driver } }

var secondLevel = map[string]bool{"co": true, "com": true, "org": true, "net": true, "gov": true, "edu": true, "ac": true, "ne": true, "or": true, "go": true}

func defaultZone(domain string) string {
	labels := strings.Split(domain, ".")
	n := len(labels)
	three := n >= 3 && len(labels[n-1]) == 2 && secondLevel[labels[n-2]]
	if three {
		return strings.Join(labels[n-3:], ".")
	}
	return strings.Join(labels[n-2:], ".")
}

// DNS manages the records of one domain in one zone.
type DNS struct {
	Provider   string
	Domain     string
	Zone       string
	ManageZone bool

	zoneOption string
	token      TokenSource
	mu         sync.Mutex
	driver     Driver
}

// New creates a DNS for a domain; it does nothing until a record is read or written.
func New(provider, domain string, options ...Option) (*DNS, error) {
	d := &DNS{Provider: provider}
	for _, option := range options {
		option(d)
	}
	normalized, err := NormalizeCertDomain(domain)
	if err != nil {
		return nil, err
	}
	d.Domain = normalized
	base := normalized
	if IsWildcardDomain(base) {
		base = base[2:]
	}
	zone := d.zoneOption
	if zone == "" {
		zone = defaultZone(base)
	}
	if d.Zone, err = NormalizeHostname(zone); err != nil {
		return nil, err
	}
	if !IsWithinZone(base, d.Zone) {
		return nil, fmt.Errorf("Domain %q is not inside zone %q", d.Domain, d.Zone)
	}
	if d.ManageZone && provider != "aws" {
		return nil, fmt.Errorf("manageZone is only supported for the aws DNS provider, not %q", provider)
	}
	return d, nil
}

func (d *DNS) checkedName(name string) (string, error) {
	normalized, err := NormalizeRecordName(name)
	if err != nil {
		return "", err
	}
	if !IsWithinZone(normalized, d.Zone) {
		return "", fmt.Errorf("%q is not inside zone %q", normalized, d.Zone)
	}
	return normalized, nil
}

// Upsert creates or replaces a record.
func (d *DNS) Upsert(ctx context.Context, record Record) error {
	name, err := d.checkedName(record.Name)
	if err != nil {
		return err
	}
	driver, err := d.open(ctx)
	if err != nil {
		return err
	}
	record.Name = name
	return driver.Upsert(ctx, record)
}

// Remove deletes a record; a missing record is not an error.
func (d *DNS) Remove(ctx context.Context, name string, recordType RecordType) error {
	checked, err := d.checkedName(name)
	if err != nil {
		return err
	}
	driver, err := d.open(ctx)
	if err != nil {
		return err
	}
	return driver.Remove(ctx, checked, recordType)
}

// Get returns a record, or nil when it does not exist.
func (d *DNS) Get(ctx context.Context, name string, recordType RecordType) (*Record, error) {
	checked, err := d.checkedName(name)
	if err != nil {
		return nil, err
	}
	driver, err := d.open(ctx)
	if err != nil {
		return nil, err
	}
	return driver.Get(ctx, checked, recordType)
}

func (d *DNS) open(ctx context.Context) (Driver, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.driver != nil {
		return d.driver, nil
	}
	var options DriverOptions
	if d.token != nil {
		token, err := d.token(ctx)
		if err != nil {
			return nil, err
		}
		options.Token = token
	}
	driver, err := createDriver(ctx, d.Provider, d.Zone, options)
	if err != nil {
		return nil, err
	}
	d.driver = driver
	return driver, nil
}
