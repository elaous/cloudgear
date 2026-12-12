package main

import (
	"context"

	"github.com/elaous/cloudgear/go/functions"
)

var rt, _ = functions.New("gcp", functions.WithArtifact("build/src.zip", functions.WithArchitecture("arm64")))

func init() {
	_ = rt.URL("GET", "/health", health, functions.Public())
}

func health(ctx context.Context, req *functions.Request) (any, error) {
	return map[string]string{"status": "ok"}, nil
}
