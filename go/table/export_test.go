package table

import "context"

func NewMemoryDriver(_ context.Context, options DriverOptions) (Driver, error) {
	return newMemoryDriver(options), nil
}
