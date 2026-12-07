package site

import (
	"fmt"
	"strings"
	"unicode/utf16"

	"github.com/elaous/cloudgear/cli/internal/jsonx"
)

const (
	maxCorsRules  = 100
	maxAgeSeconds = 31_536_000
)

var corsMethods = []string{"GET", "HEAD", "POST", "PUT", "DELETE"}

// CorsRule holds a rule's fields as the checks see them; a nil value is a field that is not there.
type CorsRule struct{ Origins, Methods, Headers, ExposeHeaders, MaxAgeSeconds jsonx.Value }

func units(s string) int { return len(utf16.Encode([]rune(s))) }

// jsWhitespace is what String.prototype.trim removes.
func jsWhitespace(r rune) bool {
	switch r {
	case '\t', '\n', '\v', '\f', '\r', ' ', 0xa0, 0x1680, 0x2028, 0x2029, 0x202f, 0x205f, 0x3000, 0xfeff:
		return true
	}
	return r >= 0x2000 && r <= 0x200a
}

func hasWhitespace(s string) bool {
	for _, r := range s {
		if jsWhitespace(r) {
			return true
		}
	}
	return false
}

func isOrigin(origin string) bool {
	if origin == "*" {
		return true
	}
	at := strings.Index(origin, "://")
	if at < 1 {
		return false
	}
	scheme := strings.ToLower(strings.ReplaceAll(origin[:at], "\u0130", "i\u0307"))
	host := origin[at+3:]
	if !strings.ContainsRune("abcdefghijklmnopqrstuvwxyz", rune(scheme[0])) {
		return false
	}
	for _, c := range scheme {
		if !strings.ContainsRune("abcdefghijklmnopqrstuvwxyz0123456789+.-", c) {
			return false
		}
	}
	return host != "" && !strings.Contains(host, "/") && !hasWhitespace(host) && strings.ReplaceAll(host, "*", "") != ""
}

// stringList is a list of non-empty strings, or false.
func stringList(v jsonx.Value) ([]string, bool) {
	arr, ok := v.(jsonx.Array)
	if !ok {
		return nil, false
	}
	out := make([]string, len(arr))
	for i, item := range arr {
		s, ok := item.(jsonx.String)
		if !ok || s == "" {
			return nil, false
		}
		out[i] = string(s)
	}
	return out, true
}

func assertStrings(v jsonx.Value, what, at string) ([]string, error) {
	list, ok := stringList(v)
	if !ok {
		return nil, fmt.Errorf("%s: %s must be a list of non-empty strings", at, what)
	}
	return list, nil
}

// AssertCorsRules is assertCorsRules in ts/packages/blob.
func AssertCorsRules(rules []CorsRule, at string) error {
	if len(rules) == 0 || len(rules) > maxCorsRules {
		return fmt.Errorf("%s: cors takes 1 to %d rules, got %d", at, maxCorsRules, len(rules))
	}
	for i, rule := range rules {
		where := fmt.Sprintf("%s: cors[%d]", at, i)
		origins, err := assertStrings(rule.Origins, "origins", where)
		if err != nil {
			return err
		}
		if len(origins) == 0 {
			return fmt.Errorf("%s: origins must not be empty", where)
		}
		for _, o := range origins {
			if !isOrigin(o) || strings.Count(o, "*") > 1 {
				return fmt.Errorf(`%s: origin "%s" must be "*" or look like "https://example.com", with at most one "*"`, where, o)
			}
		}
		methods, err := assertStrings(rule.Methods, "methods", where)
		if err != nil {
			return err
		}
		if len(methods) == 0 {
			return fmt.Errorf("%s: methods must not be empty", where)
		}
		seen := map[string]bool{}
		for _, m := range methods {
			known := false
			for _, k := range corsMethods {
				known = known || k == m
			}
			if !known {
				return fmt.Errorf(`%s: method "%s" must be one of %s`, where, m, strings.Join(corsMethods, ", "))
			}
		}
		for _, m := range methods {
			if seen[m] {
				return fmt.Errorf("%s: methods lists a method twice", where)
			}
			seen[m] = true
		}
		if rule.Headers != nil {
			if _, err := assertStrings(rule.Headers, "headers", where); err != nil {
				return err
			}
		}
		if rule.ExposeHeaders != nil {
			if _, err := assertStrings(rule.ExposeHeaders, "exposeHeaders", where); err != nil {
				return err
			}
		}
		if rule.MaxAgeSeconds != nil {
			n, ok := rule.MaxAgeSeconds.(jsonx.Number)
			valid := false
			if ok {
				text := jsonx.FormatNumber(string(n))
				var f float64
				if _, err := fmt.Sscanf(text, "%g", &f); err == nil && f == float64(int64(f)) && f >= 0 && f <= maxAgeSeconds {
					valid = true
				}
			}
			if !valid {
				return fmt.Errorf("%s: maxAgeSeconds must be an integer from 0 to %d", where, maxAgeSeconds)
			}
		}
	}
	return nil
}

