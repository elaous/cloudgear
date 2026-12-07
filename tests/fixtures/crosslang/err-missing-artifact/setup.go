package main

import (
	"context"

	"github.com/elaous/cloudgear/go/functions"
)

var rt, _ = functions.New("aws", functions.WithArtifact("build/absent.zip"))

func init() {
	_ = rt.URL("GET", "/health", health)
}

func health(ctx context.Context, req *functions.Request) (any, error) { return nil, nil }
