package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"math"
	"os"
	"path/filepath"
	"strconv"

	"github.com/elaous/cloudgear/cli/internal/cost"
	"github.com/elaous/cloudgear/cli/internal/generate"
	"github.com/elaous/cloudgear/cli/internal/graph"
)

const defaultDurationMs = 100

func runCost(opts options, out io.Writer) error {
	duration := float64(defaultDurationMs)
	if opts.hasDuration {
		v, err := strconv.ParseFloat(opts.durationMs, 64)
		if err != nil || !(v > 0) || math.IsInf(v, 0) {
			return fmt.Errorf("--duration-ms must be a positive number, got %q", opts.durationMs)
		}
		duration = v
	}
	configPath, err := filepath.Abs(opts.config)
	if err != nil {
		return err
	}
	cfg, err := readConfig(configPath)
	if err != nil {
		return err
	}
	// The order apply uses, so another region is warned about.
	for _, region := range []string{opts.region, os.Getenv("AWS_REGION"), os.Getenv("AWS_DEFAULT_REGION")} {
		if cfg.Region == "" {
			cfg.Region = region
		}
	}
	graphPath := generate.GraphDataPath(configPath)
	raw, err := os.ReadFile(graphPath)
	if errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("%s not found; run `cloudgear generate <entry.ts>` first", graphPath)
	}
	if err != nil {
		return err
	}
	data, err := graph.DecodeData(raw)
	if err != nil {
		return fmt.Errorf("%s: %w; run `cloudgear generate` again", graphPath, err)
	}
	data.Expand(os.LookupEnv)
	book, err := priceBook(opts)
	if err != nil {
		return err
	}
	report, err := cost.Estimate(cfg, data, book, duration)
	if err != nil {
		return err
	}
	enc := json.NewEncoder(out)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	return enc.Encode(report)
}

func priceBook(opts options) (cost.Book, error) {
	if !opts.hasPrices {
		return cost.Default()
	}
	raw, err := os.ReadFile(opts.prices)
	if err != nil {
		return cost.Book{}, err
	}
	book, err := cost.Parse(raw)
	if err != nil {
		return cost.Book{}, fmt.Errorf("%s: %w", opts.prices, err)
	}
	return book, nil
}
