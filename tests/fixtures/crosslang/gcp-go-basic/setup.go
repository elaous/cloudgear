package main

import (
	"context"

	"github.com/elaous/cloudgear/go/blob"
	"github.com/elaous/cloudgear/go/functions"
)

var rt, _ = functions.New("gcp", functions.WithArtifact("build/src.zip", functions.WithFunctionName("api"), functions.WithRuntime("go126"), functions.WithEntryPoint("api_handler")))

var uploads, _ = blob.New("gcp", "gs://crosslang-uploads", blob.WithPath("incoming"))

func init() {
	_ = rt.URL("GET", "/health", health, functions.Public())
	_ = rt.URL("PUT", "/files", save, functions.WithName("save-file"))
}

func save(ctx context.Context, req *functions.Request) (any, error) {
	return nil, uploads.PutText(ctx, "latest.txt", "ok", "text/plain")
}

func health(ctx context.Context, req *functions.Request) (any, error) {
	return map[string]string{"status": "ok"}, nil
}
