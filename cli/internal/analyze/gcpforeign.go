package analyze

import (
	"archive/zip"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/elaous/cloudgear/cli/internal/confine"
	"github.com/elaous/cloudgear/cli/internal/providers"
)

// DefaultGCPGoRuntime is the runtime of a Go function that names none.
const DefaultGCPGoRuntime = "go127"

// gcpSourceSettings validates a source zip's runtime and entry point.
func gcpSourceSettings(at, runtime, entryPoint, architecture, defaultRuntime, language string) (string, string, error) {
	if architecture != "" {
		return "", "", fmt.Errorf("%s: the architecture does not apply to provider gcp; Cloud Functions builds the source for its own", at)
	}
	if runtime == "" {
		runtime = defaultRuntime
	}
	if !providers.GCPSourceRuntimes[runtime] || !strings.HasPrefix(runtime, language) {
		return "", "", fmt.Errorf(`%s: runtime "%s" is not a Cloud Functions %s runtime the CLI deploys (%s)`, at, runtime, language, gcpRuntimeList(language))
	}
	if entryPoint == "" {
		entryPoint = providers.DefaultGCPEntryPoint
	}
	if !providers.GCPEntryPoint.MatchString(entryPoint) {
		return "", "", fmt.Errorf(`%s: the entry point "%s" must be an identifier of up to 128 characters`, at, entryPoint)
	}
	return runtime, entryPoint, nil
}

func gcpRuntimeList(language string) string {
	var ids []string
	for id := range providers.GCPSourceRuntimes {
		if strings.HasPrefix(id, language) {
			ids = append(ids, id)
		}
	}
	slices.Sort(ids)
	return strings.Join(ids, ", ")
}

// checkGCPForeign refuses what a source function on gcp cannot carry.
func checkGCPForeign(provider string, setup *foreignSetup) error {
	if provider != "gcp" {
		return nil
	}
	if len(setup.Secrets) > 0 || len(setup.SecretUses) > 0 {
		return unsupported("a secret store in a function on provider gcp; the CLI grants secrets on aws only")
	}
	return nil
}

// checkGCPSourceZip requires exactly one regular marker file at the zip's top level.
func checkGCPSourceZip(root *confine.Root, path string, size int64, marker string) error {
	return checkZip(root, path, size, func(files []*zip.File) error {
		return checkMarkerEntry(files, marker)
	})
}

func checkMarkerEntry(files []*zip.File, marker string) error {
	found := 0
	for _, f := range files {
		if f.Name != marker {
			continue
		}
		if !f.Mode().IsRegular() {
			return fmt.Errorf("holds a %s entry that is not a regular file", marker)
		}
		found++
	}
	switch {
	case found == 0:
		return errors.New("has no " + marker + " entry at its top level")
	case found > 1:
		return fmt.Errorf("holds %s more than once", marker)
	}
	return nil
}
