// Package tsfront reads TypeScript setups with tree-sitter and resolves names without a type checker.
package tsfront

import (
	"strconv"
	"strings"
	"unicode/utf16"

	ts "github.com/cgofree/tree-sitter"
	tstsx "github.com/cgofree/tree-sitter-typescript/tsx"
	tsts "github.com/cgofree/tree-sitter-typescript/typescript"
)

// Node is a tree-sitter node copied into plain Go values.
type Node struct {
	Type       string
	Start, End uint32
	Field      string
	Named      bool
	Parent     *Node
	Children   []*Node
	File       *File
}

func (n *Node) Text() string { return string(n.File.Src[n.Start:n.End]) }

// Field returns the child in the named grammar field.
func (n *Node) ChildByField(name string) *Node {
	for _, c := range n.Children {
		if c.Field == name {
			return c
		}
	}
	return nil
}

// NamedChildren are the children that are not punctuation or keywords.
func (n *Node) NamedChildren() []*Node {
	var out []*Node
	for _, c := range n.Children {
		if c.Named {
			out = append(out, c)
		}
	}
	return out
}

func (n *Node) FirstChildOfType(t string) *Node {
	for _, c := range n.Children {
		if c.Type == t {
			return c
		}
	}
	return nil
}

func (n *Node) HasChildOfType(t string) bool { return n.FirstChildOfType(t) != nil }

// Walk visits n and its descendants in source order; visit returns false to skip a subtree.
func (n *Node) Walk(visit func(*Node) bool) {
	if !visit(n) {
		return
	}
	for _, c := range n.Children {
		c.Walk(visit)
	}
}

// unwrapKeepingType strips parentheses, non-null assertions and `satisfies`, which leave the static type as it is.
func (n *Node) unwrapKeepingType() *Node {
	for n != nil {
		switch n.Type {
		case "parenthesized_expression", "non_null_expression", "satisfies_expression":
			inner := n.wrapped()
			if inner == nil {
				return n
			}
			n = inner
		default:
			return n
		}
	}
	return n
}

// Unwrap strips parentheses, non-null assertions and type assertions.
func (n *Node) Unwrap() *Node {
	for n != nil {
		switch n.Type {
		case "parenthesized_expression", "non_null_expression", "as_expression", "satisfies_expression", "type_assertion":
			inner := n.wrapped()
			if inner == nil {
				return n
			}
			n = inner
		default:
			return n
		}
	}
	return n
}

// wrapped is the expression a wrapper node wraps: not a comment, and not the type of an assertion.
func (n *Node) wrapped() *Node {
	var found *Node
	for _, c := range n.NamedChildren() {
		switch c.Type {
		case "comment", "type_arguments":
			continue
		}
		if n.Type == "as_expression" || n.Type == "satisfies_expression" {
			// The expression comes first; what follows is a type.
			return c
		}
		found = c
		if n.Type != "type_assertion" {
			return c
		}
	}
	return found
}

// StringValue returns the text of a plain string literal, and whether n is one.
func (n *Node) StringValue() (string, bool) {
	v, ok := n.stringValue()
	if ok && strings.ContainsAny(v, "\x00\x01") {
		return "", false
	}
	return v, ok
}

func (n *Node) stringValue() (string, bool) {
	if n == nil {
		return "", false
	}
	switch n.Type {
	case "string":
		var units []uint16
		for _, c := range n.Children {
			switch c.Type {
			case "string_fragment":
				units = append(units, utf16.Encode([]rune(c.Text()))...)
			case "escape_sequence":
				u, ok := unescape(c.Text())
				if !ok {
					return "", false
				}
				units = append(units, u...)
			}
		}
		return decodeUnits(units)
	case "template_string":
		// The cooked value of a template reads CRLF and CR as LF and decodes escapes.
		var units []uint16
		for _, c := range n.Children {
			switch c.Type {
			case "`":
			case "string_fragment":
				text := strings.NewReplacer("\r\n", "\n", "\r", "\n").Replace(c.Text())
				units = append(units, utf16.Encode([]rune(text))...)
			case "escape_sequence":
				u, ok := unescape(c.Text())
				if !ok {
					return "", false
				}
				units = append(units, u...)
			default:
				return "", false
			}
		}
		return decodeUnits(units)
	}
	return "", false
}

