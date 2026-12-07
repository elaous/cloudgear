package main

import (
	"context"
	"os"

	"github.com/elaous/cloudgear/go/functions"
)

const webhookName = "WEBHOOK_SECRET"

func webhook(ctx context.Context, req *functions.Request) (any, error) {
	staging, err := store.Path("/crosslang/staging")
	if err != nil {
		return nil, err
	}
	secret, err := staging.Get(ctx, webhookName)
	if _, ok := os.LookupEnv("WEBHOOK_DEBUG"); ok {
		return secret, err
	}
	return nil, err
}
