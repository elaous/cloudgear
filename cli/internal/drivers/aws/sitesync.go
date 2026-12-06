package aws

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"sort"
	"sync"
	"unicode/utf16"

	"github.com/elaous/cloudgear/cli/internal/apply"
	"github.com/elaous/cloudgear/cli/internal/jsonx"
	"github.com/elaous/cloudgear/cli/internal/plan"
	"github.com/elaous/cloudgear/cli/internal/site"
)

const uploadConcurrency = 8

func utf16Less(a, b string) bool {
	x, y := utf16.Encode([]rune(a)), utf16.Encode([]rune(b))
	for i := 0; i < len(x) && i < len(y); i++ {
		if x[i] != y[i] {
			return x[i] < y[i]
		}
	}
	return len(x) < len(y)
}

// siteManifest maps each key cloudgear uploaded to a fingerprint of its content and headers.
type siteManifest map[string]string

func readSiteManifest(raw string) (siteManifest, error) {
	manifest := siteManifest{}
	if raw == "" {
		return manifest, nil
	}
	damaged := fmt.Errorf("the recorded list of uploaded site files (%s) is damaged; restore the state or remove that output", plan.SiteManifest)
	parsed, err := jsonx.Parse(raw)
	object, ok := parsed.(jsonx.Object)
	if err != nil || !ok {
		return nil, damaged
	}
	for _, m := range object {
		value, ok := m.Value.(jsonx.String)
		if !ok {
			return nil, damaged
		}
		manifest[m.Key] = string(value)
	}
	return manifest, nil
}

// manifestOutput is empty when nothing was ever uploaded; "" clears an earlier manifest.
func manifestOutput(manifest siteManifest, hadManifest bool) apply.Outputs {
	if len(manifest) == 0 {
		if hadManifest {
			return apply.Out(plan.SiteManifest, "")
		}
		return nil
	}
	keys := make([]string, 0, len(manifest))
	for k := range manifest {
		keys = append(keys, k)
	}
	sort.SliceStable(keys, func(i, j int) bool { return utf16Less(keys[i], keys[j]) })
	object := jsonx.Object{}
	for _, k := range keys {
		object = object.Set(k, jsonx.String(manifest[k]))
	}
	return apply.Out(plan.SiteManifest, jsonx.MarshalCompact(jsonx.JSOrder(object)))
}

// mergeOutputs puts later outputs over earlier ones, as `{...a, ...b}` does.
func mergeOutputs(parts ...apply.Outputs) apply.Outputs {
	merged := apply.Outputs{}
	for _, part := range parts {
		for _, m := range part {
			merged = merged.Set(m.Key, m.Value)
		}
	}
	return merged
}

// siteTarget is where a provider stores the files of a site.
type siteTarget interface {
	Put(ctx context.Context, file site.File, body []byte) error
	DeleteKeys(ctx context.Context, keys []string) error
}

type siteDiff struct {
	added, changed []site.File
	removed        []string
}

func diffSite(files []site.File, manifest siteManifest) siteDiff {
	wanted := map[string]bool{}
	var diff siteDiff
	for _, f := range files {
		wanted[f.Key] = true
		have, ok := manifest[f.Key]
		switch {
		case !ok:
			diff.added = append(diff.added, f)
		case have != plan.Fingerprint(f):
			diff.changed = append(diff.changed, f)
		}
	}
	var keys []string
	for k := range manifest {
		if !wanted[k] {
			keys = append(keys, k)
		}
	}
	sort.SliceStable(keys, func(i, j int) bool { return utf16Less(keys[i], keys[j]) })
	diff.removed = keys
	return diff
}

func upload(ctx context.Context, target siteTarget, file site.File) error {
	body, err := os.ReadFile(file.Path)
	if err != nil {
		return err
	}
	sum := sha256.Sum256(body)
	if hex.EncodeToString(sum[:]) != file.SHA256 {
		return fmt.Errorf("%s changed while it was being uploaded; run apply again", file.Key)
	}
	return target.Put(ctx, file, body)
}

// syncSiteFiles uploads new and changed files and deletes removed ones when pruning; manifest is updated as it goes,
// even on failure.
func syncSiteFiles(ctx context.Context, target siteTarget, options jsonx.Object, root string, manifest siteManifest) error {
	files, err := plan.ReadSiteFiles(options, root)
	if err != nil {
		return err
	}
	diff := diffSite(files, manifest)
	pending := append(append([]site.File{}, diff.added...), diff.changed...)
	var (
		mu      sync.Mutex
		wg      sync.WaitGroup
		next    int
		failure error
	)
	worker := func() {
		defer wg.Done()
		for {
			mu.Lock()
			if failure != nil || next >= len(pending) {
				mu.Unlock()
				return
			}
			file := pending[next]
			next++
			mu.Unlock()
			err := upload(ctx, target, file)
			mu.Lock()
			if err != nil {
				if failure == nil {
					failure = err
				}
			} else {
				manifest[file.Key] = plan.Fingerprint(file)
			}
			mu.Unlock()
		}
	}
	workers := uploadConcurrency
	if len(pending) < workers {
		workers = len(pending)
	}
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go worker()
	}
	wg.Wait()
	if failure != nil {
		return failure
	}
	if stringOption(options, "site_prune") == "true" {
		if err := target.DeleteKeys(ctx, diff.removed); err != nil {
			return err
		}
		for _, key := range diff.removed {
			delete(manifest, key)
		}
	}
	return nil
}

func stringOption(options jsonx.Object, key string) string { return specString(options, key) }

// removeSiteFiles removes what cloudgear uploaded so the bucket can be deleted.
func removeSiteFiles(ctx context.Context, target siteTarget, manifest siteManifest) error {
	keys := make([]string, 0, len(manifest))
	for k := range manifest {
		keys = append(keys, k)
	}
	sort.SliceStable(keys, func(i, j int) bool { return utf16Less(keys[i], keys[j]) })
	return target.DeleteKeys(ctx, keys)
}