// decodeUnits turns UTF-16 code units into a string; a lone surrogate cannot be held in one, so it is refused.
func decodeUnits(units []uint16) (string, bool) {
	for i := 0; i < len(units); i++ {
		u := units[i]
		switch {
		case u >= 0xD800 && u < 0xDC00:
			if i+1 >= len(units) || units[i+1] < 0xDC00 || units[i+1] > 0xDFFF {
				return "", false
			}
			i++
		case u >= 0xDC00 && u <= 0xDFFF:
			return "", false
		}
	}
	return string(utf16.Decode(units)), true
}

// unescape decodes one escape of a string literal into UTF-16 units.
func unescape(seq string) ([]uint16, bool) {
	body := seq[1:]
	switch body {
	case "n":
		return []uint16{'\n'}, true
	case "t":
		return []uint16{'\t'}, true
	case "r":
		return []uint16{'\r'}, true
	case "b":
		return []uint16{'\b'}, true
	case "f":
		return []uint16{'\f'}, true
	case "v":
		return []uint16{'\v'}, true
	case "0":
		return []uint16{0}, true
	case "\n", "\r\n", "\r", "\u2028", "\u2029":
		return nil, true
	}
	switch {
	case strings.HasPrefix(body, "x") && len(body) == 3:
		if v, err := strconv.ParseUint(body[1:], 16, 16); err == nil {
			return []uint16{uint16(v)}, true
		}
	case strings.HasPrefix(body, "u{") && strings.HasSuffix(body, "}"):
		if v, err := strconv.ParseUint(body[2:len(body)-1], 16, 32); err == nil && v <= 0x10FFFF {
			return utf16.Encode([]rune{rune(v)}), true
		}
	case strings.HasPrefix(body, "u") && len(body) == 5:
		if v, err := strconv.ParseUint(body[1:], 16, 16); err == nil {
			return []uint16{uint16(v)}, true
		}
	case len(body) == 1 && !strings.ContainsAny(body, "0123456789xu"):
		return utf16.Encode([]rune(body)), true
	}
	return nil, false
}

// parse builds the node tree of a source file with the grammar its extension needs.
// It reports whether the tree has syntax errors.
func parse(f *File) (*Node, bool, error) {
	p := ts.NewParser()
	lang := tsts.Language()
	if strings.HasSuffix(f.Path, ".tsx") {
		lang = tstsx.Language()
	}
	if err := p.SetLanguage(lang); err != nil {
		return nil, false, err
	}
	tree, err := p.Parse(f.Src)
	if err != nil {
		return nil, false, err
	}
	root := tree.RootNode()
	return convert(root, nil, "", f), root.HasError(), nil
}

func convert(n ts.Node, parent *Node, field string, f *File) *Node {
	out := &Node{Type: n.Type(), Start: n.StartByte(), End: n.EndByte(), Field: field, Named: n.IsNamed(), Parent: parent, File: f}
	count := n.ChildCount()
	for i := uint32(0); i < count; i++ {
		c, ok := n.Child(i)
		if !ok {
			continue
		}
		name, _ := n.FieldNameForChild(i)
		out.Children = append(out.Children, convert(c, out, name, f))
	}
	return out
}

// Unwrap1 strips one layer of parentheses, assertion or satisfies; nil when there is none.
func (n *Node) Unwrap1() *Node {
	switch n.Type {
	case "parenthesized_expression", "non_null_expression", "as_expression", "satisfies_expression", "type_assertion":
		return n.wrapped()
	}
	return nil
}
