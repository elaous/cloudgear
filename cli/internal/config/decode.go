package config

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"

	"github.com/elaous/cloudgear/cli/internal/jsonx"
	"github.com/elaous/cloudgear/cli/internal/prototxt"
)

var repeated = map[string]bool{
	"resource": true, "function": true, "function.route": true, "function.permission": true,
	"function.permission.action": true, "function.env": true, "invoker": true, "certificate": true,
	"cdn": true, "resource.options": true, "function.options": true, "function.schedule": true,
	"function.secret": true, "function.event": true, "function.policy": true,
	"function.query_schedule": true, "function.query_schedule.query": true, "function.include": true,
	"certificate.options": true, "api.options": true, "cdn.options": true, "api.attached": true,
	"api.attached.behavior": true, "cdn.attached": true, "cdn.attached.behavior": true,
	"mailer": true, "mailer.options": true, "dns_zone": true,
}

// Read decodes a config without validating names, so ${NAME} may remain.
func Read(text string) (*Config, error) {
	return read(text, &decoder{lenient: true})
}

func read(text string, d *decoder) (*Config, error) {
	raw, err := prototxt.ParseRepeated(text, repeated)
	if err != nil {
		return nil, err
	}
	cfg := d.config(message{raw})
	if d.err != nil {
		return nil, d.err
	}
	return cfg, nil
}

// Decode parses and validates a config exactly as decodeConfig does.
func Decode(text string) (*Config, error) {
	cfg, err := read(text, &decoder{})
	if err != nil {
		return nil, err
	}
	for _, r := range cfg.Resource {
		if r.Type == "@aws.S3" {
			if err := assertS3BucketName(r.PhysicalName); err != nil {
				return nil, err
			}
		}
	}
	for _, f := range cfg.Function {
		if f.Architecture != "" && f.Architecture != "x86_64" && f.Architecture != "arm64" {
			return nil, fmt.Errorf("cloudgear config: function \"%s\": architecture must be x86_64 or arm64, got \"%s\"", f.Name, f.Architecture)
		}
		if f.Handler != "" && !f.Bundle.Archive {
			return nil, fmt.Errorf("cloudgear config: function \"%s\": handler only applies to an archive bundle; a script bundle is index.handler", f.Name)
		}
		if f.Bundle.Archive && len(f.Include) > 0 {
			return nil, fmt.Errorf("cloudgear config: function \"%s\": an archive bundle is uploaded as it is, so it cannot have include", f.Name)
		}
		if f.Bundle.Archive && f.Handler == "" {
			return nil, fmt.Errorf("cloudgear config: function \"%s\": an archive bundle needs a handler", f.Name)
		}
	}
	return cfg, nil
}

type message struct{ m prototxt.Message }

func (m message) all(name string) []prototxt.Value {
	var out []prototxt.Value
	for _, f := range m.m {
		if f.Name == name {
			out = append(out, f.Value)
		}
	}
	return out
}

func (m message) get(name string) (prototxt.Value, bool) {
	vs := m.all(name)
	if len(vs) == 0 {
		return nil, false
	}
	return vs[0], true
}

func (m message) subs(name string) []message {
	var out []message
	for _, v := range m.all(name) {
		if sub, ok := v.(prototxt.Message); ok {
			out = append(out, message{sub})
		} else {
			out = append(out, message{})
		}
	}
	return out
}

// sub returns a nested message. A truthy scalar acts as a message without fields, as in
// JavaScript, so reading a required field from it fails.
func (m message) sub(name string) (message, bool) {
	v, ok := m.get(name)
	if !ok {
		return message{}, false
	}
	if sub, ok := v.(prototxt.Message); ok {
		return message{sub}, true
	}
	return message{}, truthy(v)
}

func truthy(v prototxt.Value) bool {
	switch x := v.(type) {
	case prototxt.String:
		return x != ""
	case prototxt.Number:
		f, err := strconv.ParseFloat(string(x), 64)
		return err != nil || (f != 0 && f == f)
	case prototxt.Bool:
		return bool(x)
	}
	return true
}

