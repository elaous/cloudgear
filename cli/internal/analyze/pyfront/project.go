package pyfront

import (
	"errors"
	"fmt"
	"io/fs"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"github.com/elaous/cloudgear/cli/internal/confine"
)

var dateOnly = regexp.MustCompile(`^\d{4}-\d{2}-\d{2}$`)

var distributionName = regexp.MustCompile(`^([A-Za-z0-9]|[A-Za-z0-9][A-Za-z0-9._-]*[A-Za-z0-9])$`)

// ProjectName is `[project].name` of the pyproject.toml found from dir up to limit; "" when there is none or the
// project gives no name. A pyproject.toml the reader does not understand is an error.
func ProjectName(dir, limit string, fsOptions ...confine.Option) (string, error) {
	if limit == "" {
		limit = dir
	}
	c, err := confine.Open(limit, fsOptions...)
	if err != nil {
		return "", err
	}
	defer c.Close()
	if dir, err = filepath.Abs(dir); err != nil {
		return "", err
	}
	for d := dir; ; d = filepath.Dir(d) {
		file := filepath.Join(d, "pyproject.toml")
		if info, err := c.Stat(file); err == nil {
			if !info.Mode().IsRegular() {
				return "", fmt.Errorf("%s: not a regular file", file)
			}
			raw, err := c.ReadFile(file, maxSourceBytes)
			if err != nil {
				return "", fmt.Errorf("pyproject.toml: %w", err)
			}
			name, err := projectNameOf(raw)
			if err != nil {
				return "", fmt.Errorf("%s: %w", file, err)
			}
			return name, nil
		} else if !errors.Is(err, fs.ErrNotExist) {
			return "", fmt.Errorf("pyproject.toml: %w", err)
		}
		if d == c.Path() || filepath.Dir(d) == d {
			return "", nil
		}
	}
}

type tomlReader struct {
	src  string
	pos  int
	line int
}

func (r *tomlReader) fail(format string, args ...any) error {
	return fmt.Errorf("line %d: %s", r.line, fmt.Sprintf(format, args...))
}

func (r *tomlReader) eof() bool { return r.pos >= len(r.src) }

func (r *tomlReader) peek() byte {
	if r.eof() {
		return 0
	}
	return r.src[r.pos]
}

func (r *tomlReader) skipSpace() {
	for !r.eof() && (r.src[r.pos] == ' ' || r.src[r.pos] == '\t') {
		r.pos++
	}
}

// skipBlank skips whitespace, newlines and comments.
func (r *tomlReader) skipBlank() {
	for !r.eof() {
		switch c := r.src[r.pos]; {
		case c == '\n':
			r.line++
			r.pos++
		case c == ' ' || c == '\t' || c == '\r':
			r.pos++
		case c == '#':
			for !r.eof() && r.src[r.pos] != '\n' {
				r.pos++
			}
		default:
			return
		}
	}
}

