// Package permissions shows the access each function gets, as a change from what the state holds (src/permissions.ts).
package permissions

import (
	"fmt"
	"sort"
	"strings"
	"unicode/utf16"

	"github.com/elaous/cloudgear/cli/internal/jsonx"
	"github.com/elaous/cloudgear/cli/internal/plan"
	"github.com/elaous/cloudgear/cli/internal/providers"
)

// Unsupported says the text needs something the port cannot reproduce exactly yet.
type Unsupported struct{ What string }

func (u *Unsupported) Error() string { return "not supported yet: " + u.What }

type permission struct {
	typ, physical, path string
	// shownPath is the path as the text prints it: nothing when it is missing or empty.
	shownPath string
	actions   []string
}

type secret struct {
	service, region, path, name, env, kms string
	envKey, envShown                      string
	all                                   bool
}

type policy struct{ name, document string }

// functionSpec is the part of FunctionComparable this reads.
type functionSpec struct {
	permissions []permission
	secrets     []secret
	policies    []policy
	tracing     bool
}

func str(v jsonx.Value) string {
	s, _ := v.(jsonx.String)
	return string(s)
}

// jsString is String(value) for a field that may be missing: the TypeScript prints "undefined" for what is not there.
func jsString(v jsonx.Value) string {
	switch x := v.(type) {
	case nil:
		return "undefined"
	case jsonx.String:
		return string(x)
	case jsonx.Number:
		return jsonx.FormatNumber(string(x))
	case jsonx.Bool:
		if x {
			return "true"
		}
		return "false"
	case jsonx.Null:
		return "null"
	case jsonx.Array:
		parts := make([]string, len(x))
		for i, item := range x {
			if _, isNull := item.(jsonx.Null); isNull {
				continue
			}
			parts[i] = jsString(item)
		}
		return strings.Join(parts, ",")
	}
	return "[object Object]"
}

// typedKey tells values apart as JavaScript's !== does: missing, null, and a string from a number.
func typedKey(v jsonx.Value) string {
	switch x := v.(type) {
	case nil:
		return "undefined"
	case jsonx.Null:
		return "null"
	case jsonx.String:
		return "s:" + string(x)
	case jsonx.Number:
		return "n:" + jsonx.FormatNumber(string(x))
	case jsonx.Bool:
		if x {
			return "b:true"
		}
		return "b:false"
	}
	return "o:" + jsonx.MarshalCompact(v)
}

// shownPath is the path of a permission where the text tests it for truth.
func shownPath(v jsonx.Value) string {
	if !truthy(v) {
		return ""
	}
	return jsString(v)
}

// orEmpty is `value ?? ""` rendered as text.
func orEmpty(v jsonx.Value) string {
	switch v.(type) {
	case nil, jsonx.Null:
		return ""
	}
	return jsString(v)
}

func strList(v jsonx.Value) []string {
	list, _ := v.(jsonx.Array)
	out := make([]string, 0, len(list))
	for _, item := range list {
		out = append(out, str(item))
	}
	return out
}

func truthy(v jsonx.Value) bool {
	switch x := v.(type) {
	case nil, jsonx.Null:
		return false
	case jsonx.Bool:
		return bool(x)
	case jsonx.String:
		return x != ""
	case jsonx.Number:
		return jsonx.FormatNumber(string(x)) != "0"
	}
	return true
}

