package analyze

import (
	"strings"
	"testing"

	"github.com/elaous/cloudgear/cli/internal/jsonx"
)

func TestDeclValidationWithoutSyntaxTree(t *testing.T) {
	policyDoc := jsonx.Object{
		{Key: "Version", Value: jsonx.String("2012-10-17")},
		{Key: "Statement", Value: jsonx.Array{jsonx.Object{
			{Key: "Effect", Value: jsonx.String("Allow")},
			{Key: "Action", Value: jsonx.String("s3:GetObject")},
			{Key: "Resource", Value: jsonx.String("*")},
		}}},
	}
	cases := []struct {
		name string
		run  func() error
		want string
	}{
		{"network provider", func() error {
			_, err := (&NetworkDecl{At: "a.ts:1: Network", Provider: "gcp"}).validate()
			return err
		}, `a.ts:1: Network provider must be "aws"`},
		{"network subnets need vpc", func() error {
			_, err := (&NetworkDecl{At: "a.ts:1: Network", Provider: "aws", Subnets: OptionalStrings{Values: []string{"subnet-0123456789abcdef0"}, Set: true}}).validate()
			return err
		}, "subnets and securityGroups need a vpc"},
		{"cache engine", func() error {
			_, err := (&CacheDecl{At: "a.ts:1", Name: "c", Engine: OptionalString{Value: "x", Set: true}}).validate(&Model{})
			return err
		}, `Unsupported cache engine "x"`},
		{"instance size", func() error {
			_, err := (&InstanceDecl{At: "a.ts:1", Name: "i", Size: OptionalString{Value: "huge", Set: true}}).validate(&Model{})
			return err
		}, `Unsupported instance size "huge"`},
		{"dns provider", func() error {
			_, err := (&DNSDecl{At: "a.ts:1", Provider: "other", Domain: "example.com"}).validate()
			return err
		}, `DNS provider must be "gandi" or "aws"`},
		{"dns manage zone", func() error {
			_, err := (&DNSDecl{At: "a.ts:1", Provider: "gandi", Domain: "example.com", ManageZone: true}).validate()
			return err
		}, "manageZone is only supported for the aws DNS provider"},
		{"cert provider", func() error {
			_, err := (&CertDecl{At: "a.ts:1", Provider: "azure"}).validate(nil)
			return err
		}, `Cert provider must be "aws" or "gcp"`},
		{"cert gcp region", func() error {
			_, err := (&CertDecl{At: "a.ts:1", Provider: "gcp", Region: "us-east-1"}).validate(nil)
			return err
		}, "a gcp Cert is global"},
		{"policy name", func() error {
			_, err := (&PolicyDecl{At: "a.ts:1", Provider: "aws", Name: "cloudgear-x", Document: policyDoc}).validate(&Model{}, map[string]string{})
			return err
		}, "is reserved"},
		{"policy needs document", func() error {
			_, err := (&PolicyDecl{At: "a.ts:1", Provider: "aws", Name: "p"}).validate(&Model{}, map[string]string{})
			return err
		}, "a Policy needs a document"},
		{"web site provider", func() error {
			_, _, _, err := (&WebSiteDecl{At: "a.ts:1", Provider: "azure"}).validate(nil)
			return err
		}, `BlobStoreWebSite supports providers "aws" and "gcp"`},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			err := c.run()
			if err == nil || !strings.Contains(err.Error(), c.want) {
				t.Fatalf("got %v, want an error containing %q", err, c.want)
			}
		})
	}
}

func TestNetworkDeclOptions(t *testing.T) {
	d := &NetworkDecl{At: "a.ts:1: Network", Provider: "aws", VPC: OptionalString{Value: "vpc-0123456789abcdef0", Set: true}}
	got, err := d.validate()
	if err != nil || len(got) != 1 || got[0] != (Option{"vpc", "vpc-0123456789abcdef0"}) {
		t.Fatalf("got %v, %v", got, err)
	}
	if got, _ := (*NetworkDecl)(nil).options(); len(got) != 1 || got[0] != (Option{"vpc", "default"}) {
		t.Fatalf("no network must mean the default VPC, got %v", got)
	}
}
