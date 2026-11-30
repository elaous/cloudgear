// Package generate turns an analyzed setup into cloudgear.prototxt, as src/generate.ts does.
package generate

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"github.com/elaous/cloudgear/cli/internal/analyze"
	"github.com/elaous/cloudgear/cli/internal/analyze/tsfront"
	"github.com/elaous/cloudgear/cli/internal/config"
	"github.com/elaous/cloudgear/cli/internal/prototxt"
)

type Options struct {
	Entry      string
	ConfigPath string
	BuildDir   string
	// Project overrides the project name; nil derives it from package.json or the directory.
	Project  *string
	Invokers []string
	// ReservedConcurrency is the function-level reserved concurrency; 0 means none.
	ReservedConcurrency int
	Env                 map[string]string
	// Bundle builds one function and returns the bundle file and its SHA-256. It is required: the Go port does not
	// bundle itself.
	Bundle func(name, outDir string, trustContext bool) (file, sha256 string, err error)
}

type Result struct {
	Config   prototxt.Message
	Warnings []string
	// Notices are what the Go analyzer adds to the TypeScript one: places it could not follow.
	Notices []string
}

var invokerPattern = regexp.MustCompile(`^(\d{12}|arn:aws[a-z-]*:iam::\d{12}:(root|(user|role)/.+))$`)

func projectName(dir string) (string, error) {
	if raw, err := os.ReadFile(filepath.Join(dir, "package.json")); err == nil {
		var pkg struct {
			Name any `json:"name"`
		}
		if err := json.Unmarshal(raw, &pkg); err != nil {
			return "", &analyze.Unsupported{What: "an unreadable package.json (the TypeScript reports the parser's error)"}
		}
		if name, ok := pkg.Name.(string); ok && name != "" {
			return name, nil
		}
	}
	return filepath.Base(dir), nil
}

func str(name, value string) prototxt.Field {
	return prototxt.Field{Name: name, Value: prototxt.String(value)}
}

func num(name string, value int) prototxt.Field {
	return prototxt.Field{Name: name, Value: prototxt.Number(fmt.Sprint(value))}
}

func msg(name string, fields ...prototxt.Field) prototxt.Field {
	return prototxt.Field{Name: name, Value: prototxt.Message(fields)}
}

