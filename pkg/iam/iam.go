// Package iam declares an inline IAM policy for a function's role.
package iam

import (
	"bytes"
	"encoding/json"
	"fmt"
	"reflect"
	"regexp"
	"strings"
	"unicode/utf16"
)

// MaxPolicyChars caps one policy; IAM caps all inline policies of a role at the same size.
const MaxPolicyChars = 10_240

var policyName = regexp.MustCompile(`^[\w+=,.@-]{1,128}$`)

// Document is a policy document decoded from JSON.
type Document = map[string]any

// Options is the recorded declaration.
type Options struct {
	// Name MUST NOT start with "cloudgear".
	Name     string
	Document Document
}

// Policy is a declaration; constructing it does nothing.
type Policy struct {
	Provider string
	Options  Options
}

// Name is the name of the inline policy.
func (p *Policy) Name() string { return p.Options.Name }

// Document is the policy itself.
func (p *Policy) Document() Document { return p.Options.Document }

// New validates the declaration the way the TypeScript Policy does.
func New(provider string, options Options) (*Policy, error) {
	if provider != "aws" {
		return nil, fmt.Errorf("Policy provider %q is not supported yet (supported: aws)", provider)
	}
	if err := AssertPolicyName(options.Name); err != nil {
		return nil, err
	}
	if err := AssertPolicyDocument(options.Document, options.Name); err != nil {
		return nil, err
	}
	return &Policy{Provider: provider, Options: options}, nil
}

// AssertPolicyName checks a policy name.
func AssertPolicyName(name string) error {
	if !policyName.MatchString(name) {
		return fmt.Errorf("Invalid policy name %q: 1 to 128 letters, digits and + = , . @ _ -", name)
	}
	if strings.HasPrefix(strings.ToLower(name), "cloudgear") {
		return fmt.Errorf(`Policy name %q is reserved: names starting with "cloudgear" belong to the policies cloudgear writes`, name)
	}
	return nil
}

func asMap(value any) (map[string]any, bool) {
	m, ok := value.(map[string]any)
	return m, ok
}

func asList(value any) ([]any, bool) {
	list, ok := value.([]any)
	return list, ok
}

// truthy follows JavaScript: objects and arrays are truthy even when empty.
func truthy(value any) bool {
	switch v := value.(type) {
	case nil:
		return false
	case bool:
		return v
	case string:
		return v != ""
	case float64:
		return v != 0
	case int:
		return v != 0
	}
	return true
}

func filled(value any) bool {
	if list, ok := asList(value); ok {
		return len(list) > 0
	}
	if rv := reflect.ValueOf(value); rv.Kind() == reflect.Slice {
		return rv.Len() > 0
	}
	return value != nil && value != ""
}

func compactJSON(value any) string {
	var buf bytes.Buffer
	encoder := json.NewEncoder(&buf)
	encoder.SetEscapeHTML(false)
	if err := encoder.Encode(value); err != nil {
		return ""
	}
	return strings.TrimSuffix(buf.String(), "\n")
}

func utf16Len(text string) int { return len(utf16.Encode([]rune(text))) }

// AssertPolicyDocument checks an identity policy document; an empty name reads as "policy".
func AssertPolicyDocument(document any, name string) error {
	if name == "" {
		name = "policy"
	}
	doc, ok := asMap(document)
	if !ok || doc == nil {
		return fmt.Errorf("The document of %s must be an object", name)
	}
	if doc["Version"] != "2012-10-17" {
		return fmt.Errorf(`The document of %s needs Version "2012-10-17"`, name)
	}
	var statements []any
	if list, ok := asList(doc["Statement"]); ok {
		statements = list
	} else if truthy(doc["Statement"]) {
		statements = []any{doc["Statement"]}
	}
	if len(statements) == 0 {
		return fmt.Errorf("The document of %s needs at least one Statement", name)
	}
	sids := map[string]bool{}
	for index, statement := range statements {
		s, ok := asMap(statement)
		if !ok || s == nil {
			return fmt.Errorf("Statement %d of %s must be an object", index, name)
		}
		if s["Effect"] != "Allow" && s["Effect"] != "Deny" {
			return fmt.Errorf(`Statement %d of %s needs Effect "Allow" or "Deny"`, index, name)
		}
		if !filled(s["Action"]) && !filled(s["NotAction"]) {
			return fmt.Errorf("Statement %d of %s needs an Action", index, name)
		}
		if !filled(s["Resource"]) && !filled(s["NotResource"]) {
			return fmt.Errorf("Statement %d of %s needs a Resource", index, name)
		}
		_, principal := s["Principal"]
		_, notPrincipal := s["NotPrincipal"]
		if principal || notPrincipal {
			return fmt.Errorf("Statement %d of %s has a Principal, which an identity policy cannot have", index, name)
		}
		if condition, present := s["Condition"]; present {
			if m, ok := asMap(condition); !ok || m == nil {
				return fmt.Errorf("Statement %d of %s: Condition must be an object of operators", index, name)
			}
		}
		if sid, present := s["Sid"]; present {
			text, isString := sid.(string)
			if !isString || sids[text] {
				return fmt.Errorf("Statement %d of %s: Sid %s is not a string, or is used twice", index, name, compactJSON(sid))
			}
			sids[text] = true
		}
	}
	if utf16Len(compactJSON(document)) > MaxPolicyChars {
		return fmt.Errorf("The document of %s is over IAM's %d characters", name, MaxPolicyChars)
	}
	return nil
}

// Only S3 ARNs: other services use wildcards legitimately.
func hasBucketWildcard(arn string) bool {
	const prefix = "arn:aws:s3:::"
	if !strings.HasPrefix(arn, prefix) {
		return false
	}
	bucket, _, _ := strings.Cut(arn[len(prefix):], "/")
	return strings.ContainsAny(bucket, "*?")
}

func many(value any) []any {
	if list, ok := asList(value); ok {
		return list
	}
	return []any{value}
}

// BroadStatements lists what a reader of a plan should look at twice: Allow statements that name every action or every resource.
func BroadStatements(document Document) []string {
	var statements []any
	if list, ok := asList(document["Statement"]); ok {
		statements = list
	} else {
		statements = []any{document["Statement"]}
	}
	found := []string{}
	for index, statement := range statements {
		s, ok := asMap(statement)
		if !ok || s["Effect"] != "Allow" {
			continue
		}
		if slicesContains(many(s["Action"]), "*") {
			found = append(found, fmt.Sprintf(`statement %d allows every action ("Action": "*")`, index))
		}
		resources := many(s["Resource"])
		if slicesContains(resources, "*") {
			found = append(found, fmt.Sprintf(`statement %d applies to every resource ("Resource": "*")`, index))
		}
		for _, resource := range resources {
			if text, ok := resource.(string); ok && text != "*" && hasBucketWildcard(text) {
				found = append(found, fmt.Sprintf(`statement %d names a wildcard bucket in "%s"`, index, text))
			}
		}
	}
	return found
}

func slicesContains(list []any, want string) bool {
	for _, item := range list {
		if item == want {
			return true
		}
	}
	return false
}
