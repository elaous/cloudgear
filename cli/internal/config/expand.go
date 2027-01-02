package config

import (
	"fmt"
	"regexp"
	"sort"
	"strings"
)

var reference = regexp.MustCompile(`^\$\{([A-Za-z_][A-Za-z0-9_]*)\}`)

// Expand replaces each ${NAME} inside a quoted string of a config text with the value lookup returns. $${ is a
// literal ${ and ${$} a literal $; text outside quotes and comments is copied as it is. It fails naming every variable that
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
	if err := refusal(unset, invalid); err != nil {
		return "", err
	}
	return out.String(), nil
}

func refusal(unset, invalid []string) error {
	if len(unset) > 0 {
		return fmt.Errorf("cloudgear config: environment variable %s referenced as ${NAME} is unset or empty; export it before running", names(unset))
	}
	if len(invalid) > 0 {
		return fmt.Errorf("cloudgear config: environment variable %s contains a line break", names(invalid))
	}
	return nil
}

func expandString(body string, quote byte, lookup func(string) (string, bool), unset, invalid *[]string) string {
	escape := strings.NewReplacer(`\`, `\\`, string(quote), `\`+string(quote))
	return fill(body, escape.Replace, lookup, unset, invalid)
}

// ExpandValues fills the references of decoded values in place.
func ExpandValues(values []*string, lookup func(string) (string, bool)) error {
	var unset, invalid []string
	for _, v := range values {
		*v = fill(*v, func(s string) string { return s }, lookup, &unset, &invalid)
	}
	return refusal(unset, invalid)
}

func fill(body string, escape func(string) string, lookup func(string) (string, bool), unset, invalid *[]string) string {
	var out strings.Builder
	for i := 0; i < len(body); {
		switch {
		case strings.HasPrefix(body[i:], "$${"):
			out.WriteString("${")
			i += 3
		case strings.HasPrefix(body[i:], "${$}"):
			out.WriteByte('$')
			i += 4
		default:
			if m := reference.FindStringSubmatch(body[i:]); m != nil && strings.HasPrefix(body[i:], "${") {
				value, ok := lookup(m[1])
				switch {
				case !ok || value == "":
					*unset = append(*unset, m[1])
				case strings.ContainsAny(value, "\r\n"):
					*invalid = append(*invalid, m[1])
				default:
					out.WriteString(escape(value))
				}
				i += len(m[0])
				continue
			}
			out.WriteByte(body[i])
			i++
		}
	}
	return out.String()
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
