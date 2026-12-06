package aws

import "github.com/elaous/cloudgear/cli/internal/apply"

func init() { extra = append(extra, dataDrivers) }

func dataDrivers(c *clients) apply.Drivers {
	return apply.Drivers{
		"@aws.DynamoDB":    dynamoDBDriver{c},
		"@aws.SES":         sesDriver{c},
		"@aws.RDS":         rdsDriver{c},
		"@aws.Route53Zone": route53ZoneDriver{c},
	}
}
