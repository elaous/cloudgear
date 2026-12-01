// Package localenv adds the variables the functions read to a dotenv file, as src/localenv.ts does.
package localenv

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

const header = "# Added by `cloudgear generate`: variables the functions read. Values stay yours."

// Update is what Apply did to the file.
type Update struct {
	File    string
	Created bool
	Added   []string
	// Skipped are names that are not valid dotenv keys.
	Skipped []string
}

var validName = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_.-]*$`)

var lineBreak = regexp.MustCompile("[\n\r  ]")

// declares: a line that sets the name, possibly commented out or exported (JavaScript's multiline ^ starts a line after
// any line terminator).
func declares(text, name string) bool {
	re := regexp.MustCompile(`^[ \t]*(?:#[ \t]*)?(?:export[ \t]+)?` + regexp.QuoteMeta(name) + `[ \t]*=`)
	for _, line := range lineBreak.Split(text, -1) {
		if re.MatchString(line) {
			return true
		}
	}
	return false
}

// Apply appends the names the file lacks, required ones as `NAME=` and optional ones commented out; existing lines stay.
func Apply(file string, required, optional []string) (Update, error) {
	info, statErr := os.Stat(file)
	exists := statErr == nil
	if exists && !info.Mode().IsRegular() {
		return Update{}, fmt.Errorf("%s is not a file", file)
	}
	var raw string
	if exists {
		data, err := os.ReadFile(file)
		if err != nil {
			return Update{}, err
		}
		raw = string(data)
	}
	text := strings.TrimPrefix(raw, "\ufeff")
	var skipped, addRequired, addOptional []string
	for _, name := range append(append([]string{}, required...), optional...) {
		if !validName.MatchString(name) {
			skipped = append(skipped, name)
		}
	}
	for _, name := range required {
		if validName.MatchString(name) && !declares(text, name) {
			addRequired = append(addRequired, name)
		}
	}
	for _, name := range optional {
		if validName.MatchString(name) && !declares(text, name) {
			addOptional = append(addOptional, name)
		}
	}
	added := append(append([]string{}, addRequired...), addOptional...)
	if len(added) == 0 {
		return Update{File: file, Added: added, Skipped: skipped}, nil
	}
	eol := "\n"
	if strings.Contains(text, "\r\n") {
		eol = "\r\n"
	}
	var lines []string
	if !strings.Contains(text, header) {
		lines = append(lines, header)
	}
	for _, name := range addRequired {
		lines = append(lines, name+"=")
	}
	for _, name := range addOptional {
		lines = append(lines, "# "+name+"=")
	}
	separator := ""
	switch {
	case text == "":
	case strings.HasSuffix(text, "\n"):
		separator = eol
	default:
		separator = eol + eol
	}
	if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
		return Update{}, err
	}
	bom := ""
	if exists && strings.HasPrefix(raw, "\ufeff") {
		bom = "\ufeff"
	}
	if err := os.WriteFile(file, []byte(bom+text+separator+strings.Join(lines, eol)+eol), 0o600); err != nil {
		return Update{}, err
	}
	return Update{File: file, Created: !exists, Added: added, Skipped: skipped}, nil
}