// specOf: what state holds is the attempted spec after a half-applied apply, and the one before it is kept inside.
func specOf(spec jsonx.Object, present bool) (*functionSpec, error) {
	if !present {
		return nil, nil
	}
	if truthy(spec.MustGet("incomplete")) {
		previous, ok := spec.MustGet("previous").(jsonx.Object)
		if !ok {
			return nil, nil
		}
		spec = previous
	}
	out := &functionSpec{}
	if list, ok := spec.MustGet("permissions").(jsonx.Array); ok {
		for _, item := range list {
			o, _ := item.(jsonx.Object)
			out.permissions = append(out.permissions, permission{typ: jsString(o.MustGet("type")), physical: jsString(o.MustGet("physical_name")), path: jsString(o.MustGet("path")), shownPath: shownPath(o.MustGet("path")), actions: strList(o.MustGet("actions"))})
		}
	}
	if list, ok := spec.MustGet("secrets").(jsonx.Array); ok {
		for _, item := range list {
			o, _ := item.(jsonx.Object)
			envValue := o.MustGet("env")
			region := ""
			if v := o.MustGet("region"); v != nil {
				if _, isNull := v.(jsonx.Null); !isNull {
					region = jsString(v)
				}
			}
			kms := ""
			if truthy(o.MustGet("kms_key")) {
				kms = jsString(o.MustGet("kms_key"))
			}
			out.secrets = append(out.secrets, secret{service: jsString(o.MustGet("service")), region: region, path: jsString(o.MustGet("path")), name: jsString(o.MustGet("name")), env: jsString(o.MustGet("env")), kms: kms, envKey: typedKey(envValue), envShown: orEmpty(envValue), all: truthy(o.MustGet("all"))})
		}
	}
	if list, ok := spec.MustGet("policies").(jsonx.Array); ok {
		for _, item := range list {
			o, _ := item.(jsonx.Object)
			out.policies = append(out.policies, policy{jsString(o.MustGet("name")), jsString(o.MustGet("document"))})
		}
	}
	if options, ok := spec.MustGet("options").(jsonx.Object); ok {
		out.tracing = str(options.MustGet("tracing")) == "Active"
	}
	return out, nil
}

func less(a, b string) bool {
	x, y := utf16.Encode([]rune(a)), utf16.Encode([]rune(b))
	for i := 0; i < len(x) && i < len(y); i++ {
		if x[i] != y[i] {
			return x[i] < y[i]
		}
	}
	return len(x) < len(y)
}

func sortedUnique(list []string) []string {
	seen := map[string]bool{}
	var out []string
	for _, s := range list {
		if !seen[s] {
			seen[s] = true
			out = append(out, s)
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return less(out[i], out[j]) })
	return out
}

type line struct {
	key, text string
	// detail is what makes an entry with the same key different; hasDetail says whether there is one.
	detail    string
	hasDetail bool
	// shown is how the detail reads in a change: `detail ?? ""`.
	shown string
}

func permissionKey(p permission) string { return p.typ + "|" + p.physical + "|" + p.path }

func mergedPermissions(permissions []permission) []permission {
	merged := map[string]permission{}
	var order []string
	for _, p := range permissions {
		key := permissionKey(p)
		seen, ok := merged[key]
		if !ok {
			order = append(order, key)
		}
		p.actions = sortedUnique(append(append([]string{}, seen.actions...), p.actions...))
		merged[key] = p
	}
	sort.SliceStable(order, func(i, j int) bool { return less(order[i], order[j]) })
	out := make([]permission, len(order))
	for i, k := range order {
		out[i] = merged[k]
	}
	return out
}

// intentsOf is intentsOf: the accesses whose provider actions are all in actions, for the store's own provider.
func intentsOf(typ string, actions []string) ([]string, error) {
	provider, err := providers.ProviderOfType(typ)
	if err != nil {
		return nil, err
	}
	store, err := providers.BlobStoreOf(provider)
	if err != nil {
		return nil, err
	}
	if store.Type != typ {
		return nil, nil
	}
	var out []string
	for _, intent := range store.Intents {
		if len(intent.Actions) == 0 {
			continue
		}
		all := true
		for _, want := range intent.Actions {
			found := false
			for _, have := range actions {
				found = found || have == want
			}
			all = all && found
		}
		if all {
			out = append(out, intent.Name)
		}
	}
	return out, nil
}

func permissionLines(spec *functionSpec) ([]line, error) {
	if spec == nil {
		return nil, nil
	}
	var out []line
	for _, p := range mergedPermissions(spec.permissions) {
		intents, err := intentsOf(p.typ, p.actions)
		if err != nil {
			return nil, err
		}
		text := p.typ + " " + p.physical
		if p.shownPath != "" {
			text += ` under "` + p.shownPath + `"`
		}
		text += ": " + strings.Join(p.actions, ", ")
		if len(intents) > 0 {
			text += "  [" + strings.Join(intents, ", ") + "]"
		}
		out = append(out, line{key: permissionKey(p), text: text, detail: strings.Join(p.actions, "\x00"), hasDetail: true})
	}
	return out, nil
}

