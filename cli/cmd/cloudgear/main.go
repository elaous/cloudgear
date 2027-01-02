// Command cloudgear is the Go port of the cloudgear CLI.
package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime/debug"
	"strings"

	"github.com/elaous/cloudgear/cli/internal/analyze"
	"github.com/elaous/cloudgear/cli/internal/analyze/tsfront"
	"github.com/elaous/cloudgear/cli/internal/appmap"
	"github.com/elaous/cloudgear/cli/internal/bundle"
	"github.com/elaous/cloudgear/cli/internal/config"
	_ "github.com/elaous/cloudgear/cli/internal/drivers/aws"
	_ "github.com/elaous/cloudgear/cli/internal/drivers/gcp"
	_ "github.com/elaous/cloudgear/cli/internal/drivers/neon"
	"github.com/elaous/cloudgear/cli/internal/envfile"
	"github.com/elaous/cloudgear/cli/internal/generate"
	"github.com/elaous/cloudgear/cli/internal/gobuild"
	"github.com/elaous/cloudgear/cli/internal/graph"
	"github.com/elaous/cloudgear/cli/internal/jsonx"
	"github.com/elaous/cloudgear/cli/internal/localenv"
	"github.com/elaous/cloudgear/cli/internal/prototxt"
	"github.com/elaous/cloudgear/cli/internal/site"
)

var version = "dev"

func resolvedVersion(injected string) string {
	if injected != "dev" {
		return injected
	}
	if info, ok := debug.ReadBuildInfo(); ok && info.Main.Version != "" && info.Main.Version != "(devel)" {
		return strings.TrimPrefix(info.Main.Version, "v")
	}
	return injected
}

