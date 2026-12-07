package aws

import (
	"context"
	"fmt"
	"strings"
	"time"

	awssdk "github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/acm"
	"github.com/aws/aws-sdk-go-v2/service/acm/types"
	"github.com/elaous/cloudgear/cli/internal/apply"
	"github.com/elaous/cloudgear/cli/internal/config"
	"github.com/elaous/cloudgear/cli/internal/drivers/dns"
	"github.com/elaous/cloudgear/cli/internal/jsonx"
	"github.com/elaous/cloudgear/cli/internal/plan"
	"github.com/elaous/cloudgear/cli/internal/state"
)

const (
	recordAttempts = 36
	issueAttempts  = 180
	pollInterval   = 10 * time.Second
)

var certificateFailures = map[types.CertificateStatus]bool{
	types.CertificateStatusFailed: true, types.CertificateStatusValidationTimedOut: true, types.CertificateStatusRevoked: true,
	types.CertificateStatusInactive: true, types.CertificateStatusExpired: true,
}

type ACMAPI interface {
	RequestCertificate(ctx context.Context, in *acm.RequestCertificateInput, opts ...func(*acm.Options)) (*acm.RequestCertificateOutput, error)
	DescribeCertificate(ctx context.Context, in *acm.DescribeCertificateInput, opts ...func(*acm.Options)) (*acm.DescribeCertificateOutput, error)
	DeleteCertificate(ctx context.Context, in *acm.DeleteCertificateInput, opts ...func(*acm.Options)) (*acm.DeleteCertificateOutput, error)
	ListCertificates(ctx context.Context, in *acm.ListCertificatesInput, opts ...func(*acm.Options)) (*acm.ListCertificatesOutput, error)
}

func (c *clients) acm(region string) ACMAPI {
	return clientOf(c, "acm", region, func(cfg awssdk.Config) ACMAPI { return acm.NewFromConfig(cfg) })
}

// certificateSpec is CertificateComparable.
type certificateSpec struct {
	Domain, Region, DNSProvider, DNSZone, KeyAlgorithm string
	ForEndpoint                                        bool
	DNSToken                                           *config.SecretRef
}

func parseCertificateSpec(o jsonx.Object) certificateSpec {
	return certificateSpec{
		Domain: specString(o, "domain"), Region: specString(o, "region"), DNSProvider: specString(o, "dns_provider"), DNSZone: specString(o, "dns_zone"),
		KeyAlgorithm: optionMap(o)["key_algorithm"], ForEndpoint: specBool(o, "for_endpoint"), DNSToken: parseSecretRef(specObject(o, "dns_token")),
	}
}

// ACM reports RSA-2048 but takes RSA_2048.
func algorithmOf(o jsonx.Object) string {
	algorithm := optionMap(o)["key_algorithm"]
	if algorithm == "" {
		algorithm = "RSA_2048"
	}
	return strings.Replace(algorithm, "-", "_", 1)
}

type certificateDriver struct{ c *clients }

func (d certificateDriver) region(spec certificateSpec) string {
	if spec.Region != "" {
		return spec.Region
	}
	return d.c.region
}

func (d certificateDriver) regionOfArn(arn string) string {
	if region := arnPart(arn, 3); region != "" {
		return region
	}
	return d.c.region
}

func (d certificateDriver) describe(ctx context.Context, arn string) (*types.CertificateDetail, error) {
	out, err := d.c.acm(d.regionOfArn(arn)).DescribeCertificate(ctx, &acm.DescribeCertificateInput{CertificateArn: &arn})
	if err != nil {
		return nil, err
	}
	return out.Certificate, nil
}

func (d certificateDriver) wait(ctx context.Context, interval time.Duration) error {
	return d.c.sleep(ctx, interval)
}

// Safe to rerun after a partial failure.
func (d certificateDriver) validate(ctx context.Context, arn string, outputs *apply.Outputs, spec certificateSpec) error {
	var record *types.ResourceRecord
	d.c.logf("waiting for ACM's DNS validation record")
	for attempt := 0; attempt < recordAttempts && record == nil; attempt++ {
		cert, err := d.describe(ctx, arn)
		if err != nil {
			return err
		}
		if cert != nil && len(cert.DomainValidationOptions) > 0 {
			record = cert.DomainValidationOptions[0].ResourceRecord
		}
		if record == nil {
			if err := d.wait(ctx, pollInterval/2); err != nil {
				return err
			}
		}
	}
	if record == nil {
		return fmt.Errorf("ACM did not provide a DNS validation record for %s", arn)
	}

	name := strings.TrimSuffix(awssdk.ToString(record.Name), ".")
	value := awssdk.ToString(record.Value)
	*outputs = outputs.Set("validation_name", jsonx.String(name)).Set("validation_value", jsonx.String(value))
	zone, err := d.c.dnsFor(ctx, spec.DNSProvider, spec.DNSZone, spec.DNSToken)
	if err != nil {
		return err
	}
	// ACM shares one validation record per domain; reuse it.
	existing, err := zone.Get(ctx, name, "CNAME")
	if err != nil {
		return err
	}
	if existing != nil && !dns.SameTarget(first(existing.Values), value) {
		return fmt.Errorf("DNS record %s already exists with a different value (%s); remove it so the certificate can be validated", name, first(existing.Values))
	}
	if existing == nil {
		if err := zone.Upsert(ctx, dns.Record{Name: name, Type: "CNAME", Values: []string{value}, TTL: 300}); err != nil {
			return err
		}
		d.c.logf("wrote validation record " + name)
	} else {
		d.c.logf(fmt.Sprintf("validation record %s is already in place", name))
	}

	d.c.logf("waiting for the certificate to be issued")
	for attempt := 0; attempt < issueAttempts; attempt++ {
		cert, err := d.describe(ctx, arn)
		if err != nil {
			return err
		}
		if cert != nil {
			if cert.Status == types.CertificateStatusIssued {
				d.c.logf("certificate issued")
				return nil
			}
			if certificateFailures[cert.Status] {
				return fmt.Errorf("Certificate %s ended as %s", arn, cert.Status)
			}
		}
		if err := d.wait(ctx, pollInterval); err != nil {
			return err
		}
	}
	return fmt.Errorf("Timed out waiting for certificate %s to be issued; check the validation record %s", arn, name)
}

