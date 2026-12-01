// Package site holds what `cloudgear generate` does with a static site's files: matching globs the way Bun does,
// listing the files and hashing them.
package site

import (
	"strings"
	"unicode/utf8"
)

// Match reports whether a glob matches a slash-separated key, as Bun.Glob.match does.
func Match(pattern, key string) bool {
	if strings.HasPrefix(pattern, "!") {
		return !Match(pattern[1:], key)
	}
	if key == "" {
		for _, p := range expandBraces(pattern) {
			if strings.Trim(p, "*") == "" {
				return true
			}
		}
		return false
	}
	for _, p := range expandBraces(pattern) {
		if matchPlain(p, key, true) {
			return true
		}
	}
	return false
}

// expandBraces turns `a{b,c}d` into `abd` and `acd`; nested braces expand recursively. A brace that does not close
// is a literal.
func expandBraces(p string) []string {
	open := -1
	depth := 0
	for i := 0; i < len(p); i++ {
		switch p[i] {
		case '\\':
			i++
		case '[':
			// a class hides its braces
			if end := classEnd(p, i); end > 0 {
				i = end
			}
		case '{':
			if depth == 0 {
				open = i
			}
			depth++
		case '}':
			if depth > 0 {
				depth--
				if depth == 0 {
					var out []string
					for _, alt := range splitTop(p[open+1 : i]) {
						for _, rest := range expandBraces(p[:open] + alt + p[i+1:]) {
							out = append(out, rest)
						}
					}
					return out
				}
			}
		}
	}
	return []string{p}
}

func splitTop(s string) []string {
	var parts []string
	depth, start := 0, 0
	for i := 0; i < len(s); i++ {
		switch s[i] {
		case '\\':
			i++
		case '{':
			depth++
		case '}':
			depth--
		case ',':
			if depth == 0 {
				parts = append(parts, s[start:i])
				start = i + 1
			}
		}
	}
	return append(parts, s[start:])
}

// classEnd is the index of the `]` that closes the class opening at i, or -1.
func classEnd(p string, i int) int {
	j := i + 1
	if j < len(p) && (p[j] == '!' || p[j] == '^') {
		j++
	}
	if j < len(p) && p[j] == ']' {
		j++
	}
	for ; j < len(p); j++ {
		if p[j] == '\\' {
			j++
			continue
		}
		if p[j] == ']' {
			return j
		}
	}
	return -1
}

// matchPlain matches a brace-free pattern; atStart says the pattern begins a path segment, where `**` spans directories.
func matchPlain(p, k string, atStart bool) bool {
	if p == "" {
		return k == ""
	}
	if atStart && strings.HasPrefix(p, "**") && (len(p) == 2 || p[2] == '/') {
		if len(p) == 2 {
			return true
		}
		rest := p[3:]
		if matchPlain(rest, k, true) {
			return true
		}
		for i := 1; i < len(k); i++ {
			if k[i] == '/' && matchPlain(rest, k[i+1:], true) {
				return true
			}
		}
		return false
	}
	switch p[0] {
	case '*':
		rest := p[1:]
		for i := 0; ; i++ {
			if matchPlain(rest, k[i:], false) {
				return true
			}
			if i >= len(k) || k[i] == '/' {
				return false
			}
		}
	case '?':
		if k == "" || k[0] == '/' {
			return false
		}
		_, size := utf8.DecodeRuneInString(k)
		return matchPlain(p[1:], k[size:], false)
	case '[':
		if end := classEnd(p, 0); end > 0 && k != "" {
			r, size := utf8.DecodeRuneInString(k)
			return inClass(p[1:end], r) && matchPlain(p[end+1:], k[size:], r == '/')
		}
	case '\\':
		if len(p) > 1 {
			return k != "" && k[0] == p[1] && matchPlain(p[2:], k[1:], p[1] == '/')
		}
	}
	return k != "" && k[0] == p[0] && matchPlain(p[1:], k[1:], p[0] == '/')
}

func inClass(class string, c rune) bool {
	negate := false
	if class != "" && (class[0] == '!' || class[0] == '^') {
		negate, class = true, class[1:]
	}
	runes := []rune(class)
	matched := false
	for i := 0; i < len(runes); i++ {
		lo := runes[i]
		if lo == '\\' && i+1 < len(runes) {
			i++
			lo = runes[i]
		}
		if i+2 < len(runes) && runes[i+1] == '-' {
			if lo <= c && c <= runes[i+2] {
				matched = true
			}
			i += 2
			continue
		}
		if lo == c {
			matched = true
		}
	}
	return matched != negate
}

// Supported says the port reproduces Bun for this pattern; empty brace alternatives and mid-segment `**` are not covered.
func Supported(pattern string) bool {
	if strings.Contains(pattern, "{,") || strings.Contains(pattern, ",}") || strings.Contains(pattern, ",,") {
		return false
	}
	for _, p := range expandBraces(strings.TrimPrefix(pattern, "!")) {
		for i := 0; i+1 < len(p); i++ {
			if p[i] == '\\' {
				i++
			} else if p[i] == '*' && p[i+1] == '*' && i > 0 && p[i-1] != '/' && p[i-1] != '*' {
				return false
			}
		}
	}
	return true
}
