// Package stream declares a data stream that `cloudgear apply` creates or adopts.
package stream

import (
	"fmt"
	"regexp"
)

// Defaults applied when the stream is created.
const (
	DefaultShards         = 1
	DefaultRetentionHours = 24
)

// Stream modes.
const (
	Provisioned = "provisioned"
	OnDemand    = "on-demand"
)

var streamName = regexp.MustCompile(`^[A-Za-z0-9_.-]{1,128}$`)

// AssertStreamName checks a stream name.
func AssertStreamName(name string) error {
	if !streamName.MatchString(name) {
		return fmt.Errorf(`Invalid stream name %q; use 1-128 letters, digits, ".", "_" or "-"`, name)
	}
	return nil
}

// Options is the recorded declaration; a nil field is unset.
type Options struct {
	Mode           *string
	Shards         *int
	RetentionHours *int
	AllowDestroy   *bool
}

// Option declares a stream option.
type Option func(*Options)

// WithMode sets "provisioned" or "on-demand".
func WithMode(mode string) Option { return func(o *Options) { o.Mode = &mode } }

// WithShards sets the shard count; provisioned mode only.
func WithShards(shards int) Option { return func(o *Options) { o.Shards = &shards } }

// WithRetentionHours sets retention from 24 to 8760 hours.
func WithRetentionHours(hours int) Option { return func(o *Options) { o.RetentionHours = &hours } }

// WithAllowDestroy lets `cloudgear destroy` delete the stream and its data.
func WithAllowDestroy(allow bool) Option { return func(o *Options) { o.AllowDestroy = &allow } }

// Stream is a declaration; constructing it does nothing.
type Stream struct {
	Provider string
	Name     string
	Options  Options
}

// New validates the declaration the way the TypeScript Stream does.
func New(provider, name string, options ...Option) (*Stream, error) {
	if provider != "aws" {
		return nil, fmt.Errorf("Stream provider %q is not supported yet (supported: aws)", provider)
	}
	if err := AssertStreamName(name); err != nil {
		return nil, err
	}
	var o Options
	for _, option := range options {
		option(&o)
	}
	if o.Mode != nil && *o.Mode != Provisioned && *o.Mode != OnDemand {
		return nil, fmt.Errorf("Unsupported stream mode %q (supported: provisioned, on-demand)", *o.Mode)
	}
	if o.Shards != nil {
		if *o.Shards < 1 || *o.Shards > 10000 {
			return nil, fmt.Errorf("shards must be a whole number from 1 to 10000; got %d", *o.Shards)
		}
		if o.Mode != nil && *o.Mode == OnDemand {
			return nil, fmt.Errorf("shards only applies to provisioned mode")
		}
	}
	if h := o.RetentionHours; h != nil && (*h < 24 || *h > 8760) {
		return nil, fmt.Errorf("retentionHours must be a whole number from 24 to 8760; got %d", *h)
	}
	return &Stream{Provider: provider, Name: name, Options: o}, nil
}
