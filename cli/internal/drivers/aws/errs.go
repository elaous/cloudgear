package aws

import (
	"errors"
	"regexp"

	"github.com/aws/smithy-go"
)

// errCode is the service's error code, such as ResourceNotFoundException; empty for other errors.
func errCode(err error) string {
	var api smithy.APIError
	if errors.As(err, &api) {
		return api.ErrorCode()
	}
	return ""
}

// errMessage is the service's message without the operation prefix the SDK adds.
func errMessage(err error) string {
	var api smithy.APIError
	if errors.As(err, &api) {
		return api.ErrorMessage()
	}
	return err.Error()
}

func isCode(err error, codes ...string) bool {
	code := errCode(err)
	for _, c := range codes {
		if code == c {
			return true
		}
	}
	return false
}

// ignoreCode drops err when it is one of the named service errors.
func ignoreCode(err error, codes ...string) error {
	if err != nil && isCode(err, codes...) {
		return nil
	}
	return err
}

var statementExists = regexp.MustCompile(`(?i)statement id.*already exists`)

// isStatementExists tells a permission that is already in place from other conflicts such as an update in progress.
func isStatementExists(err error) bool {
	return isCode(err, "ResourceConflictException") && statementExists.MatchString(errMessage(err))
}