// projectNameOf reads the name from the [project] table with a strict reader of the subset of TOML it needs. Every
// construct is parsed, so a file that is not valid TOML is refused instead of read in part.
func projectNameOf(raw []byte) (string, error) {
	r := &tomlReader{src: strings.ReplaceAll(strings.TrimPrefix(string(raw), "\ufeff"), "\r\n", "\n"), line: 1}
	if strings.ContainsRune(r.src, 0) {
		return "", errors.New("the file contains a null byte")
	}
	table := ""
	tables := map[string]bool{}
	name, haveName := "", false
	for {
		r.skipBlank()
		if r.eof() {
			break
		}
		if r.peek() == '[' {
			array := strings.HasPrefix(r.src[r.pos:], "[[")
			r.pos++
			if array {
				r.pos++
			}
			r.skipSpace()
			keys, err := r.keyPath()
			if err != nil {
				return "", err
			}
			r.skipSpace()
			closer := "]"
			if array {
				closer = "]]"
			}
			if !strings.HasPrefix(r.src[r.pos:], closer) {
				return "", r.fail("a table header is not closed")
			}
			r.pos += len(closer)
			table = strings.Join(keys, ".")
			if array && table == "project" {
				return "", r.fail("[project] is a table, not an array of tables")
			}
			if array {
				table = "[[" + table + "]]"
			} else {
				if tables[table] {
					return "", r.fail("the table [%s] is defined twice", table)
				}
				tables[table] = true
			}
		} else {
			keys, err := r.keyPath()
			if err != nil {
				return "", err
			}
			r.skipSpace()
			if r.peek() != '=' {
				return "", r.fail("a key is not followed by =")
			}
			r.pos++
			r.skipSpace()
			full := strings.Join(keys, ".")
			if table != "" {
				full = table + "." + full
			}
			text, isString, err := r.value()
			if err != nil {
				return "", err
			}
			switch {
			case full == "project":
				return "", r.fail("define [project] as a table, not as a value")
			case strings.HasPrefix(full, "project.") && !strings.HasPrefix(table, "[["):
				if full == "project.name" {
					if !isString {
						return "", r.fail("[project].name must be a string")
					}
					if haveName {
						return "", r.fail("[project].name is given twice")
					}
					name, haveName = text, true
				}
			}
		}
		r.skipSpace()
		if r.peek() == '#' {
			for !r.eof() && r.src[r.pos] != '\n' {
				r.pos++
			}
		}
		if !r.eof() && r.peek() != '\n' {
			return "", r.fail("unexpected text after a value")
		}
	}
	if haveName && !distributionName.MatchString(name) {
		return "", fmt.Errorf("[project].name %q is not a valid distribution name", name)
	}
	return name, nil
}

func (r *tomlReader) keyPath() ([]string, error) {
	var keys []string
	for {
		r.skipSpace()
		key, err := r.key()
		if err != nil {
			return nil, err
		}
		keys = append(keys, key)
		r.skipSpace()
		if r.peek() != '.' {
			return keys, nil
		}
		r.pos++
	}
}

func (r *tomlReader) key() (string, error) {
	switch c := r.peek(); {
	case c == '"':
		s, err := r.basicString()
		return s, err
	case c == '\'':
		return r.literalString()
	}
	start := r.pos
	for !r.eof() {
		c := r.src[r.pos]
		if c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '_' || c == '-' {
			r.pos++
			continue
		}
		break
	}
	if r.pos == start {
		return "", r.fail("a key is expected")
	}
	return r.src[start:r.pos], nil
}

func (r *tomlReader) basicString() (string, error) {
	if strings.HasPrefix(r.src[r.pos:], `"""`) {
		return "", r.fail("a multi-line string cannot be used here")
	}
	r.pos++
	var out strings.Builder
	for {
		if r.eof() || r.src[r.pos] == '\n' {
			return "", r.fail("a string is not closed")
		}
		c := r.src[r.pos]
		r.pos++
		switch c {
		case '"':
			return out.String(), nil
		case '\\':
			if r.eof() {
				return "", r.fail("a string is not closed")
			}
			e := r.src[r.pos]
			r.pos++
			switch e {
			case 'b':
				out.WriteByte('\b')
			case 't':
				out.WriteByte('\t')
			case 'n':
				out.WriteByte('\n')
			case 'f':
				out.WriteByte('\f')
			case 'r':
				out.WriteByte('\r')
			case '"', '\\':
				out.WriteByte(e)
			case 'u', 'U':
				width := 4
				if e == 'U' {
					width = 8
				}
				if r.pos+width > len(r.src) {
					return "", r.fail("a unicode escape is cut short")
				}
				v, err := strconv.ParseUint(r.src[r.pos:r.pos+width], 16, 32)
				if err != nil || v > 0x10FFFF || v >= 0xD800 && v < 0xE000 {
					return "", r.fail("a unicode escape is invalid")
				}
				out.WriteRune(rune(v))
				r.pos += width
			default:
				return "", r.fail("an escape sequence is invalid")
			}
		default:
			if c < 0x20 && c != '\t' {
				return "", r.fail("a control character is in a string")
			}
			out.WriteByte(c)
		}
	}
}

