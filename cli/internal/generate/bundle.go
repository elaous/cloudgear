package generate

import (
	"path/filepath"
	"sort"

	"github.com/elaous/cloudgear/cli/internal/analyze"
	"github.com/elaous/cloudgear/cli/internal/bundle"
	"github.com/elaous/cloudgear/cli/internal/jsonx"
)

func absolute(root, file string) string {
	if filepath.IsAbs(file) {
		return file
	}
	return filepath.Join(root, file)
}

// jwtSettings is the settings object the TypeScript builds: issuer and header first, then the other keys in the order
// the options first set them.
func jwtSettings(j *analyze.JwtSettings) jsonx.Object {
	if j == nil {
		return nil
	}
	settings := jsonx.Object{{Key: "issuer", Value: jsonx.String(j.Issuer)}, {Key: "header", Value: jsonx.String(j.Header)}}
	for _, key := range j.Order {
		switch key {
		case "jwksUri":
			settings = append(settings, jsonx.Member{Key: key, Value: jsonx.String(j.JwksURI)})
		case "audience":
			if j.AudienceIsList {
				list := jsonx.Array{}
				for _, a := range j.Audience {
					list = append(list, jsonx.String(a))
				}
				settings = append(settings, jsonx.Member{Key: key, Value: list})
			} else if len(j.Audience) > 0 {
				settings = append(settings, jsonx.Member{Key: key, Value: jsonx.String(j.Audience[0])})
			}
		case "clockToleranceSeconds":
			var value jsonx.Value = jsonx.Number(j.ClockTolerance)
			if j.ClockTolerance == "Infinity" {
				value = jsonx.Null{}
			}
			settings = append(settings, jsonx.Member{Key: key, Value: value})
		}
	}
	return settings
}

func secretBindings(bindings []analyze.SecretBinding) *bundle.Secrets {
	if len(bindings) == 0 {
		return nil
	}
	list := jsonx.Array{}
	seen := map[string]bool{}
	var services []string
	for _, b := range bindings {
		member := jsonx.Object{{Key: "provider", Value: jsonx.String(b.Provider)}, {Key: "service", Value: jsonx.String(b.Service)}}
		if b.Region != "" {
			member = append(member, jsonx.Member{Key: "region", Value: jsonx.String(b.Region)})
		}
		member = append(member, jsonx.Member{Key: "path", Value: jsonx.String(b.Path)}, jsonx.Member{Key: "name", Value: jsonx.String(b.Name)})
		if b.Env != "" {
			member = append(member, jsonx.Member{Key: "env", Value: jsonx.String(b.Env)})
		}
		if b.All {
			member = append(member, jsonx.Member{Key: "all", Value: jsonx.Bool(true)})
		}
		list = append(list, member)
		if !seen[b.Service] {
			seen[b.Service] = true
			services = append(services, b.Service)
		}
	}
	sort.Strings(services)
	return &bundle.Secrets{Bindings: list, Services: services}
}

// Bundler builds the function bundles with the given bundler settings; use it as Options.Bundle.
func Bundler(opts bundle.Options) func(name, outDir string, spec BundleSpec) (file, sha256 string, err error) {
	return func(name, outDir string, spec BundleSpec) (string, string, error) {
		req := bundle.Request{
			Name:         name,
			SourceFile:   spec.SourceFile,
			ExportName:   spec.ExportName,
			Member:       spec.Member,
			Provider:     spec.Provider,
			TrustContext: spec.TrustContext,
			JWT:          jwtSettings(spec.JWT),
			Anonymous:    spec.Anonymous,
			PassRequest:  spec.PassRequest,
			ResponseKind: spec.ResponseKind,
			Secrets:      secretBindings(spec.Secrets),
			OutDir:       outDir,
		}
		for _, r := range spec.Routes {
			req.Routes = append(req.Routes, bundle.Route{Method: r.Method, Path: r.Path, Name: r.Name})
		}
		for _, f := range spec.Include {
			req.Include = append(req.Include, bundle.Include{Rel: f.Rel, Abs: f.Abs})
		}
		res, err := bundle.Run(req, opts)
		return res.File, res.SHA256, err
	}
}