const usage = `cloudgear init [setup.ts|setup.go|setup.py]
cloudgear generate <entry.ts> [options]
cloudgear plan [options]
cloudgear check-dns [options]
cloudgear cost [options]
cloudgear graph <app dir or config>... [options]
cloudgear apply [options]
cloudgear destroy [options]
cloudgear dump-distributions [domain...] [--dir <dir>] [--all]
cloudgear import <name> [physical-id] | <type> <name> | --arn <arn> | --all [options]
cloudgear invalidate [path...] [--domain <cdn>]
cloudgear secrets set [NAME] [--from-envfile <file>] [--path <path>] [--all] | list
cloudgear state pull | push [--force] | unlock --force | show

init writes a starter setup file with one route (default: setup.ts) and never overwrites one.
generate reads the setup (a TypeScript file with a FunctionRouter) and writes the config; plan shows what apply would
change, against the state kept locally or in S3. dump-distributions writes each CloudFront distribution's live config
as JSON (default: the config's CDNs); invalidate clears a CDN's cache (default: everything); secrets set stores the
secrets the app declares (NAME reads its value from stdin) and secrets list shows which are stored, never their values.
cost prints, as JSON, what the config's always-on resources cost a month and what a million invocations of each
function cost, from the call counts generate wrote beside the config.
graph joins the resources generate listed for each app into cloudgear.map.json, .svg and .html.
import adopts a bucket, function, certificate, distribution or schedule
that already exists into the state: <name> [physical-id] for a bucket from the config's resources or any other thing
found by name, <type> <name> (for example @aws.Certificate www.example.com) when several things share a name, --all
for everything planned that already exists (the rest is created by apply). Imported buckets are never changed or
deleted, only forgotten.

Options:
  --config <file>        Config file (default: cloudgear.prototxt)
  --state <url>          Keep state in S3: s3://<bucket>/<prefix>[?region=<region>] (default: $CLOUDGEAR_STATE, then
                         .cloudgear/state.json) (every command that reads or writes state)
  --dns-server <ip>      Resolver for the DNS check (default: the system's) (check-dns, apply)
  --prices <file>        Price book to use instead of the built-in AWS us-east-1 one (cost)
  --duration-ms <n>      Assumed run time of one invocation (default: 100) (cost)
  --force                Overwrite existing remote state (state push), remove the lock (state unlock)
  --from <file>          Push this state file instead of .cloudgear/state.json (state push)
  --auto-approve         Apply or destroy without asking (apply, destroy)
  --skip-dns-check       Deploy without checking that the DNS is ready (apply)
  --skip-env-check       Deploy even if secrets are not stored (apply)
  --region <region>      Region for the resources (default: the router's region option, then the environment)
  --env <name>           Environment name for the cloudgear:env tag
  --author <name>        Author for the cloudgear:author tag (default: git user.name, then $USER)
  --tag <key=value>      Extra tag or label on the resources (repeatable)
  --allow-empty-remote   Start from an empty remote state although a local one has entries (apply, destroy)
  --ignore-unsaved       Go on although a state.json.unsaved file exists (apply, destroy)
  --permissions          Also list the access each function gets, as a change from the state (plan, apply, destroy)
  --project <name>       Project name used to prefix function names
  --invoker <arn>        IAM role/user ARN or account id allowed to call the functions (repeatable)
  --reserved-concurrency <n>  Cap each function's concurrent executions
  --env-file <file>      Dotenv file whose values setup.ts reads through process.env; the shell wins
  --local-env <file>     Dotenv file that gets the variables the functions read (default: local.env beside the config)
  --no-local-env         Leave the local dotenv file alone
  --no-build             Do not run site build commands
  --build                Build the Go artifact a Go setup names (go build for linux, zipped) before reading it
  --bundler <command>    Bundle functions with this shell command instead of Bun; it gets CLOUDGEAR_ENTRY (the entry
                         file) and CLOUDGEAR_OUTFILE (where it MUST write the ESM bundle)
  --allow-missing-env    Generate even if the code reads variables nothing provides
  --dir <dir>            Where dump-distributions writes (default: .cloudgear/distributions beside the config),
                         and where graph writes (default: the current directory)
  --domain <domain>      Which CDN to invalidate when the app has several
  --from-envfile <file>  Dotenv file to load secrets from (secrets set); it MUST be git-ignored
  --allow-unignored      Load an env file git does not ignore (secrets set)
  --path <path>          Restrict secrets set to one declared path
  --all                  Dump every distribution with an alias (dump-distributions); also store undeclared names
                         from the env file under the path (secrets set); import everything planned that already
                         exists (import)
  --arn <arn>            Import exactly this certificate, distribution, function, rule or bucket (import)
  --write-policies <dir> Also write the IAM policies of imported functions' roles and bucket policies there as JSON (import)
  -h, --help             Show this text
  --version              Print the version (alone)
`

type options struct {
	config, project, envFile, localEnv, bundler                   string
	hasLocalEnv                                                   bool
	state                                                         string
	region, envName, author                                       string
	tags                                                          []string
	autoApprove, skipDNSCheck, skipEnvCheck                       bool
	allowEmptyRemote, ignoreUnsaved                               bool
	dnsServer, from                                               string
	dir, domain, fromEnvfile, path                                string
	hasDir                                                        bool
	allowUnignored, all                                           bool
	force                                                         bool
	permissions                                                   bool
	invokers                                                      []string
	reservedConcurrency                                           string
	hasReserved, noLocalEnv, noBuild, buildGo, allowMissing, help bool
	hasArn, hasWritePolicies                                      bool
	arn, writePolicies                                            string
	prices, durationMs                                            string
	hasPrices, hasDuration                                        bool
}

