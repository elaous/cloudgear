package tsfront

import "sort"

// Line is the 1-based line a node starts on.
func (n *Node) Line() int { return lineOf(n) }

// ExpressionText is the source text of a node.
func (n *Node) ExpressionText() string { return n.Text() }

// NewIdentity is what a `new` expression constructs, when it is a library class or a project class.
func (p *Project) NewIdentity(n *Node) *Identity {
	if n.Type != "new_expression" {
		return nil
	}
	callee := n.ChildByField("constructor")
	if callee == nil || (callee.Type != "identifier" && callee.Type != "member_expression") {
		return nil
	}
	return p.calleeIdentity(callee)
}

// ReferencesOf lists the identifiers in the files that stand for a binding, in file order and then source order.
func (p *Project) ReferencesOf(b *Binding, files []*File) []*Node {
	var out []*Node
	for _, f := range files {
		var ids []*Node
		for id := range f.refs {
			ids = append(ids, id)
		}
		sort.Slice(ids, func(i, j int) bool { return ids[i].Start < ids[j].Start })
		for _, id := range ids {
			if got := p.Reference(id); got == b {
				out = append(out, id)
			}
		}
	}
	return out
}

// ExportName is the first name a binding's file exports it under.
func (p *Project) ExportName(b *Binding) string {
	for _, name := range b.File.exportOrder {
		if got := p.ExportOf(b.File, name); got == b {
			return name
		}
	}
	return ""
}

// BindingOf resolves what an expression names: an identifier, or `ns.member` of a namespace import.
func (p *Project) BindingOf(e *Node) *Binding {
	e = e.Unwrap()
	switch e.Type {
	case "identifier":
		return p.Reference(e)
	case "member_expression":
		if b := p.Member(e); b != nil {
			return p.Ultimate(b)
		}
	}
	return nil
}

// TypeProperties lists the property and method names of the type a `: T` annotation names, and whether the
// annotation is a kind this can read. `any` and `unknown` report ok with a nil set.
func (p *Project) TypeProperties(param *Node) (names map[string]bool, any bool, ok bool) {
	ann := param.ChildByField("type")
	if ann == nil {
		return nil, true, true
	}
	var t *Node
	for _, c := range ann.NamedChildren() {
		t = c
		break
	}
	if t == nil {
		return nil, false, false
	}
	if t.Type == "predefined_type" && (t.Text() == "any" || t.Text() == "unknown") {
		return nil, true, true
	}
	s := p.typeNode(t)
	if s == nil || s.promised != nil || s.elem != nil {
		return nil, false, false
	}
	names = map[string]bool{}
	if !p.collectProperties(s, names, 0) {
		return nil, false, false
	}
	return names, false, true
}

func (p *Project) collectProperties(s *shape, names map[string]bool, depth int) bool {
	if depth > 16 {
		return false
	}
	body := s.lit
	if s.decl != nil {
		body = s.decl.Decl.ChildByField("body")
		if s.decl.Kind == "type" {
			body = aliasLiteral(s.decl)
			if body == nil {
				return false
			}
		}
	}
	if body == nil {
		return false
	}
	for _, m := range body.Children {
		switch m.Type {
		case "property_signature", "method_signature", "public_field_definition", "method_definition":
			names[memberName(m)] = true
		case "index_signature", "call_signature", "construct_signature":
			return false
		}
	}
	if s.decl != nil {
		for _, base := range p.bases(s.decl) {
			if !p.collectProperties(&shape{decl: base}, names, depth+1) {
				return false
			}
		}
	}
	return true
}

// ScopeBinding is the binding a declaration's own name introduces.
func (f *File) ScopeBinding(name *Node) *Binding {
	if b := f.scopeAt(name).lookup(name.Text()); b != nil && b.Node == name {
		return b
	}
	return nil
}
