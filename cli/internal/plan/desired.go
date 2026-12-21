// Package plan decides what to change: the entries a config wants, and the actions that bring a state to them.
package plan

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"regexp"
	"sort"
	"strings"
	"unicode/utf16"

	"github.com/elaous/cloudgear/cli/internal/collate"
	"github.com/elaous/cloudgear/cli/internal/config"
	"github.com/elaous/cloudgear/cli/internal/cron"
	"github.com/elaous/cloudgear/cli/internal/jsonx"
	"github.com/elaous/cloudgear/cli/internal/providers"
	"github.com/elaous/cloudgear/cli/internal/state"
)

// Unsupported says the plan needs something the port cannot reproduce exactly yet.
type Unsupported struct{ What string }

func (u *Unsupported) Error() string { return "not supported yet: " + u.What }

type DesiredEntry struct {
	Kind         string
	Type         string
	Name         string
	PhysicalName string
	Dry          bool
	Spec         jsonx.Object
	// Source is the config part the entry comes from.
	Source any
	Deps   []string
	// Refresh entries are reapplied when a dependency changes; they embed its outputs.
	Refresh bool
}

const (
	CloudFrontRegion = "us-east-1"
	GlobalRegion     = "global"
	// OutputReference marks a value filled in from another resource's outputs when the function is applied.
	OutputReference = "@output:"
)

func str(s string) jsonx.Value { return jsonx.String(s) }
func num(n int) jsonx.Value    { return jsonx.Number(fmt.Sprint(n)) }
func strs(list []string) jsonx.Value {
	out := jsonx.Array{}
	for _, s := range list {
		out = append(out, jsonx.String(s))
	}
	return out
}

// obj builds an object with the key order JavaScript gives it.
func obj(members ...jsonx.Member) jsonx.Object {
	o := jsonx.Object{}
	for _, m := range members {
		o = o.Set(m.Key, m.Value)
	}
	return o
}

func m(key string, value jsonx.Value) jsonx.Member { return jsonx.Member{Key: key, Value: value} }

func kvObject(options []config.KV) jsonx.Object {
	o := jsonx.Object{}
	for _, kv := range options {
		o = o.Set(kv.Key, jsonx.String(kv.Value))
	}
	return o
}