func actionChange(before, after line) string {
	had := strings.Split(before.detail, "\x00")
	wanted := strings.Split(after.detail, "\x00")
	if !before.hasDetail {
		had = nil
	}
	if !after.hasDetail {
		wanted = nil
	}
	has := func(list []string, s string) bool {
		for _, x := range list {
			if x == s {
				return true
			}
		}
		return false
	}
	var change []string
	for _, a := range wanted {
		if !has(had, a) {
			change = append(change, "+"+a)
		}
	}
	for _, a := range had {
		if !has(wanted, a) {
			change = append(change, "-"+a)
		}
	}
	return strings.Join(change, " ")
}

type grant struct{ bucket, role, path string }

func grantID(g grant) string { return g.bucket + "|" + g.role + "|" + g.path }

func rolesFor(actions []string) ([]string, error) {
	known := map[string]bool{"storage.objects.get": true, "storage.objects.list": true, "storage.objects.create": true, "storage.objects.delete": true}
	var unknown []string
	has := map[string]bool{}
	for _, a := range actions {
		has[a] = true
		if !known[a] {
			unknown = append(unknown, a)
		}
	}
	if len(unknown) > 0 {
		return nil, fmt.Errorf("No GCS role covers %s", strings.Join(unknown, ", "))
	}
	if has["storage.objects.delete"] {
		return []string{"roles/storage.objectUser"}, nil
	}
	var roles []string
	if has["storage.objects.get"] || has["storage.objects.list"] {
		roles = append(roles, "roles/storage.objectViewer")
	}
	if has["storage.objects.create"] {
		roles = append(roles, "roles/storage.objectCreator")
	}
	return roles, nil
}

// desiredGrants is desiredGrants in src/deploy/gcp/grants.ts: what a function's permissions ask for on GCS buckets.
func desiredGrants(permissions []permission) ([]grant, error) {
	grants := map[string]grant{}
	var order []string
	for _, p := range permissions {
		if p.typ != "@gcp.GCS" {
			continue
		}
		for _, r := range p.path {
			if r == '"' || r == '\\' || r < 32 {
				return nil, fmt.Errorf("The path \"%s\" on bucket %s has characters a GCS access condition cannot hold", p.path, p.physical)
			}
		}
		roles, err := rolesFor(p.actions)
		if err != nil {
			return nil, err
		}
		for _, role := range roles {
			g := grant{p.physical, role, p.path}
			if _, seen := grants[grantID(g)]; !seen {
				order = append(order, grantID(g))
			}
			grants[grantID(g)] = g
		}
	}
	sort.SliceStable(order, func(i, j int) bool { return less(order[i], order[j]) })
	out := make([]grant, len(order))
	for i, id := range order {
		out[i] = grants[id]
	}
	return out, nil
}

func grantLines(spec *functionSpec, problems *[]string) []line {
	if spec == nil {
		return nil
	}
	grants, err := desiredGrants(spec.permissions)
	if err != nil {
		*problems = append(*problems, err.Error())
		return nil
	}
	var out []line
	for _, g := range grants {
		text := g.role + " on bucket " + g.bucket
		if g.path != "" {
			text += ` under "` + g.path + `"`
		}
		out = append(out, line{key: grantID(g), text: text})
	}
	return out
}

func secretKey(s secret) string {
	name := s.name
	if s.all {
		name = "*"
	}
	return s.service + "|" + s.region + "|" + s.path + "|" + name
}

