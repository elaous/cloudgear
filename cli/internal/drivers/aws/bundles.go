package aws

import (
	"github.com/elaous/cloudgear/cli/internal/config"
	"github.com/elaous/cloudgear/cli/internal/drivers/bundles"
)

// BundleReader reads a function's verified bundle and included files.
type BundleReader interface {
	ReadBundle(fn *config.Function) ([]byte, error)
	ReadIncluded(fn *config.Function) ([]bundles.File, error)
}

// codeFor is the zip a function is uploaded as: a finished zip goes up as it is; a script bundle becomes index.mjs
// beside its included files.
func (c *clients) codeFor(fn *config.Function) ([]byte, error) {
	index, err := c.bundles.ReadBundle(fn)
	if err != nil {
		return nil, err
	}
	if fn.Bundle.Archive {
		return index, nil
	}
	included, err := c.bundles.ReadIncluded(fn)
	if err != nil {
		return nil, err
	}
	return bundles.Zip(append([]bundles.File{{Name: "index.mjs", Data: index}}, included...))
}
