package gcp

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"

	"github.com/elaous/cloudgear/cli/internal/apply"
	"github.com/elaous/cloudgear/cli/internal/drivers/sitesync"
	"github.com/elaous/cloudgear/cli/internal/jsonx"
	"github.com/elaous/cloudgear/cli/internal/plan"
	"github.com/elaous/cloudgear/cli/internal/site"
	"github.com/elaous/cloudgear/cli/internal/state"
)

const (
	defaultLocation   = "US"
	deleteConcurrency = 8
)

// gcsTarget is the bucket as a place for site files.
type gcsTarget struct{ bucket Bucket }

func (t gcsTarget) Put(ctx context.Context, file site.File, body []byte) error {
	return t.bucket.PutObject(ctx, file.Key, body, file.ContentType, file.CacheControl, file.SHA256)
}

func (t gcsTarget) DeleteKeys(ctx context.Context, keys []string) error {
	return sitesync.InBatches(keys, deleteConcurrency, func(key string) error {
		return t.bucket.DeleteObject(ctx, key, true)
	})
}

func websiteOf(s sitesync.Settings) map[string]any {
	if s.IndexDocument == nil && s.ErrorDocument == nil {
		return nil
	}
	suffix := "index.html"
	if s.IndexDocument != nil {
		suffix = *s.IndexDocument
	}
	var notFound any
	if s.ErrorDocument != nil {
		notFound = *s.ErrorDocument
	}
	return map[string]any{"mainPageSuffix": suffix, "notFoundPage": notFound}
}

// corsOf has one list for the headers a rule allows and exposes, as GCS does.
func corsOf(s sitesync.Settings) []map[string]any {
	if !s.HasCors {
		return nil
	}
	out := make([]map[string]any, 0, len(s.Cors))
	for _, rule := range s.Cors {
		item := map[string]any{"origin": rule.Origins, "method": rule.Methods}
		if len(rule.Headers) > 0 || len(rule.ExposeHeaders) > 0 {
			seen := map[string]bool{}
			headers := []string{}
			for _, h := range append(append([]string{}, rule.Headers...), rule.ExposeHeaders...) {
				if !seen[h] {
					seen[h] = true
					headers = append(headers, h)
				}
			}
			item["responseHeader"] = headers
		}
		if rule.MaxAgeSeconds != nil {
			item["maxAgeSeconds"] = *rule.MaxAgeSeconds
		}
		out = append(out, item)
	}
	return out
}

func sameJSON(a, b any) bool {
	x, _ := json.Marshal(a)
	y, _ := json.Marshal(b)
	return string(x) == string(y)
}

// siteMetadata is the patch from had to wanted; PATCH clears a field only when it is null.
func siteMetadata(wanted, had sitesync.Settings) map[string]any {
	patch := map[string]any{}
	if !sameJSON(websiteOf(wanted), websiteOf(had)) {
		patch["website"] = websiteOf(wanted)
	}
	if !sameJSON(corsOf(wanted), corsOf(had)) {
		patch["cors"] = corsOf(wanted)
	}
	return patch
}

// withoutNulls drops null fields, which a creation body must not have.
func withoutNulls(value map[string]any) map[string]any {
	data, _ := json.Marshal(value)
	var raw map[string]any
	_ = json.Unmarshal(data, &raw)
	var strip func(any) any
	strip = func(v any) any {
		if m, ok := v.(map[string]any); ok {
			for k, e := range m {
				if e == nil {
					delete(m, k)
				} else {
					m[k] = strip(e)
				}
			}
		}
		return v
	}
	strip(raw)
	return raw
}

func accessPrevention(options map[string]string) string {
	if options["public_read"] == "true" {
		return "inherited"
	}
	return "enforced"
}

func locationOf(spec jsonx.Object) string {
	location := optionsOf(spec)["location"]
	if location == "" {
		location = text(spec, "region")
	}
	if location == "" {
		location = defaultLocation
	}
	return strings.ToUpper(location)
}