// Generate analyzes the setup and builds its config.
func Generate(p *tsfront.Project, root string, opts Options) (*Result, error) {
	entry, err := filepath.Abs(opts.Entry)
	if err != nil {
		return nil, err
	}
	a := &analyze.Analyzer{P: p, Root: root, Env: opts.Env}
	model, err := a.Analyze(entry)
	if err != nil {
		return nil, err
	}
	if model.Provider != "aws" {
		return nil, &analyze.Unsupported{What: fmt.Sprintf("provider %q", model.Provider)}
	}
	if opts.Bundle == nil {
		return nil, &analyze.Unsupported{What: "bundling"}
	}
	var project string
	if opts.Project != nil {
		project = *opts.Project
	} else if project, err = projectName(filepath.Dir(entry)); err != nil {
		return nil, err
	}
	project = sanitizeProject(project)
	configDir := filepath.Dir(opts.ConfigPath)
	fromConfig := func(file string) string {
		abs := file
		if !filepath.IsAbs(abs) {
			abs = filepath.Join(root, file)
		}
		rel, err := filepath.Rel(configDir, abs)
		if err != nil {
			return file
		}
		return filepath.ToSlash(rel)
	}

	warnings := append([]string{}, model.Warnings...)
	envVars := map[string]string{}
	for _, r := range model.Resources {
		if r.Provider != "aws" {
			return nil, &analyze.Unsupported{What: fmt.Sprintf("a %s BlobStore", r.Provider)}
		}
		envVar := blobEnvVar(r.Name)
		if clash, ok := envVars[envVar]; ok {
			return nil, fmt.Errorf(`BlobStores "%s" and "%s" map to the same env var %s; rename one`, clash, r.Name, envVar)
		}
		envVars[envVar] = r.Name
	}
	physicalNames := map[string]string{}
	for _, fn := range model.Functions {
		physical := fitName(project+"-"+sanitizeName(fn.Name), 64)
		if clash, ok := physicalNames[physical]; ok {
			return nil, fmt.Errorf(`Functions "%s" and "%s" both deploy as "%s"; rename one`, clash, fn.Name, physical)
		}
		physicalNames[physical] = fn.Name
	}
	seen := map[string]bool{}
	var invokers []string
	for _, inv := range opts.Invokers {
		if !seen[inv] {
			seen[inv] = true
			invokers = append(invokers, inv)
		}
	}
	sort.Strings(invokers)
	for _, inv := range invokers {
		if !invokerPattern.MatchString(inv) {
			return nil, fmt.Errorf("Invalid invoker \"%s\"; expected an IAM role/user ARN or a 12-digit account id", inv)
		}
	}
	if opts.ReservedConcurrency < 0 {
		return nil, fmt.Errorf(`Invalid reserved concurrency "%d"; expected a non-negative integer`, opts.ReservedConcurrency)
	}

	config := prototxt.Message{str("project", project), str("provider", model.Provider)}
	for _, r := range model.Resources {
		fields := []prototxt.Field{
			str("name", r.Name),
			str("type", "@aws.S3"),
			str("physical_name", r.Name),
			{Name: "dry", Value: prototxt.Bool(r.Dry)},
			str("source", fmt.Sprintf("%s:%d", fromConfig(r.File), r.Line)),
		}
		if r.HasRegion {
			fields = append(fields, str("region", r.Region))
		}
		fields = append(fields, optionFields(r.Options)...)
		config = append(config, msg("resource", fields...))
	}
	var notices []string
	uses := make([]tsfront.EnvUse, len(model.Functions))
	for i, fn := range model.Functions {
		uses[i] = p.ScanEnvUse(fn.Node)
	}
	for _, name := range model.OptionalEnv {
		read := objectPrototypeNames[name]
		for _, u := range uses {
			if _, ok := u.Variables[name]; ok {
				read = true
			}
		}
		if !read {
			warnings = append(warnings, fmt.Sprintf(`optionalEnv "%s" is not read by any function; check the spelling`, name))
		}
	}
	for index, fn := range model.Functions {
		source := []prototxt.Field{str("file", fromConfig(fn.File)), str("export", fn.ExportName)}
		if fn.Member != "" {
			source = append(source, str("member", fn.Member))
		}
		if fn.HasInput {
			source = append(source, str("input_type", fn.InputType))
		}
		fields := []prototxt.Field{
			str("name", fn.Name),
			str("type", "@aws.Lambda"),
			str("physical_name", fitName(project+"-"+sanitizeName(fn.Name), 64)),
			str("runtime", "nodejs22.x"),
			num("memory_mb", 256),
			num("timeout_s", 10),
			msg("source", source...),
		}
		for _, r := range fn.Routes {
			fields = append(fields, msg("route", str("method", r.Method), str("path", r.Path), str("name", r.Name)))
		}
		file, sum, err := opts.Bundle(fn.Name, opts.BuildDir, model.Provider == "aws" && model.Authenticated == "iam" && model.API == nil)
		if err != nil {
			return nil, err
		}
		fields = append(fields, msg("bundle", str("path", fromConfig(file)), str("sha256", sum)))
		var used []analyze.Use
		var usedResources []string
		for _, u := range fn.Uses {
			if len(u.Accesses) == 0 {
				continue
			}
			used = append(used, u)
			seen := false
			for _, r := range usedResources {
				if r == u.Resource {
					seen = true
				}
			}
			if !seen {
				usedResources = append(usedResources, u.Resource)
			}
		}
		for _, u := range used {
			actions := map[string]bool{}
			for _, access := range u.Accesses {
				for _, action := range s3Actions[access] {
					actions[action] = true
				}
			}
			var sorted []string
			for action := range actions {
				sorted = append(sorted, action)
			}
			sort.Strings(sorted)
			permission := []prototxt.Field{str("resource", u.Resource), str("path", u.Path)}
			for _, action := range sorted {
				permission = append(permission, str("action", action))
			}
			fields = append(fields, msg("permission", permission...))
		}
		for _, r := range usedResources {
			fields = append(fields, msg("env", str("key", blobEnvVar(r)), str("value_from", r)))
		}
		fields = append(fields, num("reserved_concurrency", opts.ReservedConcurrency))
		fields = append(fields, optionFields(model.FunctionOptions)...)
		config = append(config, msg("function", fields...))

		use := uses[index]
		for name := range use.Variables {
			if !dotenvName.MatchString(name) {
				return nil, &analyze.Unsupported{What: fmt.Sprintf("the environment variable %q, which local.env cannot hold", name)}
			}
		}
		if len(use.Dynamic) > 0 {
			warnings = append(warnings, fmt.Sprintf(`%s: "%s" reads the environment in ways that cannot be listed (%s); those variables are not checked`, fn.File, fn.Name, strings.Join(use.Dynamic, ", ")))
		}
		for _, u := range use.Unresolved {
			notices = append(notices, fmt.Sprintf(`%s: "%s": could not follow %s, so an environment variable may be missed`, fn.File, fn.Name, u))
		}
	}
	for _, inv := range invokers {
		config = append(config, str("invoker", inv))
	}
	config = append(config, str("authenticated", model.Authenticated))
	if model.Region != "" {
		config = append(config, str("region", model.Region))
	}
	edge, err := edgeFields(model, opts.ConfigPath)
	if err != nil {
		return nil, err
	}
	if err := validateOptions(model); err != nil {
		return nil, err
	}
	config = append(config, edge...)
	return &Result{Config: config, Warnings: dedupe(warnings), Notices: dedupe(notices)}, nil
}

