package aws

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"

	awshttp "github.com/aws/aws-sdk-go-v2/aws/transport/http"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/elaous/cloudgear/cli/internal/apply"
	"github.com/elaous/cloudgear/cli/internal/jsonx"
	"github.com/elaous/cloudgear/cli/internal/plan"
)

const cdnStatementPrefix = "cloudgear-cdn-"

// httpStatus is the HTTP status of an SDK error, 0 when it has none.
func httpStatus(err error) int {
	var response *awshttp.ResponseError
	if errors.As(err, &response) {
		return response.HTTPStatusCode()
	}
	return 0
}

// Adopt records an existing bucket; buckets are never changed.
func (d s3Driver) Adopt(ctx context.Context, entry plan.DesiredEntry, _ apply.DriverContext, hint apply.AdoptHint) (*apply.Adopted, error) {
	region := d.regionOf(entry.Spec)
	options := specOptions(entry.Spec)
	bucket := entry.PhysicalName
	if hint.ARN != "" {
		parsed, err := expectArn(hint.ARN, "s3", "an S3 bucket")
		if err != nil {
			return nil, err
		}
		if parsed.Resource != bucket {
			return nil, fmt.Errorf(`%s is the bucket "%s", but the config uses "%s"`, hint.ARN, parsed.Resource, bucket)
		}
	}
	client := d.c.s3(region)
	if _, err := client.HeadBucket(ctx, &s3.HeadBucketInput{Bucket: &bucket}); err != nil {
		status := httpStatus(err)
		switch {
		case isCode(err, "NotFound", "NoSuchBucket") || status == http.StatusNotFound:
			return nil, nil
		case status == http.StatusForbidden || isCode(err, "Forbidden"):
			return nil, fmt.Errorf(`bucket "%s" exists but these credentials cannot read it (it may belong to another account)`, bucket)
		case status == http.StatusMovedPermanently || isCode(err, "PermanentRedirect"):
			return nil, fmt.Errorf(`bucket "%s" is not in %s; set its region with new BlobStore(..., { region })`, bucket, region)
		}
		return nil, err
	}
	adopted := &apply.Adopted{Outputs: apply.Out("arn", "arn:aws:s3:::"+bucket, "region", region)}
	settings, err := settingsOf(options)
	if err != nil {
		return nil, err
	}
	if settings.indexDocument != nil || settings.errorDocument != nil || settings.hasCors {
		adopted.Notes = append(adopted.Notes, "its website and CORS settings are not applied: cloudgear never changes an imported bucket")
	}
	if stringOption(options, "site_dir") != "" {
		adopted.Notes = append(adopted.Notes, "its site files are not uploaded: cloudgear never changes an imported bucket")
	}
	if hint.ExportPolicies {
		file, note := exportBucketPolicy(ctx, client, bucket)
		if file != nil {
			adopted.Files = append(adopted.Files, *file)
		}
		adopted.Notes = append(adopted.Notes, note)
	}
	return adopted, nil
}

// exportBucketPolicy returns the policy without cloudgear's own CDN statements, or only a note why there is none.
func exportBucketPolicy(ctx context.Context, client S3API, bucket string) (*apply.AdoptFile, string) {
	got, err := client.GetBucketPolicy(ctx, &s3.GetBucketPolicyInput{Bucket: &bucket})
	if err != nil {
		if isCode(err, "NoSuchBucketPolicy") {
			return nil, "it has no bucket policy to export"
		}
		return nil, fmt.Sprintf("its bucket policy could not be exported (%s)", errMessage(err))
	}
	text := ""
	if got.Policy != nil {
		text = *got.Policy
	}
	parsed, err := jsonx.Parse(text)
	policy, isObject := parsed.(jsonx.Object)
	if err != nil || !isObject {
		return nil, "its bucket policy could not be exported (it is not a JSON object)"
	}
	var statements jsonx.Array
	switch v := policy.MustGet("Statement").(type) {
	case jsonx.Array:
		statements = v
	case nil, jsonx.Null:
	default:
		statements = jsonx.Array{v}
	}
	kept := jsonx.Array{}
	for _, statement := range statements {
		if o, ok := statement.(jsonx.Object); ok && strings.HasPrefix(specString(o, "Sid"), cdnStatementPrefix) {
			continue
		}
		kept = append(kept, statement)
	}
	document := append(jsonx.Object{}, policy...).Set("Statement", kept)
	return &apply.AdoptFile{Path: "buckets/" + bucket + "/policy.json", Content: jsonx.Marshal(document) + "\n"}, "its bucket policy was exported without cloudgear's own CDN statements"
}
