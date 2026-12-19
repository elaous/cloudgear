package config

import (
	"fmt"
	"regexp"
	"sort"
	"strings"
)

var reference = regexp.MustCompile(`\$?\$\{([A-Za-z_][A-Za-z0-9_]*)\}`)

// Expand replaces each ${NAME} inside a quoted string of a config text with the value lookup returns. $${NAME}
// stays a literal ${NAME}; text outside quotes and comments is copied as it is. It fails naming every variable that
// is unset or empty, or whose value has a line break.
func Expand(text string, lookup func(string) (string, bool)) (string, error) {
	var unset, invalid []string
	var out strings.Builder
	for i := 0; i < len(text); {
		c := text[i]
		switch {
		case c == '#':
			j := strings.IndexByte(text[i:], '\n')
			if j < 0 {
				j = len(text) - i
			}
			out.WriteString(text[i : i+j])
			i += j
		case c == '"' || c == '\'':
			j := i + 1
			for j < len(text) && text[j] != c && text[j] != '\n' {
				if text[j] == '\\' {
					j++
				}
				j++
			}
			if j > len(text) {
				j = len(text)
			}
			out.WriteByte(c)
			out.WriteString(expandString(text[i+1:j], c, lookup, &unset, &invalid))
			if j < len(text) && text[j] == c {
				out.WriteByte(c)
				j++
			}
			i = j
		default:
			out.WriteByte(c)
			i++
		}
	}
	if len(unset) > 0 {
		return "", fmt.Errorf("cloudgear config: environment variable %s referenced as ${NAME} is unset or empty; export it before running", names(unset))
	}
	if len(invalid) > 0 {
		return "", fmt.Errorf("cloudgear config: environment variable %s contains a line break", names(invalid))
	}
	return out.String(), nil
}

func expandString(body string, quote byte, lookup func(string) (string, bool), unset, invalid *[]string) string {
	escape := strings.NewReplacer(`\`, `\\`, string(quote), `\`+string(quote))
	return reference.ReplaceAllStringFunc(body, func(match string) string {
		if strings.HasPrefix(match, "$$") {
			return match[1:]
		}
		name := match[2 : len(match)-1]
		value, ok := lookup(name)
		switch {
		case !ok || value == "":
			*unset = append(*unset, name)
		case strings.ContainsAny(value, "\r\n"):
			*invalid = append(*invalid, name)
		default:
			return escape.Replace(value)
		}
		return match
	})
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
