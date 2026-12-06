package cdn

import (
	"context"
	"errors"
	"fmt"
	"os"
	"sync"

	"github.com/elaous/cloudgear/pkg/dns"
)

type CertState string

const (
	CertNone    CertState = "none"
	CertPending CertState = "pending"
	CertIssued  CertState = "issued"
	CertFailed  CertState = "failed"
)

// CertInfo is what a provider reports about the certificate of a domain.
type CertInfo struct {
	State CertState
	ID    string
}

// CertDriver looks up the certificate of a domain.
type CertDriver interface {
	Describe(ctx context.Context, domain string) (CertInfo, error)
}

// CertDriverOptions say how a driver reaches its provider.
type CertDriverOptions struct{ Region string }

// CertDriverFactory makes the driver of a provider.
type CertDriverFactory func(ctx context.Context, options CertDriverOptions) (CertDriver, error)

var (
	certMu        sync.RWMutex
	certFactories = map[string]CertDriverFactory{"aws": newAcmDriver, "gcp": newGcpCertDriver}
)

// RegisterCertDriver sets the driver factory of a provider.
func RegisterCertDriver(provider string, factory CertDriverFactory) {
	certMu.Lock()
	defer certMu.Unlock()
	certFactories[provider] = factory
}

func createCertDriver(ctx context.Context, provider string, options CertDriverOptions) (CertDriver, error) {
	if os.Getenv("CLOUDGEAR_CERT_DRIVER") == "memory" {
		return NewMemoryCertDriver(), nil
	}
	certMu.RLock()
	factory := certFactories[provider]
	certMu.RUnlock()
	if factory == nil {
		return nil, fmt.Errorf("No certificate driver for provider %q; register one with RegisterCertDriver()", provider)
	}
	return factory(ctx, options)
}

var supportedProviders = "aws, gcp"

func supported(provider string) bool { return provider == "aws" || provider == "gcp" }

// CertOption configures a Cert.
type CertOption func(*Cert)

// WithCertRegion sets the region of the certificate; ACM defaults to us-east-1.
func WithCertRegion(region string) CertOption { return func(c *Cert) { c.Region = region } }

// WithCertDriver uses the given driver instead of the provider's.
func WithCertDriver(driver CertDriver) CertOption { return func(c *Cert) { c.driver = driver } }

// Cert is the TLS certificate of a domain; it does nothing until Status is called.
type Cert struct {
	Provider string
	DNS      *dns.DNS
	Region   string

	mu     sync.Mutex
	driver CertDriver
}

// NewCert declares the certificate for the domain of a DNS.
func NewCert(provider string, d *dns.DNS, options ...CertOption) (*Cert, error) {
	if !supported(provider) {
		return nil, fmt.Errorf("Certificate provider %q is not supported yet (supported: %s)", provider, supportedProviders)
	}
	if d == nil {
		return nil, errors.New("A Cert needs a DNS")
	}
	c := &Cert{Provider: provider, DNS: d}
	for _, option := range options {
		option(c)
	}
	return c, nil
}

// Domain is the domain the certificate covers, possibly a wildcard.
func (c *Cert) Domain() string { return c.DNS.Domain }

// Status reports what cloudgear apply deployed.
func (c *Cert) Status(ctx context.Context) (CertInfo, error) {
	driver, err := c.open(ctx)
	if err != nil {
		return CertInfo{}, err
	}
	return driver.Describe(ctx, c.Domain())
}

func (c *Cert) open(ctx context.Context) (CertDriver, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.driver == nil {
		driver, err := createCertDriver(ctx, c.Provider, CertDriverOptions{Region: c.Region})
		if err != nil {
			return nil, err
		}
		c.driver = driver
	}
	return c.driver, nil
}