// optT is the text of a field the TypeScript reader tests for truthiness; falsy means absent.
func (m message) optT(name string) string {
	if v, ok := m.get(name); ok && truthy(v) {
		return text(v)
	}
	return ""
}

// text mirrors JavaScript String(value).
func text(v prototxt.Value) string {
	switch x := v.(type) {
	case prototxt.String:
		return string(x)
	case prototxt.Number:
		return jsonx.FormatNumber(string(x))
	case prototxt.Bool:
		return strconv.FormatBool(bool(x))
	}
	return "[object Object]"
}

// opt is String(m[name] ?? "") with a truthiness test: empty means absent.
func (m message) opt(name string) string {
	if v, ok := m.get(name); ok {
		return text(v)
	}
	return ""
}

func (m message) isTrue(name string) bool {
	v, ok := m.get(name)
	b, isBool := v.(prototxt.Bool)
	return ok && isBool && bool(b)
}

func (m message) number(name string, fallback int) int {
	v, ok := m.get(name)
	if !ok {
		return fallback
	}
	f, err := strconv.ParseFloat(text(v), 64)
	if err != nil {
		return 0
	}
	return int(f)
}

type decoder struct {
	err error
	// lenient skips checks that a ${NAME} would fail.
	lenient bool
}

func (d *decoder) fail(format string, args ...any) {
	if d.err == nil {
		d.err = fmt.Errorf(format, args...)
	}
}

func (d *decoder) str(m message, name string) string {
	v, ok := m.get(name)
	s, isString := v.(prototxt.String)
	if !ok || !isString {
		d.fail("cloudgear config: missing string field \"%s\"", name)
		return ""
	}
	return string(s)
}

func (d *decoder) strs(m message, name string) []string {
	var out []string
	for _, v := range m.all(name) {
		out = append(out, text(v))
	}
	return out
}

func options(entries []message, d *decoder) []KV {
	var out []KV
	for _, e := range entries {
		key, value := d.str(e, "key"), e.opt("value")
		replaced := false
		for i := range out {
			if out[i].Key == key {
				out[i].Value, replaced = value, true
			}
		}
		if !replaced {
			out = append(out, KV{key, value})
		}
	}
	return out
}

func (d *decoder) config(raw message) *Config {
	cfg := &Config{
		Project:       d.str(raw, "project"),
		Provider:      d.str(raw, "provider"),
		Invoker:       d.strs(raw, "invoker"),
		Authenticated: "iam",
		Region:        raw.optT("region"),
	}
	if v, ok := raw.get("authenticated"); ok && text(v) == "none" {
		cfg.Authenticated = "none"
	}
	for _, c := range raw.subs("certificate") {
		dns, _ := c.sub("dns")
		cert := Certificate{
			Provider: "aws",
			Domain:   d.str(c, "domain"),
			DNS:      DNS{Provider: d.str(dns, "provider"), Domain: d.str(dns, "domain"), Zone: d.str(dns, "zone")},
		}
		if v, ok := c.get("provider"); ok {
			cert.Provider = text(v)
		}
		if tok, ok := dns.sub("token"); ok {
			ref := d.secretRef(tok)
			cert.DNS.Token = &ref
		}
		if u := c.optT("usage"); u == "cdn" || u == "api" {
			cert.Usage = u
		}
		cert.Region = c.optT("region")
		cert.Options = options(c.subs("options"), d)
		cfg.Certificate = append(cfg.Certificate, cert)
	}
	for _, c := range raw.subs("cdn") {
		cfg.CDN = append(cfg.CDN, CDN{
			Provider:    d.str(c, "provider"),
			Domain:      d.str(c, "domain"),
			Bucket:      d.str(c, "bucket"),
			Path:        c.opt("path"),
			Certificate: c.optT("certificate"),
			Options:     options(c.subs("options"), d),
			Attached:    d.attached(c),
		})
	}
	if api, ok := raw.sub("api"); ok {
		a := &API{
			Provider:    d.str(api, "provider"),
			Domain:      d.str(api, "domain"),
			Certificate: api.optT("certificate"),
			Options:     options(api.subs("options"), d),
			Attached:    d.attached(api),
		}
		if api.opt("via") == "cloudfront" {
			a.Via = "cloudfront"
		}
		a.MethodRouting = api.isTrue("method_routing")
		cfg.API = a
	}
	for _, m := range raw.subs("mailer") {
		dns, _ := m.sub("dns")
		mailer := Mailer{
			Provider:          "aws",
			Domain:            d.str(m, "domain"),
			DNS:               DNS{Provider: d.str(dns, "provider"), Domain: d.str(dns, "domain"), Zone: d.str(dns, "zone")},
			From:              d.str(m, "from"),
			Region:            m.optT("region"),
			MailFromSubdomain: m.optT("mail_from_subdomain"),
			DmarcPolicy:       m.optT("dmarc_policy"),
			ConfigurationSet:  m.optT("configuration_set"),
		}
		if v, ok := m.get("provider"); ok {
			mailer.Provider = text(v)
		}
		if tok, ok := dns.sub("token"); ok {
			ref := d.secretRef(tok)
			mailer.DNS.Token = &ref
		}
		mailer.Options = options(m.subs("options"), d)
		cfg.Mailer = append(cfg.Mailer, mailer)
	}
	for _, z := range raw.subs("dns_zone") {
		cfg.DNSZone = append(cfg.DNSZone, DNSZone{Provider: d.str(z, "provider"), Name: d.str(z, "name")})
	}
	for _, r := range raw.subs("resource") {
		cfg.Resource = append(cfg.Resource, Resource{
			Name:         d.str(r, "name"),
			Type:         d.str(r, "type"),
			PhysicalName: d.str(r, "physical_name"),
			Dry:          r.isTrue("dry"),
			Source:       r.opt("source"),
			Region:       r.optT("region"),
			Options:      options(r.subs("options"), d),
		})
	}
	for _, f := range raw.subs("function") {
		cfg.Function = append(cfg.Function, d.function(f))
	}
	return cfg
}

