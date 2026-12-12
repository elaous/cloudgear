package main

import (
	"context"

	"github.com/elaous/cloudgear/go/secrets"
	"github.com/elaous/cloudgear/go/functions"
)

var rt, _ = functions.New("gcp", functions.WithArtifact("build/src.zip"))

var store, _ = secrets.New("aws")

var paths, _ = store.Path("/app")

func init() {
	_ = rt.URL("GET", "/health", health, functions.Public())
}

func health(ctx context.Context, req *functions.Request) (any, error) {
	_, _ = paths.Get(ctx, "KEY")
	return map[string]string{"status": "ok"}, nil
}
