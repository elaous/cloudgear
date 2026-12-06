// Package network declares an existing network that cloudgear never creates or changes.
package network

import (
	"fmt"
	"regexp"
)

// Lambda accepts up to 16 subnets and 5 security groups.
const (
	MaxSubnets        = 16
	MaxSecurityGroups = 5
)

var (
	vpcID           = regexp.MustCompile(`^vpc-[0-9a-f]{8,17}$`)
	subnetID        = regexp.MustCompile(`^subnet-[0-9a-f]{8,17}$`)
	securityGroupID = regexp.MustCompile(`^sg-[0-9a-f]{8,17}$`)
)

// Options is the recorded declaration; a nil field is unset.
type Options struct {
	VPC            *string
	Subnets        []string
	SecurityGroups []string
}

// Option declares a network option.
type Option func(*Options)

// WithVPC names an existing VPC; without it the region's default VPC is used.
func WithVPC(id string) Option { return func(o *Options) { o.VPC = &id } }

// WithSubnets lists subnet ids inside the VPC; an empty, non-nil list is declared and rejected.
func WithSubnets(ids []string) Option { return func(o *Options) { o.Subnets = ids } }

// WithSecurityGroups lists security group ids; an empty, non-nil list is declared and rejected.
func WithSecurityGroups(ids []string) Option { return func(o *Options) { o.SecurityGroups = ids } }

// Network is a declaration; constructing it does nothing.
type Network struct {
	Provider string
	Options  Options
}

// New validates the declaration the way the TypeScript Network does.
func New(provider string, options ...Option) (*Network, error) {
	if provider != "aws" {
		return nil, fmt.Errorf("Network provider %q is not supported yet (supported: aws)", provider)
	}
	var o Options
	for _, option := range options {
		option(&o)
	}
	if o.VPC != nil && !vpcID.MatchString(*o.VPC) {
		return nil, fmt.Errorf(`Invalid VPC id %q; expected an id such as "vpc-0123456789abcdef0"`, *o.VPC)
	}
	if o.VPC == nil && (o.Subnets != nil || o.SecurityGroups != nil) {
		return nil, fmt.Errorf("subnets and securityGroups need a vpc; omit all three to use the default VPC")
	}
	if err := assertIDs("subnets", "subnet", o.Subnets, subnetID, MaxSubnets); err != nil {
		return nil, err
	}
	if err := assertIDs("securityGroups", "securityGroup", o.SecurityGroups, securityGroupID, MaxSecurityGroups); err != nil {
		return nil, err
	}
	return &Network{Provider: provider, Options: o}, nil
}

func assertIDs(label, singular string, ids []string, pattern *regexp.Regexp, max int) error {
	if ids == nil {
		return nil
	}
	if len(ids) == 0 {
		return fmt.Errorf("%s must not be empty; omit it to use the default", label)
	}
	if len(ids) > max {
		return fmt.Errorf("%s accepts at most %d ids; got %d", label, max, len(ids))
	}
	seen := make(map[string]bool, len(ids))
	for _, id := range ids {
		if !pattern.MatchString(id) {
			return fmt.Errorf("Invalid %s id %q", singular, id)
		}
		seen[id] = true
	}
	if len(seen) != len(ids) {
		return fmt.Errorf("%s lists an id twice", label)
	}
	return nil
}
