package main

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/elaous/cloudgear/cli/internal/appmap"
)

func resourcesFile(app, config string) string {
	if info, err := os.Stat(app); err == nil && info.IsDir() {
		return appmap.Path(filepath.Join(app, filepath.Base(config)))
	}
	if strings.HasSuffix(app, ".prototxt") {
		return appmap.Path(app)
	}
	return app
}

// joinRegion is the region apply would give a resource whose app sets none.
func joinRegion(opts options) string {
	for _, region := range []string{opts.region, os.Getenv("AWS_REGION"), os.Getenv("AWS_DEFAULT_REGION")} {
		if region != "" {
			return region
		}
	}
	return ""
}

func runGraph(opts options, args []string, out, warn io.Writer) error {
	if len(args) == 0 {
		return errors.New("Usage: cloudgear graph <app dir or config>... [--dir <dir>]")
	}
	maps := make([]appmap.Map, 0, len(args))
	for _, app := range args {
		file := resourcesFile(app, opts.config)
		raw, err := os.ReadFile(file)
		if errors.Is(err, fs.ErrNotExist) {
			return fmt.Errorf("%s not found; run `cloudgear generate <entry.ts>` in that app first", file)
		}
		if err != nil {
			return err
		}
		m, err := appmap.Decode(raw, os.LookupEnv)
		if err != nil {
			return fmt.Errorf("%s: %w", file, err)
		}
		maps = append(maps, m)
	}
	joined, err := appmap.Join(maps, joinRegion(opts))
	if err != nil {
		return err
	}
	data, err := appmap.Encode(joined)
	if err != nil {
		return err
	}
	dir := "."
	if opts.hasDir {
		dir = opts.dir
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	for _, f := range []struct {
		name string
		data []byte
	}{{"cloudgear.map.json", data}, {"cloudgear.map.svg", appmap.SVG(joined)}, {"cloudgear.map.html", appmap.HTML(joined)}} {
		if err := os.WriteFile(filepath.Join(dir, f.name), f.data, 0o644); err != nil {
			return err
		}
	}
	shared := 0
	for _, r := range joined.Resources {
		if len(r.Apps) > 1 {
			shared++
		}
	}
	for _, note := range joined.Notes {
		fmt.Fprintf(warn, "warning: %s\n", note)
	}
	fmt.Fprintf(out, "Joined %d apps: %d resources (%d shared), %d links. Wrote cloudgear.map.json, .svg and .html to %s\n",
		len(joined.Apps), len(joined.Resources), shared, len(joined.Links), dir)
	return nil
}
