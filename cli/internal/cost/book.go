// Package cost prices a generated config from a price book and the call counts.
package cost

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"strings"
)

//go:embed prices/aws-us-east-1.json
var defaultBook []byte

// Book is a dated snapshot of unit prices for one region, in US dollars.
type Book struct {
	Region    string             `json:"region"`
	Effective string             `json:"effective"`
	USD       map[string]float64 `json:"usd"`
}

var sizes = []string{"micro", "small", "medium"}

var engines = []string{"valkey", "redis", "memcached"}

// keys are the prices Estimate reads; Parse rejects a book that lacks one.
func keys() []string {
	out := []string{
		"lambda.request", "lambda.gbSecond.x86_64", "lambda.gbSecond.arm64",
		"s3.write", "s3.read", "dynamodb.write", "dynamodb.read",
		"kms.request", "secretsmanager.request", "secretsmanager.secretMonth",
		"httpapi.request", "cloudfront.httpsRequest", "cloudfront.functionExecution",
		"ec2.gp3.gbMonth", "rds.gp3.gbMonth",
		"kinesis.shardHour", "kinesis.onDemandStreamHour", "route53.zoneMonth",
	}
	for _, size := range sizes {
		out = append(out, "ec2.t4g."+size+".hour", "rds.db.t4g."+size+".hour")
		for _, engine := range engines {
			out = append(out, "elasticache."+engine+".cache.t4g."+size+".hour")
		}
	}
	return out
}

// Default is the price book built into the CLI.
func Default() (Book, error) { return Parse(defaultBook) }

func Parse(data []byte) (Book, error) {
	var b Book
	if err := json.Unmarshal(data, &b); err != nil {
		return Book{}, fmt.Errorf("price book: %w", err)
	}
	if b.Region == "" || b.Effective == "" {
		return Book{}, fmt.Errorf("price book needs region and effective")
	}
	var missing []string
	for _, k := range keys() {
		if price, ok := b.USD[k]; !ok || price < 0 {
			missing = append(missing, k)
		}
	}
	if len(missing) > 0 {
		return Book{}, fmt.Errorf("price book has no valid price for %s", strings.Join(missing, ", "))
	}
	return b, nil
}
