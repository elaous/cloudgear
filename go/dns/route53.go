package dns

import (
	"context"
	"fmt"
	"strings"
	"sync"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/config"
	"github.com/aws/aws-sdk-go-v2/service/route53"
	"github.com/aws/aws-sdk-go-v2/service/route53/types"

	"github.com/elaous/cloudgear/go/internal/cloudgearawsv1"
)

type route53API interface {
	ListHostedZonesByName(ctx context.Context, in *route53.ListHostedZonesByNameInput, optFns ...func(*route53.Options)) (*route53.ListHostedZonesByNameOutput, error)
	ListResourceRecordSets(ctx context.Context, in *route53.ListResourceRecordSetsInput, optFns ...func(*route53.Options)) (*route53.ListResourceRecordSetsOutput, error)
	ChangeResourceRecordSets(ctx context.Context, in *route53.ChangeResourceRecordSetsInput, optFns ...func(*route53.Options)) (*route53.ChangeResourceRecordSetsOutput, error)
}

type route53Driver struct {
	zone   string
	client route53API
	mu     sync.Mutex
	zoneID string
}

func newRoute53Driver(ctx context.Context, zone string, _ DriverOptions) (Driver, error) {
	cfg, err := config.LoadDefaultConfig(ctx)
	if err != nil {
		return nil, err
	}
	if cfg.Region == "" {
		cfg.Region = "us-east-1"
	}
	return &route53Driver{zone: zone, client: route53.NewFromConfig(cfg)}, nil
}

func (d *route53Driver) Upsert(ctx context.Context, record Record) error {
	ttl := record.TTL
	if ttl == 0 {
		ttl = DefaultTTL
	}
	values := make([]types.ResourceRecord, len(record.Values))
	for i, v := range record.Values {
		values[i] = types.ResourceRecord{Value: aws.String(cloudgearawsv1.Route53Value(string(record.Type), v))}
	}
	return d.change(ctx, types.ChangeActionUpsert, types.ResourceRecordSet{
		Name:            aws.String(withTrailingDot(record.Name)),
		Type:            types.RRType(record.Type),
		TTL:             aws.Int64(int64(ttl)),
		ResourceRecords: values,
	})
}

func (d *route53Driver) Remove(ctx context.Context, name string, recordType RecordType) error {
	existing, err := d.find(ctx, name, recordType)
	if err != nil || existing == nil {
		return err
	}
	return d.change(ctx, types.ChangeActionDelete, *existing)
}

func (d *route53Driver) Get(ctx context.Context, name string, recordType RecordType) (*Record, error) {
	existing, err := d.find(ctx, name, recordType)
	if err != nil || existing == nil {
		return nil, err
	}
	record := &Record{Name: name, Type: recordType}
	for _, r := range existing.ResourceRecords {
		record.Values = append(record.Values, aws.ToString(r.Value))
	}
	if existing.TTL != nil {
		record.TTL = int(*existing.TTL)
	}
	return record, nil
}

func (d *route53Driver) find(ctx context.Context, name string, recordType RecordType) (*types.ResourceRecordSet, error) {
	id, err := d.hostedZoneID(ctx)
	if err != nil {
		return nil, err
	}
	fqdn := strings.ToLower(withTrailingDot(name))
	start := strings.ReplaceAll(fqdn, "*", `\052`)
	input := &route53.ListResourceRecordSetsInput{
		HostedZoneId:    aws.String(id),
		StartRecordName: aws.String(start),
		StartRecordType: types.RRType(recordType),
	}
	for {
		out, err := d.client.ListResourceRecordSets(ctx, input)
		if err != nil {
			return nil, err
		}
		for i := range out.ResourceRecordSets {
			set := out.ResourceRecordSets[i]
			stored := strings.ToLower(aws.ToString(set.Name))
			if stored != start {
				return nil, nil
			}
			if string(set.Type) == string(recordType) {
				return &set, nil
			}
		}
		if !out.IsTruncated || out.NextRecordName == nil {
			return nil, nil
		}
		input.StartRecordName, input.StartRecordType, input.StartRecordIdentifier = out.NextRecordName, out.NextRecordType, out.NextRecordIdentifier
	}
}

func (d *route53Driver) change(ctx context.Context, action types.ChangeAction, set types.ResourceRecordSet) error {
	id, err := d.hostedZoneID(ctx)
	if err != nil {
		return err
	}
	_, err = d.client.ChangeResourceRecordSets(ctx, &route53.ChangeResourceRecordSetsInput{
		HostedZoneId: aws.String(id),
		ChangeBatch:  &types.ChangeBatch{Changes: []types.Change{{Action: action, ResourceRecordSet: &set}}},
	})
	return err
}

func (d *route53Driver) hostedZoneID(ctx context.Context) (string, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.zoneID != "" {
		return d.zoneID, nil
	}
	out, err := d.client.ListHostedZonesByName(ctx, &route53.ListHostedZonesByNameInput{DNSName: aws.String(d.zone), MaxItems: aws.Int32(5)})
	if err != nil {
		return "", err
	}
	for _, zone := range out.HostedZones {
		private := zone.Config != nil && zone.Config.PrivateZone
		if aws.ToString(zone.Name) == withTrailingDot(d.zone) && !private {
			d.zoneID = strings.TrimPrefix(aws.ToString(zone.Id), "/hostedzone/")
			return d.zoneID, nil
		}
	}
	return "", fmt.Errorf("No public Route 53 hosted zone named %q", d.zone)
}
