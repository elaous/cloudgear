package functions

import (
	"fmt"
	"regexp"
)

var artifactName = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_-]{0,63}$`)

type artifact struct {
	path         string
	architecture string
	name         string
}

// ArtifactOption configures WithArtifact.
type ArtifactOption func(*artifact)

// WithArchitecture sets the Lambda architecture of the artifact: "x86_64" or "arm64".
func WithArchitecture(architecture string) ArtifactOption {
	return func(a *artifact) { a.architecture = architecture }
}

// WithFunctionName names the deployed function; the default is the zip's file name without its extension.
func WithFunctionName(name string) ArtifactOption {
	return func(a *artifact) { a.name = name }
}

// WithArtifact names the zip the user built from this program; cloudgear generate deploys it as the function
// for every route. The path MUST be a string literal or a constant of the same file, inside the project, relative to the directory of the
// setup file.
func WithArtifact(path string, options ...ArtifactOption) RouterOption {
	return func(r *Router) {
		a := &artifact{path: path}
		for _, option := range options {
			option(a)
		}
		r.artifact = a
	}
}

func (a *artifact) check() error {
	if a.path == "" {
		return fmt.Errorf("Artifact path must not be empty")
	}
	if a.architecture != "" && a.architecture != "x86_64" && a.architecture != "arm64" {
		return fmt.Errorf(`Artifact architecture must be "x86_64" or "arm64", got %q`, a.architecture)
	}
	if a.name != "" && !artifactName.MatchString(a.name) {
		return fmt.Errorf(`Artifact function name %q must start with a letter and use up to 64 letters, digits, "_" or "-"`, a.name)
	}
	return nil
}