func secretLines(spec *functionSpec) []line {
	if spec == nil {
		return nil
	}
	sorted := append([]secret{}, spec.secrets...)
	sort.SliceStable(sorted, func(i, j int) bool { return less(secretKey(sorted[i]), secretKey(sorted[j])) })
	var out []line
	kms := map[string]string{}
	var kmsOrder []string
	for _, s := range sorted {
		region := ""
		if s.region != "" {
			region = " in " + s.region
		}
		var what string
		if s.all {
			what = s.path + "/*"
		} else {
			what = s.path + "/" + s.name + " as " + s.env
		}
		extra := ""
		if s.all && s.service == "secretsmanager" {
			extra = " (and secretsmanager:ListSecrets)"
		}
		l := line{key: secretKey(s), text: "secret " + s.service + region + " " + what + extra}
		if !s.all {
			l.detail, l.hasDetail, l.shown = s.envKey, true, s.envShown
		}
		out = append(out, l)
		if s.kms != "" {
			key := s.kms + "|" + s.region
			if _, seen := kms[key]; !seen {
				kmsOrder = append(kmsOrder, key)
			}
			kms[key] = "kms:Decrypt with " + s.kms
		}
	}
	sort.SliceStable(kmsOrder, func(i, j int) bool { return less(kmsOrder[i], kmsOrder[j]) })
	for _, key := range kmsOrder {
		out = append(out, line{key: "kms|" + key, text: kms[key]})
	}
	return out
}

func tracingLines(spec *functionSpec) []line {
	if spec != nil && spec.tracing {
		return []line{{key: "tracing", text: "tracing: xray:PutTraceSegments, xray:PutTelemetryRecords on *"}}
	}
	return nil
}

// policyActions are the actions a declared policy document allows, when it can be read.
func policyActions(document string) (string, error) {
	parsed, err := jsonx.Parse(document)
	if err != nil {
		return "", nil
	}
	root, ok := parsed.(jsonx.Object)
	if !ok {
		// null and numbers: reading .Statement of null throws in JavaScript and is caught; others have none
		return "", nil
	}
	var statements []jsonx.Value
	switch st := root.MustGet("Statement").(type) {
	case jsonx.Array:
		statements = st
	default:
		if truthy(st) {
			statements = []jsonx.Value{st}
		}
	}
	var actions []string
	for _, s := range statements {
		switch x := s.(type) {
		case jsonx.Null:
			return "", nil // s.Action of null throws, and the whole text is dropped
		case jsonx.Object:
			switch a := x.MustGet("Action").(type) {
			case nil:
			case jsonx.String:
				actions = append(actions, string(a))
			case jsonx.Array:
				for _, item := range a {
					switch v := item.(type) {
					case jsonx.String:
						actions = append(actions, string(v))
					default:
						return "", &Unsupported{"a policy action that is not text"}
					}
				}
			default:
				return "", &Unsupported{"a policy action that is not text"}
			}
		}
	}
	if len(actions) == 0 {
		return "", nil
	}
	return ": " + strings.Join(sortedUnique(actions), ", "), nil
}

func policyLines(spec *functionSpec) ([]line, error) {
	if spec == nil {
		return nil, nil
	}
	sorted := append([]policy{}, spec.policies...)
	sort.SliceStable(sorted, func(i, j int) bool { return less(sorted[i].name, sorted[j].name) })
	var out []line
	for _, p := range sorted {
		actions, err := policyActions(p.document)
		if err != nil {
			return nil, err
		}
		out = append(out, line{key: p.name, text: "policy " + p.name + actions, detail: p.document, hasDetail: true})
	}
	return out, nil
}

func lineMap(lines []line) (map[string]line, []string) {
	m := map[string]line{}
	var order []string
	for _, l := range lines {
		if _, seen := m[l.key]; !seen {
			order = append(order, l.key)
		}
		m[l.key] = l
	}
	return m, order
}

func diff(had, wanted []line, changed func(before, after line) string) []string {
	before, beforeOrder := lineMap(had)
	after, afterOrder := lineMap(wanted)
	var out []string
	for _, key := range afterOrder {
		l := after[key]
		old, ok := before[key]
		if !ok {
			out = append(out, "    + "+l.text)
			continue
		}
		detail := ""
		if changed != nil {
			detail = changed(old, l)
		}
		if detail == "" && old.text != l.text {
			detail = "changed"
		}
		if detail != "" {
			out = append(out, fmt.Sprintf("    ~ %s (%s)", l.text, detail))
		} else {
			out = append(out, "      "+l.text)
		}
	}
	for _, key := range beforeOrder {
		if _, ok := after[key]; !ok {
			out = append(out, "    - "+before[key].text)
		}
	}
	return out
}

