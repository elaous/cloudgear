// Package instance declares a virtual machine.
package instance

import (
	"fmt"
	"regexp"
	"slices"
	"strings"

	"github.com/elaous/cloudgear/pkg/network"
)

var Sizes = []string{"micro", "small", "medium"}

const MaxUserDataBytes = 16384

var (
	instanceName = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9 ._-]{0,127}$`)
	ami          = regexp.MustCompile(`^ami-[0-9a-f]{8,17}$`)
	keyName      = regexp.MustCompile(`^[\x20-\x7E]{1,255}$`)
	profileName  = regexp.MustCompile(`^[\w+=,.@-]{1,128}$`)
)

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

type Option func(*Options)

func WithSize(size string) Option { return func(o *Options) { o.Size = &size } }

func WithImage(id string) Option { return func(o *Options) { o.Image = &id } }

func WithDiskGB(gb int) Option { return func(o *Options) { o.DiskGB = &gb } }

func WithKeyName(name string) Option { return func(o *Options) { o.KeyName = &name } }

func WithProfile(name string) Option { return func(o *Options) { o.Profile = &name } }

func WithUserData(script string) Option { return func(o *Options) { o.UserData = &script } }

func WithNetwork(n *network.Network) Option { return func(o *Options) { o.Network = n } }

func WithAllowDestroy(allow bool) Option { return func(o *Options) { o.AllowDestroy = &allow } }

type Instance struct {
	Provider string
	Name     string
	Options  Options
}

func New(provider, name string, options ...Option) (*Instance, error) {
	if provider != "aws" {
		return nil, fmt.Errorf("Instance provider \"%s\" is not supported yet (supported: aws)", provider)
	}
	if !instanceName.MatchString(name) {
		return nil, fmt.Errorf(`Invalid instance name "%s"; use 1-128 letters, digits, spaces, ".", "_" or "-"`, name)
	}
	var o Options
	for _, option := range options {
		option(&o)
	}
	if o.Size != nil && !slices.Contains(Sizes, *o.Size) {
		return nil, fmt.Errorf("Unsupported instance size \"%s\" (supported: %s)", *o.Size, strings.Join(Sizes, ", "))
	}
	if o.Image != nil && !ami.MatchString(*o.Image) {
		return nil, fmt.Errorf(`Invalid image "%s"; expected an AMI id such as "ami-0123456789abcdef0"`, *o.Image)
	}
	if o.DiskGB != nil && (*o.DiskGB < 1 || *o.DiskGB > 16384) {
		return nil, fmt.Errorf("diskGb must be a whole number from 1 to 16384; got %d", *o.DiskGB)
	}
	if o.KeyName != nil && !keyName.MatchString(*o.KeyName) {
		return nil, fmt.Errorf("Invalid keyName \"%s\"", *o.KeyName)
	}
	if o.Profile != nil && !profileName.MatchString(*o.Profile) {
		return nil, fmt.Errorf("Invalid profile \"%s\"", *o.Profile)
	}
	if o.UserData != nil && len(*o.UserData) > MaxUserDataBytes {
		return nil, fmt.Errorf("userData is over %d bytes", MaxUserDataBytes)
	}
	return &Instance{Provider: provider, Name: name, Options: o}, nil
}
