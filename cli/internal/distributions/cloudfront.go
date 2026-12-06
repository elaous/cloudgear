package distributions

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	awsconfig "github.com/aws/aws-sdk-go-v2/config"
	"github.com/aws/aws-sdk-go-v2/service/cloudfront"
	"github.com/aws/aws-sdk-go-v2/service/cloudfront/types"

	"github.com/elaous/cloudgear/cli/internal/jsonx"
)

// API is the part of the CloudFront client these commands use.
type API interface {
	CreateInvalidation(ctx context.Context, in *cloudfront.CreateInvalidationInput, opts ...func(*cloudfront.Options)) (*cloudfront.CreateInvalidationOutput, error)
	ListDistributions(ctx context.Context, in *cloudfront.ListDistributionsInput, opts ...func(*cloudfront.Options)) (*cloudfront.ListDistributionsOutput, error)
	GetDistribution(ctx context.Context, in *cloudfront.GetDistributionInput, opts ...func(*cloudfront.Options)) (*cloudfront.GetDistributionOutput, error)
	GetDistributionConfig(ctx context.Context, in *cloudfront.GetDistributionConfigInput, opts ...func(*cloudfront.Options)) (*cloudfront.GetDistributionConfigOutput, error)
}

// NewClient is a CloudFront client; the service is global and answers in us-east-1.
func NewClient(ctx context.Context) (API, error) {
	cfg, err := awsconfig.LoadDefaultConfig(ctx, awsconfig.WithRegion("us-east-1"))
	if err != nil {
		return nil, err
	}
	return cloudfront.NewFromConfig(cfg), nil
}

// Invalidate clears the paths of a distribution and returns the invalidation's id.
func Invalidate(ctx context.Context, api API, distributionID string, paths []string) (string, error) {
	out, err := api.CreateInvalidation(ctx, &cloudfront.CreateInvalidationInput{
		DistributionId: aws.String(distributionID),
		InvalidationBatch: &types.InvalidationBatch{
			CallerReference: aws.String(fmt.Sprintf("cloudgear-%d", time.Now().UnixMilli())),
			Paths:           &types.Paths{Quantity: aws.Int32(int32(len(paths))), Items: paths},
		},
	})
	if err != nil {
		return "", err
	}
	if out.Invalidation == nil {
		return "", nil
	}
	return aws.ToString(out.Invalidation.Id), nil
}

type DumpResult struct {
	Written []string
	Missing []string
}

// Redact blanks, in place, the values of custom origin headers, which are often secrets; the names stay.
func Redact(distributionConfig jsonx.Value) {
	root, ok := distributionConfig.(jsonx.Object)
	if !ok {
		return
	}
	origins, _ := root.MustGet("Origins").(jsonx.Object)
	items, _ := origins.MustGet("Items").(jsonx.Array)
	for _, origin := range items {
		o, _ := origin.(jsonx.Object)
		headers, _ := o.MustGet("CustomHeaders").(jsonx.Object)
		list, _ := headers.MustGet("Items").(jsonx.Array)
		for _, header := range list {
			if h, ok := header.(jsonx.Object); ok {
				for i := range h {
					if h[i].Key == "HeaderValue" {
						h[i].Value = jsonx.String("<redacted>")
					}
				}
			}
		}
	}
}

// withoutNulls drops what the SDK leaves unset, as JSON.stringify drops undefined.
func withoutNulls(v jsonx.Value) jsonx.Value {
	switch x := v.(type) {
	case jsonx.Object:
		out := jsonx.Object{}
		for _, m := range x {
			if _, null := m.Value.(jsonx.Null); !null {
				out = append(out, jsonx.Member{Key: m.Key, Value: withoutNulls(m.Value)})
			}
		}
		return out
	case jsonx.Array:
		out := make(jsonx.Array, len(x))
		for i, e := range x {
			out[i] = withoutNulls(e)
		}
		return out
	}
	return v
}

func toJSON(v any) (jsonx.Value, error) {
	var buf bytes.Buffer
	if err := json.NewEncoder(&buf).Encode(v); err != nil {
		return nil, err
	}
	parsed, err := jsonx.Parse(buf.String())
	if err != nil {
		return nil, err
	}
	return withoutNulls(parsed), nil
}

// FileName is the dump file of a domain; anything but letters, digits, "_", "." and "-" becomes "_".
func FileName(domain string) string {
	var b strings.Builder
	for _, r := range domain {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '_', r == '.', r == '-':
			b.WriteRune(r)
		case r > 0xFFFF:
			b.WriteString("__")
		default:
			b.WriteByte('_')
		}
	}
	return b.String() + ".json"
}

// Dump writes each distribution's live config as JSON, found by its alias. all dumps every aliased distribution.
func Dump(ctx context.Context, api API, domains []string, all bool, dir string) (DumpResult, error) {
	byAlias := map[string]string{}
	var marker *string
	for {
		page, err := api.ListDistributions(ctx, &cloudfront.ListDistributionsInput{Marker: marker})
		if err != nil {
			return DumpResult{}, err
		}
		list := page.DistributionList
		if list == nil {
			break
		}
		for _, item := range list.Items {
			if item.Aliases == nil {
				continue
			}
			for _, alias := range item.Aliases.Items {
				byAlias[alias] = aws.ToString(item.Id)
			}
		}
		if marker = list.NextMarker; !aws.ToBool(list.IsTruncated) || aws.ToString(marker) == "" {
			break
		}
	}

	var names []string
	if all {
		for alias := range byAlias {
			names = append(names, alias)
		}
		sort.Strings(names)
	} else {
		for _, domain := range domains {
			names = append(names, strings.ToLower(domain))
		}
	}
	seen := map[string]bool{}
	var wanted []string
	for _, name := range names {
		key := name
		if id, ok := byAlias[name]; ok {
			key = id
		}
		if !seen[key] {
			seen[key] = true
			wanted = append(wanted, name)
		}
	}

	var result DumpResult
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return result, err
	}
	for _, domain := range wanted {
		id, ok := byAlias[domain]
		if !ok || id == "" {
			result.Missing = append(result.Missing, domain)
			continue
		}
		live, err := api.GetDistribution(ctx, &cloudfront.GetDistributionInput{Id: aws.String(id)})
		if err != nil {
			return result, err
		}
		cfg, err := api.GetDistributionConfig(ctx, &cloudfront.GetDistributionConfigInput{Id: aws.String(id)})
		if err != nil {
			return result, err
		}
		body := jsonx.Object{{Key: "id", Value: jsonx.String(id)}}
		if d := live.Distribution; d != nil {
			for _, field := range []struct {
				key   string
				value *string
			}{{"arn", d.ARN}, {"domain_name", d.DomainName}, {"status", d.Status}} {
				if field.value != nil {
					body = append(body, jsonx.Member{Key: field.key, Value: jsonx.String(*field.value)})
				}
			}
		}
		var redacted jsonx.Value = jsonx.Object{}
		if cfg.DistributionConfig != nil {
			if redacted, err = toJSON(cfg.DistributionConfig); err != nil {
				return result, err
			}
		}
		Redact(redacted)
		body = append(body, jsonx.Member{Key: "config", Value: redacted})
		file := filepath.Join(dir, FileName(domain))
		if err := os.WriteFile(file, []byte(jsonx.Marshal(body)+"\n"), 0o644); err != nil {
			return result, err
		}
		result.Written = append(result.Written, file)
	}
	return result, nil
}
