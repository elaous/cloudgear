package aws

import (
	"context"

	"github.com/elaous/cloudgear/cli/internal/apply"
	"github.com/elaous/cloudgear/cli/internal/config"
	"github.com/elaous/cloudgear/cli/internal/drivers/dns"
	"github.com/elaous/cloudgear/cli/internal/jsonx"
	"github.com/elaous/cloudgear/cli/internal/state"
)

func init() { extra = append(extra, edgeDrivers) }

func edgeDrivers(c *clients) apply.Drivers {
	if c.dnsFactory == nil {
		c.dnsFactory = c.recordDrivers()
	}
	return apply.Drivers{
		"@aws.Certificate": certificateDriver{c},
		"@aws.CloudFront":  cloudFrontDriver{c},
		"@aws.ECR":         ecrDriver{c},
		"@aws.Kinesis":     kinesisDriver{c},
		"@aws.EC2":         instanceDriver{c},
		"@aws.ElastiCache": elastiCacheDriver{c},
	}
}

// recordDrivers builds the DNS driver of a zone; a token is read from the secret the zone names.
func (c *clients) recordDrivers() DNSFactory {
	return func(ctx context.Context, provider, zone string, token *config.SecretRef) (DNSDriver, error) {
		var options dns.Options
		if token != nil {
			secret, err := dns.ReadSecretRef(ctx, *token, c.region)
			if err != nil {
				return nil, err
			}
			options.Token = secret
		}
		driver, err := dns.Create(ctx, provider, zone, options)
		if err != nil {
			return nil, err
		}
		return recordAdapter{driver}, nil
	}
}

type recordAdapter struct{ dns.Driver }

func (a recordAdapter) Upsert(ctx context.Context, r DNSRecord) error {
	return a.Driver.Upsert(ctx, dns.Record{Name: r.Name, Type: dns.RecordType(r.Type), Values: r.Values, TTL: r.TTL})
}

func (a recordAdapter) Remove(ctx context.Context, name, recordType string) error {
	return a.Driver.Remove(ctx, name, dns.RecordType(recordType))
}

func (a recordAdapter) Get(ctx context.Context, name, recordType string) (*DNSRecord, error) {
	r, err := a.Driver.Get(ctx, name, dns.RecordType(recordType))
	if err != nil || r == nil {
		return nil, err
	}
	return &DNSRecord{Name: r.Name, Type: string(r.Type), Values: r.Values, TTL: r.TTL}, nil
}

// optionMap is the options of a spec; a key the config did not set is missing.
func optionMap(spec jsonx.Object) map[string]string {
	options := map[string]string{}
	for _, kv := range stringMap(specObject(spec, "options")) {
		options[kv.Key] = kv.Value
	}
	return options
}

// destroyAllowed is the allow_destroy option of an entry that holds data.
func destroyAllowed(current state.Entry) bool {
	return optionMap(current.Spec)["allow_destroy"] == "true"
}
