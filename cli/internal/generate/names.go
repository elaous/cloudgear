package generate

import (
	"crypto/sha256"
	"encoding/hex"
	"regexp"
	"sort"
	"strings"
	"unicode/utf16"
)

var (
	nameChars    = regexp.MustCompile(`[^A-Za-z0-9_-]+`)
	projectChars = regexp.MustCompile(`[^A-Za-z0-9-]+`)
)

func sanitizeName(name string) string {
	out := strings.Trim(nameChars.ReplaceAllString(name, "-"), "-")
	if out == "" {
		return "fn"
	}
	return out
}

// fitName truncates a long name and appends a hash of the whole name.
func fitName(name string, max int) string {
	if utf16Len(name) <= max {
		return name
	}
	sum := sha256.Sum256([]byte(name))
	hash := hex.EncodeToString(sum[:])[:8]
	return truncateUTF16(name, max-len(hash)-1) + "-" + hash
}

func utf16Len(s string) int {
	n := 0
	for _, r := range s {
		if r >= 0x10000 {
			n += 2
		} else {
			n++
		}
	}
	return n
}

func truncateUTF16(s string, n int) string {
	var b strings.Builder
	count := 0
	for _, r := range s {
		w := 1
		if r >= 0x10000 {
			w = 2
		}
		if count+w > n {
			break
		}
		b.WriteRune(r)
		count += w
	}
	return b.String()
}

// sanitizeProject turns a package name into a project name.
func sanitizeProject(name string) string {
	name = strings.TrimPrefix(name, "@")
	name = strings.ToLower(strings.Trim(projectChars.ReplaceAllString(name, "-"), "-"))
	if name == "" {
		return "app"
	}
	return name
}

// sortUTF16 sorts the way JavaScript's default sort does: by UTF-16 code unit.
func sortUTF16(list []string) {
	sort.Slice(list, func(i, j int) bool {
		a, b := utf16.Encode([]rune(list[i])), utf16.Encode([]rune(list[j]))
		for k := 0; k < len(a) && k < len(b); k++ {
			if a[k] != b[k] {
				return a[k] < b[k]
			}
		}
		return len(a) < len(b)
	})
}
