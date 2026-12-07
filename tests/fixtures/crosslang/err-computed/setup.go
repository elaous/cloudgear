package main

import (
	"context"
	"os"

	"github.com/elaous/cloudgear/go/functions"
)

var rt, _ = functions.New("aws", functions.WithArtifact("build/app.zip"))

func init() {
	_ = rt.URL("GET", os.Getenv("ROUTE_PATH"), health)
}

func health(ctx context.Context, req *functions.Request) (any, error) { return nil, nil }
