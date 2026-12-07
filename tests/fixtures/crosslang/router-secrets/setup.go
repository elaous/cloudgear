package main

import (
	"context"
	"os"

	"github.com/aws/aws-lambda-go/lambda"

	bill "example.com/crosslang/router-secrets/internal/billing"
	"github.com/elaous/cloudgear/go/functions"
	"github.com/elaous/cloudgear/go/secrets"
)

var rt, _ = functions.New("aws", functions.WithArtifact("build/app.zip"))

var store, _ = secrets.New("aws", secrets.WithService("ssm"), secrets.WithRegion("eu-west-1"))

var billing, _ = store.Path("/crosslang/prod")

func init() {
	_ = rt.URL("POST", "/charge", charge)
	_ = rt.URL("POST", "/webhook", webhook)
}

func charge(ctx context.Context, req *functions.Request) (any, error) {
	key, err := billing.Get(ctx, "STRIPE_KEY")
	if err != nil {
		return nil, err
	}
	return bill.Charge(key, os.Getenv("REGION_NAME")), nil
}

func main() { lambda.Start(rt.LambdaHandler()) }
