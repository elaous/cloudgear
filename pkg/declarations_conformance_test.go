package pkg_test

import (
	"encoding/json"
	"fmt"
	"os"
	"reflect"
	"strings"
	"testing"

	"github.com/elaous/cloudgear/pkg/database"
	"github.com/elaous/cloudgear/pkg/debug"
	"github.com/elaous/cloudgear/pkg/iam"
	"github.com/elaous/cloudgear/pkg/instance"
	"github.com/elaous/cloudgear/pkg/network"
	"github.com/elaous/cloudgear/pkg/registry"
	"github.com/elaous/cloudgear/pkg/stream"
)

type declarationCase struct {
	In    json.RawMessage `json:"in"`
	Out   any             `json:"out"`
	Error *string         `json:"error"`
}

type declaration struct {
	Provider string          `json:"provider"`
	Name     string          `json:"name"`
	Options  declarationOpts `json:"options"`
	Document any             `json:"document"`
}

type declarationOpts struct {
	Size             *string                    `json:"size"`
	Image            *string                    `json:"image"`
	DiskGB           *int                       `json:"diskGb"`
	KeyName          *string                    `json:"keyName"`
	Profile          *string                    `json:"profile"`
	UserData         *string                    `json:"userData"`
	Network          *struct{ Provider string } `json:"network"`
	AllowDestroy     *bool                      `json:"allowDestroy"`
	ScanOnPush       *bool                      `json:"scanOnPush"`
	ImmutableTags    *bool                      `json:"immutableTags"`
	KeepUntaggedDays json.RawMessage            `json:"keepUntaggedDays"`
	Mode             *string                    `json:"mode"`
	Shards           *int                       `json:"shards"`
	RetentionHours   *int                       `json:"retentionHours"`
	Region           *string                    `json:"region"`
	Postgres         *int                       `json:"postgres"`
	VPC              *string                    `json:"vpc"`
	Subnets          *[]string                  `json:"subnets"`
	SecurityGroups   *[]string                  `json:"securityGroups"`
}

func loadDeclarations(t *testing.T) map[string][]declarationCase {
	t.Helper()
	data, err := os.ReadFile("../tests/conformance/declarations.json")
	if err != nil {
		t.Fatal(err)
	}
	var cases map[string][]declarationCase
	if err := json.Unmarshal(data, &cases); err != nil {
		t.Fatal(err)
	}
	return cases
}

func runDeclarations(t *testing.T, cases map[string][]declarationCase, key string, fn func(in json.RawMessage) (any, error)) {
	t.Helper()
	if len(cases[key]) == 0 {
		t.Fatalf("no %s cases", key)
	}
	for _, c := range cases[key] {
		got, err := fn(c.In)
		if c.Error != nil {
			if err == nil || !strings.Contains(err.Error(), *c.Error) {
				t.Errorf("%s(%s): want error %q, got %v %v", key, c.In, *c.Error, got, err)
			}
			continue
		}
		if err != nil {
			t.Errorf("%s(%s): unexpected error %v", key, c.In, err)
			continue
		}
		encoded, _ := json.Marshal(got)
		var roundTrip any
		_ = json.Unmarshal(encoded, &roundTrip)
		if !reflect.DeepEqual(roundTrip, c.Out) {
			t.Errorf("%s(%s): want %v, got %v", key, c.In, c.Out, roundTrip)
		}
	}
}

func decode[T any](in json.RawMessage) T {
	var v T
	if err := json.Unmarshal(in, &v); err != nil {
		panic(fmt.Sprintf("decode %s: %v", in, err))
	}
	return v
}

func text(in json.RawMessage) string          { return decode[string](in) }
func anyValue(in json.RawMessage) any         { return decode[any](in) }
func declared(in json.RawMessage) declaration { return decode[declaration](in) }

func nameChecker(check func(string) error) func(json.RawMessage) (any, error) {
	return func(in json.RawMessage) (any, error) {
		name := text(in)
		return name, check(name)
	}
}

func networkOf(o declarationOpts) (*network.Network, error) {
	if o.Network == nil {
		return nil, nil
	}
	return network.New(o.Network.Provider)
}

