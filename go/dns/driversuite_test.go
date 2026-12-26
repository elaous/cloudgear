package dns_test

import (
	"context"
	"testing"

	"github.com/elaous/cloudgear/go/dns"
	"github.com/elaous/cloudgear/go/driversuite"
)

func TestRegisteredDriverSuite(t *testing.T) {
	t.Setenv("CLOUDGEAR_DNS_DRIVER", "")
	dns.RegisterDriver("suite", func(_ context.Context, zone string, _ dns.DriverOptions) (dns.Driver, error) {
		return dns.NewMemoryDriver(zone), nil
	})
	driver, err := dns.CreateDriver(t.Context(), "suite", "example.com", dns.DriverOptions{})
	if err != nil {
		t.Fatal(err)
	}
	driversuite.DNS(t, "example.com", driver)
}
