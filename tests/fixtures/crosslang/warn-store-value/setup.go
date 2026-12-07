package main

import (
	"context"

	"github.com/aws/aws-lambda-go/lambda"
	"github.com/elaous/cloudgear/go/blob"
	"github.com/elaous/cloudgear/go/functions"
)

var rt, _ = functions.New("aws", functions.WithArtifact("build/app.zip"))

var assets, _ = blob.New("aws", "s3://crosslang-assets")

func init() {
	_ = rt.URL("GET", "/asset", asset)
}

func asset(ctx context.Context, req *functions.Request) (any, error) {
	return serve(ctx, assets)
}

func serve(ctx context.Context, store *blob.Store) (any, error) {
	return store.Name(), nil
}

func main() { lambda.Start(rt.LambdaHandler()) }
