// Package sitesync uploads a site's files to a bucket and remembers what it uploaded in a manifest.
package sitesync

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"sync"
	"unicode/utf16"

	"github.com/elaous/cloudgear/cli/internal/jsonx"
	"github.com/elaous/cloudgear/cli/internal/site"
)

// ManifestKey is the output that records the uploaded files.
const ManifestKey = "site_manifest"

const uploadConcurrency = 8

// Manifest maps each key cloudgear uploaded to a fingerprint of its content and headers.
type Manifest map[string]string

func Fingerprint(file site.File) string {
	sum := sha256.Sum256([]byte(file.SHA256 + "\x00" + file.ContentType + "\x00" + file.CacheControl))
	return hex.EncodeToString(sum[:])
}

// ReadManifest parses the recorded manifest; an empty text is an empty manifest.
func ReadManifest(raw string) (Manifest, error) {
	manifest := Manifest{}
	if raw == "" {
		return manifest, nil
	}
	damaged := fmt.Errorf("the recorded list of uploaded site files (%s) is damaged; restore the state or remove that output", ManifestKey)
	parsed, err := jsonx.Parse(raw)
	if err != nil {
		return nil, damaged
	}
	object, ok := parsed.(jsonx.Object)
	if !ok {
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

// Output is the manifest's output value; present is false when there is nothing to record.
// An empty value clears an earlier manifest.
func (m Manifest) Output(hadManifest bool) (value string, present bool) {
	if len(m) == 0 {
		return "", hadManifest
	}
	keys := make([]string, 0, len(m))
	for key := range m {
		keys = append(keys, key)
	}
	sort.Slice(keys, func(i, j int) bool { return utf16Less(keys[i], keys[j]) })
	object := make(jsonx.Object, len(keys))
	for i, key := range keys {
		object[i] = jsonx.Member{Key: key, Value: jsonx.String(m[key])}
	}
	return jsonx.MarshalCompact(jsonx.JSOrder(object)), true
}

func utf16Less(a, b string) bool {
	x, y := utf16.Encode([]rune(a)), utf16.Encode([]rune(b))
	for i := 0; i < len(x) && i < len(y); i++ {
		if x[i] != y[i] {
			return x[i] < y[i]
		}
	}
	return len(x) < len(y)
}

// Rules reads the site's include, exclude and cache-control options.
func Rules(options map[string]string) (site.Rules, error) {
	var rules site.Rules
	var cache []struct{ Match, Value string }
	for _, item := range []struct {
		key  string
		into any
	}{{"site_include", &rules.Include}, {"site_exclude", &rules.Exclude}, {"site_cache_control", &cache}} {
		if text := options[item.key]; text != "" {
			if err := json.Unmarshal([]byte(text), item.into); err != nil {
				return rules, fmt.Errorf("option %s is not valid: %w", item.key, err)
			}
		}
	}
	for _, c := range cache {
		rules.CacheControl = append(rules.CacheControl, site.CacheRule{Match: c.Match, Value: c.Value})
	}
	return rules, nil
}

// ReadFiles lists the site's files, refusing a directory that no longer matches the config's hash.
func ReadFiles(options map[string]string, root string) ([]site.File, error) {
	if options["site_dir"] == "" {
		return nil, nil
	}
	if root == "" {
		return nil, fmt.Errorf("site files (%s) cannot be located: the config's directory is unknown", options["site_dir"])
	}
	rules, err := Rules(options)
	if err != nil {
		return nil, err
	}
	files, err := site.List(filepath.Join(root, options["site_dir"]), rules, root)
	if err != nil {
		return nil, err
	}
	if site.Hash(files) != options["site_files_hash"] {
		return nil, fmt.Errorf("%s changed since the config was generated; re-run `cloudgear generate`", options["site_dir"])
	}
	return files, nil
}

type Diff struct {
	Added, Changed []site.File
	// Removed are keys cloudgear uploaded earlier that the site no longer holds.
	Removed []string
}

func DiffSite(files []site.File, manifest Manifest) Diff {
	wanted := map[string]bool{}
	var d Diff
	for _, file := range files {
		wanted[file.Key] = true
		had, ok := manifest[file.Key]
		switch {
		case !ok:
			d.Added = append(d.Added, file)
		case had != Fingerprint(file):
			d.Changed = append(d.Changed, file)
		}
	}
	for key := range manifest {
		if !wanted[key] {
			d.Removed = append(d.Removed, key)
		}
	}
	sort.Slice(d.Removed, func(i, j int) bool { return utf16Less(d.Removed[i], d.Removed[j]) })
	return d
}

// Target is where a provider stores the files of a site.
type Target interface {
	// Put writes one file; body is its verified content.
	Put(ctx context.Context, file site.File, body []byte) error
	DeleteKeys(ctx context.Context, keys []string) error
}

// InBatches runs the function over the items, size at a time; it stops starting items after a failure and returns the first one.
func InBatches[T any](items []T, size int, run func(T) error) error {
	var (
		mu      sync.Mutex
		next    int
		failure error
		wg      sync.WaitGroup
	)
	worker := func() {
		defer wg.Done()
		for {
			mu.Lock()
			if failure != nil || next >= len(items) {
				mu.Unlock()
				return
			}
			item := items[next]
			next++
			mu.Unlock()
			if err := run(item); err != nil {
				mu.Lock()
				if failure == nil {
					failure = err
				}
				mu.Unlock()
			}
		}
	}
	for i := 0; i < min(size, len(items)); i++ {
		wg.Add(1)
		go worker()
	}
	wg.Wait()
	return failure
}

func upload(ctx context.Context, target Target, file site.File) error {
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

// Sync uploads new and changed files and deletes removed ones when pruning; manifest is updated as it goes, even on failure.
func Sync(ctx context.Context, target Target, options map[string]string, root string, manifest Manifest) error {
	files, err := ReadFiles(options, root)
	if err != nil {
		return err
	}
	diff := DiffSite(files, manifest)
	var mu sync.Mutex
	err = InBatches(append(append([]site.File{}, diff.Added...), diff.Changed...), uploadConcurrency, func(file site.File) error {
		if err := upload(ctx, target, file); err != nil {
			return err
		}
		mu.Lock()
		manifest[file.Key] = Fingerprint(file)
		mu.Unlock()
		return nil
	})
	if err != nil {
		return err
	}
	if options["site_prune"] == "true" {
		if err := target.DeleteKeys(ctx, diff.Removed); err != nil {
			return err
		}
		for _, key := range diff.Removed {
			delete(manifest, key)
		}
	}
	return nil
}

// Remove deletes what cloudgear uploaded so the bucket can be deleted.
func Remove(ctx context.Context, target Target, manifest Manifest) error {
	keys := make([]string, 0, len(manifest))
	for key := range manifest {
		keys = append(keys, key)
	}
	sort.Slice(keys, func(i, j int) bool { return utf16Less(keys[i], keys[j]) })
	return target.DeleteKeys(ctx, keys)
}

// CorsRule is one CORS rule of the site's cors option.
type CorsRule struct {
	Origins       []string `json:"origins"`
	Methods       []string `json:"methods"`
	Headers       []string `json:"headers,omitempty"`
	ExposeHeaders []string `json:"expose_headers,omitempty"`
	MaxAgeSeconds *int     `json:"max_age_seconds,omitempty"`
}

// Settings are the website and CORS settings; unset fields are nil.
type Settings struct {
	IndexDocument, ErrorDocument *string
	Cors                         []CorsRule
	HasCors                      bool
}

func SettingsOf(options map[string]string) (Settings, error) {
	var s Settings
	if v := options["index_document"]; v != "" {
		s.IndexDocument = &v
	}
	if v := options["error_document"]; v != "" {
		s.ErrorDocument = &v
	}
	if text := options["cors"]; text != "" {
		s.HasCors = true
		if err := json.Unmarshal([]byte(text), &s.Cors); err != nil {
			return s, fmt.Errorf("option cors is not valid: %w", err)
		}
	}
	return s, nil
}

func (s Settings) HasAny() bool { return s.IndexDocument != nil || s.ErrorDocument != nil || s.HasCors }
