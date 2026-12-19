// Package generate turns an analyzed setup into cloudgear.prototxt.
package generate

import (
	"fmt"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"github.com/elaous/cloudgear/cli/internal/analyze"
	"github.com/elaous/cloudgear/cli/internal/analyze/tsfront"
	"github.com/elaous/cloudgear/cli/internal/config"
	"github.com/elaous/cloudgear/cli/internal/graph"
	"github.com/elaous/cloudgear/cli/internal/jsonx"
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
	ReservedConcurrency float64
	Env                 map[string]string
	// Build runs a site build command from the project root; nil leaves site build commands unrun.
	Build func(command, dir string) error
	// BuildArtifact builds a Go artifact before it is read; nil leaves it as it is.
	BuildArtifact func(analyze.ArtifactBuild) error
	// Bundle builds one function and returns the bundle file and its SHA-256. It is required: the Go port does not
	// bundle itself.
	Bundle func(name, outDir string, spec BundleSpec) (file, sha256 string, err error)
}

// BundleSpec is what the bundle of a function depends on besides its code.
type BundleSpec struct {
	// SourceFile, ExportName, Member and Routes say which function to bundle.
	SourceFile   string
	ExportName   string
	Member       string
	Routes       []analyze.Route
	Provider     string
	TrustContext bool
	// Secrets are the bindings filled into the environment when the function starts.
	Secrets []analyze.SecretBinding
	// Include, PassRequest and ResponseKind are the route settings that change what is packaged.
	Include      []analyze.IncludeFile
	PassRequest  bool
	ResponseKind string
	// JWT is set when the router verifies tokens; Anonymous says this function's routes are all public.
	JWT       *analyze.JwtSettings
	Anonymous bool
}

type Result struct {
	Config   prototxt.Message
	Warnings []string
	// Notices are what the Go analyzer adds to the TypeScript one: places it could not follow.
	Notices []string
	// Env says where each variable the functions read comes from.
	Env   EnvReport
	Graph graph.Graph

	raw       []string
	trackedAt int
}

// WarningsWith is Warnings with the local env file's skipped-names warning in the place the TypeScript puts it: after
// everything but the tracked env file warnings.
func (r *Result) WarningsWith(skipped string) []string {
	if skipped == "" {
		return r.Warnings
	}
	list := append(append(append([]string{}, r.raw[:r.trackedAt]...), skipped), r.raw[r.trackedAt:]...)
	return dedupe(list)
}

var invokerPattern = regexp.MustCompile(`^(\d{12}|arn:aws[a-z-]*:iam::\d{12}:(root|(user|role)/.+))$`)

func projectName(fe analyze.Frontend, dir string) (string, error) {
	name, err := fe.ProjectName(dir)
	if err != nil {
		return "", err
	}
	if name == "" {
		return filepath.Base(dir), nil
	}
	return name, nil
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
	return GenerateWith(analyze.NewTypeScript(p), root, opts)
}

// GenerateWith is Generate for the given language front end.
func GenerateWith(fe analyze.Frontend, root string, opts Options) (*Result, error) {
	res, err := generateWith(fe, root, opts)
	if err != nil {
		if shown := analyze.ShowEnvReferences(err.Error()); shown != err.Error() {
			return nil, shownError{shown, err}
		}
		return nil, err
	}
	for i, w := range res.Warnings {
		res.Warnings[i] = analyze.ShowEnvReferences(w)
	}
	for i, n := range res.Notices {
		res.Notices[i] = analyze.ShowEnvReferences(n)
	}
	return res, nil
}

// shownError is an error whose text has its env reference markers rendered, keeping the cause for errors.As.
type shownError struct {
	text  string
	cause error
}

func (e shownError) Error() string { return e.text }
func (e shownError) Unwrap() error { return e.cause }

