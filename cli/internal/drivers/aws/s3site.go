package aws

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/aws/aws-sdk-go-v2/service/s3/types"
	"github.com/elaous/cloudgear/cli/internal/jsonx"
	"github.com/elaous/cloudgear/cli/internal/site"
)

const deleteBatch = 1000

// s3Target is the S3 bucket as a place for site files.
type s3Target struct {
	client S3API
	bucket string
}

func (t s3Target) Put(ctx context.Context, file site.File, body []byte) error {
	in := &s3.PutObjectInput{
		Bucket:      &t.bucket,
		Key:         &file.Key,
		Body:        bytes.NewReader(body),
		ContentType: &file.ContentType,
		Metadata:    map[string]string{"sha256": file.SHA256},
	}
	if file.CacheControl != "" {
		in.CacheControl = &file.CacheControl
	}
	_, err := t.client.PutObject(ctx, in)
	return err
}

func (t s3Target) DeleteKeys(ctx context.Context, keys []string) error {
	for start := 0; start < len(keys); start += deleteBatch {
		end := min(start+deleteBatch, len(keys))
		objects := make([]types.ObjectIdentifier, 0, end-start)
		for _, key := range keys[start:end] {
			objects = append(objects, types.ObjectIdentifier{Key: &key})
		}
		quiet := true
		result, err := t.client.DeleteObjects(ctx, &s3.DeleteObjectsInput{Bucket: &t.bucket, Delete: &types.Delete{Objects: objects, Quiet: &quiet}})
		if err != nil {
			return err
		}
		if result != nil && len(result.Errors) > 0 {
			failed := make([]string, len(result.Errors))
			for i, e := range result.Errors {
				if e.Key != nil {
					failed[i] = *e.Key
				}
			}
			message := "denied"
			if result.Errors[0].Message != nil {
				message = *result.Errors[0].Message
			}
			return fmt.Errorf("could not delete %s: %s", strings.Join(failed, ", "), message)
		}
	}
	return nil
}

type corsRule struct {
	Origins       []string `json:"origins"`
	Methods       []string `json:"methods"`
	Headers       []string `json:"headers,omitempty"`
	ExposeHeaders []string `json:"expose_headers,omitempty"`
	MaxAgeSeconds *int     `json:"max_age_seconds,omitempty"`
}

// siteSettings are the website and CORS settings of a bucket; unset fields are absent.
type siteSettings struct {
	indexDocument, errorDocument *string
	cors                         []corsRule
	hasCors                      bool
}

func settingsOf(options jsonx.Object) (siteSettings, error) {
	var s siteSettings
	if v := specString(options, "index_document"); v != "" {
		s.indexDocument = &v
	}
	if v := specString(options, "error_document"); v != "" {
		s.errorDocument = &v
	}
	if raw := specString(options, "cors"); raw != "" {
		if err := json.Unmarshal([]byte(raw), &s.cors); err != nil {
			return s, fmt.Errorf("the cors option is not a list of rules: %v", err)
		}
		s.hasCors = true
	}
	return s, nil
}

func sameString(a, b *string) bool {
	if a == nil || b == nil {
		return a == b
	}
	return *a == *b
}

func normalizeRules(rules []corsRule) string {
	if rules == nil {
		return "null"
	}
	out := make([]corsRule, len(rules))
	for i, r := range rules {
		out[i] = corsRule{Origins: append([]string{}, r.Origins...), Methods: append([]string{}, r.Methods...), MaxAgeSeconds: r.MaxAgeSeconds}
		if len(r.Headers) > 0 {
			out[i].Headers = append([]string{}, r.Headers...)
		}
		if len(r.ExposeHeaders) > 0 {
			out[i].ExposeHeaders = append([]string{}, r.ExposeHeaders...)
		}
	}
	data, _ := json.Marshal(out)
	return string(data)
}

// applySite sets what differs between had and wanted.
func applySite(ctx context.Context, client S3API, bucket string, wanted, had siteSettings) error {
	websiteWanted := wanted.indexDocument != nil || wanted.errorDocument != nil
	websiteHad := had.indexDocument != nil || had.errorDocument != nil
	if websiteWanted {
		if !sameString(wanted.indexDocument, had.indexDocument) || !sameString(wanted.errorDocument, had.errorDocument) {
			suffix := "index.html"
			if wanted.indexDocument != nil {
				suffix = *wanted.indexDocument
			}
			config := &types.WebsiteConfiguration{IndexDocument: &types.IndexDocument{Suffix: &suffix}}
			if wanted.errorDocument != nil {
				config.ErrorDocument = &types.ErrorDocument{Key: wanted.errorDocument}
			}
			if _, err := client.PutBucketWebsite(ctx, &s3.PutBucketWebsiteInput{Bucket: &bucket, WebsiteConfiguration: config}); err != nil {
				return err
			}
		}
	} else if websiteHad {
		if _, err := client.DeleteBucketWebsite(ctx, &s3.DeleteBucketWebsiteInput{Bucket: &bucket}); err != nil {
			return err
		}
	}
	if wanted.hasCors {
		hadRules := "null"
		if had.hasCors {
			hadRules = normalizeRules(had.cors)
		}
		if normalizeRules(wanted.cors) != hadRules {
			rules := make([]types.CORSRule, 0, len(wanted.cors))
			for _, r := range wanted.cors {
				rule := types.CORSRule{AllowedOrigins: r.Origins, AllowedMethods: r.Methods}
				if len(r.Headers) > 0 {
					rule.AllowedHeaders = r.Headers
				}
				if len(r.ExposeHeaders) > 0 {
					rule.ExposeHeaders = r.ExposeHeaders
				}
				if r.MaxAgeSeconds != nil {
					age := int32(*r.MaxAgeSeconds)
					rule.MaxAgeSeconds = &age
				}
				rules = append(rules, rule)
			}
			if _, err := client.PutBucketCors(ctx, &s3.PutBucketCorsInput{Bucket: &bucket, CORSConfiguration: &types.CORSConfiguration{CORSRules: rules}}); err != nil {
				return err
			}
		}
	} else if had.hasCors {
		if _, err := client.DeleteBucketCors(ctx, &s3.DeleteBucketCorsInput{Bucket: &bucket}); err != nil {
			return err
		}
	}
	return nil
}
