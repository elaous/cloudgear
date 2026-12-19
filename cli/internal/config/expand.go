package config

import (
	"fmt"
	"regexp"
	"sort"
	"strings"
)

var reference = regexp.MustCompile(`\$?\$\{([A-Za-z_][A-Za-z0-9_]*)\}`)

// Expand replaces each ${NAME} in a config text with the value lookup returns. $${NAME} stays a literal ${NAME}.
// It fails naming every variable that is unset or empty, or whose value cannot sit inside a quoted string.
func Expand(text string, lookup func(string) (string, bool)) (string, error) {
	var unset, invalid []string
	out := reference.ReplaceAllStringFunc(text, func(match string) string {
		if strings.HasPrefix(match, "$$") {
			return match[1:]
		}
		name := match[2 : len(match)-1]
		value, ok := lookup(name)
		switch {
		case !ok || value == "":
			unset = append(unset, name)
		case strings.ContainsAny(value, "\r\n"):
			invalid = append(invalid, name)
		default:
			return strings.NewReplacer(`\`, `\\`, `"`, `\"`).Replace(value)
		}
		return match
	})
	if len(unset) > 0 {
		return "", fmt.Errorf("cloudgear config: environment variable %s referenced as ${NAME} is unset or empty; export it before running", names(unset))
	}
	if len(invalid) > 0 {
		return "", fmt.Errorf("cloudgear config: environment variable %s contains a line break", names(invalid))
	}
	return out, nil
}

func names(list []string) string {
	sort.Strings(list)
	var out []string
	for i, n := range list {
		if i == 0 || n != list[i-1] {
			out = append(out, n)
		}
	}
	return strings.Join(out, ", ")
}
