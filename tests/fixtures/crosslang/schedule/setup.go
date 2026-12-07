package main

import (
	"context"

	"github.com/aws/aws-lambda-go/lambda"
	"github.com/elaous/cloudgear/go/functions"
)

const nightly = "0 3 * * *"

var rt, _ = functions.New("aws", functions.WithArtifact("build/app.zip"))

func init() {
	_ = rt.URL("POST", "/jobs/sync", sync,
		functions.WithName("sync"),
		functions.WithSchedule("*/15 * * * *", map[string]string{"job": "sync"}),
		functions.WithSchedule(nightly),
		functions.OnEvent("order.created"))
}

func sync(ctx context.Context, req *functions.Request) (any, error) {
	return req.Input, nil
}

func main() { lambda.Start(rt.LambdaHandler()) }