// function reads fields in the order decodeConfig does, so the first error is the same.
func (d *decoder) function(f message) Function {
	src, _ := f.sub("source")
	bundle, _ := f.sub("bundle")
	fn := Function{
		Name:         d.str(f, "name"),
		Type:         d.str(f, "type"),
		PhysicalName: d.str(f, "physical_name"),
		Runtime:      d.str(f, "runtime"),
		MemoryMB:     f.number("memory_mb", 128),
		TimeoutS:     f.number("timeout_s", 10),
		Source:       Source{File: d.str(src, "file"), Export: d.str(src, "export"), Member: src.opt("member"), InputType: src.opt("input_type")},
	}
	for _, r := range f.subs("route") {
		fn.Route = append(fn.Route, Route{Method: d.str(r, "method"), Path: d.str(r, "path"), Name: r.opt("name")})
	}
	fn.Bundle = Bundle{Path: d.str(bundle, "path"), SHA256: d.str(bundle, "sha256"), Archive: bundle.isTrue("archive")}
	fn.Handler = f.optT("handler")
	fn.Architecture = f.optT("architecture")
	for _, p := range f.subs("permission") {
		fn.Permission = append(fn.Permission, Permission{Resource: d.str(p, "resource"), Path: p.opt("path"), Action: d.strs(p, "action")})
	}
	for _, e := range f.subs("env") {
		if _, ok := e.get("value_from"); ok {
			fn.Env = append(fn.Env, Env{Key: d.str(e, "key"), ValueFrom: d.str(e, "value_from"), Output: e.optT("output"), FromEntry: true})
		} else {
			fn.Env = append(fn.Env, Env{Key: d.str(e, "key"), Value: e.opt("value")})
		}
	}
	fn.ReservedConcurrency = f.number("reserved_concurrency", 0)
	fn.Schedule = d.strs(f, "schedule")
	fn.Include = d.strs(f, "include")
	fn.PassRequest = f.isTrue("pass_request")
	fn.OpenURL = f.isTrue("open_url")
	if v := f.opt("response_arg"); v == "helper" || v == "writer" {
		fn.ResponseArg = v
	}
	for _, s := range f.subs("secret") {
		fn.Secret = append(fn.Secret, SecretBinding{SecretRef: d.secretRef(s), Env: s.opt("env"), All: s.isTrue("all")})
	}
	for _, q := range f.subs("query_schedule") {
		fn.QuerySchedule = append(fn.QuerySchedule, QuerySchedule{Cron: d.str(q, "cron"), Query: options(q.subs("query"), d)})
	}
	for _, p := range f.subs("policy") {
		fn.Policy = append(fn.Policy, Policy{Name: d.str(p, "name"), Document: d.str(p, "document")})
	}
	for _, e := range f.subs("event") {
		fn.Event = append(fn.Event, EventTrigger{Bus: d.str(e, "bus"), Type: d.str(e, "type"), Source: e.optT("source")})
	}
	fn.Options = options(f.subs("options"), d)
	return fn
}

