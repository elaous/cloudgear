package secrets_test

import (
	"context"
	"testing"

	"github.com/elaous/cloudgear/go/driversuite"
	"github.com/elaous/cloudgear/go/secrets"
)

func TestRegisteredDriverSuite(t *testing.T) {
	t.Setenv("CLOUDGEAR_SECRETS_DRIVER", "")
	secrets.Register("aws", "suite", func(context.Context, secrets.DriverOptions) (secrets.Driver, error) {
		return secrets.NewMemoryDriver(), nil
	})
	driver, err := secrets.CreateDriver(t.Context(), "aws", secrets.DriverOptions{Service: "suite"})
	if err != nil {
		t.Fatal(err)
	}
	driversuite.Secrets(t, driver)
}
