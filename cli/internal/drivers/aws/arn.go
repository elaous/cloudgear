package aws

import (
	"fmt"
	"regexp"
)

type ParsedArn struct{ Partition, Service, Region, Account, Resource string }

var arnPattern = regexp.MustCompile(`^arn:(aws(?:-[a-z]+)*):([a-z0-9-]+):([a-z0-9-]*):(\d*):(.+)$`)

// parseArn reports false when text is not an ARN; the resource part may hold colons and slashes.
func parseArn(arn string) (ParsedArn, bool) {
	m := arnPattern.FindStringSubmatch(arn)
	if m == nil {
		return ParsedArn{}, false
	}
	return ParsedArn{m[1], m[2], m[3], m[4], m[5]}, true
}

func expectArn(arn, service, what string) (ParsedArn, error) {
	parsed, ok := parseArn(arn)
	if !ok || parsed.Service != service {
		return ParsedArn{}, fmt.Errorf(`"%s" is not %s ARN`, arn, what)
	}
	return parsed, nil
}
