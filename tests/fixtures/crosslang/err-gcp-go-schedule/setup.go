package main

import (
	"context"

	"github.com/elaous/cloudgear/go/functions"
)

var rt, _ = functions.New("gcp", functions.WithArtifact("build/src.zip"))

func init() {
	_ = rt.URL("GET", "/health", health, functions.Public())
	_ = rt.URL("POST", "/jobs", health, functions.WithSchedule("0 3 * * *"))
}

func health(ctx context.Context, req *functions.Request) (any, error) {
	return map[string]string{"status": "ok"}, nil
}
