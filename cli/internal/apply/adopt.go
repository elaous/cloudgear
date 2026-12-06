package apply

import (
	"context"
	"fmt"
	"regexp"
	"strings"

	"github.com/elaous/cloudgear/cli/internal/jsonx"
	"github.com/elaous/cloudgear/cli/internal/plan"
	"github.com/elaous/cloudgear/cli/internal/state"
)

// AdoptHint narrows a lookup.
type AdoptHint struct {
	ARN string
	// ExportPolicies also reads the policies of an imported function's role, to be written out as files.
	ExportPolicies bool
}

// AdoptFile is a file for the user to keep, with a path relative to the directory they chose.
type AdoptFile struct{ Path, Content string }

// Adopted is what a lookup found.
type Adopted struct {
	Files   []AdoptFile
	Outputs Outputs
	// Spec is recorded in state; nil records an empty spec.
	Spec  jsonx.Object
	Notes []string
}

// Adopter is a Driver that can find an existing resource and record it. Read only: nil, nil means not found.
type Adopter interface {
	Adopt(ctx context.Context, entry plan.DesiredEntry, dc DriverContext, hint AdoptHint) (*Adopted, error)
}

// AdoptResult sorts what an import did.
type AdoptResult struct {
	Adopted, Missing, Skipped, Failed, Notes []string
	Files                                    []AdoptFile
}

// Buckets are recorded, never changed; other resources get managed.
var recordOnly = map[string]bool{"@aws.S3": true, "@gcp.GCS": true}

var arnTypes = map[string]bool{"@aws.Certificate": true, "@aws.CloudFront": true, "@aws.Lambda": true, "@aws.Schedule": true, "@aws.S3": true}

var typeOfService = map[string]string{"acm": "@aws.Certificate", "cloudfront": "@aws.CloudFront", "lambda": "@aws.Lambda", "events": "@aws.Schedule", "s3": "@aws.S3"}

// ARN is an Amazon Resource Name; the resource part may hold colons and slashes.
type ARN struct{ Partition, Service, Region, Account, Resource string }

var arnPattern = regexp.MustCompile(`^arn:(aws(?:-[a-z]+)*):([a-z0-9-]+):([a-z0-9-]*):(\d*):(.+)$`)

// ParseARN reports false when text is not an ARN.
func ParseARN(arn string) (ARN, bool) {
	m := arnPattern.FindStringSubmatch(arn)
	if m == nil {
		return ARN{}, false
	}
	return ARN{m[1], m[2], m[3], m[4], m[5]}, true
}

// TypeOfARN is the resource type an ARN names.
func TypeOfARN(arn string) (string, error) {
	parsed, ok := ParseARN(arn)
	if !ok {
		return "", fmt.Errorf(`"%s" is not an ARN`, arn)
	}
	typ, ok := typeOfService[parsed.Service]
	if !ok {
		return "", fmt.Errorf("Importing a %s ARN is not supported (certificates, distributions, functions, schedule rules and buckets are)", parsed.Service)
	}
	return typ, nil
}

func label(a plan.Action) string { return a.Type + " " + a.Name }

// AdoptEntries records what already exists for the selected actions.
func AdoptEntries(ctx context.Context, actions []plan.Action, st *state.State, drivers Drivers, selected func(plan.Action) bool, hint AdoptHint) AdoptResult {
	result := AdoptResult{}
	dc := view{st}
	for _, a := range actions {
		if !selected(a) {
			continue
		}
		entry := a.Desired
		_, inState := st.Lookup(a.Key)
		adopter, _ := drivers[a.Type].(Adopter)
		if entry != nil && inState && hint.ExportPolicies && adopter != nil && a.Type == "@aws.Lambda" {
			again, err := adopter.Adopt(ctx, *entry, dc, hint)
			if err != nil {
				result.Failed = append(result.Failed, label(a)+": "+err.Error())
			} else if again != nil {
				for _, note := range again.Notes {
					result.Notes = append(result.Notes, label(a)+": "+note)
				}
				result.Files = append(result.Files, again.Files...)
			}
			result.Skipped = append(result.Skipped, label(a))
			continue
		}
		if entry == nil || a.Op == plan.Dry || inState || adopter == nil {
			result.Skipped = append(result.Skipped, label(a))
			continue
		}
		if hint.ARN != "" && !arnTypes[a.Type] {
			result.Failed = append(result.Failed, fmt.Sprintf("%s: importing by ARN is not supported for %s", label(a), a.Type))
			continue
		}
		found, err := adopter.Adopt(ctx, *entry, dc, hint)
		if err != nil {
			result.Failed = append(result.Failed, label(a)+": "+err.Error())
			continue
		}
		if found == nil {
			result.Missing = append(result.Missing, label(a))
			continue
		}
		for _, note := range found.Notes {
			result.Notes = append(result.Notes, label(a)+": "+note)
		}
		result.Files = append(result.Files, found.Files...)
		imported := state.Entry{Key: state.Key(entry.Type, entry.Name), Kind: entry.Kind, Type: entry.Type, Name: entry.Name, PhysicalName: entry.PhysicalName, Deps: entry.Deps, Outputs: found.Outputs, Spec: found.Spec}
		if recordOnly[entry.Type] {
			imported.Imported = true
			imported.Spec = jsonx.Object{}.Set("physical_name", jsonx.String(entry.PhysicalName))
		}
		if imported.Spec == nil {
			imported.Spec = jsonx.Object{}
		}
		if imported.Outputs == nil {
			imported.Outputs = jsonx.Object{}
		}
		st.Put(imported)
		result.Adopted = append(result.Adopted, label(a))
	}
	return result
}

