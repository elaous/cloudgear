// Package registry declares a container image repository that `cloudgear apply` creates or adopts.
package registry

import (
	"fmt"
	"regexp"
)

// DefaultKeepUntaggedDays is how long untagged images live unless declared otherwise.
const DefaultKeepUntaggedDays = 14

var repository = regexp.MustCompile(`^(?:[a-z0-9]+(?:[._-][a-z0-9]+)*/)*[a-z0-9]+(?:[._-][a-z0-9]+)*$`)

// AssertRepositoryName checks a repository name.
func AssertRepositoryName(name string) error {
	if len(name) < 2 || len(name) > 256 || !repository.MatchString(name) {
		return fmt.Errorf(`Invalid repository name %q; use 2-256 lowercase letters, digits, ".", "_", "-" and "/" between words`, name)
	}
	return nil
}

// Options is the recorded declaration; a nil field is unset.
type Options struct {
	ScanOnPush    *bool
	ImmutableTags *bool
	// KeepUntaggedDays is nil when unset; KeepUntaggedForever records the TypeScript `false`.
	KeepUntaggedDays    *int
	KeepUntaggedForever bool
	AllowDestroy        *bool
}

// Option declares a registry option.
type Option func(*Options)

// WithScanOnPush sets image scanning on push (default true).
func WithScanOnPush(scan bool) Option { return func(o *Options) { o.ScanOnPush = &scan } }

// WithImmutableTags forbids moving tags (default false).
func WithImmutableTags(immutable bool) Option {
	return func(o *Options) { o.ImmutableTags = &immutable }
}

// WithKeepUntaggedDays expires untagged images after this many days (default 14).
func WithKeepUntaggedDays(days int) Option {
	return func(o *Options) { o.KeepUntaggedDays, o.KeepUntaggedForever = &days, false }
}

// WithKeepUntaggedForever leaves lifecycle policies alone.
func WithKeepUntaggedForever() Option {
	return func(o *Options) { o.KeepUntaggedDays, o.KeepUntaggedForever = nil, true }
}

// WithAllowDestroy lets `cloudgear destroy` delete the repository and its images.
func WithAllowDestroy(allow bool) Option { return func(o *Options) { o.AllowDestroy = &allow } }

// Registry is a declaration; constructing it does nothing.
type Registry struct {
	Provider string
	Name     string
	Options  Options
}

// New validates the declaration the way the TypeScript Registry does.
func New(provider, name string, options ...Option) (*Registry, error) {
	if provider != "aws" {
		return nil, fmt.Errorf("Registry provider %q is not supported yet (supported: aws)", provider)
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
