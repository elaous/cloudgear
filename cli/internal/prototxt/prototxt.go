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

// Encode renders the message exactly as src/config/prototxt.ts does.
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
			*lines = append(*lines, indent+f.Name+": "+Quote(string(v)))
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
