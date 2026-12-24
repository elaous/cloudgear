// Package gcp deploys cloudgear resources to Google Cloud through its REST APIs.
package gcp

import (
	"context"
	"fmt"
	"os"
	"sort"
	"strings"
	"unicode"
	"unicode/utf16"

	"github.com/elaous/cloudgear/cli/internal/apply"
)

type Tag struct{ Key, Value string }

type Deps struct {
	Storage        func(project string) Storage
	DefaultProject func(ctx context.Context) (string, error)
	Labels         []Tag
	Log            func(string)
	Getenv         func(string) string
	SiteRoot       string
	Functions      *FunctionDeps
	Edge           *EdgeDeps
	Gateway        *GatewayDeps
}

func (d Deps) getenv(key string) string {
	if d.Getenv != nil {
		return d.Getenv(key)
	}
	return os.Getenv(key)
}

func (d Deps) log(message string) {
	if d.Log != nil {
		d.Log(message)
	}
}

func resolveProject(ctx context.Context, deps Deps, option, what string) (string, error) {
	if option != "" {
		return option, nil
	}
	if given := deps.getenv("GOOGLE_CLOUD_PROJECT"); given != "" {
		return given, nil
	}
	var failure string
	var found string
	if deps.DefaultProject != nil {
		project, err := deps.DefaultProject(ctx)
		if err != nil {
			failure = err.Error()
		}
		found = project
	}
	if found == "" {
		suffix := ""
		if failure != "" {
			suffix = fmt.Sprintf(" (looking it up failed: %s)", failure)
		}
		return "", fmt.Errorf("%s has no GCP project; set its project option, GOOGLE_CLOUD_PROJECT, or the project of your Application Default Credentials (gcloud config set project <id>)%s", what, suffix)
	}
	return found, nil
}

func getenv(key string) string { return os.Getenv(key) }

func jsLower(text string) string {
	return strings.ToLower(strings.ReplaceAll(text, "İ", "i̇"))
}

func cleanLabel(text string) string {
	var units []rune
	for _, r := range jsLower(text) {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '_' || r == '-' {
			units = append(units, r)
			continue
		}
		for range utf16.RuneLen(r) {
			units = append(units, '_')
		}
	}
	if len(units) > 63 {
		units = units[:63]
	}
	return string(units)
}

func labelsFrom(tags []Tag, resource string) (map[string]string, error) {
	all := append([]Tag{}, tags...)
	replaced := false
	for i := range all {
		if all[i].Key == "cloudgear:resource" {
			all[i].Value = resource
			replaced = true
		}
	}
	if !replaced {
		all = append(all, Tag{"cloudgear:resource", resource})
	}
	labels := map[string]string{}
	source := map[string]string{}
	for _, tag := range all {
		name := strings.TrimLeftFunc(cleanLabel(tag.Key), func(r rune) bool { return r < 'a' || r > 'z' })
		if name == "" {
			return nil, fmt.Errorf(`Tag "%s" cannot become a GCP label; give it a key that contains a letter`, tag.Key)
		}
		if strings.HasPrefix(name, "goog") {
			return nil, fmt.Errorf(`Tag "%s" would become the label "%s"; GCP reserves the "goog" prefix`, tag.Key, name)
		}
		if previous, ok := source[name]; ok && previous != tag.Key {
			return nil, fmt.Errorf(`Tags "%s" and "%s" both become the GCP label "%s"; rename one`, previous, tag.Key, name)
		}
		source[name] = tag.Key
		labels[name] = cleanLabel(tag.Value)
	}
	return labels, nil
}

const tagPrefix = "cloudgear:"

func allowedTagRune(r rune) bool {
	return unicode.IsLetter(r) || unicode.IsNumber(r) || strings.ContainsRune(" +-=._:/@", r)
}

func tagValue(value string) string {
	var out []rune
	for _, r := range value {
		if !allowedTagRune(r) {
			r = '_'
		}
		out = append(out, r)
	}
	if len(out) > 256 {
		out = out[:256]
	}
	return string(out)
}

var ToolVersion = "0.2.1"

func baseTags(project, version, env, author string, extra map[string]string) ([]Tag, error) {
	keys := make([]string, 0, len(extra))
	for key := range extra {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	var tags []Tag
	for _, key := range keys {
		lower := strings.ToLower(key)
		if strings.HasPrefix(lower, tagPrefix) || strings.HasPrefix(lower, "aws:") {
			return nil, fmt.Errorf(`Tag "%s" is reserved; "%s" and "aws:" tags are set by cloudgear and AWS`, key, tagPrefix)
		}
		count := 0
		valid := key != ""
		for _, r := range key {
			count++
			valid = valid && allowedTagRune(r)
		}
		if !valid || count > 128 {
			return nil, fmt.Errorf(`Tag key "%s" is invalid: use up to 128 letters, digits, spaces and + - = . _ : / @`, key)
		}
		tags = append(tags, Tag{key, tagValue(extra[key])})
	}
	tags = append(tags, Tag{tagPrefix + "managed-by", "cloudgear"}, Tag{tagPrefix + "version", tagValue(version)}, Tag{tagPrefix + "project", tagValue(project)})
	if env != "" {
		tags = append(tags, Tag{tagPrefix + "env", tagValue(env)})
	}
	if author != "" {
		tags = append(tags, Tag{tagPrefix + "author", tagValue(author)})
	}
	if len(tags)+1 > 50 {
		return nil, fmt.Errorf("Too many tags: AWS allows 50 per resource, cloudgear adds 6")
	}
	return tags, nil
}

func Drivers(deps Deps) apply.Drivers {
	drivers := apply.Drivers{"@gcp.GCS": &gcsDriver{deps: deps}}
	if deps.Functions != nil {
		drivers["@gcp.CloudFunction"] = newFunctionDriver(deps, *deps.Functions)
	}
	if deps.Edge != nil {
		drivers["@gcp.Certificate"] = &certificateDriver{deps: deps, edge: *deps.Edge}
		drivers["@gcp.CloudCdn"] = &cdnDriver{deps: deps, edge: *deps.Edge}
	}
	if deps.Gateway != nil {
		drivers["@gcp.ApiGateway"] = &gatewayDriver{deps: deps, gw: *deps.Gateway}
	}
	return drivers
}
