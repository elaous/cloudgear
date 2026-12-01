package analyze

import (
	"fmt"
	"path/filepath"
	"strings"

	"github.com/elaous/cloudgear/cli/internal/analyze/tsfront"
	"github.com/elaous/cloudgear/cli/internal/jsonx"
	"github.com/elaous/cloudgear/cli/internal/site"
)

var (
	siteOptionKeys = []string{"path", "region", "options", "driver", "indexDocument", "errorDocument", "files", "cors"}
	siteFilesKeys  = []string{"dir", "include", "exclude", "prune", "cacheControl", "buildCommand"}
	corsKeys       = []string{"origins", "methods", "headers", "exposeHeaders", "maxAgeSeconds"}
	cacheRuleKeys  = []string{"match", "value"}
)

// assertKnownKeys requires an object literal that uses only the given keys.
func (a *Analyzer) assertKnownKeys(n *tsfront.Node, allowed []string, what, at string) error {
	if n.Type != "object" {
		return fmt.Errorf("%s: %s must be an object literal", at, what)
	}
	for _, prop := range n.NamedChildren() {
		if prop.Type == "comment" {
			continue
		}
		if prop.Type == "spread_element" {
			return fmt.Errorf("%s: spread in %s cannot be analyzed", at, what)
		}
		key, computed := propName(prop)
		if computed {
			return fmt.Errorf("%s:%d: computed property keys cannot be analyzed", a.rel(prop.File.Path), prop.Line())
		}
		if kn := prop.ChildByField("key"); prop.Type == "pair" && kn != nil && kn.Type == "number" && !plainInteger.MatchString(kn.Text()) {
			return unsupported("a numeric key written in another form")
		}
		hasKey := prop.Type == "pair" || prop.Type == "shorthand_property_identifier" || (prop.Type == "method_definition" && !prop.HasChildOfType("get") && !prop.HasChildOfType("set"))
		known := false
		for _, k := range allowed {
			known = known || (hasKey && k == key)
		}
		if !known {
			shown := key
			if !hasKey {
				shown = prop.Text()
			}
			return fmt.Errorf(`%s: unknown %s option "%s"; use %s`, at, what, shown, strings.Join(allowed, ", "))
		}
	}
	return nil
}

func (a *Analyzer) objectElements(n *tsfront.Node, what, at string) ([]*tsfront.Node, error) {
	if n.Type != "array" {
		return nil, fmt.Errorf("%s: %s must be an array of object literals", at, what)
	}
	items, err := a.arrayItems(n, at)
	if err != nil {
		return nil, err
	}
	var out []*tsfront.Node
	for _, item := range items {
		if item == nil || unwrapLiteral(item).Type != "object" {
			return nil, fmt.Errorf("%s: each %s entry must be an object literal", at, what)
		}
		out = append(out, unwrapLiteral(item))
	}
	return out, nil
}

func stringsValue(list []string) jsonx.Value {
	arr := jsonx.Array{}
	for _, s := range list {
		arr = append(arr, jsonx.String(s))
	}
	return arr
}

