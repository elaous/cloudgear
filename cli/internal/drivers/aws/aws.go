// Package aws holds the deploy drivers of the aws provider: one driver per resource type, registered with the apply
// loop. Each file mirrors a file of src/deploy/aws.
package aws

import (
	"context"
	"errors"
	"os"

	awssdk "github.com/aws/aws-sdk-go-v2/aws"
	awsconfig "github.com/aws/aws-sdk-go-v2/config"
	"github.com/elaous/cloudgear/cli/internal/apply"
)

func init() {
	apply.Register("aws", func(ctx context.Context, env apply.Env) (apply.Drivers, error) {
		return build(ctx, env, os.Getenv, func(ctx context.Context) (awssdk.Config, error) { return awsconfig.LoadDefaultConfig(ctx) }, nil)
	})
}

// resolveRegion is the router's region option, then --region, then AWS_REGION, then AWS_DEFAULT_REGION.
func resolveRegion(fromConfig, flag string, getenv func(string) string) (string, error) {
	for _, region := range []string{fromConfig, flag, getenv("AWS_REGION"), getenv("AWS_DEFAULT_REGION")} {
		if region != "" {
			return region, nil
		}
	}
	return "", errors.New("Set the router's region option, --region or AWS_REGION to deploy")
}

// build makes the shared clients and every driver. fakes replace SDK clients by service name in tests.
func build(ctx context.Context, env apply.Env, getenv func(string) string, load func(context.Context) (awssdk.Config, error), fakes map[string]any) (apply.Drivers, error) {
	base, err := baseTags(TagInput{Project: projectOf(env), Version: Version, Env: env.Environment, Author: env.Author, Extra: env.ExtraTags})
	if err != nil {
		return nil, err
	}
	region, err := resolveRegion(configRegion(env), env.Region, getenv)
	if err != nil {
		return nil, err
	}
	sdk, err := load(ctx)
	if err != nil {
		return nil, err
	}
	c := &clients{
		region: region, tagger: taggerFor(base), log: env.Log, dnsFactory: dnsFactory,
		bundles: fileBundles{env.ConfigDir}, siteRoot: env.ConfigDir, sdk: sdk, fakes: fakes,
	}
	return driversOf(c), nil
}

func configRegion(env apply.Env) string {
	if env.Config == nil {
		return ""
	}
	return env.Config.Region
}

func projectOf(env apply.Env) string {
	if env.Config == nil {
		return ""
	}
	return env.Config.Project
}

func driversOf(c *clients) apply.Drivers {
	drivers := apply.Drivers{
		"@aws.Schedule":   scheduleDriver{c},
		"@aws.EventBus":   eventBusDriver{c},
		"@aws.EventRule":  eventRuleDriver{c},
		"@aws.ApiGateway": apiGatewayDriver{c},
		"@aws.S3":         s3Driver{c},
		"@aws.Lambda":     lambdaDriver{c},
	}
	for _, more := range extra {
		for typ, driver := range more(c) {
			drivers[typ] = driver
		}
	}
	return drivers
}
