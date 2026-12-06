package aws

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"unicode/utf16"
)

var s3BucketName = regexp.MustCompile(`^[a-z0-9][a-z0-9.-]{1,61}[a-z0-9]$`)

func assertS3BucketName(name string) error {
	if !s3BucketName.MatchString(name) {
		return fmt.Errorf(`Invalid S3 bucket name "%s": use 3-63 lowercase letters, digits, dots and hyphens`, name)
	}
	return nil
}

func traced(spec functionSpec) bool { return spec.option("tracing") == "Active" }

func marshalPolicy(v any) string {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	_ = enc.Encode(v)
	return strings.TrimSuffix(buf.String(), "\n")
}

// policyDocument is the inline policy cloudgear infers from a function's permissions, tracing and secrets. The
// account and region are needed for event buses and secrets; ctx is nil when the caller has none.
func policyDocument(spec functionSpec, ctx *secretContext) (string, error) {
	statements := []statement{}
	for _, p := range spec.Permissions {
		if p.Type == "@aws.EventBus" {
			if ctx == nil {
				return "", errors.New("The account and region are needed to grant a function its event buses")
			}
			statements = append(statements, statement{Effect: "Allow", Action: p.Actions, Resource: fmt.Sprintf("arn:aws:events:%s:%s:event-bus/%s", ctx.Region, ctx.Account, p.PhysicalName)})
			continue
		}
		if p.Type == "@aws.DynamoDB" {
			if ctx == nil {
				return "", errors.New("The account and region are needed to grant a function its tables")
			}
			statements = append(statements, statement{Effect: "Allow", Action: p.Actions, Resource: fmt.Sprintf("arn:aws:dynamodb:%s:%s:table/%s", ctx.Region, ctx.Account, p.PhysicalName)})
			continue
		}
		if p.Type == "@aws.SES" {
			if ctx == nil {
				return "", errors.New("The account and region are needed to grant a function its mail identities")
			}
			region := p.Region
			if region == "" {
				region = ctx.Region
			}
			statements = append(statements, statement{Effect: "Allow", Action: p.Actions, Resource: fmt.Sprintf("arn:aws:ses:%s:%s:identity/%s", region, ctx.Account, p.PhysicalName)})
			continue
		}
		if p.Type == rdsType {
			for _, action := range p.Actions {
				if action != "secretsmanager:GetSecretValue" {
					return "", fmt.Errorf("No IAM mapping for action %s on %s; only secretsmanager:GetSecretValue is granted", action, p.Type)
				}
			}
			if p.SecretARN == "" {
				return "", fmt.Errorf("Database %s has no master secret to grant", p.PhysicalName)
			}
			statements = append(statements, statement{Effect: "Allow", Action: []string{"secretsmanager:GetSecretValue"}, Resource: p.SecretARN})
			continue
		}
		if p.Type != "@aws.S3" {
			return "", fmt.Errorf("No IAM mapping for permissions on %s", p.Type)
		}
		if err := assertS3BucketName(p.PhysicalName); err != nil {
			return "", err
		}
		bucketArn := "arn:aws:s3:::" + p.PhysicalName
		var bucketActions, objectActions []string
		for _, a := range p.Actions {
			if a == "s3:ListBucket" {
				bucketActions = append(bucketActions, a)
			} else {
				objectActions = append(objectActions, a)
			}
		}
		if len(objectActions) > 0 {
			statements = append(statements, statement{Effect: "Allow", Action: objectActions, Resource: bucketArn + "/" + p.Path + "*"})
		}
		if len(bucketActions) > 0 {
			s := statement{Effect: "Allow", Action: bucketActions, Resource: bucketArn}
			if p.Path != "" {
				s.Condition = map[string]map[string][]string{"StringLike": {"s3:prefix": {p.Path + "*"}}}
			}
			statements = append(statements, s)
		}
	}
	if traced(spec) {
		statements = append(statements, statement{Effect: "Allow", Action: []string{"xray:PutTraceSegments", "xray:PutTelemetryRecords"}, Resource: "*"})
	}
	if len(spec.Secrets) > 0 {
		if ctx == nil {
			return "", errors.New("The account and region are needed to grant a function its secrets")
		}
		more, err := secretStatements(spec.Secrets, *ctx)
		if err != nil {
			return "", err
		}
		statements = append(statements, more...)
	}
	return marshalPolicy(struct {
		Version   string      `json:"Version"`
		Statement []statement `json:"Statement"`
	}{"2012-10-17", statements}), nil
}

func utf16Len(s string) int { return len(utf16.Encode([]rune(s))) }

// fitName truncates a long name and appends a hash of the whole name.
func fitName(name string, max int) string {
	if utf16Len(name) <= max {
		return name
	}
	sum := sha256.Sum256([]byte(name))
	hash := hex.EncodeToString(sum[:])[:8]
	units := utf16.Encode([]rune(name))[:max-len(hash)-1]
	return string(utf16.Decode(units)) + "-" + hash
}