// parse reads the command line; options and positionals may be mixed.
func parse(args []string) (opts options, positionals []string, err error) {
	opts.config = "cloudgear.prototxt"
	value := func(i *int, name string) (string, error) {
		if *i+1 >= len(args) {
			return "", fmt.Errorf("Option '--%s <value>' argument missing", name)
		}
		next := args[*i+1]
		if len(next) > 1 && strings.HasPrefix(next, "-") {
			return "", fmt.Errorf("Option '--%s' argument is ambiguous.\nDid you forget to specify the option argument for '--%s'?\nTo specify an option argument starting with a dash use '--%s=-XYZ'.", name, name, name)
		}
		*i++
		return next, nil
	}
	for i := 0; i < len(args); i++ {
		arg := args[i]
		if arg == "--" {
			positionals = append(positionals, args[i+1:]...)
			break
		}
		if !strings.HasPrefix(arg, "-") || arg == "-" {
			positionals = append(positionals, arg)
			continue
		}
		name, inline, hasInline := strings.Cut(strings.TrimPrefix(arg, "--"), "=")
		if arg == "-h" {
			name = "help"
		}
		need := func() (string, error) {
			if hasInline {
				return inline, nil
			}
			return value(&i, name)
		}
		flag := func() error {
			if hasInline {
				return fmt.Errorf("Option '--%s' does not take an argument", name)
			}
			return nil
		}
		var v string
		switch name {
		case "help":
			err = flag()
			opts.help = true
		case "no-local-env":
			err = flag()
			opts.noLocalEnv = true
		case "no-build":
			err = flag()
			opts.noBuild = true
		case "build":
			err = flag()
			opts.buildGo = true
		case "allow-missing-env":
			err = flag()
			opts.allowMissing = true
		case "permissions":
			err = flag()
			opts.permissions = true
		case "all":
			err = flag()
			opts.all = true
		case "arn":
			if v, err = need(); err == nil {
				opts.arn, opts.hasArn = v, true
			}
		case "write-policies":
			if v, err = need(); err == nil {
				opts.writePolicies, opts.hasWritePolicies = v, true
			}
		case "prices":
			if v, err = need(); err == nil {
				opts.prices, opts.hasPrices = v, true
			}
		case "duration-ms":
			if v, err = need(); err == nil {
				opts.durationMs, opts.hasDuration = v, true
			}
		case "state":
			if v, err = need(); err == nil {
				opts.state = v
			}
		case "force":
			err = flag()
			opts.force = true
		case "allow-unignored":
			err = flag()
			opts.allowUnignored = true
		case "dir":
			if v, err = need(); err == nil {
				opts.dir, opts.hasDir = v, true
			}
		case "domain":
			if v, err = need(); err == nil {
				opts.domain = v
			}
		case "from-envfile":
			if v, err = need(); err == nil {
				opts.fromEnvfile = v
			}
		case "path":
			if v, err = need(); err == nil {
				opts.path = v
			}
		case "auto-approve":
			err = flag()
			opts.autoApprove = true
		case "skip-dns-check":
			err = flag()
			opts.skipDNSCheck = true
		case "skip-env-check":
			err = flag()
			opts.skipEnvCheck = true
		case "allow-empty-remote":
			err = flag()
			opts.allowEmptyRemote = true
		case "ignore-unsaved":
			err = flag()
			opts.ignoreUnsaved = true
		case "region":
			if v, err = need(); err == nil {
				opts.region = v
			}
		case "env":
			if v, err = need(); err == nil {
				opts.envName = v
			}
		case "author":
			if v, err = need(); err == nil {
				opts.author = v
			}
		case "tag":
			if v, err = need(); err == nil {
				opts.tags = append(opts.tags, v)
			}
		case "from":
			if v, err = need(); err == nil {
				opts.from = v
			}
		case "dns-server":
			if v, err = need(); err == nil {
				opts.dnsServer = v
			}
		case "config":
			if v, err = need(); err == nil {
				opts.config = v
			}
		case "project":
			if v, err = need(); err == nil {
				opts.project = v
			}
		case "env-file":
			if v, err = need(); err == nil {
				opts.envFile = v
			}
		case "local-env":
			if v, err = need(); err == nil {
				opts.localEnv, opts.hasLocalEnv = v, true
			}
		case "bundler":
			if v, err = need(); err == nil {
				opts.bundler = v
			}
		case "invoker":
			if v, err = need(); err == nil {
				opts.invokers = append(opts.invokers, v)
			}
		case "reserved-concurrency":
			if v, err = need(); err == nil {
				opts.reservedConcurrency, opts.hasReserved = v, true
			}
		default:
			err = fmt.Errorf("Unknown option '%s'. To specify a positional argument starting with a '-', place it at the end of the command after '--', as in '-- \"%s\"", arg, arg)
		}
		if err != nil {
			return opts, nil, err
		}
	}
	return opts, positionals, nil
}

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintf(os.Stderr, "cloudgear: %s\n", err)
		os.Exit(1)
	}
}

