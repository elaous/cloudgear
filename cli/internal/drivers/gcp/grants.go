package gcp

import (
	"context"
	"fmt"
	"net/http"
	"slices"
	"sort"
	"strings"
	"unicode/utf16"

	"github.com/elaous/cloudgear/cli/internal/jsonx"
)

// Grant is one role on one bucket, optionally only for object names under a prefix.
type Grant struct{ Bucket, Role, Path string }

func (g Grant) id() string { return g.Bucket + "|" + g.Role + "|" + g.Path }

func parseGrant(id string) Grant {
	parts := strings.Split(id, "|")
	for len(parts) < 3 {
		parts = append(parts, "")
	}
	return Grant{Bucket: parts[0], Role: parts[1], Path: strings.Join(parts[2:], "|")}
}

// rolesFor is the smallest predefined roles that cover the permissions. Viewer includes list, and a delete needs the
// broader object user role (which also allows overwrites).
func rolesFor(actions []string) ([]string, error) {
	known := map[string]bool{"storage.objects.get": true, "storage.objects.list": true, "storage.objects.create": true, "storage.objects.delete": true}
	var unknown []string
	for _, action := range actions {
		if !known[action] {
			unknown = append(unknown, action)
		}
	}
	if len(unknown) > 0 {
		return nil, fmt.Errorf("No GCS role covers %s", strings.Join(unknown, ", "))
	}
	has := func(action string) bool { return slices.Contains(actions, action) }
	if has("storage.objects.delete") {
		return []string{"roles/storage.objectUser"}, nil
	}
	var roles []string
	if has("storage.objects.get") || has("storage.objects.list") {
		roles = append(roles, "roles/storage.objectViewer")
	}
	if has("storage.objects.create") {
		roles = append(roles, "roles/storage.objectCreator")
	}
	return roles, nil
}

func utf16Less(a, b string) bool {
	x, y := utf16.Encode([]rune(a)), utf16.Encode([]rune(b))
	for i := 0; i < len(x) && i < len(y); i++ {
		if x[i] != y[i] {
			return x[i] < y[i]
		}
	}
	return len(x) < len(y)
}

// desiredGrants is what a function's permissions ask for on GCS buckets; other providers' stores are not granted here.
func desiredGrants(permissions jsonx.Array) ([]Grant, error) {
	grants := map[string]Grant{}
	for _, item := range permissions {
		permission, _ := item.(jsonx.Object)
		if text(permission, "type") != "@gcp.GCS" {
			continue
		}
		path := text(permission, "path")
		for _, r := range path {
			if r == '"' || r == '\\' || r < 32 {
				return nil, fmt.Errorf(`The path "%s" on bucket %s has characters a GCS access condition cannot hold`, path, text(permission, "physical_name"))
			}
		}
		var actions []string
		if list, ok := permission.MustGet("actions").(jsonx.Array); ok {
			for _, a := range list {
				s, _ := a.(jsonx.String)
				actions = append(actions, string(s))
			}
		}
		roles, err := rolesFor(actions)
		if err != nil {
			return nil, err
		}
		for _, role := range roles {
			grant := Grant{Bucket: text(permission, "physical_name"), Role: role, Path: path}
			grants[grant.id()] = grant
		}
	}
	out := make([]Grant, 0, len(grants))
	for _, g := range grants {
		out = append(out, g)
	}
	sort.Slice(out, func(i, j int) bool { return utf16Less(out[i].id(), out[j].id()) })
	return out, nil
}

func conditionFor(grant Grant) *Condition {
	if grant.Path == "" {
		return nil
	}
	title := []rune("cloudgear: " + grant.Path)
	if len(title) > 100 {
		title = title[:100]
	}
	return &Condition{Title: string(title), Expression: fmt.Sprintf(`resource.name.startsWith("projects/_/buckets/%s/objects/%s")`, grant.Bucket, grant.Path)}
}

func expressionOf(c *Condition) string {
	if c == nil {
		return ""
	}
	return c.Expression
}

// changeGrant adds or removes one member's binding, leaving every other binding as it is.
// It reports whether the policy changed: false when the member already had (or already lacked) the binding.
func changeGrant(ctx context.Context, storage Storage, grant Grant, member string, add bool) (bool, error) {
	bucket := storage.Bucket(grant.Bucket)
	condition := conditionFor(grant)
	for attempt := 0; ; attempt++ {
		policy, err := bucket.GetPolicy(ctx)
		if err != nil {
			if !add && statusOf(err) == http.StatusNotFound {
				return false, nil
			}
			return false, err
		}
		bindings := make([]Binding, len(policy.Bindings))
		for i, b := range policy.Bindings {
			bindings[i] = Binding{Role: b.Role, Members: slices.Clone(b.Members), Condition: b.Condition}
		}
		var match *Binding
		for i := range bindings {
			if bindings[i].Role == grant.Role && expressionOf(bindings[i].Condition) == expressionOf(condition) {
				match = &bindings[i]
				break
			}
		}
		if add {
			if match != nil && slices.Contains(match.Members, member) {
				return false, nil
			}
			if match != nil {
				match.Members = append(match.Members, member)
			} else {
				bindings = append(bindings, Binding{Role: grant.Role, Members: []string{member}, Condition: condition})
			}
		} else {
			if match == nil || !slices.Contains(match.Members, member) {
				return false, nil
			}
			match.Members = slices.DeleteFunc(match.Members, func(m string) bool { return m == member })
		}
		kept := []Binding{}
		anyCondition := false
		for _, b := range bindings {
			if len(b.Members) > 0 {
				kept = append(kept, b)
			}
			anyCondition = anyCondition || b.Condition != nil
		}
		next := &Policy{Bindings: kept, Version: policy.Version, Extra: policy.Extra}
		if condition != nil || anyCondition {
			next.Version = 3
		}
		err = bucket.SetPolicy(ctx, next)
		if err == nil {
			return true, nil
		}
		// Someone else changed the policy between the read and the write.
		status := statusOf(err)
		if attempt >= 2 || (status != http.StatusConflict && status != http.StatusPreconditionFailed) {
			return false, err
		}
	}
}