type gcsDriver struct{ deps Deps }

func (d *gcsDriver) projectFor(ctx context.Context, spec jsonx.Object, name string) (string, error) {
	return resolveProject(ctx, d.deps, optionsOf(spec)["project"], fmt.Sprintf(`Bucket "%s"`, name))
}

func manifestOutputs(base jsonx.Object, manifest sitesync.Manifest, had bool) apply.Outputs {
	out := append(jsonx.Object{}, base...)
	if value, present := manifest.Output(had); present {
		out = out.Set(sitesync.ManifestKey, jsonx.String(value))
	}
	return out
}

func (d *gcsDriver) Create(ctx context.Context, entry plan.DesiredEntry, _ apply.DriverContext) (apply.Outputs, error) {
	project, err := d.projectFor(ctx, entry.Spec, entry.PhysicalName)
	if err != nil {
		return nil, err
	}
	options := optionsOf(entry.Spec)
	location := locationOf(entry.Spec)
	if _, err := sitesync.ReadFiles(options, d.deps.SiteRoot); err != nil {
		return nil, err
	}
	// Versioning starts after the files so cleanup leaves no versions.
	versioned := options["versioning"] == "true"
	hasFiles := options["site_dir"] != ""
	settings, err := sitesync.SettingsOf(options)
	if err != nil {
		return nil, err
	}
	extra := withoutNulls(siteMetadata(settings, sitesync.Settings{}))
	labels, err := labelsFrom(d.deps.Labels, entry.Name)
	if err != nil {
		return nil, err
	}
	storage := d.deps.Storage(project)
	body := map[string]any{
		"location":   location,
		"versioning": map[string]any{"enabled": versioned && !hasFiles},
		// Private unless public_read: no per-object ACLs either way.
		"iamConfiguration": map[string]any{"uniformBucketLevelAccess": map[string]any{"enabled": true}, "publicAccessPrevention": accessPrevention(options)},
		"labels":           labels,
	}
	if options["storage_class"] != "" {
		body["storageClass"] = options["storage_class"]
	}
	for key, value := range extra {
		body[key] = value
	}
	if err := storage.CreateBucket(ctx, entry.PhysicalName, body); err != nil {
		if statusOf(err) == http.StatusConflict {
			return nil, fmt.Errorf("Bucket \"%s\" already exists (bucket names are global); run `cloudgear import` if it is yours, or use another name", entry.PhysicalName)
		}
		return nil, err
	}
	bucket := storage.Bucket(entry.PhysicalName)
	uploaded := sitesync.Manifest{}
	syncErr := sitesync.Sync(ctx, gcsTarget{bucket}, options, d.deps.SiteRoot, uploaded)
	if syncErr == nil && versioned && hasFiles {
		syncErr = bucket.SetMetadata(ctx, map[string]any{"versioning": map[string]any{"enabled": true}})
	}
	if syncErr != nil {
		cleanup := context.WithoutCancel(ctx)
		_ = sitesync.Remove(cleanup, gcsTarget{bucket}, uploaded)
		_ = bucket.Delete(cleanup)
		return nil, syncErr
	}
	d.deps.log(fmt.Sprintf("created bucket %s in %s", entry.PhysicalName, location))
	return manifestOutputs(apply.Out("name", entry.PhysicalName, "location", location, "project", project), uploaded, false), nil
}

