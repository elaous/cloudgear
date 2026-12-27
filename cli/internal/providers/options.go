// Package providers holds what cloudgear knows about each provider: option schemas and the validators the planner and
// generate share.
package providers

import (
	"fmt"
	"github.com/elaous/cloudgear/cli/internal/jsonx"
	"github.com/elaous/cloudgear/cli/internal/site"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf16"
)

// rule checks one option value: a problem text, or declined when the rule is not ported.
// ReservedEnv: names the platform keeps, per provider.
var tableAttribute = regexp.MustCompile(`^[^\s.#:\[\]]{1,255}$`)

var (
	AWSReserved = regexp.MustCompile(`^(AWS_|CLOUDGEAR_|LAMBDA_|NODE_OPTIONS$|_)`)
	GCPReserved = regexp.MustCompile(`^(CLOUDGEAR_|FUNCTION_|K_|GOOGLE_|GCP_|NODE_OPTIONS$|_)`)
)

type rule func(value string) (problem string, declined bool)

type optionSchema struct {
	keys     []string
	rules    map[string]rule
	prefixes map[string]rule
	// prefixOrder keeps the order the supported list names the prefixes in.
	prefixOrder []string
}

func units(s string) int { return len(utf16.Encode([]rune(s))) }

func oneOf(allowed ...string) rule {
	return func(value string) (string, bool) {
		for _, a := range allowed {
			if a == value {
				return "", false
			}
		}
		return "must be one of " + strings.Join(allowed, ", "), false
	}
}

var digits = regexp.MustCompile(`^[0-9]+$`)

func integerBetween(min, max int) rule {
	message := fmt.Sprintf("must be an integer from %d to %d", min, max)
	return func(value string) (string, bool) {
		if !digits.MatchString(value) {
			return message, false
		}
		trimmed := strings.TrimLeft(value, "0")
		if len(trimmed) > 7 {
			return message, false
		}
		n := 0
		for _, c := range trimmed {
			n = n*10 + int(c-'0')
		}
		if n < min || n > max {
			return message, false
		}
		return "", false
	}
}

func idList(pattern *regexp.Regexp, max int, label string) rule {
	return func(value string) (string, bool) {
		ids := strings.Split(value, ",")
		if len(ids) > max {
			return fmt.Sprintf("accepts at most %d %s ids", max, label), false
		}
		seen := map[string]bool{}
		ok := true
		for _, id := range ids {
			if !pattern.MatchString(id) {
				ok = false
			}
			seen[id] = true
		}
		if ok && len(seen) == len(ids) {
			return "", false
		}
		return fmt.Sprintf("must be a comma-separated list of distinct %s ids", label), false
	}
}

func matchesPattern(pattern *regexp.Regexp, message string) rule {
	return func(value string) (string, bool) {
		if pattern.MatchString(value) {
			return "", false
		}
		return message, false
	}
}

