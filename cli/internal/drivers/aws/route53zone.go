package aws

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"strings"

	awssdk "github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/route53"
	"github.com/aws/aws-sdk-go-v2/service/route53/types"
	"github.com/elaous/cloudgear/cli/internal/apply"
	"github.com/elaous/cloudgear/cli/internal/plan"
	"github.com/elaous/cloudgear/cli/internal/state"
)

// route53Region is where the Route 53 API of the aws partition lives.
const route53Region = "us-east-1"

type Route53API interface {
	CreateHostedZone(ctx context.Context, in *route53.CreateHostedZoneInput, opts ...func(*route53.Options)) (*route53.CreateHostedZoneOutput, error)
	GetHostedZone(ctx context.Context, in *route53.GetHostedZoneInput, opts ...func(*route53.Options)) (*route53.GetHostedZoneOutput, error)
	ListHostedZonesByName(ctx context.Context, in *route53.ListHostedZonesByNameInput, opts ...func(*route53.Options)) (*route53.ListHostedZonesByNameOutput, error)
	ListResourceRecordSets(ctx context.Context, in *route53.ListResourceRecordSetsInput, opts ...func(*route53.Options)) (*route53.ListResourceRecordSetsOutput, error)
	DeleteHostedZone(ctx context.Context, in *route53.DeleteHostedZoneInput, opts ...func(*route53.Options)) (*route53.DeleteHostedZoneOutput, error)
	ChangeTagsForResource(ctx context.Context, in *route53.ChangeTagsForResourceInput, opts ...func(*route53.Options)) (*route53.ChangeTagsForResourceOutput, error)
}

func (c *clients) route53() Route53API {
	return clientOf(c, "route53", route53Region, func(cfg awssdk.Config) Route53API { return route53.NewFromConfig(cfg) })
}

func zoneIDOf(id *string) string { return strings.TrimPrefix(awssdk.ToString(id), "/hostedzone/") }

func nameServers(delegation *types.DelegationSet) []string {
	if delegation == nil {
		return nil
	}
	return delegation.NameServers
}

func zoneOutputs(id string, delegation *types.DelegationSet) apply.Outputs {
	return apply.Out("zone_id", id, "name_servers", strings.Join(nameServers(delegation), ","))
}

type route53ZoneDriver struct{ c *clients }

// findPublic returns the first public zone of the name, like the record driver.
func (d route53ZoneDriver) findPublic(ctx context.Context, name string) (string, error) {
	dnsName := name + "."
	out, err := d.c.route53().ListHostedZonesByName(ctx, &route53.ListHostedZonesByNameInput{DNSName: &dnsName, MaxItems: awssdk.Int32(5)})
	if err != nil {
		return "", err
	}
	for _, zone := range out.HostedZones {
		if awssdk.ToString(zone.Name) == dnsName && (zone.Config == nil || !zone.Config.PrivateZone) {
			return zoneIDOf(zone.Id), nil
		}
	}
	return "", nil
}

func (d route53ZoneDriver) ensure(ctx context.Context, entry plan.DesiredEntry) (apply.Outputs, error) {
	name := strings.TrimSuffix(entry.PhysicalName, ".")
	api := d.c.route53()
	id, err := d.findPublic(ctx, name)
	if err != nil {
		return nil, err
	}
	if id != "" {
		d.c.logf("adopted existing hosted zone " + name)
		got, err := api.GetHostedZone(ctx, &route53.GetHostedZoneInput{Id: &id})
		if err != nil {
			return nil, err
		}
		return zoneOutputs(id, got.DelegationSet), nil
	}
	reference := make([]byte, 16)
	if _, err := rand.Read(reference); err != nil {
		return nil, err
	}
	comment := "cloudgear: " + entry.Name
	created, err := api.CreateHostedZone(ctx, &route53.CreateHostedZoneInput{
		Name: &name, CallerReference: awssdk.String(hex.EncodeToString(reference)),
		HostedZoneConfig: &types.HostedZoneConfig{Comment: &comment, PrivateZone: false},
	})
	if err != nil {
		return nil, err
	}
	id = zoneIDOf(created.HostedZone.Id)
	outputs := zoneOutputs(id, created.DelegationSet)
	d.c.logf(fmt.Sprintf("created hosted zone %s; delegate the domain to %s", name, strings.Join(nameServers(created.DelegationSet), ", ")))
	if d.c.tagger != nil {
		input := &route53.ChangeTagsForResourceInput{ResourceId: &id, ResourceType: types.TagResourceTypeHostedzone}
		for _, tag := range d.c.tagger(entry.Name) {
			input.AddTags = append(input.AddTags, types.Tag{Key: awssdk.String(tag.Key), Value: awssdk.String(tag.Value)})
		}
		if _, err := api.ChangeTagsForResource(ctx, input); err != nil {
			return nil, &apply.PartialError{Cause: err, Outputs: outputs}
		}
	}
	return outputs, nil
}

func (d route53ZoneDriver) Create(ctx context.Context, entry plan.DesiredEntry, _ apply.DriverContext) (apply.Outputs, error) {
	return d.ensure(ctx, entry)
}

func (d route53ZoneDriver) Update(ctx context.Context, entry plan.DesiredEntry, _ state.Entry, _ []string, _ apply.DriverContext) (apply.Outputs, error) {
	return d.ensure(ctx, entry)
}

// foreignRecords are the records other than the apex NS and SOA that every zone has.
func (d route53ZoneDriver) foreignRecords(ctx context.Context, id, name string) ([]string, error) {
	api := d.c.route53()
	apex := name + "."
	input := &route53.ListResourceRecordSetsInput{HostedZoneId: &id}
	var found []string
	for {
		out, err := api.ListResourceRecordSets(ctx, input)
		if err != nil {
			return nil, err
		}
		for _, set := range out.ResourceRecordSets {
			isApexDefault := awssdk.ToString(set.Name) == apex && (set.Type == types.RRTypeNs || set.Type == types.RRTypeSoa)
			if !isApexDefault {
				found = append(found, fmt.Sprintf("%s %s", strings.TrimSuffix(awssdk.ToString(set.Name), "."), set.Type))
			}
		}
		if !out.IsTruncated {
			return found, nil
		}
		input.StartRecordName, input.StartRecordType, input.StartRecordIdentifier = out.NextRecordName, out.NextRecordType, out.NextRecordIdentifier
	}
}

func (d route53ZoneDriver) Delete(ctx context.Context, current state.Entry, _ apply.DriverContext) error {
	name := strings.TrimSuffix(current.PhysicalName, ".")
	id := specString(current.Outputs, "zone_id")
	if id == "" {
		var err error
		if id, err = d.findPublic(ctx, name); err != nil || id == "" {
			return err
		}
	}
	records, err := d.foreignRecords(ctx, id, name)
	if err != nil {
		return ignoreCode(err, "NoSuchHostedZone")
	}
	if len(records) > 0 {
		shown := records
		if len(shown) > 5 {
			shown = append(append([]string{}, shown[:5]...), "...")
		}
		return fmt.Errorf(`Refusing to delete hosted zone "%s": it still holds %d record(s) (%s). Remove them, then apply again.`, name, len(records), strings.Join(shown, ", "))
	}
	if _, err := d.c.route53().DeleteHostedZone(ctx, &route53.DeleteHostedZoneInput{Id: &id}); err != nil {
		return ignoreCode(err, "NoSuchHostedZone")
	}
	d.c.logf("deleted hosted zone " + name)
	return nil
}