func (d certificateDriver) Create(ctx context.Context, entry plan.DesiredEntry, dc apply.DriverContext) (apply.Outputs, error) {
	spec := parseCertificateSpec(entry.Spec)
	outputs := apply.Outputs{}
	taken := false
	for _, typ := range []string{"@aws.CloudFront", "@aws.ApiGateway"} {
		if _, ok := dc.Entry(state.Key(typ, spec.Domain)); ok {
			taken = true
		}
	}
	// Fail early if the endpoint rejects the record; wildcards have none.
	if spec.ForEndpoint && !taken && !strings.HasPrefix(spec.Domain, "*.") {
		zone, err := d.c.dnsFor(ctx, spec.DNSProvider, spec.DNSZone, spec.DNSToken)
		if err != nil {
			return nil, err
		}
		record, err := zone.Get(ctx, spec.Domain, "CNAME")
		if err != nil {
			return nil, err
		}
		if record != nil {
			return nil, fmt.Errorf("DNS record %s already exists (CNAME %s); remove it or serve the site from another name", spec.Domain, first(record.Values))
		}
	}
	input := &acm.RequestCertificateInput{DomainName: &spec.Domain, ValidationMethod: types.ValidationMethodDns}
	if spec.KeyAlgorithm != "" {
		input.KeyAlgorithm = types.KeyAlgorithm(spec.KeyAlgorithm)
	}
	if d.c.tagger != nil {
		for _, tag := range d.c.tagger(spec.Domain) {
			input.Tags = append(input.Tags, types.Tag{Key: awssdk.String(tag.Key), Value: awssdk.String(tag.Value)})
		}
	}
	requested, err := d.c.acm(d.region(spec)).RequestCertificate(ctx, input)
	if err != nil {
		return nil, err
	}
	arn := awssdk.ToString(requested.CertificateArn)
	outputs = outputs.Set("arn", jsonx.String(arn))
	d.c.logf("requested a certificate for " + spec.Domain)
	if err := d.validate(ctx, arn, &outputs, spec); err != nil {
		return nil, &apply.PartialError{Cause: err, Outputs: outputs}
	}
	return outputs, nil
}

func (d certificateDriver) Update(ctx context.Context, entry plan.DesiredEntry, current state.Entry, _ []string, _ apply.DriverContext) (apply.Outputs, error) {
	arn := specString(current.Outputs, "arn")
	if arn == "" {
		return nil, fmt.Errorf("Certificate state has no ARN; destroy and apply again")
	}
	spec := parseCertificateSpec(entry.Spec)
	wanted := d.region(spec)
	if have := d.regionOfArn(arn); have != wanted {
		return nil, fmt.Errorf("Certificate %s cannot move from %s to %s; destroy it and apply again", entry.PhysicalName, have, wanted)
	}
	if algorithmOf(current.Spec) != algorithmOf(entry.Spec) {
		return nil, fmt.Errorf("Certificate %s cannot change key_algorithm; destroy it and apply again", entry.PhysicalName)
	}
	// Imported certificates have no validation record to wait for.
	if specString(current.Outputs, "validated") == "externally" {
		return append(apply.Outputs{}, current.Outputs...), nil
	}
	// Issued certificates need no validation or DNS.
	cert, err := d.describe(ctx, arn)
	if err != nil {
		return nil, err
	}
	if cert != nil && cert.Status == types.CertificateStatusIssued {
		d.c.logf(fmt.Sprintf("certificate %s is issued; nothing to do", entry.PhysicalName))
		return append(apply.Outputs{}, current.Outputs...), nil
	}
	outputs := append(apply.Outputs{}, current.Outputs...)
	if err := d.validate(ctx, arn, &outputs, spec); err != nil {
		return nil, &apply.PartialError{Cause: err, Outputs: current.Outputs}
	}
	return outputs, nil
}

func (d certificateDriver) Delete(ctx context.Context, current state.Entry, _ apply.DriverContext) error {
	// The validation record stays; ACM shares it per domain.
	if name := specString(current.Outputs, "validation_name"); name != "" {
		d.c.logf(fmt.Sprintf("leaving the validation record %s in place", name))
	}
	arn := specString(current.Outputs, "arn")
	if arn == "" {
		return nil
	}
	// CloudFront releases the certificate after its distribution is gone.
	for attempt := 0; ; attempt++ {
		_, err := d.c.acm(d.regionOfArn(arn)).DeleteCertificate(ctx, &acm.DeleteCertificateInput{CertificateArn: &arn})
		if err == nil || isCode(err, "ResourceNotFoundException") {
			return nil
		}
		if !isCode(err, "ResourceInUseException") || attempt >= 30 {
			return err
		}
		if err := d.wait(ctx, 20*time.Second); err != nil {
			return err
		}
	}
}
