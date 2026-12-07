// Package network declares an existing network.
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

type Options struct {
	VPC            *string
	Subnets        []string
	SecurityGroups []string
}

type Option func(*Options)

func WithVPC(id string) Option { return func(o *Options) { o.VPC = &id } }

// An empty, non-nil list is declared and rejected.
func WithSubnets(ids []string) Option { return func(o *Options) { o.Subnets = ids } }

// An empty, non-nil list is declared and rejected.
func WithSecurityGroups(ids []string) Option { return func(o *Options) { o.SecurityGroups = ids } }

type Network struct {
	Provider string
	Options  Options
}

func New(provider string, options ...Option) (*Network, error) {
	if provider != "aws" {
		return nil, fmt.Errorf("Network provider \"%s\" is not supported yet (supported: aws)", provider)
	}
	var o Options
	for _, option := range options {
		option(&o)
	}
	if o.VPC != nil && !vpcID.MatchString(*o.VPC) {
		return nil, fmt.Errorf(`Invalid VPC id "%s"; expected an id such as "vpc-0123456789abcdef0"`, *o.VPC)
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
			return fmt.Errorf("Invalid %s id \"%s\"", singular, id)
		}
		seen[id] = true
	}
	if len(seen) != len(ids) {
		return fmt.Errorf("%s lists an id twice", label)
	}
	return nil
}
