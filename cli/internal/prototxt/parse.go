package prototxt

import (
	"fmt"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf16"
	"unicode/utf8"
)

type tokenKind int

const (
	tIdent tokenKind = iota
	tString
	tNumber
	tPunct
)

type token struct {
	kind tokenKind
	text string
	line int
}

// ParseRepeated reads text format like Parse and rejects a field set twice unless
// its dotted path (for example "function.route") is in repeated.
func ParseRepeated(text string, repeated map[string]bool) (Message, error) {
	toks, err := tokenize(text)
	if err != nil {
		return nil, err
	}
	p := &parser{toks: toks, repeated: repeated, check: true}
	return p.message("", "")
}

// Parse reads text format into an ordered message.
func Parse(text string) (Message, error) {
	toks, err := tokenize(text)
	if err != nil {
		return nil, err
	}
	p := &parser{toks: toks}
	return p.message("", "")
}

// isJSSpace reports whether s starts with a character JavaScript's \s matches beyond ASCII.
func isJSSpace(s string) bool {
	r, _ := utf8.DecodeRuneInString(s)
	return r == 0xFEFF || unicode.IsSpace(r)
}

func tokenize(s string) ([]token, error) {
	var toks []token
	line := 1
	for i := 0; i < len(s); {
		c := s[i]
		switch {
		case c == '\n':
			line++
			i++
		case c == ' ' || c == '\t' || c == '\r' || c == '\v' || c == '\f':
			i++
		case c >= 0x80 && isJSSpace(s[i:]):
			_, size := utf8.DecodeRuneInString(s[i:])
			i += size
		case c == '#':
			for i < len(s) && s[i] != '\n' {
				i++
			}
		case c == '"' || c == '\'':
			j := i + 1
			for j < len(s) && s[j] != c {
				if s[j] == '\n' {
					return nil, fmt.Errorf("prototxt:%d: unterminated string", line)
				}
				if s[j] == '\\' {
					j++
					if j < len(s) && s[j] == '\n' {
						return nil, fmt.Errorf("prototxt:%d: unterminated string", line)
					}
				}
				j++
			}
			if j >= len(s) {
				return nil, fmt.Errorf("prototxt:%d: unterminated string", line)
			}
			toks = append(toks, token{tString, s[i : j+1], line})
			i = j + 1
		case c == '-' || (c >= '0' && c <= '9'):
			j := i + 1
			for j < len(s) && strings.IndexByte("0123456789.eE+-", s[j]) >= 0 {
				j++
			}
			toks = append(toks, token{tNumber, s[i:j], line})
			i = j
		case c == '_' || (c|0x20 >= 'a' && c|0x20 <= 'z'):
			j := i + 1
			for j < len(s) && (s[j] == '_' || s[j] == '.' || (s[j]|0x20 >= 'a' && s[j]|0x20 <= 'z') || (s[j] >= '0' && s[j] <= '9')) {
				j++
			}
			toks = append(toks, token{tIdent, s[i:j], line})
			i = j
		case strings.IndexByte("{}:[],;<>", c) >= 0:
			toks = append(toks, token{tPunct, string(c), line})
			i++
		default:
			r, _ := utf8.DecodeRuneInString(s[i:])
			return nil, fmt.Errorf("prototxt:%d: unexpected character \"%c\"", line, r)
		}
	}
	return toks, nil
}

type parser struct {
	toks     []token
	pos      int
	repeated map[string]bool
	check    bool
}

func (p *parser) peek() *token {
	if p.pos < len(p.toks) {
		return &p.toks[p.pos]
	}
	return nil
}

func (p *parser) isPunct(t *token, text string) bool {
	return t != nil && t.kind == tPunct && t.text == text
}

func (p *parser) fail(t *token, msg string) error {
	if t == nil {
		return fmt.Errorf("prototxt:EOF: %s", msg)
	}
	return fmt.Errorf("prototxt:%d: %s, got %q", t.line, msg, t.text)
}

