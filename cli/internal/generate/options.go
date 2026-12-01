package generate

import (
	"errors"
	"fmt"
	"sort"

	"github.com/elaous/cloudgear/cli/internal/analyze"
	"github.com/elaous/cloudgear/cli/internal/prototxt"
	"github.com/elaous/cloudgear/cli/internal/providers"
)

func validateOne(typ string, options []analyze.Option, label string) error {
	kv := make([]providers.KV, len(options))
	for i, o := range options {
		kv[i] = providers.KV{Key: o.Key, Value: o.Value}
	}
	err := providers.ValidateOne(typ, kv, label)
	var declined *providers.Declined
	if errors.As(err, &declined) {
		return &analyze.Unsupported{What: declined.What}
	}
	return err
}

// validateOptions is validateConfigOptions: resources, functions, certificates, CDNs, then the API's CloudFront.
func validateOptions(model *analyze.Model) error {
	for _, r := range model.Resources {
		typ := profiles[r.Provider].blobType
		if err := validateOne(typ, r.Options, fmt.Sprintf(`%s "%s"`, typ, r.Name)); err != nil {
			return err
		}
	}
	for _, fn := range model.Functions {
		fnType := profiles[model.Provider].functionType
		if err := validateOne(fnType, fn.Options, fmt.Sprintf(`%s "%s"`, fnType, fn.Name)); err != nil {
			return err
		}
		hasVPC, hasMore := false, false
		for _, o := range fn.Options {
			switch o.Key {
			case "vpc":
				hasVPC = o.Value != ""
			case "subnets", "security_groups":
				hasMore = hasMore || o.Value != ""
			}
		}
		if !hasVPC && hasMore {
			return fmt.Errorf(`@aws.Lambda "%s": subnets and security_groups need a vpc`, fn.Name)
		}
	}
	for _, c := range model.Certificates {
		typ := profiles[c.Provider].certType
		if err := validateOne(typ, c.Options, fmt.Sprintf(`%s "%s"`, typ, c.Domain)); err != nil {
			return err
		}
	}
	for _, c := range model.CDNs {
		typ := profiles[c.Provider].cdnType
		if err := validateOne(typ, c.Options, fmt.Sprintf(`%s "%s"`, typ, c.Domain)); err != nil {
			return err
		}
	}
	if api := model.API; api != nil && api.Via == "cloudfront" {
		return validateOne("@aws.CloudFront", api.Options, fmt.Sprintf(`@aws.CloudFront "%s"`, api.Domain))
	}
	return nil
}

// optionFields writes a map the way the config encoder does: entries sorted by key as localeCompare orders them.
func optionFields(options []analyze.Option) []prototxt.Field {
	sorted := append([]analyze.Option{}, options...)
	sort.SliceStable(sorted, func(i, j int) bool { return analyze.LocaleCompare(sorted[i].Key, sorted[j].Key) < 0 })
	var fields []prototxt.Field
	for _, o := range sorted {
		fields = append(fields, msg("options", str("key", o.Key), str("value", o.Value)))
	}
	return fields
}