var (
	vpcID       = regexp.MustCompile(`^vpc-[0-9a-f]{8,17}$`)
	subnetID    = regexp.MustCompile(`^subnet-[0-9a-f]{8,17}$`)
	securityID  = regexp.MustCompile(`^sg-[0-9a-f]{8,17}$`)
	sha256Hex   = regexp.MustCompile(`^[0-9a-f]{64}$`)
	webACL      = regexp.MustCompile(`^arn:aws:wafv2:us-east-1:[0-9]{12}:global/webacl/[A-Za-z0-9_-]+/[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)
	policyID    = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)
	rootObject  = regexp.MustCompile(`^[A-Za-z0-9_./-]*$`)
	envVarName  = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_]*$`)
	gcpProject  = regexp.MustCompile(`^[a-z][a-z0-9-]{4,28}[a-z0-9]$`)
	gcsLocation = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9-]{1,30}$`)
)

func networkRules() ([]string, map[string]rule) {
	return []string{"vpc", "subnets", "security_groups"}, map[string]rule{
		"vpc": func(v string) (string, bool) {
			if v == "default" || vpcID.MatchString(v) {
				return "", false
			}
			return `must be "default" or a VPC id such as "vpc-0123456789abcdef0"`, false
		},
		"subnets":         idList(subnetID, 16, "subnet"),
		"security_groups": idList(securityID, 5, "security group"),
	}
}

var (
	amiID           = regexp.MustCompile(`^ami-[0-9a-f]{8,17}$`)
	keyName         = regexp.MustCompile(`^[\x20-\x7E]{1,255}$`)
	instanceProfile = regexp.MustCompile(`^[A-Za-z0-9_+=,.@-]{1,128}$`)
	neonRegion      = regexp.MustCompile(`^(aws|azure)-[a-z0-9]+(-[a-z0-9]+)+$`)
)

func inRange(digits string, min, max int) bool {
	n, err := strconv.Atoi(digits)
	return err == nil && n >= min && n <= max
}

// withNetwork adds the network options every network-attached resource takes.
func withNetwork(s *optionSchema) *optionSchema {
	keys, rules := networkRules()
	s.keys = append(s.keys, keys...)
	for k, r := range rules {
		s.rules[k] = r
	}
	return s
}

func Schemas() map[string]*optionSchema {
	netKeys, netRules := networkRules()
	lambda := &optionSchema{
		keys:  append([]string{"tracing", "ephemeral_storage_mb"}, netKeys...),
		rules: map[string]rule{"tracing": oneOf("Active", "PassThrough"), "ephemeral_storage_mb": integerBetween(512, 10240)},
		prefixes: map[string]rule{"env.": func(v string) (string, bool) {
			if units(v) <= 4096 {
				return "", false
			}
			return "must be at most 4096 characters", false
		}},
		prefixOrder: []string{"env."},
	}
	for k, r := range netRules {
		lambda.rules[k] = r
	}
	s3 := &optionSchema{
		keys: []string{"versioning", "object_lock", "index_document", "error_document", "cors", "site_dir", "site_include", "site_exclude", "site_cache_control", "site_prune", "site_build_command", "site_files_hash", "site_files_count"},
		rules: map[string]rule{
			"versioning":  oneOf("true", "false"),
			"object_lock": oneOf("true"),
			"index_document": func(v string) (string, bool) {
				if n := units(v); n >= 1 && n <= 255 && !strings.Contains(v, "/") {
					return "", false
				}
				return `must be a file name without "/"`, false
			},
			"error_document": func(v string) (string, bool) {
				n := units(v)
				if n >= 1 && n <= 1024 && !strings.HasPrefix(v, "/") && !strings.ContainsAny(v[len(string([]rune(v)[:1])):], "\r\n") {
					return "", false
				}
				return `must be a key that does not start with "/"`, false
			},
			"cors": corsRules,
			"site_dir": func(v string) (string, bool) {
				if n := units(v); n > 0 && n <= 4096 {
					return "", false
				}
				return "must be a directory path", false
			},
			"site_include":       jsonStrings("globs"),
			"site_exclude":       jsonStrings("globs"),
			"site_cache_control": cacheControlRules,
			"site_prune":         oneOf("true"),
			"site_build_command": func(v string) (string, bool) {
				if site.ValidBuildCommand(v) {
					return "", false
				}
				return "must be a one-line command", false
			},
			"site_files_hash":  matchesPattern(sha256Hex, "must be a SHA-256 in hex"),
			"site_files_count": integerBetween(0, 10000),
		},
	}
	gcs := &optionSchema{
		keys:  append([]string{"versioning", "project", "location", "storage_class", "public_read"}, s3.keys[2:]...),
		rules: map[string]rule{},
	}
	for k, r := range s3.rules {
		gcs.rules[k] = r
	}
	delete(gcs.rules, "object_lock")
	gcs.rules["cors"] = gcsCorsRules
	gcs.rules["project"] = matchesPattern(gcpProject, `must be a GCP project id such as "my-project-123"`)
	gcs.rules["location"] = matchesPattern(gcsLocation, `must be a bucket location such as "US" or "us-central1"`)
	gcs.rules["storage_class"] = oneOf("STANDARD", "NEARLINE", "COLDLINE", "ARCHIVE")
	gcs.rules["public_read"] = oneOf("true")
	cloudFunction := &optionSchema{
		keys: []string{"project", "max_instances"},
		rules: map[string]rule{
			"project":       matchesPattern(gcpProject, `must be a GCP project id such as "my-project-123"`),
			"max_instances": integerBetween(1, 1000),
		},
		prefixes:    lambda.prefixes,
		prefixOrder: []string{"env."},
	}
	return map[string]*optionSchema{
		"@aws.S3":            s3,
		"@gcp.GCS":           gcs,
		"@gcp.CloudFunction": cloudFunction,
		"@gcp.CloudCdn":      {},
		"@gcp.ApiGateway": {
			keys: []string{"project", "region"},
			rules: map[string]rule{
				"project": matchesPattern(gcpProject, `must be a GCP project id such as "my-project-123"`),
				"region":  oneOf(APIGatewayRegions...),
			},
		},
		"@gcp.Certificate": {},
		"@aws.Lambda":      lambda,
		"@aws.CloudFront": {
			keys: []string{"price_class", "web_acl", "default_root_object", "response_headers_policy"},
			rules: map[string]rule{
				"price_class": oneOf("PriceClass_100", "PriceClass_200", "PriceClass_All"),
				"web_acl": func(v string) (string, bool) {
					if v == "true" || webACL.MatchString(v) {
						return "", false
					}
					return "must be true (keep the web ACL the distribution has) or a WAFv2 web ACL ARN in us-east-1 (arn:aws:wafv2:us-east-1:<account>:global/webacl/<name>/<id>); only the aws partition is supported", false
				},
				"default_root_object": func(v string) (string, bool) {
					if !strings.HasPrefix(v, "/") && !strings.Contains(v, "..") && rootObject.MatchString(v) {
						return "", false
					}
					return "must be a relative object key", false
				},
				"response_headers_policy": func(v string) (string, bool) {
					if policyID.MatchString(v) {
						return "", false
					}
					return "must be the id of a CloudFront response headers policy", false
				},
			},
		},
		"@aws.ECR": {
			keys: []string{"scan_on_push", "immutable_tags", "keep_untagged_days", "allow_destroy"},
			rules: map[string]rule{
				"scan_on_push":   oneOf("true", "false"),
				"immutable_tags": oneOf("true", "false"),
				"keep_untagged_days": func(v string) (string, bool) {
					if v == "off" || (digits.MatchString(v) && inRange(v, 1, 365)) {
						return "", false
					}
					return `must be an integer from 1 to 365, or "off"`, false
				},
				"allow_destroy": oneOf("true"),
			},
		},
		"@aws.ElastiCache": withNetwork(&optionSchema{
			keys:  []string{"engine", "size", "allow_destroy"},
			rules: map[string]rule{"engine": oneOf("valkey", "redis", "memcached"), "size": oneOf("micro", "small", "medium"), "allow_destroy": oneOf("true")},
		}),
		"@aws.EC2": withNetwork(&optionSchema{
			keys: []string{"size", "image", "disk_gb", "key_name", "profile", "user_data", "allow_destroy"},
			rules: map[string]rule{
				"size":     oneOf("micro", "small", "medium"),
				"image":    matchesPattern(amiID, `must be an AMI id such as "ami-0123456789abcdef0"`),
				"disk_gb":  integerBetween(1, 16384),
				"key_name": matchesPattern(keyName, "must be a key pair name"),
				"profile":  matchesPattern(instanceProfile, "must be an instance profile name"),
				"user_data": func(v string) (string, bool) {
					if len(v) <= 16384 {
						return "", false
					}
					return "must be at most 16384 bytes", false
				},
				"allow_destroy": oneOf("true"),
			},
		}),
		"@aws.Kinesis": {
			keys: []string{"mode", "shards", "retention_hours", "allow_destroy"},
			rules: map[string]rule{
				"mode":            oneOf("provisioned", "on-demand"),
				"shards":          integerBetween(1, 10000),
				"retention_hours": integerBetween(24, 8760),
				"allow_destroy":   oneOf("true"),
			},
		},
		"@neon.Database": {
			keys: []string{"region", "pg_version", "allow_destroy"},
			rules: map[string]rule{
				"region":        matchesPattern(neonRegion, `must be a Neon region id such as "aws-us-east-1"`),
				"pg_version":    oneOf("14", "15", "16", "17"),
				"allow_destroy": oneOf("true"),
			},
		},
		"@aws.RDS": withNetwork(&optionSchema{
			keys:  []string{"pg_version", "size", "allow_destroy"},
			rules: map[string]rule{"pg_version": oneOf("14", "15", "16", "17"), "size": oneOf("micro", "small", "medium"), "allow_destroy": oneOf("true")},
		}),
		"@aws.DynamoDB": {
			keys: []string{"partition_key", "partition_key_type", "sort_key", "sort_key_type", "ttl_attribute", "allow_destroy"},
			rules: map[string]rule{
				"partition_key":      matchesPattern(tableAttribute, "must be 1 to 255 characters without spaces or . # : [ ]"),
				"sort_key":           matchesPattern(tableAttribute, "must be 1 to 255 characters without spaces or . # : [ ]"),
				"ttl_attribute":      matchesPattern(tableAttribute, "must be 1 to 255 characters without spaces or . # : [ ]"),
				"partition_key_type": oneOf("string", "number", "binary"),
				"sort_key_type":      oneOf("string", "number", "binary"),
				"allow_destroy":      oneOf("true"),
			},
		},
		"@aws.SES":         {},
		"@aws.Route53Zone": {},
		"@aws.Certificate": {keys: []string{"key_algorithm"}, rules: map[string]rule{"key_algorithm": oneOf("RSA_2048", "EC_prime256v1", "EC_secp384r1")}},
	}
}

// validateOne validates options for the aws types the Go analyzer can produce.
// KV is one option.
type KV struct{ Key, Value string }

// Declined says an option rule cannot reproduce the TypeScript exactly for this value.
type Declined struct{ What string }

func (d *Declined) Error() string { return "not supported yet: " + d.What }

// ValidateOne validates the options of one resource of the given type.
func ValidateOne(typ string, options []KV, label string) error {
	schema := Schemas()[typ]
	// The TypeScript walks an object's entries: integer-like keys first.
	ordered := jsonx.Object{}
	for _, o := range options {
		ordered = append(ordered, jsonx.Member{Key: o.Key, Value: jsonx.String(o.Value)})
	}
	ordered = jsonx.JSOrder(ordered)
	options = make([]KV, len(ordered))
	for i, mem := range ordered {
		options[i] = KV{mem.Key, string(mem.Value.(jsonx.String))}
	}
	for _, o := range options {
		var r rule
		prefix := ""
		if schema != nil {
			for _, p := range schema.prefixOrder {
				if strings.HasPrefix(o.Key, p) {
					prefix = p
					break
				}
			}
			r = schema.rules[o.Key]
			if r == nil && prefix != "" {
				r = schema.prefixes[prefix]
			}
		}
		if r == nil {
			var supported []string
			if schema != nil {
				supported = append(supported, schema.keys...)
				for _, p := range schema.prefixOrder {
					supported = append(supported, p+"<NAME>")
				}
			}
			list := "none"
			if len(supported) > 0 {
				list = strings.Join(supported, ", ")
			}
			return fmt.Errorf(`%s: unknown option "%s" for %s (supported: %s)`, label, o.Key, typ, list)
		}
		problem, declined := r(o.Value)
		if declined {
			return &Declined{What: fmt.Sprintf("the %q option rule (JSON values are not checked yet)", o.Key)}
		}
		if problem != "" {
			return fmt.Errorf(`%s: option "%s" %s`, label, o.Key, problem)
		}
		if prefix == "env." {
			name := o.Key[len(prefix):]
			reserved := AWSReserved
			if strings.HasPrefix(typ, "@gcp.") {
				reserved = GCPReserved
			}
			if !envVarName.MatchString(name) || reserved.MatchString(name) {
				return fmt.Errorf(`%s: option "%s" is not a usable environment variable name`, label, o.Key)
			}
		}
	}
	return nil
}

// parsedJSON reads a JSON option value; text the port cannot read exactly like JavaScript is declined.
func parsedJSON(value string) (jsonx.Value, string, bool) {
	if surrogateEscape.MatchString(value) {
		return nil, "", true
	}
	v, err := jsonx.Parse(value)
	if err != nil {
		return nil, "must be JSON", false
	}
	return v, "", false
}

var surrogateEscape = regexp.MustCompile(`(?i)\\u[dD][89a-fA-F]`)

func jsonStrings(what string) rule {
	return func(value string) (string, bool) {
		v, problem, declined := parsedJSON(value)
		if declined || problem != "" {
			return problem, declined
		}
		if _, ok := stringList(v); ok {
			return "", false
		}
		return "must be a JSON list of non-empty " + what, false
	}
}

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

var corsRuleKeys = []string{"origins", "methods", "headers", "expose_headers", "max_age_seconds"}

func corsRules(value string) (string, bool) {
	v, problem, declined := parsedJSON(value)
	if declined || problem != "" {
		return problem, declined
	}
	arr, ok := v.(jsonx.Array)
	if !ok {
		return "must be a JSON list of CORS rules", false
	}
	var rules []site.CorsRule
	for _, element := range arr {
		switch x := element.(type) {
		case jsonx.Object:
			for _, m := range x {
				known := false
				for _, k := range corsRuleKeys {
					known = known || k == m.Key
				}
				if !known {
					return fmt.Sprintf(`has a rule with the unknown key "%s"`, m.Key), false
				}
			}
			get := func(key string) jsonx.Value { v, _ := x.Get(key); return v }
			rules = append(rules, site.CorsRule{Origins: get("origins"), Methods: get("methods"), Headers: get("headers"), ExposeHeaders: get("expose_headers"), MaxAgeSeconds: get("max_age_seconds")})
		case jsonx.String:
			if x != "" {
				return `has a rule with the unknown key "0"`, false
			}
			rules = append(rules, site.CorsRule{})
		case jsonx.Null:
			return "", true
		case jsonx.Array:
			if len(x) > 0 {
				return "", true
			}
			rules = append(rules, site.CorsRule{})
		default:
			rules = append(rules, site.CorsRule{})
		}
	}
	if err := site.AssertCorsRules(rules, "cors"); err != nil {
		return strings.TrimPrefix(err.Error(), "cors: "), false
	}
	return "", false
}

// gcsCorsRules: GCS allows a literal origin or "*" alone.
func gcsCorsRules(value string) (string, bool) {
	if problem, declined := corsRules(value); problem != "" || declined {
		return problem, declined
	}
	v, _, _ := parsedJSON(value)
	arr, _ := v.(jsonx.Array)
	for _, element := range arr {
		rule, ok := element.(jsonx.Object)
		if !ok {
			continue
		}
		origins, _ := rule.Get("origins")
		list, _ := origins.(jsonx.Array)
		for _, o := range list {
			if str, ok := o.(jsonx.String); ok && strings.Contains(string(str), "*") && string(str) != "*" {
				return fmt.Sprintf(`has the origin "%s"; GCS accepts a full origin or "*" alone`, string(str)), false
			}
		}
	}
	return "", false
}

func cacheControlRules(value string) (string, bool) {
	v, problem, declined := parsedJSON(value)
	if declined || problem != "" {
		return problem, declined
	}
	arr, ok := v.(jsonx.Array)
	if !ok {
		return "must be a JSON list of { match, value } rules", false
	}
	var rules []site.CacheRuleValue
	for _, element := range arr {
		obj, ok := element.(jsonx.Object)
		if !ok {
			return "", true
		}
		match, _ := obj.Get("match")
		val, _ := obj.Get("value")
		rules = append(rules, site.CacheRuleValue{Match: match, Value: val})
	}
	if err := site.AssertSiteFiles("site", nil, nil, nil, rules, "site_cache_control"); err != nil {
		return strings.TrimPrefix(err.Error(), "site_cache_control: files."), false
	}
	return "", false
}
