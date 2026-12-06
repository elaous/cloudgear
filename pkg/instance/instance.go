// Package instance declares a virtual machine that `cloudgear apply` creates or adopts.
package instance

import (
	"fmt"
	"regexp"
	"slices"
	"strings"

	"github.com/elaous/cloudgear/pkg/network"
)

// Sizes an instance may declare (t4g, arm64); the default is "micro".
var Sizes = []string{"micro", "small", "medium"}

// MaxUserDataBytes caps the first-boot script.
const MaxUserDataBytes = 16384

var (
	instanceName = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9 ._-]{0,127}$`)
	ami          = regexp.MustCompile(`^ami-[0-9a-f]{8,17}$`)
	keyName      = regexp.MustCompile(`^[\x20-\x7E]{1,255}$`)
	profileName  = regexp.MustCompile(`^[\w+=,.@-]{1,128}$`)
)

// Options is the recorded declaration; a nil field is unset.
type Options struct {
	Size         *string
	Image        *string
	DiskGB       *int
	KeyName      *string
	Profile      *string
	UserData     *string
	Network      *network.Network
	AllowDestroy *bool
}

// Option declares an instance option.
type Option func(*Options)

// WithSize sets "micro", "small" or "medium".
func WithSize(size string) Option { return func(o *Options) { o.Size = &size } }

// WithImage sets an AMI id; without it the latest Amazon Linux 2023 (arm64) is used.
func WithImage(id string) Option { return func(o *Options) { o.Image = &id } }

// WithDiskGB sets the root volume size in GB.
func WithDiskGB(gb int) Option { return func(o *Options) { o.DiskGB = &gb } }

// WithKeyName names an existing key pair to log in with SSH.
func WithKeyName(name string) Option { return func(o *Options) { o.KeyName = &name } }

// WithProfile names an existing instance profile.
func WithProfile(name string) Option { return func(o *Options) { o.Profile = &name } }

// WithUserData sets the script run at first boot.
func WithUserData(script string) Option { return func(o *Options) { o.UserData = &script } }

// WithNetwork places the instance in an existing network; without it the default VPC is used.
func WithNetwork(n *network.Network) Option { return func(o *Options) { o.Network = n } }

// WithAllowDestroy lets `cloudgear destroy` terminate the instance.
func WithAllowDestroy(allow bool) Option { return func(o *Options) { o.AllowDestroy = &allow } }

// Instance is a declaration; constructing it does nothing.
type Instance struct {
	Provider string
	Name     string
	Options  Options
}

// New validates the declaration the way the TypeScript Instance does.
func New(provider, name string, options ...Option) (*Instance, error) {
	if provider != "aws" {
		return nil, fmt.Errorf("Instance provider %q is not supported yet (supported: aws)", provider)
	}
	if !instanceName.MatchString(name) {
		return nil, fmt.Errorf(`Invalid instance name %q; use 1-128 letters, digits, spaces, ".", "_" or "-"`, name)
	}
	var o Options
	for _, option := range options {
		option(&o)
	}
	if o.Size != nil && !slices.Contains(Sizes, *o.Size) {
		return nil, fmt.Errorf("Unsupported instance size %q (supported: %s)", *o.Size, strings.Join(Sizes, ", "))
	}
	if o.Image != nil && !ami.MatchString(*o.Image) {
		return nil, fmt.Errorf(`Invalid image %q; expected an AMI id such as "ami-0123456789abcdef0"`, *o.Image)
	}
	if o.DiskGB != nil && (*o.DiskGB < 1 || *o.DiskGB > 16384) {
		return nil, fmt.Errorf("diskGb must be a whole number from 1 to 16384; got %d", *o.DiskGB)
	}
	if o.KeyName != nil && !keyName.MatchString(*o.KeyName) {
		return nil, fmt.Errorf("Invalid keyName %q", *o.KeyName)
	}
	if o.Profile != nil && !profileName.MatchString(*o.Profile) {
		return nil, fmt.Errorf("Invalid profile %q", *o.Profile)
	}
	if o.UserData != nil && len(*o.UserData) > MaxUserDataBytes {
		return nil, fmt.Errorf("userData is over %d bytes", MaxUserDataBytes)
	}
	return &Instance{Provider: provider, Name: name, Options: o}, nil
}
