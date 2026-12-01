// Command cloudgear is the Go port of the cloudgear CLI.
package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/elaous/cloudgear/cli/internal/analyze"
	"github.com/elaous/cloudgear/cli/internal/analyze/tsfront"
	"github.com/elaous/cloudgear/cli/internal/bundle"
	"github.com/elaous/cloudgear/cli/internal/envfile"
	"github.com/elaous/cloudgear/cli/internal/generate"
	"github.com/elaous/cloudgear/cli/internal/jsonx"
	"github.com/elaous/cloudgear/cli/internal/localenv"
	"github.com/elaous/cloudgear/cli/internal/prototxt"
	"github.com/elaous/cloudgear/cli/internal/site"
)

const usage = `cloudgear generate <entry.ts> [options]

Reads the setup (a TypeScript file with a FunctionRouter) and writes the config.

Options:
  --config <file>        Config file (default: cloudgear.prototxt)
  --project <name>       Project name used to prefix function names
  --invoker <arn>        IAM role/user ARN or account id allowed to call the functions (repeatable)
  --reserved-concurrency <n>  Cap each function's concurrent executions
  --env-file <file>      Dotenv file whose values setup.ts reads through process.env; the shell wins
  --local-env <file>     Dotenv file that gets the variables the functions read (default: local.env beside the config)
  --no-local-env         Leave the local dotenv file alone
  --no-build             Do not run site build commands
  --bundler <command>    Bundle functions with this shell command instead of Bun; it gets CLOUDGEAR_ENTRY (the entry
                         file) and CLOUDGEAR_OUTFILE (where it MUST write the ESM bundle)
  --allow-missing-env    Generate even if the code reads variables nothing provides
  -h, --help             Show this text

The other commands (plan, apply, destroy, ...) are not in the Go CLI yet.
`

type options struct {
	config, project, envFile, localEnv, bundler          string
	invokers                                             []string
	reservedConcurrency                                  string
	hasReserved, noLocalEnv, noBuild, allowMissing, help bool
}

// parse reads the command line; options and positionals may be mixed, as in the TypeScript CLI.
func parse(args []string) (opts options, positionals []string, err error) {
	opts.config = "cloudgear.prototxt"
	value := func(i *int, name string) (string, error) {
		if *i+1 >= len(args) {
			return "", fmt.Errorf("option '--%s' needs a value", name)
		}
		*i++
		return args[*i], nil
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
		var v string
		switch name {
		case "help":
			opts.help = true
		case "no-local-env":
			opts.noLocalEnv = true
		case "no-build":
			opts.noBuild = true
		case "allow-missing-env":
			opts.allowMissing = true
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
				opts.localEnv = v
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
			err = fmt.Errorf("unknown option '%s'", arg)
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
	if command != "generate" {
		return fmt.Errorf("%q is not in the Go CLI yet; use the TypeScript CLI", command)
	}
	return runGenerate(opts, positionals[1:])
}

// jsNumber is Number(text) for a command line value; ok is false for NaN.
func jsNumber(text string) (float64, bool) {
	text = strings.TrimSpace(text)
	if text == "" {
		return 0, true
	}
	if printed, ok := jsonx.NumberLiteral(strings.TrimPrefix(text, "+")); ok {
		f, err := strconv.ParseFloat(printed, 64)
		return f, err == nil
	}
	if strings.HasPrefix(text, "-") {
		if printed, ok := jsonx.NumberLiteral(text[1:]); ok {
			f, err := strconv.ParseFloat(printed, 64)
			return -f, err == nil
		}
	}
	return 0, false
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
	if opts.project != "" {
		gen.Project = &opts.project
	}
	if opts.hasReserved {
		n, ok := jsNumber(opts.reservedConcurrency)
		if !ok || n != float64(int(n)) || n < 0 {
			shown := "NaN"
			if ok {
				shown = jsonx.FormatFloat(n)
			}
			return fmt.Errorf("Invalid reserved concurrency \"%s\"; expected a non-negative integer", shown)
		}
		gen.ReservedConcurrency = int(n)
	}

	p := tsfront.NewProject()
	p.Root = root
	res, err := generate.Generate(p, root, gen)
	var unsupported *analyze.Unsupported
	if errors.As(err, &unsupported) {
		return fmt.Errorf("this setup uses something the Go CLI does not support yet (%s); use the TypeScript CLI", unsupported.What)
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
	_ = os.Remove(strings.TrimSuffix(configPath, ".prototxt") + ".env.json")
	var update *localenv.Update
	skippedWarning := ""
	if !opts.noLocalEnv {
		file := filepath.Join(filepath.Dir(configPath), "local.env")
		if opts.localEnv != "" {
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
