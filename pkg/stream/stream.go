// Package stream declares a data stream.
package stream

import (
	"fmt"
	"regexp"
)

const (
	DefaultShards         = 1
	DefaultRetentionHours = 24
)

const (
	Provisioned = "provisioned"
	OnDemand    = "on-demand"
)

var streamName = regexp.MustCompile(`^[A-Za-z0-9_.-]{1,128}$`)

func AssertStreamName(name string) error {
	if !streamName.MatchString(name) {
		return fmt.Errorf(`Invalid stream name "%s"; use 1-128 letters, digits, ".", "_" or "-"`, name)
	}
	return nil
}

type Options struct {
	Mode           *string
	Shards         *int
	RetentionHours *int
	AllowDestroy   *bool
}

type Option func(*Options)

func WithMode(mode string) Option { return func(o *Options) { o.Mode = &mode } }

func WithShards(shards int) Option { return func(o *Options) { o.Shards = &shards } }

func WithRetentionHours(hours int) Option { return func(o *Options) { o.RetentionHours = &hours } }

func WithAllowDestroy(allow bool) Option { return func(o *Options) { o.AllowDestroy = &allow } }

type Stream struct {
	Provider string
	Name     string
	Options  Options
}

func New(provider, name string, options ...Option) (*Stream, error) {
	if provider != "aws" {
		return nil, fmt.Errorf("Stream provider \"%s\" is not supported yet (supported: aws)", provider)
	}
	if err := AssertStreamName(name); err != nil {
		return nil, err
	}
	var o Options
	for _, option := range options {
		option(&o)
	}
	if o.Mode != nil && *o.Mode != Provisioned && *o.Mode != OnDemand {
		return nil, fmt.Errorf("Unsupported stream mode \"%s\" (supported: provisioned, on-demand)", *o.Mode)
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