func (d *gcsDriver) Update(ctx context.Context, entry plan.DesiredEntry, current state.Entry, _ []string, _ apply.DriverContext) (apply.Outputs, error) {
	before := text(current.Outputs, "location")
	if before == "" {
		before = locationOf(current.Spec)
	}
	before = strings.ToUpper(before)
	after := locationOf(entry.Spec)
	if before != after {
		return nil, fmt.Errorf(`Bucket "%s" cannot move from %s to %s; destroy it (after emptying it) and apply again`, entry.PhysicalName, before, after)
	}
	wantedOptions := optionsOf(entry.Spec)
	hadOptions := optionsOf(current.Spec)
	project := text(current.Outputs, "project")
	if project == "" {
		var err error
		if project, err = d.projectFor(ctx, entry.Spec, entry.PhysicalName); err != nil {
			return nil, err
		}
	}
	// A bucket cannot move between projects, so a different project is an error, not a silent record.
	if recorded := text(current.Outputs, "project"); wantedOptions["project"] != "" && recorded != "" && wantedOptions["project"] != recorded {
		return nil, fmt.Errorf(`Bucket "%s" is in project %s and cannot move to %s`, entry.PhysicalName, recorded, wantedOptions["project"])
	}
	patch := map[string]any{}
	if (wantedOptions["versioning"] == "true") != (hadOptions["versioning"] == "true") {
		patch["versioning"] = map[string]any{"enabled": wantedOptions["versioning"] == "true"}
	}
	if wantedOptions["storage_class"] != "" && wantedOptions["storage_class"] != hadOptions["storage_class"] {
		patch["storageClass"] = wantedOptions["storage_class"]
	}
	if accessPrevention(wantedOptions) != accessPrevention(hadOptions) {
		patch["iamConfiguration"] = map[string]any{"publicAccessPrevention": accessPrevention(wantedOptions)}
	}
	wantedSettings, err := sitesync.SettingsOf(wantedOptions)
	if err != nil {
		return nil, err
	}
	hadSettings, err := sitesync.SettingsOf(hadOptions)
	if err != nil {
		return nil, err
	}
	for key, value := range siteMetadata(wantedSettings, hadSettings) {
		patch[key] = value
	}
	if _, err := sitesync.ReadFiles(wantedOptions, d.deps.SiteRoot); err != nil {
		return nil, err
	}
	bucket := d.deps.Storage(project).Bucket(entry.PhysicalName)
	if len(patch) > 0 {
		if err := bucket.SetMetadata(ctx, patch); err != nil {
			return nil, err
		}
	}
	recordedManifest := text(current.Outputs, sitesync.ManifestKey)
	uploaded, err := sitesync.ReadManifest(recordedManifest)
	if err != nil {
		return nil, err
	}
	hadManifest := recordedManifest != ""
	if err := sitesync.Sync(ctx, gcsTarget{bucket}, wantedOptions, d.deps.SiteRoot, uploaded); err != nil {
		return nil, &apply.PartialError{Cause: err, Outputs: manifestOutputs(current.Outputs, uploaded, hadManifest)}
	}
	return manifestOutputs(jsonx.Object{}, uploaded, hadManifest), nil
}

func (d *gcsDriver) Delete(ctx context.Context, current state.Entry, _ apply.DriverContext) error {
	project := text(current.Outputs, "project")
	if project == "" {
		var err error
		if project, err = d.projectFor(ctx, current.Spec, current.PhysicalName); err != nil {
			return err
		}
	}
	uploaded, err := sitesync.ReadManifest(text(current.Outputs, sitesync.ManifestKey))
	if err != nil {
		return err
	}
	if len(uploaded) > 0 && optionsOf(current.Spec)["versioning"] == "true" {
		return fmt.Errorf("Bucket \"%s\" is versioned and holds site files whose versions cloudgear cannot delete; empty it, or run cloudgear import to keep it, then retry", current.PhysicalName)
	}
	bucket := d.deps.Storage(project).Bucket(current.PhysicalName)
	err = sitesync.Remove(ctx, gcsTarget{bucket}, uploaded)
	if err == nil {
		err = bucket.Delete(ctx)
	}
	switch statusOf(err) {
	case 0:
		return err
	case http.StatusNotFound:
		return nil
	case http.StatusConflict:
		return fmt.Errorf("Bucket \"%s\" is not empty; empty it, or run cloudgear import to keep it, then retry", current.PhysicalName)
	}
	return err
}
