// Package tsfront reads TypeScript setups with tree-sitter and resolves names without a type checker.
package tsfront

import (
	"strconv"
	"strings"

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
	if n == nil {
		return "", false
	}
	switch n.Type {
	case "string":
		var b []byte
		for _, c := range n.Children {
			switch c.Type {
			case "string_fragment":
				b = append(b, c.Text()...)
			case "escape_sequence":
				if v, ok := unescape(c.Text()); ok {
					b = append(b, v...)
				} else {
					return "", false
				}
			}
		}
		return string(b), true
	case "template_string":
		if len(n.Children) == 3 && n.Children[1].Type == "string_fragment" {
			return n.Children[1].Text(), true
		}
		if len(n.Children) == 2 {
			return "", true
		}
	}
	return "", false
}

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

// unescape decodes the escapes a plain string literal can hold.
func unescape(seq string) (string, bool) {
	switch seq {
	case `\n`:
		return "\n", true
	case `\t`:
		return "\t", true
	case `\r`:
		return "\r", true
	case `\\`:
		return `\`, true
	case `\"`:
		return `"`, true
	case `\'`:
		return "'", true
	case `\/`:
		return "/", true
	}
	if len(seq) == 6 && strings.HasPrefix(seq, `\u`) {
		if v, err := strconv.ParseUint(seq[2:], 16, 32); err == nil {
			return string(rune(v)), true
		}
	}
	return "", false
}

// parse builds the node tree of a source file with the grammar its extension needs.
