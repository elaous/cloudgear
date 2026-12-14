package aws

import (
	"context"
	"fmt"
	"net/http"

	"github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/aws/aws-sdk-go-v2/service/s3/types"
	"github.com/elaous/cloudgear/cli/internal/apply"
	"github.com/elaous/cloudgear/cli/internal/drivers/sitesync"
	"github.com/elaous/cloudgear/cli/internal/jsonx"
	"github.com/elaous/cloudgear/cli/internal/plan"
	"github.com/elaous/cloudgear/cli/internal/state"
)

type s3Driver struct{ c *clients }

func specOptions(o jsonx.Object) jsonx.Object { return specObject(o, "options") }

func (d s3Driver) regionOf(spec jsonx.Object) string {
	if r := specString(spec, "region"); r != "" {
		return r
	}
	return d.c.region
}

func s3Tags(tags Tags) []types.Tag {
	out := make([]types.Tag, len(tags))
	for i := range tags {
		out[i] = types.Tag{Key: &tags[i].Key, Value: &tags[i].Value}
	}
	return out
}

func (d s3Driver) setVersioning(ctx context.Context, bucket, region string, enabled bool) error {
	status := types.BucketVersioningStatusSuspended
	if enabled {
		status = types.BucketVersioningStatusEnabled
	}
	_, err := d.c.s3(region).PutBucketVersioning(ctx, &s3.PutBucketVersioningInput{Bucket: &bucket, VersioningConfiguration: &types.VersioningConfiguration{Status: status}})
	return err
}

// enableObjectLock turns on versioning first, which S3 requires.
func (d s3Driver) enableObjectLock(ctx context.Context, bucket, region string) error {
	if err := d.setVersioning(ctx, bucket, region, true); err != nil {
		return err
	}
	_, err := d.c.s3(region).PutObjectLockConfiguration(ctx, &s3.PutObjectLockConfigurationInput{
		Bucket:                  &bucket,
		ObjectLockConfiguration: &types.ObjectLockConfiguration{ObjectLockEnabled: types.ObjectLockEnabledEnabled},
	})
	return err
}

func (d s3Driver) Create(ctx context.Context, entry plan.DesiredEntry, _ apply.DriverContext) (apply.Outputs, error) {
	region := d.regionOf(entry.Spec)
	options := specOptions(entry.Spec)
	siteFiles, err := plan.ReadSiteFiles(options, d.c.siteRoot)
	if err != nil {
		return nil, err
	}
	uploaded := sitesync.Manifest{}
	client := d.c.s3(region)
	bucket := entry.PhysicalName
	input := &s3.CreateBucketInput{Bucket: &bucket}
	if region != "us-east-1" {
		input.CreateBucketConfiguration = &types.CreateBucketConfiguration{LocationConstraint: types.BucketLocationConstraint(region)}
	}
	if stringOption(options, "object_lock") == "true" {
		lock := true
		input.ObjectLockEnabledForBucket = &lock
	}
	if err := checkBucketAbsent(ctx, client, bucket); err != nil {
		return nil, err
	}
	if _, err := client.CreateBucket(ctx, input); err != nil {
		return nil, createBucketError(bucket, err)
	}
	target := s3Target{client, bucket}
	err = func() error {
		if d.c.tagger != nil {
			tags := d.c.tagger(entry.Name)
			if _, err := client.PutBucketTagging(ctx, &s3.PutBucketTaggingInput{Bucket: &bucket, Tagging: &types.Tagging{TagSet: s3Tags(tags)}}); err != nil {
				return err
			}
		}
		wanted, err := settingsOf(options)
		if err != nil {
			return err
		}
		if err := applySite(ctx, client, bucket, wanted, siteSettings{}); err != nil {
			return err
		}
		if err := syncSiteFiles(ctx, target, options, d.c.siteRoot, uploaded); err != nil {
			return err
		}
		if stringOption(options, "versioning") == "true" {
			return d.setVersioning(ctx, bucket, region, true)
		}
		return nil
	}()
	if err != nil {
		undo := context.WithoutCancel(ctx)
		_ = sitesync.Discard(undo, target, siteFiles, uploaded)
		if _, deleteErr := client.DeleteBucket(undo, &s3.DeleteBucketInput{Bucket: &bucket}); deleteErr != nil {
			d.c.logf(fmt.Sprintf("could not delete bucket %s after a failed create; delete it by hand: %v", bucket, deleteErr))
		}
		return nil, err
	}
	return mergeOutputs(apply.Out("arn", "arn:aws:s3:::"+bucket, "region", region), manifestOutput(uploaded, false)), nil
}

