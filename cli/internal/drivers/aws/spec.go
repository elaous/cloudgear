package aws

import (
	"strconv"

	"github.com/elaous/cloudgear/cli/internal/config"
	"github.com/elaous/cloudgear/cli/internal/jsonx"
)

// The helpers below read the spec objects the plan stores in state; a missing or mistyped field reads as empty.

func specString(o jsonx.Object, key string) string {
	s, _ := o.MustGet(key).(jsonx.String)
	return string(s)
}

func specInt(o jsonx.Object, key string) int {
	n, _ := o.MustGet(key).(jsonx.Number)
	f, err := strconv.ParseFloat(string(n), 64)
	if err != nil {
		return 0
	}
	return int(f)
}

func specBool(o jsonx.Object, key string) bool {
	b, _ := o.MustGet(key).(jsonx.Bool)
	return bool(b)
}

func specObject(o jsonx.Object, key string) jsonx.Object {
	v, _ := o.MustGet(key).(jsonx.Object)
	return v
}

func specArray(o jsonx.Object, key string) jsonx.Array {
	v, _ := o.MustGet(key).(jsonx.Array)
	return v
}

func specStrings(o jsonx.Object, key string) []string {
	var out []string
	for _, item := range specArray(o, key) {
		if s, ok := item.(jsonx.String); ok {
			out = append(out, string(s))
		}
	}
	return out
}

func hasKey(o jsonx.Object, key string) bool {
	_, ok := o.Get(key)
	return ok
}

// stringMap is an object of strings, such as a function's options.
func stringMap(o jsonx.Object) []config.KV {
	var out []config.KV
	for _, m := range o {
		if s, ok := m.Value.(jsonx.String); ok {
			out = append(out, config.KV{Key: m.Key, Value: string(s)})
		}
	}
	return out
}

func lookupKV(kvs []config.KV, key string) string {
	for _, kv := range kvs {
		if kv.Key == key {
			return kv.Value
		}
	}
	return ""
}

type permissionSpec struct {
	Type, PhysicalName, Path string
	Actions                  []string
	// Region is for mail; the rest are database references.
	Region, SecretARN, Port, SecurityGroups string
}

type policySpec struct{ Name, Document string }

// functionSpec is FunctionComparable.
type functionSpec struct {
	PhysicalName        string
	Runtime             string
	MemoryMB, TimeoutS  int
	Archive             bool
	Handler             string
	Architecture        string
	ReservedConcurrency int
	Options             []config.KV
	Auth                string
	ScheduledOnly       bool
	Invokers            []string
	Env                 []config.KV
	Permissions         []permissionSpec
	Policies            []policySpec
	Secrets             []config.SecretBinding
}

func (f functionSpec) option(key string) string { return lookupKV(f.Options, key) }

func secretBindings(o jsonx.Object, key string) []config.SecretBinding {
	var out []config.SecretBinding
	for _, item := range specArray(o, key) {
		b, ok := item.(jsonx.Object)
		if !ok {
			continue
		}
		out = append(out, config.SecretBinding{
			SecretRef: config.SecretRef{
				Provider: specString(b, "provider"), Service: specString(b, "service"), Region: specString(b, "region"),
				KMSKey: specString(b, "kms_key"), Path: specString(b, "path"), Name: specString(b, "name"),
			},
			Env: specString(b, "env"), All: specBool(b, "all"),
		})
	}
	return out
}

func parseFunctionSpec(o jsonx.Object) functionSpec {
	f := functionSpec{
		PhysicalName: specString(o, "physical_name"), Runtime: specString(o, "runtime"),
		MemoryMB: specInt(o, "memory_mb"), TimeoutS: specInt(o, "timeout_s"), Archive: specBool(o, "archive"),
		Handler: specString(o, "handler"), Architecture: specString(o, "architecture"),
		ReservedConcurrency: specInt(o, "reserved_concurrency"), Options: stringMap(specObject(o, "options")),
		Auth: specString(o, "auth"), ScheduledOnly: specBool(o, "scheduled_only"), Invokers: specStrings(o, "invokers"),
		Env: stringMap(specObject(o, "env")), Secrets: secretBindings(o, "secrets"),
	}
	for _, item := range specArray(o, "permissions") {
		if p, ok := item.(jsonx.Object); ok {
			f.Permissions = append(f.Permissions, permissionSpec{Type: specString(p, "type"), PhysicalName: specString(p, "physical_name"), Path: specString(p, "path"), Actions: specStrings(p, "actions"),
				Region: specString(p, "region"), SecretARN: specString(p, "secret_arn"), Port: specString(p, "port"), SecurityGroups: specString(p, "security_group_ids")})
		}
	}
	for _, item := range specArray(o, "policies") {
		if p, ok := item.(jsonx.Object); ok {
			f.Policies = append(f.Policies, policySpec{Name: specString(p, "name"), Document: specString(p, "document")})
		}
	}
	return f
}

// policyNames are the names of the policies a function's spec declares.
func policyNames(o jsonx.Object) []string {
	var names []string
	for _, item := range specArray(o, "policies") {
		if p, ok := item.(jsonx.Object); ok {
			names = append(names, specString(p, "name"))
		}
	}
	return names
}

type routeSpec struct{ Key, Function string }

// apiSpec is ApiComparable.
type apiSpec struct {
	Domain, Region, DNSProvider, DNSZone string
	DNSToken                             *config.SecretRef
	Routes                               []routeSpec
}

func parseSecretRef(o jsonx.Object) *config.SecretRef {
	if o == nil {
		return nil
	}
	return &config.SecretRef{Provider: specString(o, "provider"), Service: specString(o, "service"), Region: specString(o, "region"), KMSKey: specString(o, "kms_key"), Path: specString(o, "path"), Name: specString(o, "name")}
}

func parseRoutes(o jsonx.Object) []routeSpec {
	var out []routeSpec
	for _, item := range specArray(o, "routes") {
		if r, ok := item.(jsonx.Object); ok {
			out = append(out, routeSpec{Key: specString(r, "key"), Function: specString(r, "function")})
		}
	}
	return out
}

func parseAPISpec(o jsonx.Object) apiSpec {
	return apiSpec{
		Domain: specString(o, "domain"), Region: specString(o, "region"), DNSProvider: specString(o, "dns_provider"), DNSZone: specString(o, "dns_zone"),
		DNSToken: parseSecretRef(specObject(o, "dns_token")), Routes: parseRoutes(o),
	}
}