// readWebSiteOptions reads the settings of a `new BlobStoreWebSite(...)`: site options as strings, and the directory.
func (a *Analyzer) readWebSiteOptions(options *tsfront.Node, provider, at, callerFile string) (opts []Option, dir string, hasDir bool, err error) {
	if provider != "aws" && provider != "gcp" {
		return nil, "", false, fmt.Errorf(`%s: BlobStoreWebSite supports providers "aws" and "gcp" for now`, at)
	}
	if options != nil {
		if err := a.assertKnownKeys(options, siteOptionKeys, "BlobStoreWebSite", at); err != nil {
			return nil, "", false, err
		}
	}
	index, hasIndex, err := a.readStringOption(options, "indexDocument", at)
	if err != nil {
		return nil, "", false, err
	}
	if !hasIndex {
		index = "index.html"
	}
	errorDoc, hasError, err := a.readStringOption(options, "errorDocument", at)
	if err != nil {
		return nil, "", false, err
	}
	if err := site.AssertWebSiteDocuments(index, true, errorDoc, hasError, at); err != nil {
		return nil, "", false, err
	}
	opts = append(opts, Option{"index_document", index})
	if hasError {
		opts = append(opts, Option{"error_document", errorDoc})
	}

	corsNode, err := a.optionValue(options, "cors", at)
	if err != nil {
		return nil, "", false, err
	}
	if corsNode != nil {
		rules, err := a.objectElements(corsNode, "cors", at)
		if err != nil {
			return nil, "", false, err
		}
		var checked []site.CorsRule
		var rendered jsonx.Array
		for _, rule := range rules {
			if err := a.assertKnownKeys(rule, corsKeys, "cors rule", at); err != nil {
				return nil, "", false, err
			}
			headers, hasHeaders, err := a.readStringArrayOption(rule, "headers", at+": cors")
			if err != nil {
				return nil, "", false, err
			}
			expose, hasExpose, err := a.readStringArrayOption(rule, "exposeHeaders", at+": cors")
			if err != nil {
				return nil, "", false, err
			}
			ageText, _, hasAge, err := a.readNumberOption(rule, "maxAgeSeconds", at+": cors")
			if err != nil {
				return nil, "", false, err
			}
			origins, _, err := a.readStringArrayOption(rule, "origins", at+": cors")
			if err != nil {
				return nil, "", false, err
			}
			methods, _, err := a.readStringArrayOption(rule, "methods", at+": cors")
			if err != nil {
				return nil, "", false, err
			}
			c := site.CorsRule{Origins: stringsValue(origins), Methods: stringsValue(methods)}
			out := jsonx.Object{{Key: "origins", Value: c.Origins}, {Key: "methods", Value: c.Methods}}
			if hasHeaders {
				c.Headers = stringsValue(headers)
				out = append(out, jsonx.Member{Key: "headers", Value: c.Headers})
			}
			if hasExpose {
				c.ExposeHeaders = stringsValue(expose)
				out = append(out, jsonx.Member{Key: "expose_headers", Value: c.ExposeHeaders})
			}
			if hasAge {
				c.MaxAgeSeconds = jsonx.Number(ageText)
				out = append(out, jsonx.Member{Key: "max_age_seconds", Value: c.MaxAgeSeconds})
			}
			checked = append(checked, c)
			rendered = append(rendered, out)
		}
		if err := site.AssertCorsRules(checked, at); err != nil {
			return nil, "", false, err
		}
		opts = append(opts, Option{"cors", jsonx.MarshalCompact(rendered)})
	}

	filesNode, err := a.optionValue(options, "files", at)
	if err != nil {
		return nil, "", false, err
	}
	if filesNode == nil {
		return opts, "", false, nil
	}
	if err := a.assertKnownKeys(filesNode, siteFilesKeys, "files", at); err != nil {
		return nil, "", false, err
	}
	filesAt := at + ": files"
	dirText, _, err := a.readStringOption(filesNode, "dir", filesAt)
	if err != nil {
		return nil, "", false, err
	}
	include, _, err := a.readStringArrayOption(filesNode, "include", filesAt)
	if err != nil {
		return nil, "", false, err
	}
	exclude, _, err := a.readStringArrayOption(filesNode, "exclude", filesAt)
	if err != nil {
		return nil, "", false, err
	}
	prune, _, err := a.readBooleanOption(filesNode, "prune", filesAt)
	if err != nil {
		return nil, "", false, err
	}
	buildCommand, hasBuild, err := a.readStringOption(filesNode, "buildCommand", filesAt)
	if err != nil {
		return nil, "", false, err
	}
	var build *string
	if hasBuild {
		build = &buildCommand
	}
	cacheNode, err := a.optionValue(filesNode, "cacheControl", filesAt)
	if err != nil {
		return nil, "", false, err
	}
	var cache []site.CacheRule
	var cacheChecked []site.CacheRuleValue
	if cacheNode != nil {
		rules, err := a.objectElements(cacheNode, "cacheControl", filesAt)
		if err != nil {
			return nil, "", false, err
		}
		for _, rule := range rules {
			if err := a.assertKnownKeys(rule, cacheRuleKeys, "cacheControl rule", filesAt); err != nil {
				return nil, "", false, err
			}
			match, _, err := a.readStringOption(rule, "match", filesAt+".cacheControl")
			if err != nil {
				return nil, "", false, err
			}
			value, _, err := a.readStringOption(rule, "value", filesAt+".cacheControl")
			if err != nil {
				return nil, "", false, err
			}
			cache = append(cache, site.CacheRule{Match: match, Value: value})
			cacheChecked = append(cacheChecked, site.CacheRuleValue{Match: jsonx.String(match), Value: jsonx.String(value)})
		}
	}
	if err := site.AssertSiteFiles(dirText, include, exclude, build, cacheChecked, at); err != nil {
		return nil, "", false, err
	}
	for _, p := range append(append(append([]string{}, include...), exclude...), cacheMatches(cache)...) {
		if !site.Supported(p) {
			return nil, "", false, unsupported("a site glob with an empty brace alternative")
		}
	}
	dir = resolveRoutePath(dirText, callerFile)
	root := projectRootOf(callerFile)
	fromRoot, rerr := filepath.Rel(root, dir)
	if rerr != nil || strings.HasPrefix(fromRoot, "..") || filepath.IsAbs(fromRoot) {
		return nil, "", false, fmt.Errorf("%s: %s is outside the project (%s)", filesAt, dirText, root)
	}
	if hasBuild && a.Build != nil {
		if err := a.Build(buildCommand, root); err != nil {
			return nil, "", false, err
		}
	}
	listed, lerr := site.List(dir, site.Rules{Include: include, Exclude: exclude, CacheControl: cache}, root)
	if lerr != nil {
		return nil, "", false, lerr
	}
	if len(listed) == 0 {
		return nil, "", false, fmt.Errorf("%s: %s holds no files after include and exclude", filesAt, dirText)
	}
	opts = append(opts, Option{"site_files_hash", site.Hash(listed)}, Option{"site_files_count", fmt.Sprint(len(listed))})
	if len(include) > 0 {
		opts = append(opts, Option{"site_include", jsonx.MarshalCompact(stringsValue(include))})
	}
	if len(exclude) > 0 {
		opts = append(opts, Option{"site_exclude", jsonx.MarshalCompact(stringsValue(exclude))})
	}
	if prune {
		opts = append(opts, Option{"site_prune", "true"})
	}
	if hasBuild {
		opts = append(opts, Option{"site_build_command", buildCommand})
	}
	if len(cache) > 0 {
		rendered := jsonx.Array{}
		for _, r := range cache {
			rendered = append(rendered, jsonx.Object{{Key: "match", Value: jsonx.String(r.Match)}, {Key: "value", Value: jsonx.String(r.Value)}})
		}
		opts = append(opts, Option{"site_cache_control", jsonx.MarshalCompact(rendered)})
	}
	return opts, dir, true, nil
}

func cacheMatches(rules []site.CacheRule) []string {
	out := make([]string, len(rules))
	for i, r := range rules {
		out[i] = r.Match
	}
	return out
}
