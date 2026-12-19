// Package prototxt reads and writes the text-format dialect cloudgear emits.
package prototxt

import (
	"fmt"
	"strings"
	"unicode/utf8"
)

// Value is a String, Number, Bool or Message.
type Value interface{ isValue() }

type String string

// Number keeps its source text so encoding is byte-stable.
type Number string
type Bool bool

type Field struct {
	Name  string
	Value Value
	// Line is the source line of the field name when parsed; zero otherwise.
	Line int
}

// Message is an ordered list of fields; repeated fields repeat the name.
type Message []Field

func (String) isValue()  {}
func (Number) isValue()  {}
func (Bool) isValue()    {}
func (Message) isValue() {}

// Get returns the first field named name.
func (m Message) Get(name string) (Value, bool) {
	for _, f := range m {
		if f.Name == name {
			return f.Value, true
		}
	}
	return nil, false
}

// Encode renders the message in the dialect the package reads.
func Encode(m Message, header []string) string {
	var lines []string
	for _, h := range header {
		lines = append(lines, "# "+h)
	}
	if len(lines) > 0 {
		lines = append(lines, "")
	}
	encodeFields(m, 0, &lines)
	return strings.Join(lines, "\n") + "\n"
}

func encodeFields(m Message, depth int, lines *[]string) {
	indent := strings.Repeat("  ", depth)
	for _, f := range m {
		switch v := f.Value.(type) {
		case Message:
			*lines = append(*lines, indent+f.Name+" {")
			encodeFields(v, depth+1, lines)
			*lines = append(*lines, indent+"}")
		case String:
			*lines = append(*lines, indent+f.Name+": "+Quote(ConfigText(string(v))))
		case Number:
			*lines = append(*lines, indent+f.Name+": "+string(v))
		case Bool:
			*lines = append(*lines, fmt.Sprintf("%s%s: %t", indent, f.Name, bool(v)))
		}
	}
}

// Quote mirrors JSON.stringify for strings.
func Quote(s string) string {
	var b strings.Builder
	b.WriteByte('"')
	for _, r := range s {
		switch r {
		case '"':
			b.WriteString(`\"`)
		case '\\':
			b.WriteString(`\\`)
		case '\b':
			b.WriteString(`\b`)
		case '\f':
			b.WriteString(`\f`)
		case '\n':
			b.WriteString(`\n`)
		case '\r':
			b.WriteString(`\r`)
		case '\t':
			b.WriteString(`\t`)
		default:
			if r < 0x20 {
				fmt.Fprintf(&b, `\u%04x`, r)
			} else if r == utf8.RuneError {
				b.WriteString(`�`)
			} else {
				b.WriteRune(r)
			}
		}
	}
	b.WriteByte('"')
	return b.String()
}

// RefOpen and RefClose wrap the name of an env reference inside a value the analyzer holds.
const (
	RefOpen  = "\x00"
	RefClose = "\x01"
)

// ConfigText turns the analyzer's reference markers into ${NAME} for a config value. A literal ${ is written $${,
// and a literal $ that precedes a reference is written ${$}, so config.Expand reads every value back exactly.
func ConfigText(s string) string {
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		next := ""
		if i+1 < len(s) {
			next = s[i+1 : i+2]
		}
		switch {
		case s[i] == RefOpen[0]:
			b.WriteString("${")
		case s[i] == RefClose[0]:
			b.WriteByte('}')
		case s[i] == '$' && dollarsBeforeReference(s[i:]):
			b.WriteString("${$}")
		case s[i] == '$' && next == "{":
			b.WriteString("$$")
		default:
			b.WriteByte(s[i])
		}
	}
	return b.String()
}

func dollarsBeforeReference(s string) bool {
	return strings.HasPrefix(strings.TrimLeft(s, "$"), RefOpen)
}

// FromConfigText is the inverse of ConfigText: it turns written config text back into the analyzer's form.
func FromConfigText(s string) string {
	var b strings.Builder
	for i := 0; i < len(s); {
		switch {
		case strings.HasPrefix(s[i:], "$${"):
			b.WriteString("${")
			i += 3
		case strings.HasPrefix(s[i:], "${$}"):
			b.WriteByte('$')
			i += 4
		case strings.HasPrefix(s[i:], "${"):
			end := strings.IndexByte(s[i:], '}')
			if end < 0 {
				b.WriteString(s[i:])
				return b.String()
			}
			b.WriteString(RefOpen + s[i+2:i+end] + RefClose)
			i += end + 1
		default:
			b.WriteByte(s[i])
			i++
		}
	}
	return b.String()
}
