package main

import (
	"context"

	"example.com/crosslang/err-dotdot-import/../../outside"
	"github.com/elaous/cloudgear/go/functions"
)

var rt, _ = functions.New("aws", functions.WithArtifact("build/app.zip"))

func init() { _ = rt.URL("GET", "/x", handler) }

func handler(ctx context.Context, req *functions.Request) (any, error) { return outside.X, nil }
