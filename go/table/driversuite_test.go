package table_test

import (
	"testing"

	"github.com/elaous/cloudgear/go/driversuite"
	"github.com/elaous/cloudgear/go/table"
)

func TestRegisteredDriverSuite(t *testing.T) {
	t.Setenv("CLOUDGEAR_TABLE_DRIVER", "")
	t.Setenv(table.EnvVarFor("suite"), "suite")
	table.Register("suite", table.NewMemoryDriver)
	handle, err := table.New("suite", "suite", driversuite.TableSchema())
	if err != nil {
		t.Fatal(err)
	}
	driversuite.Table(t, handle)
}
