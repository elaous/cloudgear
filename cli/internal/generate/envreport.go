package generate

import (
	"fmt"
	"regexp"
	"sort"
	"strings"

	"github.com/elaous/cloudgear/cli/internal/analyze"
	"github.com/elaous/cloudgear/cli/internal/analyze/tsfront"
)

// Where a variable the code reads comes from; "" means nothing provides it.
const (
	FromResource       = "resource"
	FromOption         = "option"
	FromSecret         = "secret"
	FromSecretWildcard = "secret-wildcard"
	FromPlatform       = "platform"
)

type EnvVariable struct {
	Name     string
	Required bool
	Files    []string
	Provided string
}

type EnvFunction struct {
	Name      string
	Routes    []string
	Variables []EnvVariable
	Dynamic   []string
}

// EnvReport is EnvReport in src/envreport.ts. Variables are listed by name.
type EnvReport struct{ Functions []EnvFunction }

// platformEnv is set by the Lambda runtime or every Node program.
var platformEnv = map[string]bool{"TZ": true, "LANG": true, "PATH": true, "LD_LIBRARY_PATH": true, "NODE_PATH": true, "NODE_ENV": true, "CI": true}

func functionEnv(fn *analyze.Function, use tsfront.EnvUse, envKeys, optional []string, reserved *regexp.Regexp) EnvFunction {
	provided := func(name string) string {
		for _, key := range envKeys {
			if key == name {
				return FromResource
			}
		}
		for _, o := range fn.Options {
			if o.Key == "env."+name {
				return FromOption
			}
		}
		for _, sec := range fn.Secrets {
			if sec.Env == name {
				return FromSecret
			}
		}
		for _, sec := range fn.Secrets {
			if sec.All {
				return FromSecretWildcard
			}
		}
		if reserved.MatchString(name) || platformEnv[name] {
			return FromPlatform
		}
		return ""
	}
	out := EnvFunction{Name: fn.Name, Dynamic: use.Dynamic}
	for _, r := range fn.Routes {
		out.Routes = append(out.Routes, r.Method+" "+r.Path)
	}
	names := make([]string, 0, len(use.Variables))
	for name := range use.Variables {
		names = append(names, name)
	}
	sort.SliceStable(names, func(i, j int) bool { return analyze.LocaleCompare(names[i], names[j]) < 0 })
	for _, name := range names {
		v := use.Variables[name]
		isOptional := false
		for _, o := range optional {
			isOptional = isOptional || o == name
		}
		out.Variables = append(out.Variables, EnvVariable{Name: name, Required: v.Required && !isOptional, Files: v.Files, Provided: provided(name)})
	}
	return out
}

type MissingEnv struct {
	Function, Variable string
	Files              []string
}

// Missing lists the variables the code requires that nothing provides.
func (r EnvReport) Missing() []MissingEnv {
	var out []MissingEnv
	for _, fn := range r.Functions {
		for _, v := range fn.Variables {
			if v.Required && v.Provided == "" {
				out = append(out, MissingEnv{fn.Name, v.Name, v.Files})
			}
		}
	}
	return out
}

// FormatMissingEnv is formatMissingEnv in src/envreport.ts.
func FormatMissingEnv(missing []MissingEnv) string {
	var order []string
	byFunction := map[string][]MissingEnv{}
	for _, m := range missing {
		if _, ok := byFunction[m.Function]; !ok {
			order = append(order, m.Function)
		}
		byFunction[m.Function] = append(byFunction[m.Function], m)
	}
	lines := []string{"The code reads environment variables that nothing provides:"}
	for _, name := range order {
		var items []string
		for _, i := range byFunction[name] {
			items = append(items, fmt.Sprintf("%s (%s)", i.Variable, strings.Join(i.Files, ", ")))
		}
		lines = append(lines, fmt.Sprintf("  %s: %s", name, strings.Join(items, ", ")))
	}
	lines = append(lines, `Provide each with a secret (env: store.path("/app")(["NAME"])), a functionOptions "env.NAME" literal, or read it with a fallback (?? or ||) if it is optional.`)
	return strings.Join(lines, "\n")
}

// LocalVariables is what a developer sets locally: everything the code reads except what the platform or cloudgear
// sets, required names and optional names, each sorted.
func (r EnvReport) LocalVariables() (required, optional []string) {
	req, opt := map[string]bool{}, map[string]bool{}
	for _, fn := range r.Functions {
		for _, v := range fn.Variables {
			if v.Provided == FromPlatform || v.Provided == FromResource {
				continue
			}
			if v.Required {
				req[v.Name] = true
			} else {
				opt[v.Name] = true
			}
		}
	}
	for name := range req {
		delete(opt, name)
	}
	for name := range req {
		required = append(required, name)
	}
	for name := range opt {
		optional = append(optional, name)
	}
	sortUTF16(required)
	sortUTF16(optional)
	return required, optional
}
