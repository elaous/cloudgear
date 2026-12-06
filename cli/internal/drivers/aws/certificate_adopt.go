package aws

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"time"

	awssdk "github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/acm"
	"github.com/aws/aws-sdk-go-v2/service/acm/types"
	"github.com/elaous/cloudgear/cli/internal/apply"
	"github.com/elaous/cloudgear/cli/internal/jsonx"
	"github.com/elaous/cloudgear/cli/internal/plan"
)

var certificateKeyTypes = []types.KeyAlgorithm{"RSA_1024", "RSA_2048", "RSA_3072", "RSA_4096", "EC_prime256v1", "EC_secp384r1", "EC_secp521r1"}

type foundCertificate struct {
	arn, domain  string
	status       types.CertificateStatus
	kind         types.CertificateType
	keyAlgorithm types.KeyAlgorithm
	notAfter     time.Time
}

func foundFromDetail(arn string, detail *types.CertificateDetail) foundCertificate {
	return foundCertificate{arn: arn, domain: awssdk.ToString(detail.DomainName), status: detail.Status, kind: detail.Type, keyAlgorithm: detail.KeyAlgorithm, notAfter: awssdk.ToTime(detail.NotAfter)}
}

// Adopt picks the issued certificate for the domain that expires last, or one waiting for validation.
func (d certificateDriver) Adopt(ctx context.Context, entry plan.DesiredEntry, _ apply.DriverContext, hint apply.AdoptHint) (*apply.Adopted, error) {
	spec := parseCertificateSpec(entry.Spec)
	var matches []foundCertificate
	if hint.ARN != "" {
		arn := hint.ARN
		parsed, err := expectArn(arn, "acm", "an ACM certificate")
		if err != nil {
			return nil, err
		}
		if !strings.HasPrefix(parsed.Resource, "certificate/") {
			return nil, fmt.Errorf(`"%s" is not an ACM certificate ARN`, arn)
		}
		if wanted := d.region(spec); parsed.Region != wanted {
			return nil, fmt.Errorf("%s is in %s, but this certificate must be in %s", arn, parsed.Region, wanted)
		}
		described, err := d.describe(ctx, arn)
		if err != nil {
			if isCode(err, "ResourceNotFoundException") {
				return nil, nil
			}
			return nil, err
		}
		if described == nil {
			return nil, nil
		}
		found := foundFromDetail(arn, described)
		if found.domain != spec.Domain {
			return nil, fmt.Errorf("%s is a certificate for %s, not %s", arn, found.domain, spec.Domain)
		}
		if found.status != types.CertificateStatusIssued && found.status != types.CertificateStatusPendingValidation {
			return nil, fmt.Errorf("%s is %s; only an issued certificate, or one waiting for validation, can be imported", arn, found.status)
		}
		matches = append(matches, found)
	} else {
		client := d.c.acm(d.region(spec))
		var token *string
		for {
			page, err := client.ListCertificates(ctx, &acm.ListCertificatesInput{
				CertificateStatuses: []types.CertificateStatus{types.CertificateStatusIssued, types.CertificateStatusPendingValidation},
				Includes:            &types.Filters{KeyTypes: certificateKeyTypes},
				NextToken:           token,
			})
			if err != nil {
				return nil, err
			}
			for _, summary := range page.CertificateSummaryList {
				if awssdk.ToString(summary.DomainName) == spec.Domain && awssdk.ToString(summary.CertificateArn) != "" {
					matches = append(matches, foundCertificate{
						arn: awssdk.ToString(summary.CertificateArn), domain: spec.Domain, status: summary.Status, kind: summary.Type,
						keyAlgorithm: summary.KeyAlgorithm, notAfter: awssdk.ToTime(summary.NotAfter),
					})
				}
			}
			if token = page.NextToken; token == nil {
				break
			}
		}
	}
	var issued []foundCertificate
	for _, m := range matches {
		if m.status == types.CertificateStatusIssued {
			issued = append(issued, m)
		}
	}
	sort.SliceStable(issued, func(i, j int) bool { return issued[i].notAfter.After(issued[j].notAfter) })
	if len(matches) == 0 {
		return nil, nil
	}
	chosen := matches[0]
	if len(issued) > 0 {
		chosen = issued[0]
	}
	var notes []string
	if len(matches) > 1 {
		suffix := ""
		if len(issued) > 0 {
			suffix = ", the issued one that expires last"
		}
		notes = append(notes, fmt.Sprintf("%d certificates exist for %s; using %s%s", len(matches), spec.Domain, chosen.arn, suffix))
	}
	external := chosen.kind != "" && chosen.kind != types.CertificateTypeAmazonIssued
	if external {
		notes = append(notes, fmt.Sprintf("it is an %s certificate, not one ACM validates by DNS; cloudgear will use it as it is", chosen.kind))
	}
	actualRaw := string(chosen.keyAlgorithm)
	if actualRaw == "" {
		actualRaw = "RSA_2048"
	}
	actual := strings.Replace(actualRaw, "-", "_", 1)
	wanted, set := optionMap(entry.Spec)["key_algorithm"]
	if !set {
		wanted = "RSA_2048"
	}
	outputs := apply.Out("arn", chosen.arn)
	if external {
		outputs = outputs.Set("validated", jsonx.String("externally"))
	}
	recorded := entry.Spec
	if actual != wanted || chosen.status != types.CertificateStatusIssued {
		recorded = jsonx.Object{}.Set("options", jsonx.Object{}.Set("key_algorithm", jsonx.String(actual)))
	}
	return &apply.Adopted{Outputs: outputs, Spec: recorded, Notes: notes}, nil
}
