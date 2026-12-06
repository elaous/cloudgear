package cdn

import (
	"context"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/config"
	"github.com/aws/aws-sdk-go-v2/service/acm"
	acmtypes "github.com/aws/aws-sdk-go-v2/service/acm/types"
	"github.com/aws/aws-sdk-go-v2/service/cloudfront"
)

// ACMRegion is the only region CloudFront accepts certificates from.
const ACMRegion = "us-east-1"

var acmStates = map[acmtypes.CertificateStatus]CertState{
	acmtypes.CertificateStatusIssued:             CertIssued,
	acmtypes.CertificateStatusPendingValidation:  CertPending,
	acmtypes.CertificateStatusFailed:             CertFailed,
	acmtypes.CertificateStatusValidationTimedOut: CertFailed,
	acmtypes.CertificateStatusRevoked:            CertFailed,
	acmtypes.CertificateStatusInactive:           CertFailed,
	acmtypes.CertificateStatusExpired:            CertFailed,
}

var certRank = map[CertState]int{CertNone: 0, CertFailed: 1, CertPending: 2, CertIssued: 3}

type acmAPI interface {
	ListCertificates(context.Context, *acm.ListCertificatesInput, ...func(*acm.Options)) (*acm.ListCertificatesOutput, error)
}

type acmDriver struct{ client acmAPI }

func newAcmDriver(ctx context.Context, options CertDriverOptions) (CertDriver, error) {
	region := options.Region
	if region == "" {
		region = ACMRegion
	}
	cfg, err := config.LoadDefaultConfig(ctx, config.WithRegion(region))
	if err != nil {
		return nil, err
	}
	return &acmDriver{client: acm.NewFromConfig(cfg)}, nil
}

// Describe prefers issued, then validating, then failed; newest first.
func (d *acmDriver) Describe(ctx context.Context, domain string) (CertInfo, error) {
	var best struct {
		arn     string
		created int64
		state   CertState
	}
	found := false
	var token *string
	for {
		page, err := d.client.ListCertificates(ctx, &acm.ListCertificatesInput{
			NextToken: token,
			CertificateStatuses: []acmtypes.CertificateStatus{
				acmtypes.CertificateStatusPendingValidation, acmtypes.CertificateStatusIssued, acmtypes.CertificateStatusInactive,
				acmtypes.CertificateStatusExpired, acmtypes.CertificateStatusValidationTimedOut, acmtypes.CertificateStatusRevoked,
				acmtypes.CertificateStatusFailed,
			},
		})
		if err != nil {
			return CertInfo{}, err
		}
		for _, summary := range page.CertificateSummaryList {
			if aws.ToString(summary.DomainName) != domain || summary.CertificateArn == nil {
				continue
			}
			state, ok := acmStates[summary.Status]
			if !ok {
				state = CertPending
			}
			var created int64
			if summary.CreatedAt != nil {
				created = summary.CreatedAt.UnixMilli()
			}
			if !found || certRank[state] > certRank[best.state] || (certRank[state] == certRank[best.state] && created > best.created) {
				best.arn, best.created, best.state, found = *summary.CertificateArn, created, state, true
			}
		}
		if page.NextToken == nil || *page.NextToken == "" {
			break
		}
		token = page.NextToken
	}
	if !found {
		return CertInfo{State: CertNone}, nil
	}
	return CertInfo{State: best.state, ID: best.arn}, nil
}

type cloudFrontAPI interface {
	ListDistributions(context.Context, *cloudfront.ListDistributionsInput, ...func(*cloudfront.Options)) (*cloudfront.ListDistributionsOutput, error)
}

type cloudFrontDriver struct{ client cloudFrontAPI }

// CloudFront is a global service reached through us-east-1.
func newCloudFrontDriver(ctx context.Context) (Driver, error) {
	cfg, err := config.LoadDefaultConfig(ctx, config.WithRegion("us-east-1"))
	if err != nil {
		return nil, err
	}
	return &cloudFrontDriver{client: cloudfront.NewFromConfig(cfg)}, nil
}

func (d *cloudFrontDriver) Describe(ctx context.Context, domain string) (Info, error) {
	var marker *string
	for {
		page, err := d.client.ListDistributions(ctx, &cloudfront.ListDistributionsInput{Marker: marker})
		if err != nil {
			return Info{}, err
		}
		if page.DistributionList == nil {
			return Info{State: StateNone}, nil
		}
		for _, item := range page.DistributionList.Items {
			if item.Aliases == nil {
				continue
			}
			for _, alias := range item.Aliases.Items {
				if alias == domain {
					state := StateDeploying
					if aws.ToString(item.Status) == "Deployed" {
						state = StateDeployed
					}
					return Info{State: state, ID: aws.ToString(item.Id), URL: "https://" + aws.ToString(item.DomainName)}, nil
				}
			}
		}
		if !aws.ToBool(page.DistributionList.IsTruncated) || page.DistributionList.NextMarker == nil {
			return Info{State: StateNone}, nil
		}
		marker = page.DistributionList.NextMarker
	}
}
