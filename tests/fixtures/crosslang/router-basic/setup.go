package main

import (
	"context"
	"net/http"

	"github.com/aws/aws-lambda-go/lambda"
	"github.com/elaous/cloudgear/go/functions"
)

const methodGet = "GET"

var rt, _ = functions.New("aws", functions.WithArtifact("./build/app.zip", functions.WithArchitecture("arm64"), functions.WithFunctionName("api")))

func init() {
	_ = rt.URL(methodGet, "/health", health, functions.Public())
	_ = rt.URL(http.MethodPost, "/echo/{id}", echo, functions.WithName("echo-by-id"), functions.WithRequest())
	_ = rt.URL("*", "/proxy", func(ctx context.Context, req *functions.Request) (any, error) {
		return relay(ctx, req, health)
	})
}

func health(ctx context.Context, req *functions.Request) (any, error) {
	return map[string]string{"status": "ok"}, nil
}

func echo(ctx context.Context, req *functions.Request) (any, error) {
	return req.Input, nil
}

func relay(ctx context.Context, req *functions.Request, next functions.Handler) (any, error) {
	return next(ctx, req)
}

func main() { lambda.Start(rt.LambdaHandler()) }