// AssertWebSiteDocuments checks the index and error document names.
func AssertWebSiteDocuments(index string, hasIndex bool, errorDoc string, hasError bool, at string) error {
	if hasIndex && (units(index) < 1 || units(index) > 255 || strings.Contains(index, "/")) {
		return fmt.Errorf(`%s: indexDocument must be a file name without "/", such as "index.html"`, at)
	}
	if hasError && (units(errorDoc) < 1 || units(errorDoc) > 1024 || strings.HasPrefix(errorDoc, "/") || strings.ContainsAny(errorDoc, "\n\r")) {
		return fmt.Errorf(`%s: errorDocument must be a key that does not start with "/", such as "404.html"`, at)
	}
	return nil
}

func assertGlobs(patterns []string, what, at string) error {
	for _, p := range patterns {
		if strings.HasPrefix(p, "./") || strings.HasPrefix(p, "/") || strings.HasPrefix(p, "!") {
			return fmt.Errorf(`%s: %s "%s" must not start with "./", "/" or "!"; globs match paths such as "assets/app.js"`, at, what, p)
		}
	}
	return nil
}

// CacheRuleValue is a cache rule as the checks see it.
type CacheRuleValue struct{ Match, Value jsonx.Value }

// AssertSiteFiles is assertSiteFiles in ts/packages/blob.
func AssertSiteFiles(dir string, include, exclude []string, buildCommand *string, cache []CacheRuleValue, at string) error {
	where := at + ": files"
	if strings.TrimFunc(dir, jsWhitespace) == "" {
		return fmt.Errorf("%s.dir must be a non-empty string", where)
	}
	for _, list := range []struct {
		items []string
		what  string
	}{{include, "files.include"}, {exclude, "files.exclude"}} {
		for _, item := range list.items {
			if item == "" {
				return fmt.Errorf("%s: %s must be a list of non-empty strings", at, list.what)
			}
		}
		if err := assertGlobs(list.items, list.what, at); err != nil {
			return err
		}
	}
	if buildCommand != nil && !ValidBuildCommand(*buildCommand) {
		return fmt.Errorf("%s.buildCommand must be a one-line command of at most 4096 characters", where)
	}
	for i, rule := range cache {
		match, ok := rule.Match.(jsonx.String)
		if !ok || match == "" {
			return fmt.Errorf("%s.cacheControl[%d].match must be a non-empty glob", where, i)
		}
		if err := assertGlobs([]string{string(match)}, fmt.Sprintf("files.cacheControl[%d].match", i), at); err != nil {
			return err
		}
		value, ok := rule.Value.(jsonx.String)
		if !ok || value == "" || strings.ContainsAny(string(value), "\n\r") {
			return fmt.Errorf("%s.cacheControl[%d].value must be a one-line header value", where, i)
		}
	}
	return nil
}

// ValidBuildCommand is the rule for a site build command: not blank, one line, at most 4096 UTF-16 units.
func ValidBuildCommand(command string) bool {
	return strings.TrimFunc(command, jsWhitespace) != "" && len(utf16.Encode([]rune(command))) <= 4096 && !strings.ContainsAny(command, "\r\n\x00")
}