// s3Actions maps a store access to the IAM actions it needs.
var s3Actions = map[string][]string{
	"read":   {"s3:GetObject", "s3:ListBucket"},
	"write":  {"s3:PutObject"},
	"delete": {"s3:DeleteObject"},
	"list":   {"s3:ListBucket"},
}

var nonAlnum = regexp.MustCompile(`[^A-Z0-9]`)

// dotenvName is what a line of a dotenv file can name; the TypeScript warns about the others.
var dotenvName = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)

// blobEnvVar is the variable that tells a function where a store is.
func blobEnvVar(name string) string {
	return "CLOUDGEAR_BLOB_" + nonAlnum.ReplaceAllString(strings.ToUpper(name), "_")
}

func dedupe(in []string) []string {
	seen := map[string]bool{}
	var out []string
	for _, s := range in {
		if !seen[s] {
			seen[s] = true
			out = append(out, s)
		}
	}
	return out
}

// Header is the comment block `cloudgear generate` writes above a config.
var Header = []string{
	"proto-file: cloudgear/config/v1/config.proto",
	"proto-message: cloudgear.config.v1.Config",
	"Generated by `cloudgear generate`. Do not edit by hand.",
}

// edgeFields is the certificate, cdn and api part of the config.
func edgeFields(model *analyze.Model, configPath string) ([]prototxt.Field, error) {
	var fields []prototxt.Field
	declined := func([]analyze.Option) error { return nil }
	for _, c := range model.Certificates {
		if err := declined(c.Options); err != nil {
			return nil, err
		}
		cert := []prototxt.Field{
			str("provider", c.Provider),
			str("domain", c.Domain),
			msg("dns", str("provider", c.DNS.Provider), str("domain", c.DNS.Domain), str("zone", c.DNS.Zone)),
		}
		if c.Usage != "" {
			cert = append(cert, str("usage", c.Usage))
		}
		if c.Region != "" {
			cert = append(cert, str("region", c.Region))
		}
		cert = append(cert, optionFields(c.Options)...)
		fields = append(fields, msg("certificate", cert...))
	}
	for _, c := range model.CDNs {
		if err := declined(c.Options); err != nil {
			return nil, err
		}
		cdn := []prototxt.Field{str("provider", c.Provider), str("domain", c.Domain)}
		if c.Certificate != c.Domain {
			cdn = append(cdn, str("certificate", c.Certificate))
		}
		cdn = append(cdn, str("bucket", c.Bucket), str("path", c.Path))
		cdn = append(cdn, optionFields(c.Options)...)
		fields = append(fields, msg("cdn", cdn...))
	}
	if api := model.API; api != nil {
		if err := declined(api.Options); err != nil {
			return nil, err
		}
		fs := []prototxt.Field{str("provider", api.Provider), str("domain", api.Domain)}
		if api.Certificate != "" {
			fs = append(fs, str("certificate", api.Certificate))
		}
		if api.Via != "" {
			fs = append(fs, str("via", api.Via))
		}
		if api.MethodRouting {
			fs = append(fs, prototxt.Field{Name: "method_routing", Value: prototxt.Bool(true)})
		}
		fs = append(fs, optionFields(api.Options)...)
		fields = append(fields, msg("api", fs...))
	}
	if previousHasAttached(configPath) {
		return nil, &analyze.Unsupported{What: "attached origins kept from a previous config"}
	}
	return fields, nil
}

// previousHasAttached reports whether the config already on disk carries attached origins.
func previousHasAttached(configPath string) bool {
	raw, err := os.ReadFile(configPath)
	if err != nil {
		return false
	}
	old, err := config.Decode(string(raw))
	if err != nil {
		return false
	}
	for _, c := range old.CDN {
		if len(c.Attached) > 0 {
			return true
		}
	}
	return old.API != nil && len(old.API.Attached) > 0
}

// objectPrototypeNames are what the TypeScript's `name in variables` finds on any plain object.
var objectPrototypeNames = map[string]bool{
	"constructor": true, "hasOwnProperty": true, "isPrototypeOf": true, "propertyIsEnumerable": true, "toLocaleString": true,
	"toString": true, "valueOf": true, "__proto__": true, "__defineGetter__": true, "__defineSetter__": true,
	"__lookupGetter__": true, "__lookupSetter__": true,
}