func TestDeclarationConformance(t *testing.T) {
	cases := loadDeclarations(t)

	runDeclarations(t, cases, "repositoryName", nameChecker(registry.AssertRepositoryName))
	runDeclarations(t, cases, "streamName", nameChecker(stream.AssertStreamName))
	runDeclarations(t, cases, "databaseName", nameChecker(database.AssertDatabaseName))
	runDeclarations(t, cases, "regionId", nameChecker(database.AssertRegionID))
	runDeclarations(t, cases, "policyName", func(in json.RawMessage) (any, error) {
		name := text(in)
		return name, iam.AssertPolicyName(name)
	})
	runDeclarations(t, cases, "policyDocument", func(in json.RawMessage) (any, error) {
		return true, iam.AssertPolicyDocument(anyValue(in), "policy")
	})
	runDeclarations(t, cases, "broadStatements", func(in json.RawMessage) (any, error) {
		document, _ := anyValue(in).(map[string]any)
		return iam.BroadStatements(document), nil
	})
	runDeclarations(t, cases, "redact", func(in json.RawMessage) (any, error) {
		return debug.Redact(anyValue(in)), nil
	})

	runDeclarations(t, cases, "instance", func(in json.RawMessage) (any, error) {
		d := declared(in)
		o := d.Options
		n, err := networkOf(o)
		if err != nil {
			return nil, err
		}
		var options []instance.Option
		if o.Size != nil {
			options = append(options, instance.WithSize(*o.Size))
		}
		if o.Image != nil {
			options = append(options, instance.WithImage(*o.Image))
		}
		if o.DiskGB != nil {
			options = append(options, instance.WithDiskGB(*o.DiskGB))
		}
		if o.KeyName != nil {
			options = append(options, instance.WithKeyName(*o.KeyName))
		}
		if o.Profile != nil {
			options = append(options, instance.WithProfile(*o.Profile))
		}
		if o.UserData != nil {
			options = append(options, instance.WithUserData(*o.UserData))
		}
		if n != nil {
			options = append(options, instance.WithNetwork(n))
		}
		if o.AllowDestroy != nil {
			options = append(options, instance.WithAllowDestroy(*o.AllowDestroy))
		}
		_, err = instance.New(d.Provider, d.Name, options...)
		return true, err
	})

	runDeclarations(t, cases, "network", func(in json.RawMessage) (any, error) {
		d := declared(in)
		var options []network.Option
		if d.Options.VPC != nil {
			options = append(options, network.WithVPC(*d.Options.VPC))
		}
		if d.Options.Subnets != nil {
			options = append(options, network.WithSubnets(*d.Options.Subnets))
		}
		if d.Options.SecurityGroups != nil {
			options = append(options, network.WithSecurityGroups(*d.Options.SecurityGroups))
		}
		_, err := network.New(d.Provider, options...)
		return true, err
	})

	runDeclarations(t, cases, "registry", func(in json.RawMessage) (any, error) {
		d := declared(in)
		o := d.Options
		var options []registry.Option
		if o.ScanOnPush != nil {
			options = append(options, registry.WithScanOnPush(*o.ScanOnPush))
		}
		if o.ImmutableTags != nil {
			options = append(options, registry.WithImmutableTags(*o.ImmutableTags))
		}
		if string(o.KeepUntaggedDays) == "false" {
			options = append(options, registry.WithKeepUntaggedForever())
		} else if o.KeepUntaggedDays != nil {
			var days int
			if err := json.Unmarshal(o.KeepUntaggedDays, &days); err != nil {
				return nil, err
			}
			options = append(options, registry.WithKeepUntaggedDays(days))
		}
		if o.AllowDestroy != nil {
			options = append(options, registry.WithAllowDestroy(*o.AllowDestroy))
		}
		_, err := registry.New(d.Provider, d.Name, options...)
		return true, err
	})

	runDeclarations(t, cases, "stream", func(in json.RawMessage) (any, error) {
		d := declared(in)
		o := d.Options
		var options []stream.Option
		if o.Mode != nil {
			options = append(options, stream.WithMode(*o.Mode))
		}
		if o.Shards != nil {
			options = append(options, stream.WithShards(*o.Shards))
		}
		if o.RetentionHours != nil {
			options = append(options, stream.WithRetentionHours(*o.RetentionHours))
		}
		if o.AllowDestroy != nil {
			options = append(options, stream.WithAllowDestroy(*o.AllowDestroy))
		}
		_, err := stream.New(d.Provider, d.Name, options...)
		return true, err
	})

	runDeclarations(t, cases, "database", func(in json.RawMessage) (any, error) {
		d := declared(in)
		o := d.Options
		n, err := networkOf(o)
		if err != nil {
			return nil, err
		}
		var options []database.Option
		if o.Region != nil {
			options = append(options, database.WithRegion(*o.Region))
		}
		if o.Postgres != nil {
			options = append(options, database.WithPostgres(*o.Postgres))
		}
		if o.Size != nil {
			options = append(options, database.WithSize(*o.Size))
		}
		if n != nil {
			options = append(options, database.WithNetwork(n))
		}
		if o.AllowDestroy != nil {
			options = append(options, database.WithAllowDestroy(*o.AllowDestroy))
		}
		_, err = database.New(d.Provider, d.Name, options...)
		return true, err
	})

	runDeclarations(t, cases, "policy", func(in json.RawMessage) (any, error) {
		d := declared(in)
		document, _ := d.Document.(map[string]any)
		_, err := iam.New(d.Provider, iam.Options{Name: d.Name, Document: document})
		return true, err
	})
}