type groups struct{ permissions, grants, secrets, tracing, policies []line }

func allLines(spec *functionSpec, problems *[]string) (groups, error) {
	var g groups
	var err error
	if g.permissions, err = permissionLines(spec); err != nil {
		return g, err
	}
	g.grants = grantLines(spec, problems)
	g.secrets = secretLines(spec)
	g.tracing = tracingLines(spec)
	g.policies, err = policyLines(spec)
	return g, err
}

func detailChange(a, b line) string {
	if a.detail == b.detail && a.hasDetail == b.hasDetail {
		return ""
	}
	return a.shown + " -> " + b.shown
}

func functionLines(a plan.Action) ([]string, error) {
	var problems []string
	var had, wanted *functionSpec
	var err error
	if a.Current != nil {
		if had, err = specOf(a.Current.Spec, true); err != nil {
			return nil, err
		}
	}
	if a.Op != plan.Delete && a.Op != plan.Forget && a.Desired != nil {
		if wanted, err = specOf(a.Desired.Spec, true); err != nil {
			return nil, err
		}
	}
	before, err := allLines(had, &problems)
	if err != nil {
		return nil, err
	}
	after, err := allLines(wanted, &problems)
	if err != nil {
		return nil, err
	}
	var out []string
	pick := func(g groups, name string) []line {
		switch name {
		case "permissions":
			return g.permissions
		case "grants":
			return g.grants
		case "tracing":
			return g.tracing
		case "secrets":
			return g.secrets
		}
		return g.policies
	}
	for _, name := range []string{"permissions", "grants", "tracing", "secrets", "policies"} {
		b, w := pick(before, name), pick(after, name)
		if a.Op == plan.Replace {
			for _, l := range b {
				out = append(out, "    - "+l.text)
			}
			for _, l := range w {
				out = append(out, "    + "+l.text)
			}
			continue
		}
		switch name {
		case "permissions":
			out = append(out, diff(b, w, actionChange)...)
		case "policies":
			out = append(out, diff(b, w, func(x, y line) string {
				if x.detail != y.detail {
					return "document changed"
				}
				return ""
			})...)
		default:
			out = append(out, diff(b, w, detailChange)...)
		}
	}
	for _, p := range sortedUniqueKeepOrder(problems) {
		out = append(out, "    ! "+p)
	}
	return out, nil
}

func sortedUniqueKeepOrder(list []string) []string {
	seen := map[string]bool{}
	var out []string
	for _, s := range list {
		if !seen[s] {
			seen[s] = true
			out = append(out, s)
		}
	}
	return out
}

var marks = map[plan.Op]string{plan.Create: "+", plan.Delete: "-", plan.Noop: " ", plan.Replace: "-/+"}

// Format is formatPermissions: the access each function gets, as a change from what state holds; empty when no function is
// planned.
func Format(actions []plan.Action) (string, error) {
	var blocks []string
	for _, a := range actions {
		if a.Kind != "function" || a.Op == plan.Dry {
			continue
		}
		var lines []string
		switch {
		case a.Op == plan.Forget:
			lines = []string{"      imported: removed from state only, nothing is revoked"}
		case a.Current != nil && a.Current.Imported:
			lines = []string{"      imported: its access is not managed by cloudgear"}
		default:
			var err error
			if lines, err = functionLines(a); err != nil {
				return "", err
			}
			if len(lines) == 0 {
				lines = []string{"      no permissions"}
			}
		}
		mark, ok := marks[a.Op]
		if !ok {
			mark = "~"
		}
		blocks = append(blocks, strings.Join(append([]string{fmt.Sprintf("  %s %s %s", mark, a.Type, a.Name)}, lines...), "\n"))
	}
	if len(blocks) == 0 {
		return "", nil
	}
	return strings.Join(append([]string{"Permissions (+ granted, - revoked):"}, blocks...), "\n"), nil
}
