// Package envfile reads dotenv files the way src/secrets/envfile.ts does.
package envfile

import (
	"fmt"
	"regexp"
	"strings"
)

const space = `\t\n\x0b\x0c\r \x{a0}\x{1680}\x{2000}-\x{200a}\x{2028}\x{2029}\x{202f}\x{205f}\x{3000}\x{feff}`

var (
	assignment = regexp.MustCompile(`^(?:export[` + space + `]+)?([A-Za-z_][A-Za-z0-9_]*)[` + space + `]*=[` + space + `]*([^\n\r\x{2028}\x{2029}]*)$`)
	comment    = regexp.MustCompile(`[` + space + `]+#[^\n\r\x{2028}\x{2029}]*$`)
	escape     = regexp.MustCompile(`\\([nrt"\\])`)
)

// JSSpace trims what JavaScript's String.prototype.trim does.
func jsTrim(s string) string {
	return strings.TrimFunc(s, func(r rune) bool {
		switch r {
		case '\t', '\n', '\v', '\f', '\r', ' ', 0xa0, 0x1680, 0x2028, 0x2029, 0x202f, 0x205f, 0x3000, 0xfeff:
			return true
		}
		return r >= 0x2000 && r <= 0x200a
	})
}

// Parse reads KEY=value lines. Errors name the file and line, never a value.
func Parse(text, file string) (map[string]string, error) {
	values, _, err := ParseOrdered(text, file)
	return values, err
}

// ParseOrdered is Parse plus the keys in first-seen order, as a JavaScript object lists them.
func ParseOrdered(text, file string) (map[string]string, []string, error) {
	values := map[string]string{}
	var keys []string
	set := func(key, value string) {
		if _, seen := values[key]; !seen {
			keys = append(keys, key)
		}
		values[key] = value
	}
	lines := strings.Split(strings.ReplaceAll(strings.TrimPrefix(text, "\ufeff"), "\r\n", "\n"), "\n")
	for index := 0; index < len(lines); index++ {
		line := jsTrim(lines[index])
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		match := assignment.FindStringSubmatch(line)
		if match == nil {
			return nil, nil, fmt.Errorf("%s:%d: expected KEY=value", file, index+1)
		}
		key, rest := match[1], match[2]
		if rest != "" && (rest[0] == '"' || rest[0] == '\'') {
			quote := rest[0]
			body := rest[1:]
			end := closingQuote(body, quote)
			start := index
			for end == -1 && index+1 < len(lines) {
				index++
				body += "\n" + lines[index]
				end = closingQuote(body, quote)
			}
			if end == -1 {
				return nil, nil, fmt.Errorf("%s:%d: the quoted value of %s is never closed", file, start+1, key)
			}
			tail := jsTrim(body[end+1:])
			if tail != "" && !strings.HasPrefix(tail, "#") {
				return nil, nil, fmt.Errorf("%s:%d: unexpected text after the quoted value of %s", file, start+1, key)
			}
			quoted := body[:end]
			if quote == '"' {
				quoted = unescape(quoted)
			}
			set(key, quoted)
		} else {
			set(key, jsTrim(comment.ReplaceAllString(rest, "")))
		}
	}
	return values, keys, nil
}

func closingQuote(body string, quote byte) int {
	for i := 0; i < len(body); i++ {
		if quote == '"' && body[i] == '\\' {
			i++
		} else if body[i] == quote {
			return i
		}
	}
	return -1
}

func unescape(value string) string {
	return escape.ReplaceAllStringFunc(value, func(m string) string {
		switch m[1] {
		case 'n':
			return "\n"
		case 'r':
			return "\r"
		case 't':
			return "\t"
		}
		return m[1:]
	})
}
