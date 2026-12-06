// Package registry declares a container image repository.
package registry

import (
	"fmt"
	"regexp"
)

const DefaultKeepUntaggedDays = 14

var repository = regexp.MustCompile(`^(?:[a-z0-9]+(?:[._-][a-z0-9]+)*/)*[a-z0-9]+(?:[._-][a-z0-9]+)*$`)

func AssertRepositoryName(name string) error {
	if len(name) < 2 || len(name) > 256 || !repository.MatchString(name) {
		return fmt.Errorf(`Invalid repository name "%s"; use 2-256 lowercase letters, digits, ".", "_", "-" and "/" between words`, name)
	}
	return nil
}

type Options struct {
	ScanOnPush    *bool
	ImmutableTags *bool
	// KeepUntaggedForever records the TypeScript `false`.
	KeepUntaggedDays    *int
	KeepUntaggedForever bool
	AllowDestroy        *bool
}

type Option func(*Options)

func WithScanOnPush(scan bool) Option { return func(o *Options) { o.ScanOnPush = &scan } }

func WithImmutableTags(immutable bool) Option {
	return func(o *Options) { o.ImmutableTags = &immutable }
}

func WithKeepUntaggedDays(days int) Option {
	return func(o *Options) { o.KeepUntaggedDays, o.KeepUntaggedForever = &days, false }
}

func WithKeepUntaggedForever() Option {
	return func(o *Options) { o.KeepUntaggedDays, o.KeepUntaggedForever = nil, true }
}

func WithAllowDestroy(allow bool) Option { return func(o *Options) { o.AllowDestroy = &allow } }

type Registry struct {
	Provider string
	Name     string
	Options  Options
}

func New(provider, name string, options ...Option) (*Registry, error) {
	if provider != "aws" {
		return nil, fmt.Errorf("Registry provider \"%s\" is not supported yet (supported: aws)", provider)
	}
	if err := AssertRepositoryName(name); err != nil {
		return nil, err
	}
	var o Options
	for _, option := range options {
		option(&o)
	}
	if d := o.KeepUntaggedDays; d != nil && (*d < 1 || *d > 365) {
		return nil, fmt.Errorf("keepUntaggedDays must be a whole number from 1 to 365, or false; got %d", *d)
	}
	return &Registry{Provider: provider, Name: name, Options: o}, nil
}
