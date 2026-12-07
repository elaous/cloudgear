package aws

import (
	"context"
	"fmt"
	"strings"
	"time"

	awssdk "github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/sesv2"
	"github.com/aws/aws-sdk-go-v2/service/sesv2/types"
	"github.com/elaous/cloudgear/cli/internal/apply"
	"github.com/elaous/cloudgear/cli/internal/config"
	"github.com/elaous/cloudgear/cli/internal/drivers/dns"
	"github.com/elaous/cloudgear/cli/internal/jsonx"
	"github.com/elaous/cloudgear/cli/internal/plan"
	"github.com/elaous/cloudgear/cli/internal/state"
)

const (
	sesAttempts  = 90
	sesWait      = 10 * time.Second
	sesRecordTTL = 300
	spfValue     = "v=spf1 include:amazonses.com ~all"
)

type SESv2API interface {
	CreateEmailIdentity(ctx context.Context, in *sesv2.CreateEmailIdentityInput, opts ...func(*sesv2.Options)) (*sesv2.CreateEmailIdentityOutput, error)
	GetEmailIdentity(ctx context.Context, in *sesv2.GetEmailIdentityInput, opts ...func(*sesv2.Options)) (*sesv2.GetEmailIdentityOutput, error)
	DeleteEmailIdentity(ctx context.Context, in *sesv2.DeleteEmailIdentityInput, opts ...func(*sesv2.Options)) (*sesv2.DeleteEmailIdentityOutput, error)
	PutEmailIdentityMailFromAttributes(ctx context.Context, in *sesv2.PutEmailIdentityMailFromAttributesInput, opts ...func(*sesv2.Options)) (*sesv2.PutEmailIdentityMailFromAttributesOutput, error)
}

func (c *clients) sesv2(region string) SESv2API {
	return clientOf(c, "sesv2", region, func(cfg awssdk.Config) SESv2API { return sesv2.NewFromConfig(cfg) })
}

type sesSpec struct {
	Domain, Region, MailFromSubdomain, DMARCPolicy string
	DNSProvider, DNSZone                           string
	DNSToken                                       *config.SecretRef
}

func parseSESSpec(o jsonx.Object, defaultRegion string) sesSpec {
	s := sesSpec{
		Domain: specString(o, "domain"), Region: specString(o, "region"), MailFromSubdomain: specString(o, "mail_from_subdomain"),
		DMARCPolicy: specString(o, "dmarc_policy"), DNSProvider: specString(o, "dns_provider"), DNSZone: specString(o, "dns_zone"),
		DNSToken: parseSecretRef(specObject(o, "dns_token")),
	}
	if s.Region == "" {
		s.Region = defaultRegion
	}
	return s
}

func (s sesSpec) mailFromDomain() string {
	if s.MailFromSubdomain == "" {
		return ""
	}
	return s.MailFromSubdomain + "." + s.Domain
}

func (s sesSpec) records(dkimTokens []string) []dns.Record {
	var out []dns.Record
	for _, token := range dkimTokens {
		out = append(out, dns.Record{Name: token + "._domainkey." + s.Domain, Type: "CNAME", Values: []string{token + ".dkim.amazonses.com"}, TTL: sesRecordTTL})
	}
	if from := s.mailFromDomain(); from != "" {
		out = append(out,
			dns.Record{Name: from, Type: "MX", Values: []string{"10 feedback-smtp." + s.Region + ".amazonses.com"}, TTL: sesRecordTTL},
			dns.Record{Name: from, Type: "TXT", Values: []string{spfValue}, TTL: sesRecordTTL})
	}
	if s.DMARCPolicy != "" {
		out = append(out, dns.Record{Name: "_dmarc." + s.Domain, Type: "TXT", Values: []string{"v=DMARC1; p=" + s.DMARCPolicy}, TTL: sesRecordTTL})
	}
	return out
}

func sameValues(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if !dns.SameTarget(strings.Trim(a[i], `"`), strings.Trim(b[i], `"`)) {
			return false
		}
	}
	return true
}

func sesTags(c *clients, name string) []types.Tag {
	if c.tagger == nil {
		return nil
	}
	var tags []types.Tag
	for _, tag := range c.tagger(name) {
		tags = append(tags, types.Tag{Key: awssdk.String(tag.Key), Value: awssdk.String(tag.Value)})
	}
	return tags
}

type sesDriver struct{ c *clients }