func generateWith(fe analyze.Frontend, root string, opts Options) (*Result, error) {
	entry, err := filepath.Abs(opts.Entry)
	if err != nil {
		return nil, err
	}
	model, err := fe.Analyze(analyze.Input{Root: root, Entry: entry, Env: opts.Env, Build: opts.Build, BuildArtifact: opts.BuildArtifact})
	if err != nil {
		return nil, err
	}
	prof := profiles[model.Provider]
	if prof == nil {
		return nil, &analyze.Unsupported{What: fmt.Sprintf("provider %q", model.Provider)}
	}
	if model.Provider != "aws" && (len(model.Buses) > 0 || len(model.Registries) > 0 || len(model.Caches) > 0 || len(model.Instances) > 0 || len(model.Streams) > 0 || len(model.Tables) > 0 || hasAwsDatabase(model)) {
		return nil, &analyze.Unsupported{What: fmt.Sprintf("a %s router with resources it cannot host", model.Provider)}
	}
	if opts.Bundle == nil {
		return nil, &analyze.Unsupported{What: "bundling"}
	}
	var project string
	if opts.Project != nil {
		project = *opts.Project
	} else if project, err = projectName(fe, filepath.Dir(entry)); err != nil {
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
	for _, fn := range model.Functions {
		if len(fn.Schedules) > 0 && model.Provider != "aws" {
			return nil, fmt.Errorf(`Provider "%s" does not support schedules yet`, model.Provider)
		}
	}
	storeProvider := map[string]string{}
	for _, r := range model.Resources {
		if profiles[r.Provider] == nil {
			return nil, &analyze.Unsupported{What: fmt.Sprintf("a %s BlobStore", r.Provider)}
		}
		storeProvider[r.Name] = r.Provider
	}
	for _, fn := range model.Functions {
		for _, u := range fn.Uses {
			if sp, ok := storeProvider[u.Resource]; ok && sp != model.Provider {
				warnings = append(warnings, fmt.Sprintf(`%s: "%s" (%s) uses BlobStore "%s" (%s); cross-provider access is not provisioned yet, so the function gets no credentials for it`, fn.File, fn.Name, model.Provider, u.Resource, sp))
			}
		}
	}
	envVars := map[string]string{}
	for _, r := range model.Resources {
		envVar := blobEnvVar(r.Name)
		if clash, ok := envVars[envVar]; ok {
			return nil, fmt.Errorf(`BlobStores "%s" and "%s" map to the same env var %s; rename one`, clash, r.Name, envVar)
		}
		envVars[envVar] = r.Name
	}
	tableEnvs := map[string]string{}
	tablePhysical := map[string]string{}
	for _, tb := range model.Tables {
		if tb.Region != "" && tb.Region != model.Region {
			return nil, fmt.Errorf(`%s:%d: Table "%s" sets region "%s", but its tables deploy in the router region "%s"; remove the option or match the router`, tb.File, tb.Line, tb.Name, tb.Region, model.Region)
		}
		env := tableEnvVar(tb.Name)
		if clash, ok := tableEnvs[env]; ok {
			return nil, fmt.Errorf(`Tables "%s" and "%s" map to the same env var %s; rename one`, clash, tb.Name, env)
		}
		tableEnvs[env] = tb.Name
		physical := tablePhysicalName(project, tb.Name)
		if len(physical) > 255 {
			return nil, fmt.Errorf(`Table "%s" deploys as "%s", which is over 255 characters; shorten the project or table name`, tb.Name, physical)
		}
		if same, ok := tablePhysical[physical]; ok {
			return nil, fmt.Errorf(`Tables "%s" and "%s" both deploy as "%s"; rename one`, same, tb.Name, physical)
		}
		tablePhysical[physical] = tb.Name
	}
	cacheEnvs := map[string]string{}
	cacheIDs := map[string]string{}
	for _, c := range model.Caches {
		env := cacheEnvVar(c.Name)
		if clash, ok := cacheEnvs[env]; ok {
			return nil, fmt.Errorf(`Caches "%s" and "%s" map to the same env var %s; rename one`, clash, c.Name, env)
		}
		cacheEnvs[env] = c.Name
		id := cacheID(project, c.Name)
		if same, ok := cacheIDs[id]; ok {
			return nil, fmt.Errorf(`Caches "%s" and "%s" both deploy as "%s"; rename one`, same, c.Name, id)
		}
		cacheIDs[id] = c.Name
	}
	instanceNames := map[string]string{}
	for _, in := range model.Instances {
		physical := fitName(project+"-"+sanitizeName(in.Name), 128)
		if clash, ok := instanceNames[physical]; ok {
			return nil, fmt.Errorf(`Instances "%s" and "%s" both deploy as "%s"; rename one`, clash, in.Name, physical)
		}
		instanceNames[physical] = in.Name
	}
	physicalNames := map[string]string{}
	for _, fn := range model.Functions {
		physical := functionPhysicalName(model.Provider, project, fn.Name)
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
	if r := opts.ReservedConcurrency; math.IsNaN(r) || math.IsInf(r, 0) || r != math.Trunc(r) || r < 0 {
		return nil, fmt.Errorf(`Invalid reserved concurrency "%s"; expected a non-negative integer`, jsonx.FormatFloat(r))
	}

	busPhysical := map[string]string{}
	busEnv := map[string]string{}
	for _, bus := range model.Buses {
		physical := "default"
		if bus.Name != "default" {
			physical = fitName(project+"-"+sanitizeName(bus.Name), 64)
		}
		if clash, ok := busPhysical[physical]; ok {
			return nil, fmt.Errorf(`EventBus "%s" and "%s" both deploy as "%s"; rename one`, clash, bus.Name, physical)
		}
		busPhysical[physical] = bus.Name
		if clash, ok := busEnv[eventBusEnvVar(bus.Name)]; ok {
			return nil, fmt.Errorf(`EventBus "%s" and "%s" map to the same env var %s; rename one`, clash, bus.Name, eventBusEnvVar(bus.Name))
		}
		busEnv[eventBusEnvVar(bus.Name)] = bus.Name
	}
	for _, fn := range model.Functions {
		buses := map[string]bool{}
		for _, e := range fn.Events {
			buses[e.Bus] = true
		}
		var ordered []string
		for _, e := range fn.Events {
			published := false
			for _, p := range fn.Publishes {
				if p == e.Bus {
					published = true
				}
			}
			if published && buses[e.Bus] {
				buses[e.Bus] = false
				ordered = append(ordered, e.Bus)
			}
		}
		for _, bus := range ordered {
			warnings = append(warnings, fmt.Sprintf(`%s: "%s" runs on events of bus "%s" and publishes to it; make sure it never publishes the event type it handles, or it will run forever`, fn.File, fn.Name, bus))
		}
	}

	config := prototxt.Message{str("project", project), str("provider", model.Provider)}
	for _, r := range model.Resources {
		fields := []prototxt.Field{
			str("name", r.Name),
			str("type", profiles[r.Provider].blobType),
			str("physical_name", r.Name),
			{Name: "dry", Value: prototxt.Bool(r.Dry)},
			str("source", fmt.Sprintf("%s:%d", fromConfig(r.File), r.Line)),
		}
		if r.HasRegion {
			fields = append(fields, str("region", r.Region))
		}
		resourceOptions := r.Options
		if r.SiteDir != "" {
			resourceOptions = append(append([]analyze.Option{}, r.Options...), analyze.Option{Key: "site_dir", Value: fromConfig(r.SiteDir)})
		}
		fields = append(fields, optionFields(resourceOptions)...)
		config = append(config, msg("resource", fields...))
	}
	for _, bus := range model.Buses {
		physical := "default"
		if bus.Name != "default" {
			physical = fitName(project+"-"+sanitizeName(bus.Name), 64)
		}
		config = append(config, msg("resource",
			str("name", "bus."+bus.Name),
			str("type", "@aws.EventBus"),
			str("physical_name", physical),
			prototxt.Field{Name: "dry", Value: prototxt.Bool(bus.Name == "default")},
			str("source", fmt.Sprintf("%s:%d", fromConfig(bus.File), bus.Line)),
		))
	}
	for _, r := range model.Registries {
		var opts []analyze.Option
		if r.ScanOnPush != "" {
			opts = append(opts, analyze.Option{Key: "scan_on_push", Value: r.ScanOnPush})
		}
		if r.ImmutableTags != "" {
			opts = append(opts, analyze.Option{Key: "immutable_tags", Value: r.ImmutableTags})
		}
		if r.KeepUntaggedDays != "" {
			opts = append(opts, analyze.Option{Key: "keep_untagged_days", Value: r.KeepUntaggedDays})
		}
		if r.AllowDestroy {
			opts = append(opts, analyze.Option{Key: "allow_destroy", Value: "true"})
		}
		config = append(config, resourceMsg("registry."+r.Name, "@aws.ECR", r.Name, r.File, r.Line, fromConfig, opts))
	}
	for _, c := range model.Caches {
		var opts []analyze.Option
		if c.Engine != "" {
			opts = append(opts, analyze.Option{Key: "engine", Value: c.Engine})
		}
		if c.Size != "" {
			opts = append(opts, analyze.Option{Key: "size", Value: c.Size})
		}
		opts = append(opts, c.Network...)
		if c.AllowDestroy {
			opts = append(opts, analyze.Option{Key: "allow_destroy", Value: "true"})
		}
		config = append(config, resourceMsg("cache."+c.Name, "@aws.ElastiCache", cacheID(project, c.Name), c.File, c.Line, fromConfig, opts))
	}
	for _, tb := range model.Tables {
		opts := []analyze.Option{{Key: "partition_key", Value: tb.PartitionKey}}
		if tb.PartitionKeyType != "" {
			opts = append(opts, analyze.Option{Key: "partition_key_type", Value: tb.PartitionKeyType})
		}
		if tb.SortKey != "" {
			opts = append(opts, analyze.Option{Key: "sort_key", Value: tb.SortKey})
		}
		if tb.SortKeyType != "" {
			opts = append(opts, analyze.Option{Key: "sort_key_type", Value: tb.SortKeyType})
		}
		if tb.TTLAttribute != "" {
			opts = append(opts, analyze.Option{Key: "ttl_attribute", Value: tb.TTLAttribute})
		}
		if tb.AllowDestroy {
			opts = append(opts, analyze.Option{Key: "allow_destroy", Value: "true"})
		}
		config = append(config, resourceMsg("table."+tb.Name, "@aws.DynamoDB", tablePhysicalName(project, tb.Name), tb.File, tb.Line, fromConfig, opts))
	}
	for _, in := range model.Instances {
		var opts []analyze.Option
		add := func(key, value string, ok bool) {
			if ok {
				opts = append(opts, analyze.Option{Key: key, Value: value})
			}
		}
		add("size", in.Size, in.Size != "")
		add("image", in.Image, in.Image != "")
		add("disk_gb", in.DiskGB, in.DiskGB != "")
		add("key_name", in.KeyName, in.HasKeyName)
		add("profile", in.Profile, in.HasProfile)
		add("user_data", in.UserData, in.HasUserData)
		opts = append(opts, in.Network...)
		add("allow_destroy", "true", in.AllowDestroy)
		config = append(config, resourceMsg("instance."+in.Name, "@aws.EC2", fitName(project+"-"+sanitizeName(in.Name), 128), in.File, in.Line, fromConfig, opts))
	}
	for _, st := range model.Streams {
		var opts []analyze.Option
		if st.Mode != "" {
			opts = append(opts, analyze.Option{Key: "mode", Value: st.Mode})
		}
		if st.Shards != "" {
			opts = append(opts, analyze.Option{Key: "shards", Value: st.Shards})
		}
		if st.RetentionHours != "" {
			opts = append(opts, analyze.Option{Key: "retention_hours", Value: st.RetentionHours})
		}
		if st.AllowDestroy {
			opts = append(opts, analyze.Option{Key: "allow_destroy", Value: "true"})
		}
		config = append(config, resourceMsg("stream."+st.Name, "@aws.Kinesis", st.Name, st.File, st.Line, fromConfig, opts))
	}
	for _, d := range model.Databases {
		if d.Provider == "aws" {
			var opts []analyze.Option
			if d.Postgres != "" {
				opts = append(opts, analyze.Option{Key: "pg_version", Value: d.Postgres})
			}
			if d.Size != "" {
				opts = append(opts, analyze.Option{Key: "size", Value: d.Size})
			}
			opts = append(opts, d.Network...)
			if d.AllowDestroy {
				opts = append(opts, analyze.Option{Key: "allow_destroy", Value: "true"})
			}
			config = append(config, resourceMsg("db."+d.Name, "@aws.RDS", databaseID(project, d.Name), d.File, d.Line, fromConfig, opts))
			continue
		}
		var opts []analyze.Option
		if d.HasRegion {
			opts = append(opts, analyze.Option{Key: "region", Value: d.Region})
		}
		if d.Postgres != "" {
			opts = append(opts, analyze.Option{Key: "pg_version", Value: d.Postgres})
		}
		if d.AllowDestroy {
			opts = append(opts, analyze.Option{Key: "allow_destroy", Value: "true"})
		}
		config = append(config, resourceMsg("db."+d.Name, "@neon.Database", d.Name, d.File, d.Line, fromConfig, opts))
	}
	notices := append([]string{}, model.Notices...)
	uses := make([]analyze.EnvUse, len(model.Functions))
	for i, fn := range model.Functions {
		uses[i] = fe.EnvUse(fn)
	}
	var dynamicWarnings []string
	var report EnvReport
	for index, fn := range model.Functions {
		if model.Provider != "aws" {
			if len(fn.Include) > 0 || fn.PassRequest || fn.ResponseKind != "" {
				return nil, fmt.Errorf(`%s: include, request and response are not supported for provider "%s" yet`, fn.File, model.Provider)
			}
			if len(fn.Events) > 0 || len(fn.Publishes) > 0 {
				return nil, fmt.Errorf(`%s: EventBus is not supported for provider "%s" yet`, fn.File, model.Provider)
			}
			if len(fn.Mails) > 0 {
				return nil, fmt.Errorf(`%s: "%s" uses a Mailer, which sends through SES and needs functions on provider "aws", but the router uses "%s"`, fn.File, fn.Name, model.Provider)
			}
		}
		if fn.Foreign != nil {
			if model.Provider != "aws" && !(model.Provider == "gcp" && fn.Foreign.Runtime != "") {
				return nil, fmt.Errorf(`%s: a foreign handler is a Lambda function and needs provider "aws", but the router uses "%s"`, fn.Foreign.Zip, model.Provider)
			}
			if model.JWT != nil && !fn.Anonymous {
				return nil, fmt.Errorf(`%s: "%s" is a foreign handler on a router that verifies tokens, but it cannot verify them; make its routes { public: true } or verify the token in its code`, fn.Foreign.Zip, fn.Name)
			}
			for _, b := range fn.Secrets {
				if b.Env != "" || b.All {
					return nil, fmt.Errorf(`%s: "%s" is a foreign handler, which has no wrapper that sets secrets as environment variables; read the secret in its code`, fn.Foreign.Zip, fn.Name)
				}
			}
		}
		var includedBytes int64
		for _, f := range fn.Include {
			info, err := os.Stat(f.Abs)
			if err != nil {
				return nil, &analyze.Unsupported{What: "an included file that cannot be read"}
			}
			includedBytes += info.Size()
		}
		if includedBytes > maxIncludedBytes {
			return nil, fmt.Errorf(`%s: the files included in "%s" are %d MB; a function package is limited to 250 MB unzipped`, fn.File, fn.Name, ceilMB(includedBytes))
		}
		if includedBytes > warnIncludedBytes {
			warnings = append(warnings, fmt.Sprintf(`%s: the files included in "%s" are %d MB; a zipped package over 50 MB cannot be uploaded directly`, fn.File, fn.Name, ceilMB(includedBytes)))
		}
		if fn.Foreign == nil {
			if err := checkSecrets(fn, fn.Options, model.Provider, prof.reservedEnv, &warnings); err != nil {
				return nil, err
			}
		}
		source := []prototxt.Field{str("file", fromConfig(fn.File)), str("export", fn.ExportName)}
		if fn.Member != "" {
			source = append(source, str("member", fn.Member))
		}
		if fn.HasInput {
			source = append(source, str("input_type", fn.InputType))
		}
		fields := []prototxt.Field{
			str("name", fn.Name),
			str("type", prof.functionType),
			str("physical_name", functionPhysicalName(model.Provider, project, fn.Name)),
			str("runtime", runtimeOf(prof, fn)),
			num("memory_mb", prof.memoryMB),
			num("timeout_s", prof.timeoutS),
			msg("source", source...),
		}
		for _, r := range fn.Routes {
			fields = append(fields, msg("route", str("method", r.Method), str("path", r.Path), str("name", r.Name)))
		}
		var hydrated []analyze.SecretBinding
		for _, b := range fn.Secrets {
			if b.Env != "" || b.All {
				b.KMSKey = "" // the bundle's bindings carry no key
				hydrated = append(hydrated, b)
			}
		}
		if fn.Foreign != nil {
			file, sum, size, err := copyForeignZip(fn.Foreign, fn.Name, opts.BuildDir)
			if err != nil {
				return nil, err
			}
			if size > warnIncludedBytes && model.Provider == "aws" {
				warnings = append(warnings, fmt.Sprintf(`%s: the zip of "%s" is %d MB; a zipped package over 50 MB cannot be uploaded directly`, fn.Foreign.Zip, fn.Name, ceilMB(size)))
			}
			fields = append(fields, str("handler", fn.Foreign.Handler))
			if fn.Foreign.Architecture != "" {
				fields = append(fields, str("architecture", fn.Foreign.Architecture))
			}
			fields = append(fields, msg("bundle", str("path", fromConfig(file)), str("sha256", sum), prototxt.Field{Name: "archive", Value: prototxt.Bool(true)}))
		} else {
			file, sum, err := opts.Bundle(fn.Name, opts.BuildDir, BundleSpec{SourceFile: absolute(root, fn.File), ExportName: fn.ExportName, Member: fn.Member, Routes: fn.Routes, Provider: model.Provider, TrustContext: model.Provider == "aws" && model.Authenticated == "iam" && model.API == nil, Secrets: hydrated, Include: fn.Include, PassRequest: fn.PassRequest, ResponseKind: fn.ResponseKind, JWT: model.JWT, Anonymous: fn.Anonymous})
			if err != nil {
				return nil, err
			}
			fields = append(fields, msg("bundle", str("path", fromConfig(file)), str("sha256", sum)))
		}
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
			actionsFor := profiles[model.Provider].blobActions
			if sp, ok := storeProvider[u.Resource]; ok {
				actionsFor = profiles[sp].blobActions
			}
			for _, access := range u.Accesses {
				for _, action := range actionsFor[access] {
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
		for _, bus := range fn.Publishes {
			fields = append(fields, msg("permission", str("resource", "bus."+bus), str("path", ""), str("action", "events:PutEvents")))
		}
		for _, table := range fn.Tables {
			permission := []prototxt.Field{str("resource", "table."+table), str("path", "")}
			for _, action := range tableActions {
				permission = append(permission, str("action", action))
			}
			fields = append(fields, msg("permission", permission...))
		}
		for _, domain := range fn.Mails {
			fields = append(fields, msg("permission", str("resource", "mailer."+domain), str("path", ""), str("action", "ses:SendEmail")))
		}
		var envKeys []string
		for _, r := range usedResources {
			envKeys = append(envKeys, blobEnvVar(r))
			fields = append(fields, msg("env", str("key", blobEnvVar(r)), str("value_from", r)))
		}
		for _, bus := range fn.Publishes {
			envKeys = append(envKeys, eventBusEnvVar(bus))
			fields = append(fields, msg("env", str("key", eventBusEnvVar(bus)), str("value_from", "bus."+bus)))
		}
		for _, cache := range fn.Caches {
			envKeys = append(envKeys, cacheEnvVar(cache))
			fields = append(fields, msg("env", str("key", cacheEnvVar(cache)), str("value_from", "cache."+cache), str("output", "endpoint")))
		}
		for _, table := range fn.Tables {
			envKeys = append(envKeys, tableEnvVar(table))
			fields = append(fields, msg("env", str("key", tableEnvVar(table)), str("value_from", "table."+table)))
		}
		fields = append(fields, prototxt.Field{Name: "reserved_concurrency", Value: prototxt.Number(jsonx.FormatFloat(opts.ReservedConcurrency))})
		fields = append(fields, optionFields(fn.Options)...)
		var plain, queried []analyze.Schedule
		for _, sc := range fn.Schedules {
			if len(sc.Query) > 0 {
				queried = append(queried, sc)
			} else {
				plain = append(plain, sc)
			}
		}
		for _, sc := range plain {
			fields = append(fields, str("schedule", sc.Cron))
		}
		for _, sc := range queried {
			query := []prototxt.Field{str("cron", sc.Cron)}
			for _, o := range sc.Query {
				query = append(query, msg("query", str("key", o.Key), str("value", o.Value)))
			}
			fields = append(fields, msg("query_schedule", query...))
		}
		for _, f := range fn.Include {
			fields = append(fields, str("include", f.Rel))
		}
		if fn.PassRequest {
			fields = append(fields, prototxt.Field{Name: "pass_request", Value: prototxt.Bool(true)})
		}
		if fn.ResponseKind != "" {
			fields = append(fields, str("response_arg", fn.ResponseKind))
		}
		for _, b := range fn.Secrets {
			fields = append(fields, msg("secret", append(secretRefFields(b), str("env", b.Env))...))
			if b.All {
				fields[len(fields)-1] = secretWithAll(fields[len(fields)-1])
			}
		}
		for _, p := range fn.Policies {
			fields = append(fields, msg("policy", str("name", p.Name), str("document", p.Document)))
		}
		for _, e := range fn.Events {
			event := []prototxt.Field{str("bus", "bus."+e.Bus), str("type", e.Type)}
			if e.HasSource {
				event = append(event, str("source", e.Source))
			}
			fields = append(fields, msg("event", event...))
		}
		config = append(config, msg("function", fields...))

		use := uses[index]
		report.Functions = append(report.Functions, functionEnv(fn, use, envKeys, model.OptionalEnv, prof.reservedEnv))
		for name := range use.Variables {
			if !dotenvName.MatchString(name) {
				return nil, &analyze.Unsupported{What: fmt.Sprintf("the environment variable %q, which local.env cannot hold", name)}
			}
		}
		if len(use.Dynamic) > 0 {
			dynamicWarnings = append(dynamicWarnings, fmt.Sprintf(`%s: "%s" reads the environment in ways that cannot be listed (%s); those variables are not checked`, fn.File, fn.Name, strings.Join(use.Dynamic, ", ")))
		}
		for _, u := range use.Unresolved {
			notices = append(notices, fmt.Sprintf(`%s: "%s": could not follow %s, so an environment variable may be missed`, fn.File, fn.Name, u))
		}
		notices = append(notices, loopNotices(fn)...)
	}
	mark := len(warnings)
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
	warnings = append(warnings, dynamicWarnings...)
	hasSecrets := false
	for _, fn := range model.Functions {
		hasSecrets = hasSecrets || len(fn.Secrets) > 0
	}
	for _, c := range model.Certificates {
		hasSecrets = hasSecrets || c.DNS.Token != nil
	}
	for _, m := range model.Mailers {
		hasSecrets = hasSecrets || m.DNS.Token != nil
	}
	trackedAt := len(warnings)
	if hasSecrets {
		for _, file := range trackedEnvFiles(filepath.Dir(entry)) {
			warnings = append(warnings, fmt.Sprintf("%s is tracked by git; keep env files out of the repository (add them to .gitignore) and load them with `cloudgear secrets set`", file))
		}
	}
	for _, inv := range invokers {
		config = append(config, str("invoker", inv))
	}
	config = append(config, str("authenticated", model.Authenticated))
	if model.Region != "" {
		config = append(config, str("region", model.Region))
	}
	var dropped []string
	edge, err := edgeFields(model, opts.ConfigPath, &dropped)
	if err != nil {
		return nil, err
	}
	warnings = append(warnings[:mark], append(dropped, warnings[mark:]...)...)
	trackedAt += len(dropped)
	if err := validateOptions(model); err != nil {
		return nil, err
	}
	config = append(config, edge...)
	return &Result{Config: config, Warnings: dedupe(warnings), Notices: dedupe(notices), Env: report, Graph: resourceGraph(model, project), raw: warnings, trackedAt: trackedAt}, nil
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
func edgeFields(model *analyze.Model, configPath string, warnings *[]string) ([]prototxt.Field, error) {
	var fields []prototxt.Field
	previous := previousAttached(configPath)
	carried := map[string]bool{}
	carry := func(domain string) []prototxt.Field {
		for _, p := range previous {
			if p.domain == prototxt.ConfigText(domain) {
				carried[p.domain] = true
				return p.fields
			}
		}
		return nil
	}
	declined := func([]analyze.Option) error { return nil }
	for _, c := range model.Certificates {
		if err := declined(c.Options); err != nil {
			return nil, err
		}
		cert := []prototxt.Field{
			str("provider", c.Provider),
			str("domain", c.Domain),
			msg("dns", dnsFields(c.DNS)...),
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
		cdn = append(cdn, carry(c.Domain)...)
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
		if api.Via == "cloudfront" {
			fs = append(fs, carry(api.Domain)...)
		}
		fields = append(fields, msg("api", fs...))
	}
	for _, p := range previous {
		if !carried[p.domain] {
			*warnings = append(*warnings, fmt.Sprintf("the attached origins of %s were dropped: it is no longer a CDN here", p.domain))
		}
	}
	for _, z := range model.Zones {
		fields = append(fields, msg("dns_zone", str("provider", z.Provider), str("name", z.Name)))
	}
	for _, m := range model.Mailers {
		mail := []prototxt.Field{str("provider", m.Provider), str("domain", m.Domain), msg("dns", dnsFields(m.DNS)...), str("from", m.From)}
		if m.Region != "" {
			mail = append(mail, str("region", m.Region))
		}
		if m.MailFromSubdomain != "" {
			mail = append(mail, str("mail_from_subdomain", m.MailFromSubdomain))
		}
		if m.DmarcPolicy != "" {
			mail = append(mail, str("dmarc_policy", m.DmarcPolicy))
		}
		if m.ConfigurationSet != "" {
			mail = append(mail, str("configuration_set", m.ConfigurationSet))
		}
		fields = append(fields, msg("mailer", mail...))
	}
	return fields, nil
}

type carriedOrigins struct {
	domain string
	fields []prototxt.Field
}

// previousAttached reads the attached origins of the config already on disk: the setup cannot express them, so they
// are carried over. A config that does not decode carries nothing.
func previousAttached(configPath string) []carriedOrigins {
	raw, err := os.ReadFile(configPath)
	if err != nil {
		return nil
	}
	expanded, err := config.Expand(string(raw), func(string) (string, bool) { return "x.example.com", true })
	if err != nil {
		return nil
	}
	if _, err := config.Decode(expanded); err != nil {
		return nil
	}
	parsed, err := prototxt.Parse(string(raw))
	if err != nil {
		return nil
	}
	var out []carriedOrigins
	for _, f := range parsed {
		owner, ok := f.Value.(prototxt.Message)
		if !ok || (f.Name != "cdn" && f.Name != "api") {
			continue
		}
		var domain string
		var attached []prototxt.Field
		for _, g := range owner {
			switch {
			case g.Name == "domain":
				if v, ok := g.Value.(prototxt.String); ok {
					domain = string(v)
				}
			case g.Name == "attached":
				attached = append(attached, rawToAnalyzerText(g))
			}
		}
		if len(attached) == 0 {
			continue
		}
		replaced := false
		for i := range out {
			if out[i].domain == domain {
				out[i].fields, replaced = attached, true
			}
		}
		if !replaced {
			out = append(out, carriedOrigins{domain, attached})
		}
	}
	return out
}

// objectPrototypeNames are what the TypeScript's `name in variables` finds on any plain object.
var objectPrototypeNames = map[string]bool{
	"constructor": true, "hasOwnProperty": true, "isPrototypeOf": true, "propertyIsEnumerable": true, "toLocaleString": true,
	"toString": true, "valueOf": true, "__proto__": true, "__defineGetter__": true, "__defineSetter__": true,
	"__lookupGetter__": true, "__lookupSetter__": true,
}

func dnsFields(d analyze.Dns) []prototxt.Field {
	fields := []prototxt.Field{str("provider", d.Provider), str("domain", d.Domain), str("zone", d.Zone)}
	if d.Token != nil {
		fields = append(fields, msg("token", secretRefFields(*d.Token)...))
	}
	return fields
}

// secretRefFields are the reference part of a secret: provider, service, region, kms_key, path, name.
func secretRefFields(b analyze.SecretBinding) []prototxt.Field {
	fields := []prototxt.Field{str("provider", b.Provider), str("service", b.Service)}
	if b.Region != "" {
		fields = append(fields, str("region", b.Region))
	}
	if b.KMSKey != "" {
		fields = append(fields, str("kms_key", b.KMSKey))
	}
	return append(fields, str("path", b.Path), str("name", b.Name))
}

// secretWithAll adds `all: true` after env to a secret message.
func secretWithAll(f prototxt.Field) prototxt.Field {
	m := f.Value.(prototxt.Message)
	return prototxt.Field{Name: f.Name, Value: prototxt.Message(append(append([]prototxt.Field{}, m...), prototxt.Field{Name: "all", Value: prototxt.Bool(true)}))}
}

var secretish = regexp.MustCompile(`(?i)SECRET|TOKEN|PASSWORD|PASSWD|PRIVATE|CREDENTIAL|API_?KEY`)

// checkSecrets requires the environment must be unambiguous and secrets stay out of options.
func checkSecrets(fn *analyze.Function, options []analyze.Option, provider string, reserved *regexp.Regexp, warnings *[]string) error {
	targets := map[string]string{}
	for _, b := range fn.Secrets {
		if b.Env == "" {
			continue
		}
		if reserved.MatchString(b.Env) {
			return fmt.Errorf(`%s: "%s" cannot fill %s; it is reserved by the platform`, fn.File, fn.Name, b.Env)
		}
		target := b.Path + "/" + b.Name
		if clash, ok := targets[b.Env]; ok && clash != target {
			return fmt.Errorf(`%s: "%s" fills %s from both %s and %s`, fn.File, fn.Name, b.Env, clash, target)
		}
		targets[b.Env] = target
		for _, o := range options {
			if o.Key == "env."+b.Env {
				return fmt.Errorf(`%s: "%s" sets %s as a plain env option and as a secret; keep one`, fn.File, fn.Name, b.Env)
			}
		}
	}
	for _, b := range fn.Secrets {
		if b.All {
			*warnings = append(*warnings, fmt.Sprintf(`%s: "%s" reads every secret under %s; list the names to grant only those`, fn.File, fn.Name, b.Path))
		}
	}
	for _, o := range options {
		if strings.HasPrefix(o.Key, "env.") && secretish.MatchString(o.Key[4:]) {
			*warnings = append(*warnings, fmt.Sprintf(`%s: "%s" sets %s as a plain option, which is committed and readable on the function; use a SecretStore for secrets`, fn.File, fn.Name, o.Key))
		}
	}
	if len(fn.Secrets) > 0 && provider != "aws" {
		*warnings = append(*warnings, fmt.Sprintf(`%s: "%s" (%s) reads AWS secrets; cross-provider access is not provisioned yet, so the function gets no credentials for them`, fn.File, fn.Name, provider))
	}
	return nil
}

// trackedEnvFiles lists env files git tracks next to the entry: the one way secrets reach a repository.
func trackedEnvFiles(dir string) []string {
	cmd := exec.Command("git", "-c", "core.fsmonitor=", "ls-files", "--", ".env*", "*.env")
	cmd.Dir = dir
	out, err := cmd.Output()
	if err != nil {
		return nil
	}
	var files []string
	for _, line := range strings.Split(string(out), "\n") {
		if line != "" {
			files = append(files, line)
		}
	}
	return files
}

const (
	maxIncludedBytes  = 250 * 1024 * 1024
	warnIncludedBytes = 40 * 1024 * 1024
)

func ceilMB(n int64) int64 { return (n + 999999) / 1000000 }

var eventBusNonAlnum = regexp.MustCompile(`[^A-Z0-9]`)

// eventBusEnvVar is the variable that tells a function where a bus is.
func eventBusEnvVar(name string) string {
	return "CLOUDGEAR_EVENTBUS_" + eventBusNonAlnum.ReplaceAllString(strings.ToUpper(name), "_")
}

// resourceMsg is a resource block for a declared resource that is not a BlobStore.
func resourceMsg(name, typ, physical, file string, line int, fromConfig func(string) string, options []analyze.Option) prototxt.Field {
	fields := []prototxt.Field{
		str("name", name),
		str("type", typ),
		str("physical_name", physical),
		{Name: "dry", Value: prototxt.Bool(false)},
		str("source", fmt.Sprintf("%s:%d", fromConfig(file), line)),
	}
	return msg("resource", append(fields, optionFields(options)...)...)
}

var tableActions = []string{"dynamodb:DeleteItem", "dynamodb:GetItem", "dynamodb:PutItem", "dynamodb:Query"}

func tableEnvVar(name string) string {
	return "CLOUDGEAR_TABLE_" + eventBusNonAlnum.ReplaceAllString(strings.ToUpper(name), "_")
}

func tablePhysicalName(project, name string) string { return project + "-" + name }

func cacheEnvVar(name string) string {
	return "CLOUDGEAR_CACHE_" + eventBusNonAlnum.ReplaceAllString(strings.ToUpper(name), "_")
}

var (
	cacheIDRuns  = regexp.MustCompile(`[^a-z0-9]+`)
	cacheIDDash  = regexp.MustCompile(`-{2,}`)
	startsLetter = regexp.MustCompile(`^[a-z]`)
)

// databaseID is the RDS instance identifier: lower case letters, digits and single hyphens, up to 63 characters.
func databaseID(project, name string) string {
	id := cacheIDRuns.ReplaceAllString(strings.ToLower(project+"-"+name), "-")
	id = strings.Trim(id, "-")
	if !startsLetter.MatchString(id) {
		id = "d-" + id
	}
	id = cacheIDDash.ReplaceAllString(fitName(id, 63), "-")
	return strings.TrimRight(id, "-")
}

func cacheID(project, name string) string {
	id := cacheIDRuns.ReplaceAllString(strings.ToLower(strings.ReplaceAll(project+"-"+name, "\u0130", "i\u0307")), "-")
	id = strings.Trim(id, "-")
	if !startsLetter.MatchString(id) {
		id = "c-" + id
	}
	id = cacheIDDash.ReplaceAllString(fitName(id, 40), "-")
	return strings.TrimRight(id, "-")
}

func hasAwsDatabase(model *analyze.Model) bool {
	for _, d := range model.Databases {
		if d.Provider == "aws" {
			return true
		}
	}
	return false
}

var callKindLabels = map[string]string{"blob": "BlobStore", "secret": "secret", "table": "Table"}

func loopNotices(fn *analyze.Function) []string {
	var out []string
	for _, c := range fn.Calls {
		for _, at := range c.LoopSites {
			out = append(out, fmt.Sprintf(`%s: "%s": %s "%s" %s runs inside a loop`, at, fn.Name, callKindLabels[c.Kind], c.Resource, c.Operation))
		}
	}
	return out
}

// rawToAnalyzerText converts the written config text in a parsed field back to the form encodeFields expects.
func rawToAnalyzerText(f prototxt.Field) prototxt.Field {
	switch v := f.Value.(type) {
	case prototxt.String:
		f.Value = prototxt.String(prototxt.FromConfigText(string(v)))
	case prototxt.Message:
		out := make(prototxt.Message, len(v))
		for i, g := range v {
			out[i] = rawToAnalyzerText(g)
		}
		f.Value = out
	}
	return f
}
