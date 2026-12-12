package pyfront

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
	"unicode/utf8"
)

const (
	maxFoldDepth = 256
	maxFoldNodes = 10000
	maxFoldBytes = 64 << 10
)

var (
	errFoldDepth = errors.New("constant nested too deeply")
	errNotConst  = errors.New("not a constant")
	errFoldNodes = errors.New("constant too complex")
	errFoldBytes = errors.New("constant too long")
)

// value is a folded constant: a string or a bool.
type value struct {
	s      string
	b      bool
	isBool bool
}

func newBudget() *int {
	n := maxFoldNodes
	return &n
}

// fold evaluates a string literal, an implicit concatenation, `+` over strings, and a module constant assigned once
// in the same file.
func (p *Project) fold(n *Node, what string) (string, error) {
	v, err := p.foldNode(n, 0, newBudget())
	if err == nil && !v.isBool {
		return v.s, nil
	}
	return "", p.foldError(n, what, err)
}

// foldBool evaluates True or False, or a module constant assigned once in the same file that is one of them.
func (p *Project) foldBool(n *Node, what string) (bool, error) {
	v, err := p.foldNode(n, 0, newBudget())
	if err == nil && v.isBool {
		return v.b, nil
	}
	if err == nil {
		err = errNotConst
	}
	return false, p.foldError(n, what, err)
}

func (p *Project) foldError(n *Node, what string, err error) error {
	switch {
	case errors.Is(err, errFoldNodes):
		return fmt.Errorf("%s: %s is too complex to fold (more than %d evaluations)", p.pos(n), what, maxFoldNodes)
	case errors.Is(err, errFoldBytes):
		return fmt.Errorf("%s: %s is longer than %d KB once folded", p.pos(n), what, maxFoldBytes>>10)
	case errors.Is(err, errFoldDepth):
		return fmt.Errorf("%s: %s is nested more than %d levels deep", p.pos(n), what, maxFoldDepth)
	}
	return fmt.Errorf("%s: %s must be a string literal or a constant assigned once at module level in the same file", p.pos(n), what)
}

// foldString folds one value for the scan. ok is false for a value that is not constant; err is set when folding hit
// a limit, which MUST stop the scan instead of reading as "not constant".
func (p *Project) foldString(n *Node) (s string, ok bool, err error) {
	v, ferr := p.foldNode(n, 0, newBudget())
	switch {
	case ferr == nil && !v.isBool:
		return v.s, true, nil
	case errors.Is(ferr, errFoldNodes):
		return "", false, fmt.Errorf("%s: this value is too complex to fold (more than %d evaluations)", p.pos(n), maxFoldNodes)
	case errors.Is(ferr, errFoldBytes):
		return "", false, fmt.Errorf("%s: this value is longer than %d KB once folded", p.pos(n), maxFoldBytes>>10)
	case errors.Is(ferr, errFoldDepth):
		return "", false, fmt.Errorf("%s: this value is nested more than %d levels deep", p.pos(n), maxFoldDepth)
	}
	return "", false, nil
}