func (d *decoder) secretRef(raw message) SecretRef {
	service := "ssm"
	if v, ok := raw.get("service"); ok {
		service = text(v)
	}
	if service != "ssm" && service != "secretsmanager" {
		d.fail("cloudgear config: unknown secret service \"%s\"", service)
		return SecretRef{}
	}
	path := d.str(raw, "path")
	if d.lenient {
		provider := "aws"
		if v, ok := raw.get("provider"); ok {
			provider = text(v)
		}
		return SecretRef{Provider: provider, Service: service, Region: raw.optT("region"), KMSKey: raw.optT("kms_key"), Path: strings.TrimRight(path, "/"), Name: raw.opt("name")}
	}
	prefix, all, err := parseSecretPath(path)
	if err != nil {
		d.fail("%s", err)
		return SecretRef{}
	}
	if all {
		d.fail("cloudgear config: secret path \"%s\" must not end in /*", path)
		return SecretRef{}
	}
	name := raw.opt("name")
	if name != "" {
		if err := assertSecretName(name); err != nil {
			d.fail("%s", err)
			return SecretRef{}
		}
	}
	region := raw.optT("region")
	if region != "" && !secretRegion.MatchString(region) {
		d.fail("cloudgear config: invalid secret region \"%s\"", region)
		return SecretRef{}
	}
	provider := "aws"
	if v, ok := raw.get("provider"); ok {
		provider = text(v)
	}
	return SecretRef{Provider: provider, Service: service, Region: region, KMSKey: raw.optT("kms_key"), Path: prefix, Name: name}
}

func jsonObject(raw string) (map[string]any, error) {
	var v any
	if err := json.Unmarshal([]byte(raw), &v); err != nil {
		return nil, err
	}
	obj, ok := v.(map[string]any)
	if !ok {
		return nil, fmt.Errorf("not an object")
	}
	return obj, nil
}

func (d *decoder) attached(owner message) []AttachedOrigin {
	var out []AttachedOrigin
	for _, item := range owner.subs("attached") {
		id := d.str(item, "id")
		origin := item.opt("origin")
		parsed, err := jsonObject(origin)
		if err != nil {
			d.fail("cloudgear config: attached origin \"%s\": origin is not a JSON object (%s)", id, err)
			return nil
		}
		if parsed["Id"] != id {
			d.fail("cloudgear config: attached origin \"%s\": its origin JSON has another Id", id)
			return nil
		}
		ao := AttachedOrigin{ID: id, Origin: origin}
		for _, b := range item.subs("behavior") {
			pattern := d.str(b, "path_pattern")
			body := b.opt("behavior")
			obj, err := jsonObject(body)
			if err != nil {
				d.fail("cloudgear config: attached origin \"%s\": behavior \"%s\" is not a JSON object (%s)", id, pattern, err)
				return nil
			}
			if obj["PathPattern"] != pattern {
				d.fail("cloudgear config: attached origin \"%s\": behavior \"%s\" has another PathPattern in its JSON", id, pattern)
				return nil
			}
			if obj["TargetOriginId"] != id {
				d.fail("cloudgear config: attached origin \"%s\": behavior \"%s\" targets another origin", id, pattern)
				return nil
			}
			ab := AttachedBehavior{PathPattern: pattern, Behavior: body}
			if _, ok := b.get("position"); ok {
				p := b.number("position", 0)
				ab.Position = &p
			}
			ao.Behavior = append(ao.Behavior, ab)
		}
		out = append(out, ao)
	}
	return out
}
