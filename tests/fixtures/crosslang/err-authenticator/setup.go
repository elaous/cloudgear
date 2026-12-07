package main

import (
	"context"
	"net/http"

	"github.com/elaous/cloudgear/go/functions"
)

var rt, _ = functions.New("aws", functions.WithArtifact("build/app.zip"), functions.WithAuthenticator(func(r *http.Request) (*functions.Principal, error) { return nil, nil }))

func init() {
	_ = rt.URL("GET", "/health", health)
}

func health(ctx context.Context, req *functions.Request) (any, error) { return nil, nil }
