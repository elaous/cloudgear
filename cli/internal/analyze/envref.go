package analyze

import (
	"regexp"
	"strings"

	"github.com/elaous/cloudgear/cli/internal/prototxt"
)

var (
	envReferenceSyntax = regexp.MustCompile(prototxt.RefOpen + `[A-Za-z_][A-Za-z0-9_]*` + prototxt.RefClose)
	envVariableName    = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)
)

func envReferenceText(name string) string { return prototxt.RefOpen + name + prototxt.RefClose }

// showEnvReferences renders the markers as ${NAME} for messages.
func showEnvReferences(s string) string {
	return strings.NewReplacer(prototxt.RefOpen, "${", prototxt.RefClose, "}").Replace(s)
}
