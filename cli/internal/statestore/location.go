// Package statestore keeps the state file locally or in an S3 bucket, with the lock and the local mirror.
package statestore

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

type S3Location struct {
	Bucket string
	// Prefix is empty or ends in "/".
	Prefix string
	Region string
}

var (
	locationPattern = regexp.MustCompile(`^([a-zA-Z][a-zA-Z0-9+.-]*)://([^/?#]*)([^?#]*)(?:\?([^#]*))?$`)
	bucketPattern   = regexp.MustCompile(`^[a-z0-9][a-z0-9.-]{1,61}[a-z0-9]$`)
)

// ParseS3Location reads s3://<bucket>/<prefix>[?region=<region>].
func ParseS3Location(raw string) (S3Location, error) {
	m := locationPattern.FindStringSubmatch(raw)
	if m == nil {
		return S3Location{}, fmt.Errorf("State location \"%s\" must look like s3://<bucket>/<prefix>", raw)
	}
	scheme, bucket, rawPath, query := m[1], m[2], m[3], m[4]
	if !strings.EqualFold(scheme, "s3") {
		return S3Location{}, fmt.Errorf("State location \"%s\" must use the s3:// scheme, not %s://", raw, scheme)
	}
	if bucket == "" {
		return S3Location{}, fmt.Errorf("State location \"%s\" has no bucket; expected s3://<bucket>/<prefix>", raw)
	}
	if !bucketPattern.MatchString(bucket) {
		return S3Location{}, fmt.Errorf("State location \"%s\" has an invalid bucket name \"%s\"", raw, bucket)
	}
	segments := strings.Split(rawPath, "/")[1:]
	if n := len(segments); n > 0 && segments[n-1] == "" {
		segments = segments[:n-1]
	}
	for _, s := range segments {
		if s == ".." {
			return S3Location{}, fmt.Errorf("State location \"%s\" must not contain \"..\"", raw)
		}
		if s == "" || s == "." {
			return S3Location{}, fmt.Errorf("State location \"%s\" has an empty or \".\" path segment", raw)
		}
	}
	params := parseQuery(query)
	for _, p := range params {
		if p[0] != "region" {
			return S3Location{}, fmt.Errorf("State location \"%s\" has an unknown option \"%s\"; only region is supported", raw, p[0])
		}
	}
	loc := S3Location{Bucket: bucket}
	if len(segments) > 0 {
		loc.Prefix = strings.Join(segments, "/") + "/"
	}
	for _, p := range params {
		if p[0] == "region" {
			loc.Region = p[1]
			break
		}
	}
	if len(params) > 0 && loc.Region == "" {
		return S3Location{}, fmt.Errorf("State location \"%s\" has an empty region", raw)
	}
	return loc, nil
}

// parseQuery splits like URLSearchParams: "+" is a space and a bad %-escape stays as written.
func parseQuery(query string) [][2]string {
	var out [][2]string
	for _, part := range strings.Split(query, "&") {
		if part == "" {
			continue
		}
		name, value, _ := strings.Cut(part, "=")
		out = append(out, [2]string{decodeQueryPart(name), decodeQueryPart(value)})
	}
	return out
}

func decodeQueryPart(s string) string {
	s = strings.ReplaceAll(s, "+", " ")
	var b []byte
	for i := 0; i < len(s); i++ {
		if s[i] == '%' && i+2 < len(s) && isHex(s[i+1]) && isHex(s[i+2]) {
			v, _ := strconv.ParseUint(s[i+1:i+3], 16, 8)
			b = append(b, byte(v))
			i += 2
			continue
		}
		b = append(b, s[i])
	}
	return string(b)
}

func isHex(c byte) bool {
	return c >= '0' && c <= '9' || c >= 'a' && c <= 'f' || c >= 'A' && c <= 'F'
}
