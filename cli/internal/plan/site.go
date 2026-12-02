package plan

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"path/filepath"

	"github.com/elaous/cloudgear/cli/internal/jsonx"
	"github.com/elaous/cloudgear/cli/internal/site"
)

// SiteManifest is the output that lists the keys cloudgear uploaded to a site bucket, with a fingerprint of each.
const SiteManifest = "site_manifest"

// Manifest maps each key cloudgear uploaded to a fingerprint of its content and headers, in the order JavaScript lists
// an object's keys.
type Manifest []manifestEntry

type manifestEntry struct{ key, fingerprint string }

func (m Manifest) lookup(key string) (string, bool) {
	for _, e := range m {
		if e.key == key {
			return e.fingerprint, true
		}
	}
	return "", false
}

// Fingerprint is fingerprint in src/deploy/site-sync.ts.
func Fingerprint(f site.File) string {
	sum := sha256.Sum256([]byte(f.SHA256 + "\x00" + f.ContentType + "\x00" + f.CacheControl))
	return hex.EncodeToString(sum[:])
}

// ReadManifest is readManifest: nothing for an empty or missing output, an error for a damaged one.
func ReadManifest(raw string) (Manifest, error) {
	if raw == "" {
		return nil, nil
	}
	damaged := fmt.Errorf("the recorded list of uploaded site files (%s) is damaged; restore the state or remove that output", SiteManifest)
	parsed, err := jsonx.Parse(raw)
	object, ok := parsed.(jsonx.Object)
	if err != nil || !ok {
		return nil, damaged
	}
	var out Manifest
	for _, member := range jsonx.JSOrder(object) {
		value, ok := member.Value.(jsonx.String)
		if !ok {
			return nil, damaged
		}
		out = append(out, manifestEntry{member.Key, string(value)})
	}
	return out, nil
}

// Diff is what a site directory differs by from what was uploaded.
type Diff struct {
	Added, Changed []site.File
	// Removed are the keys cloudgear uploaded earlier that the site no longer holds.
	Removed []string
}

// DiffSite is diffSite.
func DiffSite(files []site.File, manifest Manifest) Diff {
	wanted := map[string]bool{}
	var diff Diff
	for _, f := range files {
		wanted[f.Key] = true
		have, ok := manifest.lookup(f.Key)
		switch {
		case !ok:
			diff.Added = append(diff.Added, f)
		case have != Fingerprint(f):
			diff.Changed = append(diff.Changed, f)
		}
	}
	for _, e := range manifest {
		if !wanted[e.key] {
			diff.Removed = append(diff.Removed, e.key)
		}
	}
	return diff
}

// DescribeDiff is describeSiteDiff.
func DescribeDiff(diff Diff, prune bool) string {
	removed := "no longer in the site (kept)"
	if prune {
		removed = "removed"
	}
	return fmt.Sprintf("site files: %d new, %d changed, %d %s", len(diff.Added), len(diff.Changed), len(diff.Removed), removed)
}

func listOption(options jsonx.Object, key string) ([]string, error) {
	raw, ok := options.Get(key)
	if !ok {
		return nil, nil
	}
	parsed, err := jsonx.Parse(string(raw.(jsonx.String)))
	list, isList := parsed.(jsonx.Array)
	if err != nil || !isList {
		return nil, fmt.Errorf("the %s option is not a list", key)
	}
	var out []string
	for _, item := range list {
		s, ok := item.(jsonx.String)
		if !ok {
			return nil, fmt.Errorf("the %s option is not a list of strings", key)
		}
		out = append(out, string(s))
	}
	return out, nil
}

func stringOption(options jsonx.Object, key string) string {
	v, _ := options.Get(key)
	s, _ := v.(jsonx.String)
	return string(s)
}

// ReadSiteFiles lists the site's files, refusing a directory that no longer matches the config's hash.
func ReadSiteFiles(options jsonx.Object, root string) ([]site.File, error) {
	dir := stringOption(options, "site_dir")
	if dir == "" {
		return nil, nil
	}
	if root == "" {
		return nil, fmt.Errorf("site files (%s) cannot be located: the config's directory is unknown", dir)
	}
	include, err := listOption(options, "site_include")
	if err != nil {
		return nil, err
	}
	exclude, err := listOption(options, "site_exclude")
	if err != nil {
		return nil, err
	}
	rules := site.Rules{Include: include, Exclude: exclude}
	if raw, ok := options.Get("site_cache_control"); ok {
		parsed, err := jsonx.Parse(string(raw.(jsonx.String)))
		list, isList := parsed.(jsonx.Array)
		if err != nil || !isList {
			return nil, fmt.Errorf("the site_cache_control option is not a list")
		}
		for _, item := range list {
			rule, ok := item.(jsonx.Object)
			if !ok {
				return nil, fmt.Errorf("the site_cache_control option is not a list of rules")
			}
			rules.CacheControl = append(rules.CacheControl, site.CacheRule{Match: stringOption(rule, "match"), Value: stringOption(rule, "value")})
		}
	}
	abs := dir
	if !filepath.IsAbs(dir) {
		abs = filepath.Join(root, dir)
	}
	files, err := site.List(abs, rules, root)
	if err != nil {
		return nil, err
	}
	if site.Hash(files) != stringOption(options, "site_files_hash") {
		return nil, fmt.Errorf("%s changed since the config was generated; re-run `cloudgear generate`", dir)
	}
	return files, nil
}

// WithSiteChanges adds each site bucket's file changes to the plan, turning an unchanged bucket into an update when its
// files differ.
func WithSiteChanges(actions []Action, siteRoot string) ([]Action, error) {
	out := make([]Action, len(actions))
	for i, a := range actions {
		out[i] = a
		if (a.Type != "@aws.S3" && a.Type != "@gcp.GCS") || a.Desired == nil || (a.Current != nil && a.Current.Imported) {
			continue
		}
		if a.Op != Create && a.Op != Update && a.Op != Noop {
			continue
		}
		var options jsonx.Object
		if v, ok := a.Desired.Spec.Get("options"); ok {
			options, _ = v.(jsonx.Object)
		}
		raw := ""
		if a.Current != nil {
			raw = stringOption(a.Current.Outputs, SiteManifest)
		}
		manifest, err := ReadManifest(raw)
		if err != nil {
			return nil, err
		}
		if stringOption(options, "site_dir") == "" && len(manifest) == 0 {
			continue
		}
		files, err := ReadSiteFiles(options, siteRoot)
		if err != nil {
			return nil, err
		}
		diff := DiffSite(files, manifest)
		prune := stringOption(options, "site_prune") == "true"
		differs := len(diff.Added)+len(diff.Changed) > 0 || (prune && len(diff.Removed) > 0)
		if !differs && a.Op == Noop {
			continue
		}
		out[i].Changes = append(append([]string{}, a.Changes...), DescribeDiff(diff, prune))
		if a.Op == Noop {
			out[i].Op = Update
		}
	}
	return out, nil
}