func (d sesDriver) get(ctx context.Context, region, domain string) (*sesv2.GetEmailIdentityOutput, error) {
	out, err := d.c.sesv2(region).GetEmailIdentity(ctx, &sesv2.GetEmailIdentityInput{EmailIdentity: &domain})
	if err != nil {
		if isCode(err, "NotFoundException") {
			return nil, nil
		}
		return nil, err
	}
	return out, nil
}

func dkimTokensOf(out *sesv2.GetEmailIdentityOutput) []string {
	if out == nil || out.DkimAttributes == nil {
		return nil
	}
	return out.DkimAttributes.Tokens
}

func sesOutputs(spec sesSpec, tokens []string, verified bool) apply.Outputs {
	status := "pending"
	if verified {
		status = "verified"
	}
	return apply.Out("identity", spec.Domain, "region", spec.Region, "dkim_tokens", strings.Join(tokens, ","), "mail_from_domain", spec.mailFromDomain(), "status", status)
}

func (d sesDriver) writeRecords(ctx context.Context, spec sesSpec, tokens []string) error {
	if spec.DNSProvider == "" {
		d.c.logf(fmt.Sprintf("no DNS provider for %s; add its DKIM, mail-from and DMARC records by hand", spec.Domain))
		return nil
	}
	zone, err := d.c.dnsFor(ctx, spec.DNSProvider, spec.DNSZone, spec.DNSToken)
	if err != nil {
		return err
	}
	for _, record := range spec.records(tokens) {
		existing, err := zone.Get(ctx, record.Name, record.Type)
		if err != nil {
			return err
		}
		if existing != nil && sameValues(existing.Values, record.Values) {
			continue
		}
		if err := zone.Upsert(ctx, record); err != nil {
			return err
		}
		d.c.logf(fmt.Sprintf("wrote %s record %s", record.Type, record.Name))
	}
	return nil
}

// verified is false when polling runs out.
func (d sesDriver) verified(ctx context.Context, spec sesSpec) (bool, error) {
	for attempt := 0; attempt < sesAttempts; attempt++ {
		out, err := d.get(ctx, spec.Region, spec.Domain)
		if err != nil {
			return false, err
		}
		if out == nil {
			return false, fmt.Errorf(`Mail identity "%s" disappeared while waiting for it`, spec.Domain)
		}
		dkim := types.DkimStatus("")
		if out.DkimAttributes != nil {
			dkim = out.DkimAttributes.Status
		}
		if dkim == types.DkimStatusFailed {
			return false, fmt.Errorf(`SES could not verify the DKIM records of "%s"; check the CNAME records of its zone`, spec.Domain)
		}
		if out.VerifiedForSendingStatus && dkim == types.DkimStatusSuccess {
			return true, nil
		}
		if err := d.c.sleep(ctx, sesWait); err != nil {
			return false, err
		}
	}
	return false, nil
}

// adopting takes over an existing identity only if tagged by cloudgear.
func (d sesDriver) ensure(ctx context.Context, entry plan.DesiredEntry, adopting bool) (apply.Outputs, error) {
	spec := parseSESSpec(entry.Spec, d.c.region)
	if spec.Domain == "" || strings.HasPrefix(spec.Domain, "*.") {
		return nil, fmt.Errorf(`Mailer "%s" needs a plain domain; a wildcard cannot send mail`, entry.Name)
	}
	api := d.c.sesv2(spec.Region)
	existing, err := d.get(ctx, spec.Region, spec.Domain)
	if err != nil {
		return nil, err
	}
	if existing != nil {
		if adopting {
			have := map[string]string{}
			for _, tag := range existing.Tags {
				have[awssdk.ToString(tag.Key)] = awssdk.ToString(tag.Value)
			}
			if !d.c.owned(have) {
				return nil, notOwned("Mail identity", spec.Domain)
			}
		}
		d.c.logf("adopted existing mail identity " + spec.Domain)
	} else {
		_, err := api.CreateEmailIdentity(ctx, &sesv2.CreateEmailIdentityInput{
			EmailIdentity:         &spec.Domain,
			DkimSigningAttributes: &types.DkimSigningAttributes{NextSigningKeyLength: types.DkimSigningKeyLengthRsa2048Bit},
			Tags:                  sesTags(d.c, entry.Name),
		})
		if err != nil && !isCode(err, "AlreadyExistsException") {
			return nil, err
		}
		d.c.logf("created mail identity " + spec.Domain)
		existing, err = d.get(ctx, spec.Region, spec.Domain)
		if err != nil || existing == nil {
			if err == nil {
				err = fmt.Errorf(`Mail identity "%s" disappeared after it was created`, spec.Domain)
			}
			return nil, &apply.PartialError{Cause: err, Outputs: sesOutputs(spec, nil, false)}
		}
	}
	tokens := dkimTokensOf(existing)
	outputs := sesOutputs(spec, tokens, false)
	partial := func(err error) (apply.Outputs, error) { return nil, &apply.PartialError{Cause: err, Outputs: outputs} }
	if len(tokens) == 0 {
		return partial(fmt.Errorf(`Mail identity "%s" has no Easy DKIM tokens; cloudgear manages DKIM with Easy DKIM only`, spec.Domain))
	}
	if from := spec.mailFromDomain(); from != "" && (existing.MailFromAttributes == nil || awssdk.ToString(existing.MailFromAttributes.MailFromDomain) != from) {
		if _, err := api.PutEmailIdentityMailFromAttributes(ctx, &sesv2.PutEmailIdentityMailFromAttributesInput{
			EmailIdentity: &spec.Domain, MailFromDomain: &from, BehaviorOnMxFailure: types.BehaviorOnMxFailureUseDefaultValue,
		}); err != nil {
			return partial(err)
		}
	}
	if err := d.writeRecords(ctx, spec, tokens); err != nil {
		return partial(err)
	}
	if spec.DNSProvider == "" {
		d.c.logf(fmt.Sprintf("not waiting for SES to verify %s: its records are not written here", spec.Domain))
		return outputs, nil
	}
	d.c.logf("waiting for SES to verify " + spec.Domain)
	ok, err := d.verified(ctx, spec)
	if err != nil {
		return partial(err)
	}
	if !ok {
		return partial(fmt.Errorf(`SES has not verified "%s" after %d minutes; DNS can take longer, so run apply again`, spec.Domain, int(sesAttempts*sesWait/time.Minute)))
	}
	return sesOutputs(spec, tokens, true), nil
}