// optionsMember is optionsSpec: empty options are left out so older state still matches.
func optionsMember(options []config.KV) []jsonx.Member {
	if len(options) == 0 {
		return nil
	}
	return []jsonx.Member{m("options", kvObject(options))}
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

// sortedCopy is [...list].sort(): by UTF-16 code unit.
func sortedCopy(list []string) []string {
	out := append([]string{}, list...)
	sort.SliceStable(out, func(i, j int) bool { return utf16Less(out[i], out[j]) })
	return out
}

// localeLess orders like a.localeCompare(b) < 0; an error says the text has characters the collation is not ported for.
func localeCompare(a, b string) (int, error) {
	if !collate.Supported(a) || !collate.Supported(b) {
		return 0, &Unsupported{"text the collation order is not ported for"}
	}
	return collate.Compare(a, b), nil
}

func sortLocale[T any](items []T, key func(T) string) error {
	var failed error
	sort.SliceStable(items, func(i, j int) bool {
		c, err := localeCompare(key(items[i]), key(items[j]))
		if err != nil {
			failed = err
		}
		return c < 0
	})
	return failed
}

func secretRef(r config.SecretRef) jsonx.Object {
	o := obj(m("provider", str(r.Provider)), m("service", str(r.Service)))
	if r.Region != "" {
		o = o.Set("region", str(r.Region))
	}
	if r.KMSKey != "" {
		o = o.Set("kms_key", str(r.KMSKey))
	}
	return o.Set("path", str(r.Path)).Set("name", str(r.Name))
}

func secretBinding(b config.SecretBinding) jsonx.Object {
	o := secretRef(b.SecretRef).Set("env", str(b.Env))
	if b.All {
		o = o.Set("all", jsonx.Bool(true))
	}
	return o
}

// slicePhysical is physical_name.slice(0, 55); a cut through a surrogate pair is not reproduced.
func slicePhysical(s string) (string, error) {
	units := utf16.Encode([]rune(s))
	if len(units) <= 55 {
		return s, nil
	}
	if units[54] >= 0xd800 && units[54] < 0xdc00 {
		return "", &Unsupported{"a physical name cut through a surrogate pair"}
	}
	return string(utf16.Decode(units[:55])), nil
}

func idOf(text string) string {
	sum := sha256.Sum256([]byte(text))
	return hex.EncodeToString(sum[:])[:8]
}

func wildcardCovers(pattern, host string) bool {
	if !strings.HasPrefix(pattern, "*.") {
		return pattern == host
	}
	base := pattern[2:]
	return strings.HasSuffix(host, "."+base) && !strings.Contains(host[:len(host)-(len(base)+1)], ".") && len(host) > len(base)+1
}

var (
	ownOrigin   = regexp.MustCompile(`^(cloudgear-site|cloudgear-fn-)`)
	patternPart = regexp.MustCompile(`[.+?^${}()|\[\]\\]`)
)

// globMatches is the TypeScript's: `*` matches anything but a line break, and `?` only a dot, as it comes out of the
// escaping there.
// lineBreakFree is what JavaScript's `.*` matches: anything but a line terminator.
const lineBreakFree = `[^\n\r\x{2028}\x{2029}]*`

func globMatches(glob, text string) bool {
	parts := strings.Split(glob, "*")
	for i, part := range parts {
		parts[i] = strings.ReplaceAll(patternPart.ReplaceAllString(part, `\$0`), "?", ".")
	}
	re, err := regexp.Compile(`^` + strings.Join(parts, lineBreakFree) + `$`)
	return err == nil && re.MatchString(text)
}

func attachedSpec(attached []config.AttachedOrigin, domain string, ownPatterns []string) ([]jsonx.Member, error) {
	if len(attached) == 0 {
		return nil, nil
	}
	ids := map[string]bool{}
	patterns := map[string]bool{}
	for _, p := range ownPatterns {
		patterns[p] = true
	}
	list := jsonx.Array{}
	for _, origin := range attached {
		if ownOrigin.MatchString(origin.ID) {
			return nil, fmt.Errorf(`cloudgear config: %s: the attached origin "%s" uses an id cloudgear keeps for its own origins`, domain, origin.ID)
		}
		if ids[origin.ID] {
			return nil, fmt.Errorf(`cloudgear config: %s: the attached origin "%s" is listed twice`, domain, origin.ID)
		}
		ids[origin.ID] = true
		behaviors := jsonx.Array{}
		for _, b := range origin.Behavior {
			for _, own := range ownPatterns {
				if own != b.PathPattern && globMatches(own, b.PathPattern) {
					return nil, fmt.Errorf(`cloudgear config: %s: the path pattern "%s" of the attached origin "%s" is shadowed by "%s", which cloudgear matches first`, domain, b.PathPattern, origin.ID, own)
				}
			}
			if patterns[b.PathPattern] {
				return nil, fmt.Errorf(`cloudgear config: %s: the path pattern "%s" of the attached origin "%s" is already used`, domain, b.PathPattern, origin.ID)
			}
			patterns[b.PathPattern] = true
			item := obj(m("path_pattern", str(b.PathPattern)), m("behavior", str(b.Behavior)))
			if b.Position != nil {
				item = item.Set("position", num(*b.Position))
			}
			behaviors = append(behaviors, item)
		}
		list = append(list, obj(m("id", str(origin.ID)), m("origin", str(origin.Origin)), m("behavior", behaviors)))
	}
	return []jsonx.Member{m("attached", list)}, nil
}

// RDSType is the resource type of an AWS database.
const RDSType = "@aws.RDS"

type databaseVariable struct{ name, output string }

var databaseNonAlnum = regexp.MustCompile(`[^A-Z0-9]`)

// databaseEnv are the variables a function with access to the database "db.<name>" gets: CLOUDGEAR_DB_<NAME>_HOST,
// _PORT and _SECRET_ARN, where NAME is the upper-cased name with each other character turned into "_".
func databaseEnv(resource string) []databaseVariable {
	prefix := "CLOUDGEAR_DB_" + databaseNonAlnum.ReplaceAllString(strings.ToUpper(strings.TrimPrefix(resource, "db.")), "_")
	return []databaseVariable{{prefix + "_HOST", "host"}, {prefix + "_PORT", "port"}, {prefix + "_SECRET_ARN", "master_secret_arn"}}
}

func capability(provider, name string) (providers.Cap, error) {
	return providers.Capability(provider, name)
}

func providerOfType(typ string) (string, error) { return providers.ProviderOfType(typ) }

func DesiredEntries(cfg *config.Config, st *state.State) ([]DesiredEntry, error) {
	if err := validateOptions(cfg); err != nil {
		return nil, err
	}
	resources := map[string]*config.Resource{}
	for i := range cfg.Resource {
		resources[cfg.Resource[i].Name] = &cfg.Resource[i]
	}
	physicalOf := func(name string) (string, error) {
		r, ok := resources[name]
		if !ok {
			return "", fmt.Errorf(`cloudgear config references unknown resource "%s"`, name)
		}
		if e, ok := st.Lookup(state.Key(r.Type, r.Name)); ok && e.Imported {
			return e.PhysicalName, nil
		}
		return r.PhysicalName, nil
	}

	mailers := map[string]*config.Mailer{}
	for i := range cfg.Mailer {
		mailers["mailer."+cfg.Mailer[i].Domain] = &cfg.Mailer[i]
	}

	var entries []DesiredEntry
	for i := range cfg.Resource {
		r := &cfg.Resource[i]
		physical, err := physicalOf(r.Name)
		if err != nil {
			return nil, err
		}
		spec := obj(append([]jsonx.Member{m("physical_name", str(physical)), m("region", str(r.Region))}, optionsMember(r.Options)...)...)
		entries = append(entries, DesiredEntry{Kind: "resource", Type: r.Type, Name: r.Name, PhysicalName: physical, Dry: r.Dry, Spec: spec, Source: r})
	}

	for i := range cfg.Function {
		fn := &cfg.Function[i]
		if fn.Type == "@gcp.CloudFunction" && fn.Architecture != "" {
			return nil, fmt.Errorf(`cloudgear config: function "%s" is a %s, which has no architecture option`, fn.Name, fn.Type)
		}
		if fn.Type == "@gcp.CloudFunction" {
			if err := checkCloudFunctionSource(fn); err != nil {
				return nil, err
			}
		}
		if fn.Type != "@aws.Lambda" && fn.Type != "@gcp.CloudFunction" && (fn.Bundle.Archive || fn.Handler != "" || fn.Architecture != "") {
			return nil, fmt.Errorf(`cloudgear config: function "%s" is a %s, which cannot take a finished zip, a handler or an architecture; only @aws.Lambda can`, fn.Name, fn.Type)
		}
		members := []jsonx.Member{
			m("physical_name", str(fn.PhysicalName)), m("runtime", str(fn.Runtime)), m("memory_mb", num(fn.MemoryMB)),
			m("timeout_s", num(fn.TimeoutS)), m("code", str(fn.Bundle.SHA256)),
		}
		if fn.Bundle.Archive {
			members = append(members, m("archive", jsonx.Bool(true)))
		}
		if fn.Handler != "" {
			members = append(members, m("handler", str(fn.Handler)))
		}
		if fn.Architecture != "" {
			members = append(members, m("architecture", str(fn.Architecture)))
		}
		members = append(members, m("reserved_concurrency", num(fn.ReservedConcurrency)))
		members = append(members, optionsMember(fn.Options)...)
		auth := cfg.Authenticated
		if fn.OpenURL {
			auth = "none"
		}
		members = append(members, m("auth", str(auth)))
		if len(fn.Route) == 0 {
			members = append(members, m("scheduled_only", jsonx.Bool(true)))
		}
		invokers := []string{}
		if auth == "iam" {
			invokers = sortedCopy(cfg.Invoker)
		}
		members = append(members, m("invokers", strs(invokers)))
		env := jsonx.Object{}
		refresh := false
		for _, e := range fn.Env {
			var value string
			switch {
			case e.FromEntry && e.Output != "":
				r, ok := resources[e.ValueFrom]
				if !ok {
					return nil, fmt.Errorf(`cloudgear config references unknown resource "%s"`, e.ValueFrom)
				}
				value = OutputReference + state.Key(r.Type, r.Name) + "#" + e.Output
			case e.FromEntry:
				physical, err := physicalOf(e.ValueFrom)
				if err != nil {
					return nil, err
				}
				value = physical
			default:
				value = e.Value
			}
			env = env.Set(e.Key, str(value))
		}
		for _, p := range fn.Permission {
			if r, ok := resources[p.Resource]; ok && r.Type == RDSType {
				for _, v := range databaseEnv(r.Name) {
					if _, set := env.Get(v.name); !set {
						env = env.Set(v.name, str(OutputReference+state.Key(r.Type, r.Name)+"#"+v.output))
					}
				}
			}
		}
		for _, mem := range env {
			if strings.HasPrefix(string(mem.Value.(jsonx.String)), OutputReference) {
				refresh = true
			}
		}
		members = append(members, m("env", env))
		permissions := jsonx.Array{}
		for _, p := range fn.Permission {
			typ := ""
			if r, ok := resources[p.Resource]; ok {
				typ = r.Type
			}
			var physical string
			var references []jsonx.Member
			if mailer, ok := mailers[p.Resource]; ok && typ == "" {
				cap, err := capability(mailer.Provider, "mail")
				if err != nil {
					return nil, err
				}
				typ, physical = cap.Type, mailer.Domain
				region := mailer.Region
				if region == "" {
					region = cfg.Region
				}
				references = append(references, m("region", str(region)))
			} else {
				var err error
				if physical, err = physicalOf(p.Resource); err != nil {
					return nil, err
				}
			}
			if typ == RDSType {
				key := state.Key(typ, p.Resource)
				references = append(references, m("secret_arn", str(OutputReference+key+"#master_secret_arn")), m("port", str(OutputReference+key+"#port")), m("security_group_ids", str(OutputReference+key+"#security_group_ids")))
				refresh = true
			}
			permissions = append(permissions, obj(append([]jsonx.Member{m("type", str(typ)), m("physical_name", str(physical)), m("path", str(p.Path)), m("actions", strs(sortedCopy(p.Action)))}, references...)...))
		}
		members = append(members, m("permissions", permissions))
		if len(fn.Policy) > 0 {
			policies := append([]config.Policy{}, fn.Policy...)
			if err := sortLocale(policies, func(p config.Policy) string { return p.Name }); err != nil {
				return nil, err
			}
			list := jsonx.Array{}
			for _, p := range policies {
				list = append(list, obj(m("name", str(p.Name)), m("document", str(p.Document))))
			}
			members = append(members, m("policies", list))
		}
		if len(fn.Secret) > 0 {
			type item struct {
				value jsonx.Object
				text  string
			}
			items := make([]item, len(fn.Secret))
			for j, b := range fn.Secret {
				o := secretBinding(b)
				items[j] = item{o, jsonx.MarshalCompact(o)}
			}
			if err := sortLocale(items, func(it item) string { return it.text }); err != nil {
				return nil, err
			}
			list := jsonx.Array{}
			for _, it := range items {
				list = append(list, it.value)
			}
			members = append(members, m("secrets", list))
		}
		seen := map[string]bool{}
		var deps []string
		addDep := func(name string) {
			if r, ok := resources[name]; ok && !seen[name] {
				seen[name] = true
				deps = append(deps, state.Key(r.Type, r.Name))
			}
		}
		for _, p := range fn.Permission {
			addDep(p.Resource)
			if mailer, ok := mailers[p.Resource]; ok {
				cap, err := capability(mailer.Provider, "mail")
				if err != nil {
					return nil, err
				}
				if !seen[p.Resource] {
					seen[p.Resource] = true
					deps = append(deps, state.Key(cap.Type, mailer.Domain))
				}
			}
		}
		for _, e := range fn.Env {
			if e.Output != "" && e.FromEntry {
				addDep(e.ValueFrom)
			}
		}
		entries = append(entries, DesiredEntry{Kind: "function", Type: fn.Type, Name: fn.Name, PhysicalName: fn.PhysicalName, Spec: obj(members...), Source: fn, Deps: deps, Refresh: refresh})
	}

	for i := range cfg.Function {
		fn := &cfg.Function[i]
		type schedule struct {
			cron  string
			query []config.KV
			has   bool
		}
		var schedules []schedule
		for _, c := range fn.Schedule {
			schedules = append(schedules, schedule{cron: c})
		}
		for _, q := range fn.QuerySchedule {
			if len(q.Query) > 0 {
				schedules = append(schedules, schedule{q.Cron, q.Query, true})
			} else {
				schedules = append(schedules, schedule{cron: q.Cron})
			}
		}
		for _, s := range schedules {
			queryText := ""
			if s.has {
				pairs := make([]config.KV, len(s.query))
				copy(pairs, s.query)
				if err := sortLocale(pairs, func(kv config.KV) string { return kv.Key }); err != nil {
					return nil, err
				}
				list := jsonx.Array{}
				for _, kv := range pairs {
					list = append(list, jsonx.Array{str(kv.Key), str(kv.Value)})
				}
				queryText = jsonx.MarshalCompact(list)
			}
			text := fn.PhysicalName + "\x00" + s.cron
			if queryText != "" {
				text += "\x00" + queryText
			}
			id := idOf(text)
			cap, err := scheduleType(fn.Type)
			if err != nil {
				return nil, err
			}
			expression, err := cron.ToEventBridge(s.cron)
			if err != nil {
				return nil, mapCronError(err)
			}
			members := []jsonx.Member{m("cron", str(s.cron))}
			if s.has {
				members = append(members, m("query", kvObject(s.query)))
			}
			members = append(members, m("expression", str(expression)), m("function", str(fn.PhysicalName)), m("function_key", str(state.Key(fn.Type, fn.Name))))
			prefix, err := slicePhysical(fn.PhysicalName)
			if err != nil {
				return nil, err
			}
			entries = append(entries, DesiredEntry{
				Kind: "resource", Type: cap, Name: fn.Name + "@" + id, PhysicalName: prefix + "-" + id,
				Spec: obj(members...), Source: fn, Deps: []string{state.Key(fn.Type, fn.Name)}, Refresh: true,
			})
		}
	}

	for i := range cfg.Function {
		fn := &cfg.Function[i]
		for _, event := range fn.Event {
			bus, ok := resources[event.Bus]
			if !ok {
				return nil, fmt.Errorf(`cloudgear config references unknown event bus "%s"`, event.Bus)
			}
			busPhysical, err := physicalOf(event.Bus)
			if err != nil {
				return nil, err
			}
			id := idOf(fn.PhysicalName + "\x00" + busPhysical + "\x00" + event.Type + "\x00" + event.Source)
			provider, err := providerOfType(fn.Type)
			if err != nil {
				return nil, err
			}
			cap, err := capability(provider, "events")
			if err != nil {
				return nil, err
			}
			prefix, err := slicePhysical(fn.PhysicalName)
			if err != nil {
				return nil, err
			}
			entries = append(entries, DesiredEntry{
				Kind: "resource", Type: cap.Rule, Name: fn.Name + "@" + id, PhysicalName: prefix + "-" + id,
				Spec:   obj(m("bus", str(busPhysical)), m("event_type", str(event.Type)), m("source", str(event.Source)), m("function", str(fn.PhysicalName)), m("function_key", str(state.Key(fn.Type, fn.Name)))),
				Source: fn, Deps: []string{state.Key(fn.Type, fn.Name), state.Key(bus.Type, bus.Name)}, Refresh: true,
			})
		}
	}

	more, err := edgeEntries(cfg, resources, physicalOf)
	if err != nil {
		return nil, err
	}
	entries = append(entries, more...)
	zones, err := zoneEntries(cfg)
	if err != nil {
		return nil, err
	}
	entries = append(entries, zones...)
	identities, err := mailerEntries(cfg)
	if err != nil {
		return nil, err
	}
	return append(entries, identities...), nil
}

func scheduleType(fnType string) (string, error) {
	provider, err := providerOfType(fnType)
	if err != nil {
		return "", err
	}
	cap, err := capability(provider, "schedule")
	return cap.Type, err
}

func mapCronError(err error) error {
	var declined *cron.Declined
	if errors.As(err, &declined) {
		return &Unsupported{declined.What}
	}
	return err
}

func validateOptions(cfg *config.Config) error {
	err := providers.ValidateConfig(cfg)
	var declined *providers.Declined
	if errors.As(err, &declined) {
		return &Unsupported{declined.What}
	}
	return err
}

func checkCloudFunctionSource(fn *config.Function) error {
	isNode := strings.HasPrefix(fn.Runtime, "nodejs")
	switch {
	case !fn.Bundle.Archive && fn.Handler != "":
		return fmt.Errorf(`cloudgear config: function "%s": handler only applies to a source zip (an archive bundle)`, fn.Name)
	case !fn.Bundle.Archive:
		return nil
	case isNode || !providers.GCPSourceRuntimes[fn.Runtime]:
		return fmt.Errorf(`cloudgear config: function "%s": a source zip needs one of the runtimes %s, got "%s"`, fn.Name, gcpSourceRuntimeList(), fn.Runtime)
	case !providers.GCPEntryPoint.MatchString(fn.Handler):
		return fmt.Errorf(`cloudgear config: function "%s": the entry point "%s" must be an identifier of up to 128 characters`, fn.Name, fn.Handler)
	}
	return nil
}

func gcpSourceRuntimeList() string {
	ids := make([]string, 0, len(providers.GCPSourceRuntimes))
	for id := range providers.GCPSourceRuntimes {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	return strings.Join(ids, ", ")
}