func (p *Project) foldNode(n *Node, depth int, budget *int) (value, error) {
	if depth > maxFoldDepth {
		return value{}, errFoldDepth
	}
	if *budget--; *budget < 0 {
		return value{}, errFoldNodes
	}
	switch n.Type {
	case "parenthesized_expression":
		inner := n.NamedChildren()
		if len(inner) != 1 {
			return value{}, errNotConst
		}
		return p.foldNode(inner[0], depth+1, budget)
	case "string":
		s, err := stringValue(n)
		return value{s: s}, err
	case "concatenated_string":
		var out strings.Builder
		for _, c := range n.NamedChildren() {
			v, err := p.foldNode(c, depth+1, budget)
			if err != nil || v.isBool {
				return value{}, errNotConst
			}
			if out.Len()+len(v.s) > maxFoldBytes {
				return value{}, errFoldBytes
			}
			out.WriteString(v.s)
		}
		return value{s: out.String()}, nil
	case "true":
		return value{b: true, isBool: true}, nil
	case "false":
		return value{isBool: true}, nil
	case "binary_operator":
		if op := n.Child("operator"); op == nil || op.Type != "+" {
			return value{}, errNotConst
		}
		l, err := p.foldNode(n.Child("left"), depth+1, budget)
		if err != nil || l.isBool {
			return value{}, errNotConstOr(err)
		}
		r, err := p.foldNode(n.Child("right"), depth+1, budget)
		if err != nil || r.isBool {
			return value{}, errNotConstOr(err)
		}
		if len(l.s)+len(r.s) > maxFoldBytes {
			return value{}, errFoldBytes
		}
		return value{s: l.s + r.s}, nil
	case "identifier":
		scope, binds := p.lookup(n, n.Text())
		if scope == nil || !scope.Module || len(binds) != 1 {
			return value{}, errNotConst
		}
		b := binds[0]
		if b.Kind != bindAssign || !b.TopLevel || b.Value == nil || b.Node.Mod != n.Mod {
			return value{}, errNotConst
		}
		return p.foldNode(b.Value, depth+1, budget)
	}
	return value{}, errNotConst
}

func errNotConstOr(err error) error {
	if err != nil {
		return err
	}
	return errNotConst
}

// stringValue decodes a plain str literal; a bytes literal, an f-string and a literal with \N{...} are refused.
func stringValue(n *Node) (string, error) {
	var start, end *Node
	for _, c := range n.Children {
		switch c.Type {
		case "string_start":
			start = c
		case "string_end":
			end = c
		case "interpolation":
			return "", errNotConst
		}
	}
	if start == nil || end == nil || end.Start < start.End {
		return "", errNotConst
	}
	prefix := strings.ToLower(strings.TrimRight(start.Text(), `"'`))
	if strings.ContainsAny(prefix, "bf") {
		return "", errNotConst
	}
	body := string(n.Src[start.End:end.Start])
	body = strings.NewReplacer("\r\n", "\n", "\r", "\n").Replace(body)
	if len(body) > maxFoldBytes {
		return "", errFoldBytes
	}
	if strings.Contains(prefix, "r") {
		return body, nil
	}
	return unescape(body)
}

// unescape decodes the escapes of a non-raw str literal as Python does.
func unescape(body string) (string, error) {
	if !strings.Contains(body, `\`) {
		return body, nil
	}
	var out strings.Builder
	for i := 0; i < len(body); i++ {
		c := body[i]
		if c != '\\' {
			out.WriteByte(c)
			continue
		}
		i++
		if i >= len(body) {
			return "", errNotConst
		}
		switch e := body[i]; e {
		case '\n':
		case '\\', '\'', '"':
			out.WriteByte(e)
		case 'a':
			out.WriteByte(7)
		case 'b':
			out.WriteByte(8)
		case 'f':
			out.WriteByte(12)
		case 'n':
			out.WriteByte('\n')
		case 'r':
			out.WriteByte('\r')
		case 't':
			out.WriteByte('\t')
		case 'v':
			out.WriteByte(11)
		case '0', '1', '2', '3', '4', '5', '6', '7':
			j := i
			for j < len(body) && j < i+3 && body[j] >= '0' && body[j] <= '7' {
				j++
			}
			v, _ := strconv.ParseUint(body[i:j], 8, 32)
			out.WriteRune(rune(v))
			i = j - 1
		case 'x', 'u', 'U':
			width := map[byte]int{'x': 2, 'u': 4, 'U': 8}[e]
			if i+1+width > len(body) {
				return "", errNotConst
			}
			v, err := strconv.ParseUint(body[i+1:i+1+width], 16, 32)
			if err != nil || v > utf8.MaxRune || (v >= 0xD800 && v < 0xE000) {
				return "", errNotConst
			}
			out.WriteRune(rune(v))
			i += width
		case 'N':
			return "", errNotConst
		default:
			out.WriteByte('\\')
			out.WriteByte(e)
		}
	}
	return out.String(), nil
}
