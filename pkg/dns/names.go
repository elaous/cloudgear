package dns

import (
	"fmt"
	"regexp"
	"strings"
	"unicode"
)

var (
	hostnamePattern   = regexp.MustCompile(`^(?:[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?\.)+[a-z][a-z0-9-]{0,61}[a-z0-9]$`)
	recordNamePattern = regexp.MustCompile(`^(?:[a-z0-9_](?:[a-z0-9_-]{0,61}[a-z0-9_])?\.)+[a-z][a-z0-9-]{0,61}[a-z0-9]$`)
)

func isJSSpace(r rune) bool { return r != 0x85 && (unicode.IsSpace(r) || r == 0xFEFF) }

func trimmedLower(name string) string {
	return strings.TrimSuffix(jsLower(strings.TrimFunc(name, isJSSpace)), ".")
}

// NormalizeHostname lowercases a domain and drops one trailing dot; it returns an error for an invalid name.
func NormalizeHostname(name string) (string, error) {
	normalized := trimmedLower(name)
	if !hostnamePattern.MatchString(normalized) || len(normalized) > 253 {
		return "", fmt.Errorf("Invalid domain name %q", name)
	}
	return normalized, nil
}

// NormalizeCertDomain is NormalizeHostname that also accepts a "*." wildcard.
func NormalizeCertDomain(name string) (string, error) {
	trimmed := strings.TrimFunc(name, isJSSpace)
	if !strings.HasPrefix(trimmed, "*.") {
		return NormalizeHostname(trimmed)
	}
	base, err := NormalizeHostname(trimmed[2:])
	if err != nil {
		return "", err
	}
	return "*." + base, nil
}

// IsWildcardDomain reports whether the domain starts with "*.".
func IsWildcardDomain(domain string) bool { return strings.HasPrefix(domain, "*.") }

// WildcardCovers reports whether a pattern matches a host; a wildcard covers exactly one label.
func WildcardCovers(pattern, host string) bool {
	if !IsWildcardDomain(pattern) {
		return pattern == host
	}
	base := pattern[2:]
	if !strings.HasSuffix(host, "."+base) || len(host) <= len(base)+1 {
		return false
	}
	return !strings.Contains(host[:len(host)-(len(base)+1)], ".")
}

// NormalizeRecordName is NormalizeHostname for record names, whose labels may start with "_".
func NormalizeRecordName(name string) (string, error) {
	normalized := trimmedLower(name)
	if !recordNamePattern.MatchString(normalized) || len(normalized) > 253 {
		return "", fmt.Errorf("Invalid record name %q", name)
	}
	return normalized, nil
}

// IsWithinZone reports whether a name is the zone or below it.
func IsWithinZone(name, zone string) bool { return name == zone || strings.HasSuffix(name, "."+zone) }

// RelativeName returns the name relative to the zone, "@" for the apex.
func RelativeName(name, zone string) (string, error) {
	if name == zone {
		return "@", nil
	}
	if !IsWithinZone(name, zone) {
		return "", fmt.Errorf("%q is not inside zone %q", name, zone)
	}
	return name[:len(name)-(len(zone)+1)], nil
}

func withTrailingDot(value string) string {
	if strings.HasSuffix(value, ".") {
		return value
	}
	return value + "."
}

func quoteTXT(value string) string {
	if len(value) >= 2 && strings.HasPrefix(value, `"`) && strings.HasSuffix(value, `"`) {
		return value
	}
	return `"` + strings.ReplaceAll(value, `"`, `\"`) + `"`
}

// jsLower lowercases like String.prototype.toLowerCase: U+0130 becomes "i" plus a combining dot.
func jsLower(text string) string {
	return strings.ToLower(strings.ReplaceAll(text, "\u0130", "i\u0307"))
}
