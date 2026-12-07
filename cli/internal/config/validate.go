package config

import (
	"fmt"
	"regexp"
	"strings"
)

var (
	s3BucketName = regexp.MustCompile(`^[a-z0-9][a-z0-9.-]{1,61}[a-z0-9]$`)
	pathSegment  = regexp.MustCompile(`^[A-Za-z0-9_.-]+$`)
	secretRegion = regexp.MustCompile(`^[a-z]{2}(-[a-z]+)+-\d$`)
)

const maxSecretDepth = 15

func allDots(s string) bool { return strings.Trim(s, ".") == "" }

func validName(s string) bool { return pathSegment.MatchString(s) && !allDots(s) }

func assertS3BucketName(name string) error {
	if !s3BucketName.MatchString(name) {
		return fmt.Errorf("Invalid S3 bucket name \"%s\": use 3-63 lowercase letters, digits, dots and hyphens", name)
	}
	return nil
}

// AssertS3BucketName is assertS3BucketName in ts/packages/blob.
func AssertS3BucketName(name string) error { return assertS3BucketName(name) }

func assertSecretName(name string) error {
	if !validName(name) {
		return fmt.Errorf("Invalid secret name \"%s\": use letters, digits, \"_\", \".\" and \"-\"", name)
	}
	return nil
}

func parseSecretPath(path string) (prefix string, all bool, err error) {
	all = strings.HasSuffix(path, "/*")
	prefix = path
	if all {
		prefix = path[:len(path)-2]
	}
	prefix = strings.TrimRight(prefix, "/")
	segments := strings.Split(prefix, "/")[1:]
	bad := !strings.HasPrefix(prefix, "/") || len(segments) == 0 || len(segments) > maxSecretDepth-1
	for _, s := range segments {
		if !validName(s) {
			bad = true
		}
	}
	if bad {
		return "", false, fmt.Errorf("Invalid secret path \"%s\": expected \"/segment/segment\" using letters, digits, \"_\", \".\" and \"-\"", path)
	}
	return prefix, all, nil
}
