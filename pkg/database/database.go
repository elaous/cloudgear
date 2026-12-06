// Package database declares a PostgreSQL database that `cloudgear apply` creates or adopts.
package database

import (
	"fmt"
	"regexp"
	"slices"
	"strings"

	"github.com/elaous/cloudgear/pkg/network"
)

// Declaration choices.
var (
	Providers        = []string{"neon", "aws"}
	Sizes            = []string{"micro", "small", "medium"}
	PostgresVersions = []int{14, 15, 16, 17}
)

var (
	rdsName     = regexp.MustCompile(`^[a-z][a-z0-9]*(-[a-z0-9]+)*$`)
	projectName = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9 ._-]{0,62}[A-Za-z0-9]$|^[A-Za-z0-9]$`)
	regionID    = regexp.MustCompile(`^(aws|azure)-[a-z0-9]+(-[a-z0-9]+)+$`)
)

// AssertDatabaseName checks a Neon project name.
func AssertDatabaseName(name string) error {
	if !projectName.MatchString(name) {
		return fmt.Errorf(`Invalid database name %q; use 1-64 letters, digits, spaces, ".", "_" or "-"`, name)
	}
	return nil
}

// AssertRegionID checks a Neon region id.
func AssertRegionID(region string) error {
	if !regionID.MatchString(region) {
		return fmt.Errorf(`Invalid Neon region %q; expected an id such as "aws-us-east-1"`, region)
	}
	return nil
}

// Options is the recorded declaration; a nil field is unset.
type Options struct {
	Region       *string
	Postgres     *int
	Size         *string
	Network      *network.Network
	AllowDestroy *bool
}

// Option declares a database option.
type Option func(*Options)

// WithRegion sets a Neon region id such as "aws-us-east-1".
func WithRegion(region string) Option { return func(o *Options) { o.Region = &region } }

// WithPostgres sets the major version: 14, 15, 16 or 17.
func WithPostgres(version int) Option { return func(o *Options) { o.Postgres = &version } }

// WithSize sets the aws instance size (db.t4g); the default is "micro".
func WithSize(size string) Option { return func(o *Options) { o.Size = &size } }

// WithNetwork places an aws database in an existing network.
func WithNetwork(n *network.Network) Option { return func(o *Options) { o.Network = n } }

// WithAllowDestroy lets `cloudgear destroy` delete the database.
func WithAllowDestroy(allow bool) Option { return func(o *Options) { o.AllowDestroy = &allow } }

// Database is a declaration; constructing it does nothing.
type Database struct {
	Provider string
	Name     string
	Options  Options
}

// New validates the declaration the way the TypeScript Database does.
func New(provider, name string, options ...Option) (*Database, error) {
	if !slices.Contains(Providers, provider) {
		return nil, fmt.Errorf("Database provider %q is not supported yet (supported: %s)", provider, strings.Join(Providers, ", "))
	}
	var o Options
	for _, option := range options {
		option(&o)
	}
	if provider == "aws" {
		if len(name) < 1 || len(name) > 40 || !rdsName.MatchString(name) {
			return nil, fmt.Errorf(`Invalid database name %q; start with a lower case letter and use up to 40 lower case letters, digits or single "-"`, name)
		}
		if o.Region != nil {
			return nil, fmt.Errorf("The region option is for neon databases; an aws database uses the router's region")
		}
	} else {
		if err := AssertDatabaseName(name); err != nil {
			return nil, err
		}
		if o.Size != nil || o.Network != nil {
			return nil, fmt.Errorf("The size and network options are for aws databases, not %q", provider)
		}
	}
	if o.Region != nil {
		if err := AssertRegionID(*o.Region); err != nil {
			return nil, err
		}
	}
	if o.Size != nil && !slices.Contains(Sizes, *o.Size) {
		return nil, fmt.Errorf("Unsupported database size %q (supported: %s)", *o.Size, strings.Join(Sizes, ", "))
	}
	if o.Postgres != nil && !slices.Contains(PostgresVersions, *o.Postgres) {
		return nil, fmt.Errorf("Unsupported Postgres version %d (supported: %s)", *o.Postgres, joinInts(PostgresVersions))
	}
	return &Database{Provider: provider, Name: name, Options: o}, nil
}

func joinInts(values []int) string {
	parts := make([]string, len(values))
	for i, v := range values {
		parts[i] = fmt.Sprint(v)
	}
	return strings.Join(parts, ", ")
}
