package providers

import (
	"fmt"
	"regexp"
	"strings"

	"github.com/elaous/cloudgear/cli/internal/config"
)

// Cap is what a provider offers for a capability: the resource type, and for a CDN the certificate type, for events the
// rule type.
type Cap struct{ Type, Certificate, Rule string }

var capabilities = map[string]map[string]Cap{
	"aws": {
		"cdn":      {Type: "@aws.CloudFront", Certificate: "@aws.Certificate"},
		"api":      {Type: "@aws.ApiGateway"},
		"schedule": {Type: "@aws.Schedule"},
		"events":   {Type: "@aws.EventBus", Rule: "@aws.EventRule"},
		"registry": {Type: "@aws.ECR"},
		"stream":   {Type: "@aws.Kinesis"},
		"cache":    {Type: "@aws.ElastiCache"},
		"instance": {Type: "@aws.EC2"},
	},
	"gcp": {
		"cdn": {Type: "@gcp.CloudCdn", Certificate: "@gcp.Certificate"},
	},
}

var providerNames = []string{"aws", "gcp"}

// CheckProvider is providerProfile in src/providers.ts: it fails for a provider cloudgear does not know.
func CheckProvider(provider string) error {
	if _, ok := capabilities[provider]; !ok {
		return fmt.Errorf(`Provider "%s" is not supported yet (supported: %s)`, provider, strings.Join(providerNames, ", "))
	}
	return nil
}

var capabilityWords = map[string]string{"cdn": "a CDN", "api": "an API domain", "events": "an event bus", "registry": "an image registry", "stream": "a stream", "cache": "a cache", "instance": "an instance", "schedule": "schedules"}

// Capability is capability in src/providers.ts.
func Capability(provider, name string) (Cap, error) {
	if err := CheckProvider(provider); err != nil {
		return Cap{}, err
	}
	found, ok := capabilities[provider][name]
	if !ok {
		return Cap{}, fmt.Errorf(`Provider "%s" does not support %s yet`, provider, capabilityWords[name])
	}
	return found, nil
}

var typeProvider = regexp.MustCompile(`^@([a-z0-9]+)\.`)

// ProviderOfType is providerOfType in src/providers.ts.
func ProviderOfType(typ string) (string, error) {
	m := typeProvider.FindStringSubmatch(typ)
	if m == nil {
		return "", fmt.Errorf(`Resource type "%s" does not name a provider (expected "@<provider>.<Service>")`, typ)
	}
	return m[1], nil
}

func toKV(options []config.KV) []KV {
	out := make([]KV, len(options))
	for i, o := range options {
		out[i] = KV{o.Key, o.Value}
	}
	return out
}

// validate is validateOptions in src/providers.ts for a type with its provider: nothing is looked up for no options.
func validate(typ, name string, options []config.KV) error {
	provider, err := ProviderOfType(typ)
	if err != nil {
		return err
	}
	if len(options) > 0 && provider != "neon" {
		if err := CheckProvider(provider); err != nil {
			return err
		}
	}
	return ValidateOne(typ, toKV(options), fmt.Sprintf(`%s "%s"`, typ, name))
}

// ValidateConfig is validateConfigOptions in src/providers.ts.
func ValidateConfig(cfg *config.Config) error {
	for _, r := range cfg.Resource {
		if err := validate(r.Type, r.Name, r.Options); err != nil {
			return err
		}
		if r.Type == "@aws.Kinesis" {
			mode, hasMode := lookupOption(r.Options, "mode")
			if _, hasShards := lookupOption(r.Options, "shards"); hasMode && mode == "on-demand" && hasShards {
				return fmt.Errorf(`%s "%s": shards only applies to provisioned mode`, r.Type, r.Name)
			}
		}
	}
	for _, fn := range cfg.Function {
		if err := validate(fn.Type, fn.Name, fn.Options); err != nil {
			return err
		}
		vpc, _ := lookupOption(fn.Options, "vpc")
		subnets, _ := lookupOption(fn.Options, "subnets")
		groups, _ := lookupOption(fn.Options, "security_groups")
		if vpc == "" && (subnets != "" || groups != "") {
			return fmt.Errorf(`%s "%s": subnets and security_groups need a vpc`, fn.Type, fn.Name)
		}
	}
	for _, c := range cfg.Certificate {
		cap, err := Capability(c.Provider, "cdn")
		if err != nil {
			return err
		}
		if err := validate(cap.Certificate, c.Domain, c.Options); err != nil {
			return err
		}
	}
	for _, c := range cfg.CDN {
		cap, err := Capability(c.Provider, "cdn")
		if err != nil {
			return err
		}
		if err := validate(cap.Type, c.Domain, c.Options); err != nil {
			return err
		}
	}
	if api := cfg.API; api != nil && api.Via == "cloudfront" {
		cap, err := Capability(api.Provider, "cdn")
		if err != nil {
			return err
		}
		return validate(cap.Type, api.Domain, api.Options)
	}
	return nil
}

func lookupOption(options []config.KV, key string) (string, bool) {
	for _, o := range options {
		if o.Key == key {
			return o.Value, true
		}
	}
	return "", false
}
