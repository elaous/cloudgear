package pyfront

import (
	"regexp"
	"strings"
)

var envReadWord = regexp.MustCompile(`\b(environ|environb|getenv|getenvb|putenv)\b`)

// annotation scans an annotation; string forward references are parsed and scanned as expressions.
func (w *walker) annotation(n *Node) {
	if w.err != nil || n == nil {
		return
	}
	switch n.Type {
	case "type", "union_type", "parenthesized_expression", "list", "tuple":
		for _, c := range n.NamedChildren() {
			w.annotation(c)
		}
	case "binary_operator":
		if op := n.Child("operator"); op != nil && op.Type == "|" {
			w.annotation(n.Child("left"))
			w.annotation(n.Child("right"))
			return
		}
		w.walk(n)
	case "string", "concatenated_string":
		w.annotationString(n)
	case "generic_type":
		w.genericAnnotation(n)
	default:
		w.walk(n)
	}
}

func (w *walker) genericAnnotation(n *Node) {
	var base, params *Node
	for _, c := range n.Children {
		switch {
		case c.Type == "type_parameter":
			params = c
		case c.Named && base == nil && c.Type != "comment":
			base = c
		}
	}
	if base == nil || params == nil {
		w.walk(n)
		return
	}
	w.walk(base)
	name := base.Text()
	name = name[strings.LastIndexByte(name, '.')+1:]
	switch name {
	case "Literal":
	case "Annotated":
		for i, c := range params.NamedChildren() {
			if i == 0 {
				w.annotation(c)
			} else {
				w.walkMetadata(c)
			}
		}
	default:
		for _, c := range params.NamedChildren() {
			w.annotation(c)
		}
	}
}

// walkMetadata scans an Annotated extra as a plain expression, not as an annotation.
func (w *walker) walkMetadata(n *Node) {
	if n.Type != "type" {
		w.walk(n)
		return
	}
	for _, c := range n.NamedChildren() {
		w.walk(c)
	}
}

func (w *walker) annotationString(s *Node) {
	if expr, ok := w.parseAnnotationString(s); ok {
		w.annotation(expr)
		return
	}
	if w.err == nil && envReadWord.MatchString(s.Text()) {
		w.unresolvedAt(s, shorten(s.Text()), "unparsed string annotation")
	}
}

func shorten(text string) string {
	text = strings.Join(strings.Fields(text), " ")
	if len(text) > 40 {
		text = text[:40] + "..."
	}
	return text
}

// parseAnnotationString parses the body of a plain one-line string literal as one expression, placed at its source offsets.
func (w *walker) parseAnnotationString(s *Node) (*Node, bool) {
	if s.Type != "string" {
		return nil, false
	}
	var start, end *Node
	for _, c := range s.Children {
		switch c.Type {
		case "string_start":
			start = c
		case "string_end":
			end = c
		case "interpolation":
			return nil, false
		}
	}
	if start == nil || end == nil || end.Start < start.End {
		return nil, false
	}
	if strings.ContainsAny(strings.ToLower(strings.TrimRight(start.Text(), `"'`)), "bf") {
		return nil, false
	}
	body := s.Src[start.End:end.Start]
	if strings.ContainsAny(string(body), "\\\r\n") {
		return nil, false
	}
	lead := len(body) - len(strings.TrimLeft(string(body), " \t"))
	if len(strings.TrimSpace(string(body))) == 0 {
		return nil, false
	}
	offset := start.End + uint32(lead)
	mod := s.Mod
	root, syntax, err := parseSource(body[lead:], mod, w.p.spend)
	if err != nil {
		w.fail(err)
		return nil, false
	}
	if syntax != nil || root.Type != "module" {
		return nil, false
	}
	stmts := root.NamedChildren()
	if len(stmts) != 1 || stmts[0].Type != "expression_statement" {
		return nil, false
	}
	exprs := stmts[0].NamedChildren()
	if len(exprs) != 1 {
		return nil, false
	}
	switch exprs[0].Type {
	case "assignment", "augmented_assignment":
		return nil, false
	}
	expr := exprs[0]
	expr.Parent, expr.Field = s.Parent, s.Field
	expr.Walk(func(n *Node) bool {
		n.Start += offset
		n.End += offset
		n.Src = s.Src
		return true
	})
	return expr, true
}
