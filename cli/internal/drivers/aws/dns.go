package aws

import (
	"context"
	"errors"

	"github.com/elaous/cloudgear/cli/internal/config"
	"github.com/elaous/cloudgear/cli/internal/drivers/dns"
)

// DNSFactory builds the driver of a zone; token is the secret reference of a provider that needs one.
type DNSFactory func(ctx context.Context, provider, zone string, token *config.SecretRef) (dns.Driver, error)

var dnsFactory DNSFactory

// SetDNSFactory sets the DNS drivers used by every AWS driver that writes records; call it before the drivers are built.
func SetDNSFactory(factory DNSFactory) { dnsFactory = factory }

// dnsFor returns a zone's driver; the factory runs without the lock.
func (c *clients) dnsFor(ctx context.Context, provider, zone string, token *config.SecretRef) (dns.Driver, error) {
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
		c.zones = map[string]dns.Driver{}
	}
	c.zones[key] = driver
	return driver, nil
}
