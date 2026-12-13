package main

import (
	"context"

	"github.com/aws/aws-lambda-go/lambda"
	"github.com/elaous/cloudgear/go/blob"
	"github.com/elaous/cloudgear/go/functions"
	"github.com/elaous/cloudgear/go/secrets"
)

var rt, _ = functions.New("aws", functions.WithArtifact("build/app.zip"))

var uploads, _ = blob.New("aws", "s3://crosslang-loops", blob.WithPath("incoming"))

var store, _ = secrets.New("aws", secrets.WithService("ssm"), secrets.WithRegion("eu-west-1"))

var tokens, _ = store.Path("/crosslang/loops")

func init() {
	_ = rt.URL("POST", "/sync", syncAll)
}

func syncAll(ctx context.Context, req *functions.Request) (any, error) {
	names, _ := uploads.List(ctx, "")
	for _, name := range names {
		if err := copyOne(ctx, name); err != nil {
			return nil, err
		}
	}
	for i := 0; i < 3; i++ {
		_, _ = tokens.Get(ctx, "RETRY_TOKEN")
	}
	_, _ = tokens.Get(ctx, "SYNC_TOKEN")
	return nil, uploads.PutText(ctx, "done", "ok", "text/plain")
}

func copyOne(ctx context.Context, name string) error {
	body, _, _ := uploads.GetText(ctx, name)
	return uploads.PutText(ctx, name+".copy", body, "text/plain")
}

func main() { lambda.Start(rt.LambdaHandler()) }
