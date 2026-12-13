// Package pyfront reads a Python setup with tree-sitter and resolves names without running or importing any code.
package pyfront

import (
	"bytes"
	"fmt"
	"strings"
	"time"

	ts "github.com/cgofree/tree-sitter"
	python "github.com/cgofree/tree-sitter-python"
)

// Unsupported marks a construct the front end does not read.
type Unsupported struct{ What string }

func (u *Unsupported) Error() string { return "not supported by the Python front end: " + u.What }

func unsupported(format string, args ...any) error {
	return &Unsupported{What: fmt.Sprintf(format, args...)}
}

const (
	maxSourceBytes = 2 << 20
	maxNodeDepth   = 5000
	maxNodes       = 1_000_000
	maxTotalNodes  = 2_000_000
)

// loadTimeout bounds the wall-clock time Load and the scan spend parsing.
var loadTimeout = 30 * time.Second

// budget is what a Load may still spend across all its files.
type budget struct {
	nodes    int
	deadline time.Time
	parser   *ts.Parser
}

func (b *budget) parserFor() (*ts.Parser, error) {
	if b.parser == nil {
		p := ts.NewParser()
		if err := p.SetLanguage(python.Language()); err != nil {
			return nil, err
		}
		b.parser = p
	}
	return b.parser, nil
}

func newSpend() *budget { return &budget{nodes: maxTotalNodes, deadline: time.Now().Add(loadTimeout)} }

func (b *budget) check() error {
	if b.nodes <= 0 {
		return fmt.Errorf("the modules of the setup have more than %d syntax nodes together", maxTotalNodes)
	}
	if time.Now().After(b.deadline) {
		return fmt.Errorf("reading the setup took longer than %s", loadTimeout)
	}
	return nil
}

// Node is a tree-sitter node copied into plain Go values.
type Node struct {
	Type       string
	Start, End uint32
	Field      string
	Named      bool
	Missing    bool
	Parent     *Node
	Children   []*Node
	Src        []byte
	Mod        *Module
}

func (n *Node) Text() string { return string(n.Src[n.Start:n.End]) }

// Child returns the child in the named grammar field.
func (n *Node) Child(field string) *Node {
	for _, c := range n.Children {
		if c.Field == field {
			return c
		}
	}
	return nil
}

// Named lists the children that are not punctuation or keywords, without comments.
func (n *Node) NamedChildren() []*Node {
	var out []*Node
	for _, c := range n.Children {
		if c.Named && c.Type != "comment" {
			out = append(out, c)
		}
	}
	return out
}

// Walk visits n and its descendants in source order; visit returns false to skip a subtree.
func (n *Node) Walk(visit func(*Node) bool) {
	if !visit(n) {
		return
	}
	for _, c := range n.Children {
		c.Walk(visit)
	}
}

// Unparen strips parentheses around an expression.
func (n *Node) Unparen() *Node {
	for n != nil && n.Type == "parenthesized_expression" {
		var inner *Node
		for _, c := range n.NamedChildren() {
			inner = c
		}
		if inner == nil {
			return n
		}
		n = inner
	}
	return n
}

// parseSource parses src and returns the first syntax error as an error without a file name.
func parseSource(src []byte, mod *Module, spend *budget) (*Node, *syntaxError, error) {
	if err := spend.check(); err != nil {
		return nil, nil, err
	}
	p, err := spend.parserFor()
	if err != nil {
		return nil, nil, err
	}
	tree, err := p.Parse(src)
	if err != nil {
		return nil, nil, err
	}
	count := 0
	root, err := convert(tree.RootNode(), nil, "", src, mod, 0, &count, spend)
	spend.nodes -= count
	if err == nil {
		err = spend.check()
	}
	if err != nil {
		return nil, nil, err
	}
	return root, firstSyntaxError(root), nil
}

func convert(n ts.Node, parent *Node, field string, src []byte, mod *Module, depth int, count *int, spend *budget) (*Node, error) {
	if depth > maxNodeDepth {
		return nil, fmt.Errorf("the source nests more than %d levels deep", maxNodeDepth)
	}
	if *count++; *count > maxNodes {
		return nil, fmt.Errorf("the source has more than %d syntax nodes", maxNodes)
	}
	if *count%4096 == 0 {
		if err := spend.check(); err != nil {
			return nil, err
		}
	}
	out := &Node{Type: n.Type(), Start: n.StartByte(), End: n.EndByte(), Field: field, Named: n.IsNamed(), Missing: n.IsMissing(), Parent: parent, Src: src, Mod: mod}
	if n.IsError() {
		out.Type = "ERROR"
	}
	for i, total := uint32(0), n.ChildCount(); i < total; i++ {
		c, ok := n.Child(i)
		if !ok {
			continue
		}
		name, _ := n.FieldNameForChild(i)
		child, err := convert(c, out, name, src, mod, depth+1, count, spend)
		if err != nil {
			return nil, err
		}
		out.Children = append(out.Children, child)
	}
	return out, nil
}

type syntaxError struct {
	At  uint32
	Msg string
}

// firstSyntaxError finds the earliest ERROR or MISSING node.
func firstSyntaxError(root *Node) *syntaxError {
	var found *syntaxError
	root.Walk(func(n *Node) bool {
		if found != nil {
			return false
		}
		switch {
		case n.Missing:
			found = &syntaxError{n.Start, fmt.Sprintf("syntax error: missing %q", n.Type)}
		case n.Type == "block" && len(n.NamedChildren()) == 0:
			found = &syntaxError{n.Start, "syntax error: expected an indented block"}
		case n.Type == "ERROR":
			text := strings.Join(strings.Fields(n.Text()), " ")
			if len(text) > 24 {
				text = text[:24] + "..."
			}
			found = &syntaxError{n.Start, fmt.Sprintf("syntax error near %q", text)}
		}
		return found == nil
	})
	return found
}

// position is the 1-based line and byte column of an offset.
func position(src []byte, offset uint32) (line, col int) {
	if int(offset) > len(src) {
		offset = uint32(len(src))
	}
	line = 1 + bytes.Count(src[:offset], []byte("\n"))
	start := bytes.LastIndexByte(src[:offset], '\n') + 1
	return line, int(offset) - start + 1
}