func (r *tomlReader) literalString() (string, error) {
	if strings.HasPrefix(r.src[r.pos:], "'''") {
		return "", r.fail("a multi-line string cannot be used here")
	}
	r.pos++
	start := r.pos
	for !r.eof() && r.src[r.pos] != '\'' && r.src[r.pos] != '\n' {
		r.pos++
	}
	if r.eof() || r.src[r.pos] != '\'' {
		return "", r.fail("a string is not closed")
	}
	s := r.src[start:r.pos]
	r.pos++
	return s, nil
}

// multiline skips a multi-line string closed by quote.
func (r *tomlReader) multiline(quote string) error {
	r.pos += 3
	for !r.eof() {
		if quote == `"""` && r.src[r.pos] == '\\' {
			r.pos += 2
			continue
		}
		if strings.HasPrefix(r.src[r.pos:], quote) {
			r.pos += 3
			for strings.HasPrefix(r.src[r.pos:], quote[:1]) && r.pos < len(r.src) {
				r.pos++
			}
			return nil
		}
		if r.src[r.pos] == '\n' {
			r.line++
		}
		r.pos++
	}
	return r.fail("a multi-line string is not closed")
}

// value reads one value; for a single-line string it returns the text.
func (r *tomlReader) value() (text string, isString bool, err error) {
	switch c := r.peek(); {
	case strings.HasPrefix(r.src[r.pos:], `"""`):
		return "", false, r.multiline(`"""`)
	case strings.HasPrefix(r.src[r.pos:], "'''"):
		return "", false, r.multiline("'''")
	case c == '"':
		s, err := r.basicString()
		return s, true, err
	case c == '\'':
		s, err := r.literalString()
		return s, true, err
	case c == '[':
		r.pos++
		for {
			r.skipBlank()
			if r.peek() == ']' {
				r.pos++
				return "", false, nil
			}
			if _, _, err := r.value(); err != nil {
				return "", false, err
			}
			r.skipBlank()
			switch r.peek() {
			case ',':
				r.pos++
			case ']':
			default:
				return "", false, r.fail("an array is not closed")
			}
		}
	case c == '{':
		r.pos++
		for {
			r.skipSpace()
			if r.peek() == '}' {
				r.pos++
				return "", false, nil
			}
			if _, err := r.keyPath(); err != nil {
				return "", false, err
			}
			r.skipSpace()
			if r.peek() != '=' {
				return "", false, r.fail("an inline table key is not followed by =")
			}
			r.pos++
			r.skipSpace()
			if _, _, err := r.value(); err != nil {
				return "", false, err
			}
			r.skipSpace()
			switch r.peek() {
			case ',':
				r.pos++
			case '}':
			default:
				return "", false, r.fail("an inline table is not closed")
			}
		}
	}
	start := r.pos
	for !r.eof() {
		c := r.src[r.pos]
		if c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || strings.IndexByte("_+-.:", c) >= 0 {
			r.pos++
			continue
		}
		break
	}
	if r.pos == start {
		return "", false, r.fail("a value is expected")
	}
	if r.pos-start == len("2006-01-02") && dateOnly.MatchString(r.src[start:r.pos]) && r.pos+1 < len(r.src) && r.src[r.pos] == ' ' && r.src[r.pos+1] >= '0' && r.src[r.pos+1] <= '9' {
		r.pos++
		for !r.eof() && (r.src[r.pos] >= '0' && r.src[r.pos] <= '9' || strings.IndexByte("+-.:Zz", r.src[r.pos]) >= 0) {
			r.pos++
		}
	}
	return r.src[start:r.pos], false, nil
}