func run(args []string) error {
	if len(args) == 1 && args[0] == "--version" {
		fmt.Println("cloudgear", resolvedVersion(version))
		return nil
	}
	opts, positionals, err := parse(args)
	if err != nil {
		return err
	}
	if len(positionals) == 0 || opts.help {
		fmt.Print(usage)
		if len(positionals) == 0 && !opts.help {
			os.Exit(1)
		}
		return nil
	}
	command := positionals[0]
	switch command {
	case "init":
		return runInit(positionals[1:], os.Stdout)
	case "generate":
		return runGenerate(opts, positionals[1:])
	case "plan":
		return runPlan(opts)
	case "check-dns":
		return runCheckDNS(opts)
	case "cost":
		return runCost(opts, os.Stdout)
	case "graph":
		return runGraph(opts, positionals[1:], os.Stdout, os.Stderr)
	case "state":
		return runState(opts, positionals[1:])
	case "apply", "destroy":
		return runApply(opts, command)
	case "secrets":
		return runSecrets(context.Background(), opts, positionals[1:], os.Stdin, os.Stdout, os.Stderr)
	case "invalidate":
		return runInvalidate(context.Background(), opts, positionals[1:], os.Stdout)
	case "dump-distributions":
		return runDumpDistributions(context.Background(), opts, positionals[1:], os.Stdout, os.Stderr)
	case "import":
		return runImport(opts, positionals[1:])
	}
	return fmt.Errorf("%q is not in the Go CLI yet", command)
}

// frontendFor picks the front end by the entry's extension; an unknown extension goes to TypeScript.
func frontendFor(entry string, p *tsfront.Project) analyze.Frontend {
	fronts := []analyze.Frontend{analyze.NewTypeScript(p), analyze.NewGo(p.Root), analyze.NewPython(p.Root)}
	for _, fe := range fronts {
		if fe.Detect(entry) {
			return fe
		}
	}
	return fronts[0]
}

