package appmap

import (
	"encoding/json"
	"fmt"
	"regexp"
	"strings"

	"github.com/elaous/cloudgear/cli/internal/config"
)

var (
	envRef   = regexp.MustCompile(`\$\{[A-Za-z_][A-Za-z0-9_]*\}`)
	hostName = regexp.MustCompile(`(?i)^(?:[a-z0-9](?:[a-z0-9-]*[a-z0-9])?\.)+[a-z][a-z0-9-]*[a-z0-9]$`)
)

// targets returns the words of a setting's value that may name a resource.
func targets(value string) []string {
	var out []string
	for _, token := range strings.FieldsFunc(value, func(r rune) bool { return strings.ContainsRune(" \t,;\"'()[]<>=|", r) }) {
		// A reference is read once the join has its value.
		if strings.HasPrefix(token, "arn:") || strings.HasPrefix(token, "s3://") || strings.HasPrefix(token, "gs://") || strings.Contains(token, "${") || hostOf(token) != "" {
			out = append(out, token)
		}
	}
	return out
}

func hostOf(token string) string {
	_, rest, isURL := strings.Cut(token, "://")
	if !isURL {
		rest = token
	}
	if i := strings.IndexAny(rest, "/?#"); i >= 0 {
		rest = rest[:i]
	}
	if at := strings.LastIndexByte(rest, '@'); at >= 0 {
		// Without a scheme this is a mail address.
		if !isURL {
			return ""
		}
		rest = rest[at+1:]
	}
	if host, port, ok := strings.Cut(rest, ":"); ok && strings.Trim(port, "0123456789") == "" {
		rest = host
	}
	rest = strings.TrimSuffix(rest, ".")
	if !hostName.MatchString(envRef.ReplaceAllString(rest, "ref")) {
		return ""
	}
	return rest
}

func (b *appBuilder) settings(id, name, value string) {
	for _, t := range targets(value) {
		b.m.Refs = append(b.m.Refs, Ref{From: id, Via: Setting, Target: t, Line: "env " + name})
	}
}

func (b *appBuilder) origins(id string, attached []config.AttachedOrigin) {
	for _, a := range attached {
		var origin struct{ DomainName string }
		if json.Unmarshal([]byte(a.Origin), &origin) != nil {
			continue
		}
		for _, t := range targets(origin.DomainName) {
			b.m.Refs = append(b.m.Refs, Ref{From: id, Via: Setting, Target: t, Line: "origin " + a.ID})
		}
	}
}

// oneOrMany is a policy field that is a value or a list of them.
type oneOrMany []string

func (o *oneOrMany) UnmarshalJSON(data []byte) error {
	var one string
	if json.Unmarshal(data, &one) == nil {
		*o = oneOrMany{one}
		return nil
	}
	return json.Unmarshal(data, (*[]string)(o))
}

type statement struct {
	Effect   string
	Action   oneOrMany
	Resource oneOrMany
}

func statements(document string) ([]statement, error) {
	var doc struct{ Statement json.RawMessage }
	if err := json.Unmarshal([]byte(document), &doc); err != nil {
		return nil, err
	}
	var list []statement
	if json.Unmarshal(doc.Statement, &list) == nil {
		return list, nil
	}
	var one statement
	if err := json.Unmarshal(doc.Statement, &one); err != nil {
		return nil, err
	}
	return []statement{one}, nil
}

func (b *appBuilder) policies(id string, f config.Function) {
	for _, p := range f.Policy {
		list, err := statements(p.Document)
		if err != nil {
			b.m.Notes = append(b.m.Notes, fmt.Sprintf("%s/%s: policy %q could not be read for links", b.cfg.Project, f.Name, p.Name))
			continue
		}
		for _, s := range list {
			if s.Effect != "Allow" {
				continue
			}
			for _, resource := range s.Resource {
				if resource == "*" || strings.HasPrefix(resource, "arn:") {
					b.m.Refs = append(b.m.Refs, Ref{From: id, Via: Permission, Target: resource, Line: actions(s.Action)})
				}
			}
		}
	}
}