func (d sesDriver) Create(ctx context.Context, entry plan.DesiredEntry, _ apply.DriverContext) (apply.Outputs, error) {
	return d.ensure(ctx, entry, true)
}

func (d sesDriver) Update(ctx context.Context, entry plan.DesiredEntry, current state.Entry, _ []string, _ apply.DriverContext) (apply.Outputs, error) {
	before := parseSESSpec(current.Spec, d.c.region)
	after := parseSESSpec(entry.Spec, d.c.region)
	if before.Domain != "" && before.Region != after.Region {
		return nil, fmt.Errorf(`Mailer "%s" cannot move from %s to %s; destroy it and apply again`, entry.Name, before.Region, after.Region)
	}
	return d.ensure(ctx, entry, false)
}

// removeRecords deletes unchanged records; a changed one stays.
func (d sesDriver) removeRecords(ctx context.Context, spec sesSpec, tokens []string) error {
	if spec.DNSProvider == "" {
		return nil
	}
	zone, err := d.c.dnsFor(ctx, spec.DNSProvider, spec.DNSZone, spec.DNSToken)
	if err != nil {
		return err
	}
	for _, record := range spec.records(tokens) {
		existing, err := zone.Get(ctx, record.Name, record.Type)
		if err != nil {
			return err
		}
		if existing == nil || !sameValues(existing.Values, record.Values) {
			continue
		}
		if err := zone.Remove(ctx, record.Name, record.Type); err != nil {
			return err
		}
		d.c.logf(fmt.Sprintf("removed %s record %s", record.Type, record.Name))
	}
	return nil
}

func (d sesDriver) Delete(ctx context.Context, current state.Entry, _ apply.DriverContext) error {
	spec := parseSESSpec(current.Spec, d.c.region)
	if spec.Domain == "" {
		spec.Domain = current.PhysicalName
	}
	// A cancel after the records go would strand the identity.
	ctx = context.WithoutCancel(ctx)
	identity, err := d.get(ctx, spec.Region, spec.Domain)
	if err != nil {
		return err
	}
	tokens := dkimTokensOf(identity)
	if recorded := specString(current.Outputs, "dkim_tokens"); len(tokens) == 0 && recorded != "" {
		tokens = strings.Split(recorded, ",")
	}
	if err := d.removeRecords(ctx, spec, tokens); err != nil {
		return err
	}
	if identity == nil {
		return nil
	}
	if _, err := d.c.sesv2(spec.Region).DeleteEmailIdentity(ctx, &sesv2.DeleteEmailIdentityInput{EmailIdentity: &spec.Domain}); err != nil {
		return ignoreCode(err, "NotFoundException")
	}
	d.c.logf("deleted mail identity " + spec.Domain)
	return nil
}
