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

// CorsRuleDecl is a CORS rule as written.
type CorsRuleDecl struct {
	Origins, Methods, Headers, ExposeHeaders OptionalStrings
	MaxAgeSeconds                            OptionalString
}

// CacheRuleDecl is a cache-control rule as written.
type CacheRuleDecl struct{ Match, Value string }

// SiteFilesDecl is the files of a web site as written.
type SiteFilesDecl struct {
	// DirText is the directory as written; Dir is where it resolves, and Root the project it must stay inside.
	DirText, Dir, Root string
	Include, Exclude   []string
	Prune              bool
	BuildCommand       OptionalString
	CacheControl       []CacheRuleDecl
}

// WebSiteDecl is the web site settings of a BlobStoreWebSite as written.
type WebSiteDecl struct {
	At, Provider                 string
	IndexDocument, ErrorDocument OptionalString
	Cors                         []CorsRuleDecl
	HasCors                      bool
	Files                        *SiteFilesDecl
}

// validate checks the site and lists its files: site options as strings, and the directory.
func (d *WebSiteDecl) validate(build func(command, dir string) error) (opts []Option, dir string, hasDir bool, err error) {
	at := d.At
	if d.Provider != "aws" && d.Provider != "gcp" {
		return nil, "", false, fmt.Errorf(`%s: BlobStoreWebSite supports providers "aws" and "gcp" for now`, at)
	}
	index := d.IndexDocument.Value
	if !d.IndexDocument.Set {
		index = "index.html"
	}
	if err := site.AssertWebSiteDocuments(index, true, d.ErrorDocument.Value, d.ErrorDocument.Set, at); err != nil {
		return nil, "", false, err
	}
	opts = append(opts, Option{"index_document", index})
	if d.ErrorDocument.Set {
		opts = append(opts, Option{"error_document", d.ErrorDocument.Value})
	}

	if d.HasCors {
		var checked []site.CorsRule
		var rendered jsonx.Array
		for _, rule := range d.Cors {
			c := site.CorsRule{Origins: stringsValue(rule.Origins.Values), Methods: stringsValue(rule.Methods.Values)}
			out := jsonx.Object{{Key: "origins", Value: c.Origins}, {Key: "methods", Value: c.Methods}}
			if rule.Headers.Set {
				c.Headers = stringsValue(rule.Headers.Values)
				out = append(out, jsonx.Member{Key: "headers", Value: c.Headers})
			}
			if rule.ExposeHeaders.Set {
				c.ExposeHeaders = stringsValue(rule.ExposeHeaders.Values)
				out = append(out, jsonx.Member{Key: "expose_headers", Value: c.ExposeHeaders})
			}
			if rule.MaxAgeSeconds.Set {
				c.MaxAgeSeconds = jsonx.Number(rule.MaxAgeSeconds.Value)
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

	files := d.Files
	if files == nil {
		return opts, "", false, nil
	}
	filesAt := at + ": files"
	var buildCommand *string
	if files.BuildCommand.Set {
		buildCommand = &files.BuildCommand.Value
	}
	var cache []site.CacheRule
	var cacheChecked []site.CacheRuleValue
	for _, rule := range files.CacheControl {
		cache = append(cache, site.CacheRule{Match: rule.Match, Value: rule.Value})
		cacheChecked = append(cacheChecked, site.CacheRuleValue{Match: jsonx.String(rule.Match), Value: jsonx.String(rule.Value)})
	}
	if err := site.AssertSiteFiles(files.DirText, files.Include, files.Exclude, buildCommand, cacheChecked, at); err != nil {
		return nil, "", false, err
	}
	for _, p := range append(append(append([]string{}, files.Include...), files.Exclude...), cacheMatches(cache)...) {
		if !site.Supported(p) {
			return nil, "", false, unsupported("a site glob with an empty brace alternative")
		}
	}
	dir = files.Dir
	root := files.Root
	fromRoot, rerr := filepath.Rel(root, dir)
	if rerr != nil || strings.HasPrefix(fromRoot, "..") || filepath.IsAbs(fromRoot) {
		return nil, "", false, fmt.Errorf("%s: %s is outside the project (%s)", filesAt, files.DirText, root)
	}
	if files.BuildCommand.Set && build != nil {
		if err := build(files.BuildCommand.Value, root); err != nil {
			return nil, "", false, err
		}
	}
	listed, lerr := site.List(dir, site.Rules{Include: files.Include, Exclude: files.Exclude, CacheControl: cache}, root)
	if lerr != nil {
		return nil, "", false, lerr
	}
	if len(listed) == 0 {
		return nil, "", false, fmt.Errorf("%s: %s holds no files after include and exclude", filesAt, files.DirText)
	}
	opts = append(opts, Option{"site_files_hash", site.Hash(listed)}, Option{"site_files_count", fmt.Sprint(len(listed))})
	if len(files.Include) > 0 {
		opts = append(opts, Option{"site_include", jsonx.MarshalCompact(stringsValue(files.Include))})
	}
	if len(files.Exclude) > 0 {
		opts = append(opts, Option{"site_exclude", jsonx.MarshalCompact(stringsValue(files.Exclude))})
	}
	if files.Prune {
		opts = append(opts, Option{"site_prune", "true"})
	}
	if files.BuildCommand.Set {
		opts = append(opts, Option{"site_build_command", files.BuildCommand.Value})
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

// readWebSiteDecl reads the settings of a `new BlobStoreWebSite(...)`.
func (a *Analyzer) readWebSiteDecl(options *tsfront.Node, provider, at, callerFile string) (*WebSiteDecl, error) {
	d := &WebSiteDecl{At: at, Provider: provider}
	if options != nil {
		if err := a.assertKnownKeys(options, siteOptionKeys, "BlobStoreWebSite", at); err != nil {
			return nil, err
		}
	}
	var err error
	if d.IndexDocument.Value, d.IndexDocument.Set, err = a.readStringOption(options, "indexDocument", at); err != nil {
		return nil, err
	}
	if d.ErrorDocument.Value, d.ErrorDocument.Set, err = a.readStringOption(options, "errorDocument", at); err != nil {
		return nil, err
	}
	corsNode, err := a.optionValue(options, "cors", at)
	if err != nil {
		return nil, err
	}
	if corsNode != nil {
		d.HasCors = true
		rules, err := a.objectElements(corsNode, "cors", at)
		if err != nil {
			return nil, err
		}
		for _, rule := range rules {
			c, err := a.readCorsRule(rule, at)
			if err != nil {
				return nil, err
			}
			d.Cors = append(d.Cors, c)
		}
	}
	filesNode, err := a.optionValue(options, "files", at)
	if err != nil || filesNode == nil {
		return d, err
	}
	d.Files, err = a.readSiteFiles(filesNode, at, callerFile)
	if err != nil {
		return nil, err
	}
	return d, nil
}

func (a *Analyzer) readCorsRule(rule *tsfront.Node, at string) (CorsRuleDecl, error) {
	var c CorsRuleDecl
	if err := a.assertKnownKeys(rule, corsKeys, "cors rule", at); err != nil {
		return c, err
	}
	where := at + ": cors"
	for _, field := range []struct {
		name string
		into *OptionalStrings
	}{{"headers", &c.Headers}, {"exposeHeaders", &c.ExposeHeaders}} {
		values, set, err := a.readStringArrayOption(rule, field.name, where)
		if err != nil {
			return c, err
		}
		*field.into = OptionalStrings{Values: values, Set: set}
	}
	ageText, _, hasAge, err := a.readNumberOption(rule, "maxAgeSeconds", where)
	if err != nil {
		return c, err
	}
	c.MaxAgeSeconds = OptionalString{Value: ageText, Set: hasAge}
	for _, field := range []struct {
		name string
		into *OptionalStrings
	}{{"origins", &c.Origins}, {"methods", &c.Methods}} {
		values, set, err := a.readStringArrayOption(rule, field.name, where)
		if err != nil {
			return c, err
		}
		*field.into = OptionalStrings{Values: values, Set: set}
	}
	return c, nil
}

func (a *Analyzer) readSiteFiles(filesNode *tsfront.Node, at, callerFile string) (*SiteFilesDecl, error) {
	if err := a.assertKnownKeys(filesNode, siteFilesKeys, "files", at); err != nil {
		return nil, err
	}
	filesAt := at + ": files"
	f := &SiteFilesDecl{}
	var err error
	if f.DirText, _, err = a.readStringOption(filesNode, "dir", filesAt); err != nil {
		return nil, err
	}
	if f.Include, _, err = a.readStringArrayOption(filesNode, "include", filesAt); err != nil {
		return nil, err
	}
	if f.Exclude, _, err = a.readStringArrayOption(filesNode, "exclude", filesAt); err != nil {
		return nil, err
	}
	if f.Prune, _, err = a.readBooleanOption(filesNode, "prune", filesAt); err != nil {
		return nil, err
	}
	if f.BuildCommand.Value, f.BuildCommand.Set, err = a.readStringOption(filesNode, "buildCommand", filesAt); err != nil {
		return nil, err
	}
	cacheNode, err := a.optionValue(filesNode, "cacheControl", filesAt)
	if err != nil {
		return nil, err
	}
	if cacheNode != nil {
		rules, err := a.objectElements(cacheNode, "cacheControl", filesAt)
		if err != nil {
			return nil, err
		}
		for _, rule := range rules {
			if err := a.assertKnownKeys(rule, cacheRuleKeys, "cacheControl rule", filesAt); err != nil {
				return nil, err
			}
			match, _, err := a.readStringOption(rule, "match", filesAt+".cacheControl")
			if err != nil {
				return nil, err
			}
			value, _, err := a.readStringOption(rule, "value", filesAt+".cacheControl")
			if err != nil {
				return nil, err
			}
			f.CacheControl = append(f.CacheControl, CacheRuleDecl{Match: match, Value: value})
		}
	}
	f.Dir = resolveRoutePath(f.DirText, callerFile)
	f.Root = projectRootOf(callerFile)
	return f, nil
}

func cacheMatches(rules []site.CacheRule) []string {
	out := make([]string, len(rules))
	for i, r := range rules {
		out[i] = r.Match
	}
	return out
}