func runGenerate(opts options, args []string) error {
	if len(args) == 0 {
		return errors.New("Usage: cloudgear generate <entry.ts>")
	}
	root, err := os.Getwd()
	if err != nil {
		return err
	}
	configPath, err := filepath.Abs(opts.config)
	if err != nil {
		return err
	}
	env := map[string]string{}
	if opts.envFile != "" {
		data, err := os.ReadFile(opts.envFile)
		if err != nil {
			return fmt.Errorf("--env-file %s does not exist", opts.envFile)
		}
		if env, err = envfile.Parse(string(data), opts.envFile); err != nil {
			return err
		}
	}
	for _, kv := range os.Environ() {
		if k, v, ok := strings.Cut(kv, "="); ok {
			env[k] = v
		}
	}
	gen := generate.Options{
		Entry:      args[0],
		ConfigPath: configPath,
		BuildDir:   filepath.Join(filepath.Dir(configPath), ".cloudgear", "build"),
		Invokers:   opts.invokers,
		Env:        env,
		Bundle:     generate.Bundler(bundle.Options{Bundler: opts.bundler, Root: root, Stderr: os.Stderr}),
	}
	if !opts.noBuild {
		gen.Build = func(command, dir string) error { return site.Build(command, dir, os.Environ(), os.Stderr) }
	}
	if opts.buildGo {
		run := gobuild.Exec(os.Stderr)
		gen.BuildArtifact = func(b analyze.ArtifactBuild) error {
			return gobuild.Build(run, gobuild.Spec{Root: b.Root, Dir: b.Dir, Architecture: b.Architecture, Zip: b.Zip, GoMod: b.GoMod, GoSum: b.GoSum})
		}
	}
	if opts.project != "" {
		gen.Project = &opts.project
	}
	if opts.hasReserved {
		gen.ReservedConcurrency = jsonx.ParseNumber(opts.reservedConcurrency)
	}

	p := tsfront.NewProject()
	p.Root = root
	res, err := generate.GenerateWith(frontendFor(args[0], p), root, gen)
	var unsupported *analyze.Unsupported
	if errors.As(err, &unsupported) {
		return fmt.Errorf("this setup uses something the Go CLI does not support yet (%s)", unsupported.What)
	}
	if err != nil {
		return err
	}

	if err := os.MkdirAll(filepath.Dir(configPath), 0o755); err != nil {
		return err
	}
	if err := os.WriteFile(configPath, []byte(prototxt.Encode(res.Config, generate.Header)), 0o644); err != nil {
		return err
	}
	if err := os.WriteFile(generate.GraphPath(configPath), graph.SVG(res.Graph), 0o644); err != nil {
		return err
	}
	data, err := graph.EncodeData(res.GraphData)
	if err != nil {
		return err
	}
	if err := os.WriteFile(generate.GraphDataPath(configPath), data, 0o644); err != nil {
		return err
	}
	if err := writeResources(configPath, res); err != nil {
		return err
	}
	_ = os.Remove(strings.TrimSuffix(configPath, ".prototxt") + ".env.json")
	var update *localenv.Update
	skippedWarning := ""
	if !opts.noLocalEnv {
		file := filepath.Join(filepath.Dir(configPath), "local.env")
		if opts.hasLocalEnv {
			if file, err = filepath.Abs(opts.localEnv); err != nil {
				return err
			}
		}
		required, optional := res.Env.LocalVariables()
		u, err := localenv.Apply(file, required, optional)
		if err != nil {
			return err
		}
		update = &u
		if len(u.Skipped) > 0 {
			quoted := make([]string, len(u.Skipped))
			for i, name := range u.Skipped {
				quoted[i] = jsonx.MarshalCompact(jsonx.String(name))
			}
			skippedWarning = fmt.Sprintf("not added to %s: %s (not valid variable names for a dotenv file)", filepath.Base(file), strings.Join(quoted, ", "))
		}
	}
	for _, w := range res.WarningsWith(skippedWarning) {
		fmt.Fprintf(os.Stderr, "warning: %s\n", w)
	}
	for _, n := range res.Notices {
		fmt.Fprintf(os.Stderr, "notice: %s\n", n)
	}
	functions, resources := 0, 0
	for _, f := range res.Config {
		switch f.Name {
		case "function":
			functions++
		case "resource":
			resources++
		}
	}
	shown, err := filepath.Rel(root, configPath)
	if err != nil {
		shown = configPath
	}
	fmt.Printf("cloudgear: %d function(s), %d resource(s) -> %s\n", functions, resources, shown)
	if update != nil && len(update.Added) > 0 {
		verb, prep := "added", "to"
		if update.Created {
			verb, prep = "created", "in"
		}
		file, err := filepath.Rel(root, update.File)
		if err != nil {
			file = update.File
		}
		fmt.Printf("cloudgear: %s %d variable(s) %s %s: %s\n", verb, len(update.Added), prep, file, strings.Join(update.Added, ", "))
	}
	if missing := res.Env.Missing(); len(missing) > 0 && !opts.allowMissing {
		return fmt.Errorf("%s\nPass --allow-missing-env to generate anyway.", generate.FormatMissingEnv(missing))
	}
	return nil
}

func writeResources(configPath string, res *generate.Result) error {
	cfg, err := config.Read(prototxt.Encode(res.Config, generate.Header))
	if err != nil {
		return err
	}
	data, err := appmap.Encode(appmap.FromConfig(cfg, res.GraphData))
	if err != nil {
		return err
	}
	return os.WriteFile(appmap.Path(configPath), data, 0o644)
}