func (d s3Driver) Update(ctx context.Context, entry plan.DesiredEntry, current state.Entry, _ []string, _ apply.DriverContext) (apply.Outputs, error) {
	before := specString(current.Spec, "region")
	if before == "" {
		before = specString(current.Outputs, "region")
	}
	if before == "" {
		before = d.c.region
	}
	after := d.regionOf(entry.Spec)
	if before != after {
		return nil, fmt.Errorf(`Bucket "%s" cannot move from region "%s" to "%s"; destroy it (after emptying it) and apply again`, entry.PhysicalName, before, after)
	}
	options := specOptions(entry.Spec)
	if _, err := plan.ReadSiteFiles(options, d.c.siteRoot); err != nil {
		return nil, err
	}
	wantedLock := stringOption(options, "object_lock") == "true"
	hadLock := stringOption(specOptions(current.Spec), "object_lock") == "true"
	if hadLock && !wantedLock {
		return nil, fmt.Errorf(`Bucket "%s" has Object Lock, which cannot be turned off; destroy it (after its retention ends and it is emptied) and apply again`, entry.PhysicalName)
	}
	if wantedLock && !hadLock {
		if err := d.enableObjectLock(ctx, entry.PhysicalName, after); err != nil {
			return nil, err
		}
	}
	wantedVersioning := stringOption(options, "versioning") == "true"
	hadVersioning := stringOption(specOptions(current.Spec), "versioning") == "true"
	if wantedVersioning != hadVersioning && !wantedLock {
		if err := d.setVersioning(ctx, entry.PhysicalName, after, wantedVersioning); err != nil {
			return nil, err
		}
	}
	wanted, err := settingsOf(options)
	if err != nil {
		return nil, err
	}
	had, err := settingsOf(specOptions(current.Spec))
	if err != nil {
		return nil, err
	}
	client := d.c.s3(after)
	if err := applySite(ctx, client, entry.PhysicalName, wanted, had); err != nil {
		return nil, err
	}
	raw := specString(current.Outputs, plan.SiteManifest)
	uploaded, err := sitesync.ReadManifest(raw)
	if err != nil {
		return nil, err
	}
	hadManifest := raw != ""
	if err := syncSiteFiles(ctx, s3Target{client, entry.PhysicalName}, options, d.c.siteRoot, uploaded); err != nil {
		return nil, &apply.PartialError{Cause: err, Outputs: mergeOutputs(current.Outputs, manifestOutput(uploaded, hadManifest))}
	}
	return manifestOutput(uploaded, hadManifest), nil
}

func (d s3Driver) Delete(ctx context.Context, current state.Entry, _ apply.DriverContext) error {
	region := specString(current.Spec, "region")
	if region == "" {
		region = specString(current.Outputs, "region")
	}
	uploaded, err := sitesync.ReadManifest(specString(current.Outputs, plan.SiteManifest))
	if err != nil {
		return err
	}
	options := specOptions(current.Spec)
	if len(uploaded) > 0 && (stringOption(options, "versioning") == "true" || stringOption(options, "object_lock") == "true") {
		return fmt.Errorf(`Bucket "%s" is versioned and holds site files whose versions cloudgear cannot delete; empty it, or run cloudgear import to keep it, then retry`, current.PhysicalName)
	}
	client := d.c.s3(region)
	bucket := current.PhysicalName
	err = sitesync.Remove(ctx, s3Target{client, bucket}, uploaded)
	if err == nil {
		_, err = client.DeleteBucket(ctx, &s3.DeleteBucketInput{Bucket: &bucket})
	}
	switch {
	case err == nil:
		return nil
	case isCode(err, "NoSuchBucket"):
		return nil
	case isCode(err, "BucketNotEmpty"):
		return fmt.Errorf(`Bucket "%s" is not empty; empty it, or run cloudgear import to keep it, then retry`, current.PhysicalName)
	}
	return err
}

func checkBucketAbsent(ctx context.Context, client S3API, bucket string) error {
	_, err := client.HeadBucket(ctx, &s3.HeadBucketInput{Bucket: &bucket})
	status := httpStatus(err)
	switch {
	case err == nil:
		return fmt.Errorf("Bucket \"%s\" already exists; run `cloudgear import` if it is yours, or use another name", bucket)
	case isCode(err, "NotFound", "NoSuchBucket") || status == http.StatusNotFound:
		return nil
	case isCode(err, "Forbidden", "AccessDenied") || status == http.StatusForbidden:
		return fmt.Errorf("Bucket \"%s\" exists and is not accessible to these credentials (the name may belong to another account, or the credentials may lack s3:ListBucket); choose another name, since cloudgear import needs the same access", bucket)
	case isCode(err, "PermanentRedirect") || status == http.StatusMovedPermanently:
		return fmt.Errorf("Bucket \"%s\" exists in another region; choose another name, since cloudgear import needs access to that bucket", bucket)
	}
	return err
}

func createBucketError(bucket string, err error) error {
	switch {
	case isCode(err, "BucketAlreadyOwnedByYou"):
		return fmt.Errorf("Bucket \"%s\" already exists; run `cloudgear import` if it is yours, or use another name", bucket)
	case isCode(err, "BucketAlreadyExists"):
		return fmt.Errorf("Bucket \"%s\" exists and is not accessible to these credentials (the name may belong to another account, or the credentials may lack s3:ListBucket); choose another name, since cloudgear import needs the same access", bucket)
	case isCode(err, "OperationAborted"):
		return fmt.Errorf("Bucket \"%s\": another operation on this bucket name is in progress (OperationAborted); retry in a few minutes: %w", bucket, err)
	}
	return err
}
