package main

import (
	"context"

	"github.com/aws/aws-lambda-go/lambda"
	"github.com/elaous/cloudgear/go/blob"
	"github.com/elaous/cloudgear/go/functions"
)

var rt, _ = functions.New("aws", functions.WithArtifact("build/app.zip"))

var uploads, _ = blob.New("aws", "s3://crosslang-uploads", blob.WithPath("incoming"))

func init() {
	_ = rt.URL("GET", "/files", listFiles)
	_ = rt.URL("PUT", "/files", saveFile)
}

func listFiles(ctx context.Context, req *functions.Request) (any, error) {
	return uploads.List(ctx, "")
}

func saveFile(ctx context.Context, req *functions.Request) (any, error) {
	return nil, uploads.PutText(ctx, "latest.txt", "ok", "text/plain")
}

func main() { lambda.Start(rt.LambdaHandler()) }
