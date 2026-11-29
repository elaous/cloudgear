package statestore

import (
	"context"
	"errors"
)

// Errors an API implementation wraps so the store can tell what happened.
var (
	ErrPreconditionFailed = errors.New("precondition failed")
	ErrConflict           = errors.New("conditional request conflict")
	ErrNotFound           = errors.New("not found")
	ErrNoSuchBucket       = errors.New("no such bucket")
	ErrAccessDenied       = errors.New("access denied")
)

// Condition is an HTTP precondition on a write: If-Match or If-None-Match.
type Condition struct {
	IfMatch     string
	IfNoneMatch string
}

type Object struct {
	Text string
	ETag string
}

// API is the part of S3 the store uses.
type API interface {
	// Get returns nil, nil when the key does not exist.
	Get(ctx context.Context, key string) (*Object, error)
	Put(ctx context.Context, key, text string, cond Condition) (etag string, err error)
	Delete(ctx context.Context, key string, cond Condition) error
}
