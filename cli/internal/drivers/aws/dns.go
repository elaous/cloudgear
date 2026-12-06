package aws

import (
	"context"
	"errors"
	"strings"

	"github.com/elaous/cloudgear/cli/internal/config"
)

// DNSRecord is a record in a zone: a fully qualified name without a trailing dot.
type DNSRecord struct {
	Name   string
	Type   string
	Values []string
	TTL    int
}

// DNSDriver writes the records of one zone; Remove of a missing record is not an error and Get returns nil for one.
type DNSDriver interface {
	Upsert(ctx context.Context, record DNSRecord) error
	Remove(ctx context.Context, name, recordType string) error
	Get(ctx context.Context, name, recordType string) (*DNSRecord, error)
}

// DNSFactory builds the driver of a zone; token is the secret reference of a provider that needs one.
type DNSFactory func(ctx context.Context, provider, zone string, token *config.SecretRef) (DNSDriver, error)

var dnsFactory DNSFactory

// SetDNSFactory sets the DNS drivers used by every AWS driver that writes records; call it before the drivers are built.
func SetDNSFactory(factory DNSFactory) { dnsFactory = factory }

// dnsFor returns a zone's driver; the factory runs without the lock.
func (c *clients) dnsFor(ctx context.Context, provider, zone string, token *config.SecretRef) (DNSDriver, error) {
	if c.dnsFactory == nil {
		return nil, errors.New("A DNS driver is required for the certificate and CDN, but none was configured")
	}
	key := provider + "/" + zone
	c.mu.Lock()
	driver, ok := c.zones[key]
	c.mu.Unlock()
	if ok {
		return driver, nil
	}
	driver, err := c.dnsFactory(ctx, provider, zone, token)
	if err != nil {
		return nil, err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if existing, ok := c.zones[key]; ok {
		return existing, nil
	}
	if c.zones == nil {
		c.zones = map[string]DNSDriver{}
	}
	c.zones[key] = driver
	return driver, nil
}

// sameTarget compares two DNS targets ignoring case, spaces and a trailing dot.
func sameTarget(a, b string) bool {
	normalize := func(s string) string {
		return strings.TrimSuffix(strings.ToLower(strings.TrimSpace(s)), ".")
	}
	return normalize(a) == normalize(b)
}
