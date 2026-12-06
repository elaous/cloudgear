package aws

import (
	"fmt"
	"regexp"
	"sort"
	"strings"
	"unicode/utf8"
)

// Version is the cloudgear version recorded in the cloudgear:version tag.
const Version = "0.1.0"

// TagPrefix starts every tag cloudgear sets.
const TagPrefix = "cloudgear:"

const maxTags = 50

var (
	valueChars = regexp.MustCompile(`[^\p{L}\p{N} +\-=._:/@]`)
	keyPattern = regexp.MustCompile(`^[\p{L}\p{N} +\-=._:/@]{1,128}$`)
)

type Tag struct{ Key, Value string }

// Tags keep the order they were built in.
type Tags []Tag

// Map is the tags as the map some SDK calls take.
func (t Tags) Map() map[string]string {
	out := make(map[string]string, len(t))
	for _, tag := range t {
		out[tag.Key] = tag.Value
	}
	return out
}

func (t Tags) set(key, value string) Tags {
	out := append(Tags{}, t...)
	for i := range out {
		if out[i].Key == key {
			out[i].Value = value
			return out
		}
	}
	return append(out, Tag{key, value})
}

func tagValue(value string) string {
	replaced := valueChars.ReplaceAllString(value, "_")
	if utf8.RuneCountInString(replaced) <= 256 {
		return replaced
	}
	return string([]rune(replaced)[:256])
}

// TagInput is what baseTags needs; Extra never overrides the cloudgear: tags.
type TagInput struct {
	Project, Version, Env, Author string
	Extra                         map[string]string
}

func baseTags(input TagInput) (Tags, error) {
	var tags Tags
	keys := make([]string, 0, len(input.Extra))
	for key := range input.Extra {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	for _, key := range keys {
		lower := strings.ToLower(key)
		if strings.HasPrefix(lower, TagPrefix) || strings.HasPrefix(lower, "aws:") {
			return nil, fmt.Errorf(`Tag "%s" is reserved; "%s" and "aws:" tags are set by cloudgear and AWS`, key, TagPrefix)
		}
		if !keyPattern.MatchString(key) {
			return nil, fmt.Errorf(`Tag key "%s" is invalid: use up to 128 letters, digits, spaces and + - = . _ : / @`, key)
		}
		tags = tags.set(key, tagValue(input.Extra[key]))
	}
	tags = tags.set(TagPrefix+"managed-by", "cloudgear")
	tags = tags.set(TagPrefix+"version", tagValue(input.Version))
	tags = tags.set(TagPrefix+"project", tagValue(input.Project))
	if input.Env != "" {
		tags = tags.set(TagPrefix+"env", tagValue(input.Env))
	}
	if input.Author != "" {
		tags = tags.set(TagPrefix+"author", tagValue(input.Author))
	}
	if len(tags)+1 > maxTags {
		return nil, fmt.Errorf("Too many tags: AWS allows %d per resource, cloudgear adds 6", maxTags)
	}
	return tags, nil
}

// Tagger gives the tags of one resource, by its logical name. A nil Tagger means no tagging.
type Tagger func(resource string) Tags

func taggerFor(base Tags) Tagger {
	if base == nil {
		return nil
	}
	return func(resource string) Tags { return base.set(TagPrefix+"resource", tagValue(resource)) }
}
