package driversuite

import (
	"bytes"
	"context"
	"os"
	"testing"

	"github.com/elaous/cloudgear/go/blob"
	"github.com/elaous/cloudgear/go/dns"
	"github.com/elaous/cloudgear/go/secrets"
	"github.com/elaous/cloudgear/go/table"
)

func TestShippedScenariosAreTheSharedOnes(t *testing.T) {
	want, err := os.ReadFile("../../tests/conformance/drivers.json")
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(shared, want) {
		t.Fatal("drivers.json differs from tests/conformance/drivers.json")
	}
}

func TestMemoryDrivers(t *testing.T) {
	t.Run("blob", func(t *testing.T) { Blob(t, blob.NewMemoryDriver("suite")) })
	t.Run("secrets", func(t *testing.T) { Secrets(t, secrets.NewMemoryDriver()) })
	t.Run("dns", func(t *testing.T) { DNS(t, "example.com", dns.NewMemoryDriver("example.com")) })
	t.Run("table", func(t *testing.T) {
		t.Setenv("CLOUDGEAR_TABLE_DRIVER", "memory")
		t.Setenv(table.EnvVarFor("suite"), "suite")
		handle, err := table.New("aws", "suite", TableSchema())
		if err != nil {
			t.Fatal(err)
		}
		Table(t, handle)
	})
}

func TestRegisteredBlobDriver(t *testing.T) {
	t.Setenv("CLOUDGEAR_BLOB_DRIVER", "")
	made := 0
	blob.Register("azure", func(_ context.Context, bucket string, _ blob.DriverOptions) (blob.Driver, error) {
		made++
		return blob.NewMemoryDriver(bucket), nil
	})
	store, err := blob.New("azure", "://suite-registered")
	if err != nil {
		t.Fatal(err)
	}
	Blob(t, store)
	if made != 1 {
		t.Fatalf("the registered factory ran %d times", made)
	}
}