func (p *parser) message(path, closer string) (Message, error) {
	msg := Message{}
	seen := map[string]bool{}
	for {
		t := p.peek()
		if t == nil {
			if closer != "" {
				return nil, p.fail(t, fmt.Sprintf("expected %q", closer))
			}
			return msg, nil
		}
		if closer != "" && p.isPunct(t, closer) {
			p.pos++
			return msg, nil
		}
		if t.kind != tIdent {
			return nil, p.fail(t, "expected a field name")
		}
		p.pos++
		fieldPath := t.text
		if path != "" {
			fieldPath = path + "." + t.text
		}
		before := len(msg)
		sep := p.peek()
		if p.isPunct(sep, ":") {
			p.pos++
			sep = p.peek()
		}
		switch {
		case p.isPunct(sep, "{") || p.isPunct(sep, "<"):
			p.pos++
			end := "}"
			if sep.text == "<" {
				end = ">"
			}
			sub, err := p.message(fieldPath, end)
			if err != nil {
				return nil, err
			}
			msg = append(msg, Field{t.text, sub, t.line})
		case p.isPunct(sep, "["):
			p.pos++
			for !p.isPunct(p.peek(), "]") {
				if p.peek() == nil {
					return nil, p.fail(nil, `expected "]"`)
				}
				v, err := p.scalar()
				if err != nil {
					return nil, err
				}
				msg = append(msg, Field{t.text, v, t.line})
				if p.isPunct(p.peek(), ",") {
					p.pos++
				}
			}
			p.pos++
		default:
			v, err := p.scalar()
			if err != nil {
				return nil, err
			}
			msg = append(msg, Field{t.text, v, t.line})
		}
		if p.check && len(msg) > before && seen[t.text] && !p.repeated[fieldPath] {
			return nil, fmt.Errorf("prototxt:%d: field %q is set more than once but is not repeated, got %q", t.line, fieldPath, t.text)
		}
		seen[t.text] = true
		if n := p.peek(); p.isPunct(n, ",") || p.isPunct(n, ";") {
			p.pos++
		}
	}
}

func (p *parser) scalar() (Value, error) {
	t := p.peek()
	if t == nil {
		return nil, p.fail(nil, "unexpected end of input")
	}
	p.pos++
	switch t.kind {
	case tString:
		out, err := unquote(t.text)
		if err != nil {
			return nil, fmt.Errorf("prototxt:%d: %w", t.line, err)
		}
		for n := p.peek(); n != nil && n.kind == tString; n = p.peek() {
			p.pos++
			more, err := unquote(n.text)
			if err != nil {
				return nil, fmt.Errorf("prototxt:%d: %w", n.line, err)
			}
			out += more
		}
		return String(out), nil
	case tNumber:
		if _, err := strconv.ParseFloat(t.text, 64); err != nil {
			return nil, p.fail(t, "invalid number")
		}
		return Number(t.text), nil
	case tIdent:
		switch t.text {
		case "true":
			return Bool(true), nil
		case "false":
			return Bool(false), nil
		}
		return String(t.text), nil
	}
	return nil, p.fail(t, "expected a value")
}

func unquote(raw string) (string, error) {
	body := raw[1 : len(raw)-1]
	var b strings.Builder
	for i := 0; i < len(body); i++ {
		c := body[i]
		if c != '\\' {
			b.WriteByte(c)
			continue
		}
		i++
		if i >= len(body) {
			return "", fmt.Errorf("dangling escape")
		}
		switch e := body[i]; e {
		case 'n':
			b.WriteByte('\n')
		case 't':
			b.WriteByte('\t')
		case 'r':
			b.WriteByte('\r')
		case 'b':
			b.WriteByte('\b')
		case 'f':
			b.WriteByte('\f')
		case 'x', 'u':
			n := 2
			if e == 'u' {
				n = 4
			}
			if i+1+n > len(body) {
				return "", fmt.Errorf("short escape")
			}
			v, err := strconv.ParseUint(body[i+1:i+1+n], 16, 32)
			if err != nil {
				return "", fmt.Errorf("bad escape")
			}
			i += n
			r := rune(v)
			if utf16.IsSurrogate(r) && strings.HasPrefix(body[i+1:], `\u`) && i+7 <= len(body) {
				if low, err := strconv.ParseUint(body[i+3:i+7], 16, 32); err == nil {
					if joined := utf16.DecodeRune(r, rune(low)); joined != utf8.RuneError {
						r = joined
						i += 6
					}
				}
			}
			b.WriteRune(r)
		default:
			if e >= '0' && e <= '7' {
				j := i
				for j < len(body) && j < i+3 && body[j] >= '0' && body[j] <= '7' {
					j++
				}
				v, _ := strconv.ParseUint(body[i:j], 8, 32)
				b.WriteRune(rune(v))
				i = j - 1
			} else {
				b.WriteByte(e)
			}
		}
	}
	return b.String(), nil
}