// nameInARN is the name an ARN carries; only for types told apart by name.
func nameInARN(typ, arn string) (string, bool) {
	parsed, ok := ParseARN(arn)
	if !ok {
		return "", false
	}
	switch typ {
	case "@aws.Lambda":
		parts := strings.Split(parsed.Resource, ":")
		if len(parts) > 1 {
			return parts[1], true
		}
		return "", false
	case "@aws.Schedule":
		if rest, ok := strings.CutPrefix(parsed.Resource, "rule/"); ok {
			parts := strings.Split(rest, "/")
			return parts[len(parts)-1], true
		}
		return "", false
	case "@aws.S3":
		return parsed.Resource, true
	}
	return "", false
}

const maxReasons = 5

var reasonPrefix = regexp.MustCompile(`^[^:]*: `)

// AdoptByARN looks only at the entries of one type and records the one that fits the ARN, if exactly one does.
func AdoptByARN(ctx context.Context, actions []plan.Action, st *state.State, drivers Drivers, typ, arn string, exportPolicies bool) AdoptResult {
	total := AdoptResult{}
	var typed, candidates []plan.Action
	for _, a := range actions {
		if a.Type != typ {
			continue
		}
		typed = append(typed, a)
		if _, inState := st.Lookup(a.Key); a.Op != plan.Dry && !inState && a.Desired != nil {
			candidates = append(candidates, a)
		}
	}
	if len(candidates) == 0 {
		if len(typed) > 0 {
			total.Failed = append(total.Failed, fmt.Sprintf("all %d %s entries in the config are already imported or are not managed here", len(typed), typ))
		} else {
			total.Failed = append(total.Failed, fmt.Sprintf("the config has no %s entry", typ))
		}
		return total
	}
	named, hasName := nameInARN(typ, arn)
	type fit struct {
		action  plan.Action
		scratch *state.State
		result  AdoptResult
	}
	var fits []fit
	var reasons []string
	namesOf := map[string][]string{}
	for _, candidate := range candidates {
		if hasName && candidate.Desired.PhysicalName != named {
			continue
		}
		scratch := &state.State{Project: st.Project, Provider: st.Provider, Entries: append([]state.Entry(nil), st.Entries...)}
		result := AdoptEntries(ctx, actions, scratch, drivers, func(a plan.Action) bool { return a.Key == candidate.Key }, AdoptHint{ARN: arn, ExportPolicies: exportPolicies})
		if len(result.Adopted) > 0 {
			fits = append(fits, fit{candidate, scratch, result})
		}
		all := append([]string(nil), result.Failed...)
		for _, m := range result.Missing {
			all = append(all, m+" was not found in the cloud")
		}
		for _, reason := range all {
			text := reasonPrefix.ReplaceAllString(reason, "")
			if _, seen := namesOf[text]; !seen {
				reasons = append(reasons, text)
			}
			namesOf[text] = append(namesOf[text], candidate.Name)
		}
	}
	if len(fits) > 1 {
		names := make([]string, len(fits))
		for i, f := range fits {
			names[i] = f.action.Name
		}
		total.Failed = append(total.Failed, fmt.Sprintf("the ARN fits several entries (%s); say which: cloudgear import <type> <name> --arn <arn>", strings.Join(names, ", ")))
		return total
	}
	if len(fits) == 1 {
		f := fits[0]
		recorded, _ := f.scratch.Lookup(f.action.Key)
		st.Put(*recorded)
		return f.result
	}
	var lines []string
	for _, text := range reasons {
		lines = append(lines, fmt.Sprintf("%s (%s)", text, strings.Join(namesOf[text], ", ")))
	}
	total.Failed = append(total.Failed, lines[:min(len(lines), maxReasons)]...)
	if len(lines) > maxReasons {
		total.Failed = append(total.Failed, fmt.Sprintf("... and %d more", len(lines)-maxReasons))
	}
	if len(lines) == 0 {
		total.Failed = append(total.Failed, fmt.Sprintf(`no %s entry is named "%s" in the config`, typ, named))
	}
	return total
}
