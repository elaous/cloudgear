package analyze

import (
	"slices"

	"github.com/elaous/cloudgear/cli/internal/analyze/tsfront"
)

// narrowed is the exports read through a `() => import()` loader, when every read can be seen.
func (a *Analyzer) narrowed(load *tsfront.Node) ([]string, bool) {
	names, _, ok := a.loaderUse(load)
	return names, ok
}

// readFromLoader says a member access reads an export that narrowing counted.
func (a *Analyzer) readFromLoader(access *tsfront.Node) bool {
	if a.loaderReads == nil {
		a.loaderReads = map[*tsfront.Node]bool{}
		for _, f := range a.files {
			f.Root.Walk(func(n *tsfront.Node) bool {
				if _, ok := tsfront.LoadedSpecifier(n); ok && !tsfront.LoadFollowed(n) {
					if _, reads, ok := a.loaderUse(n); ok {
						for _, r := range reads {
							a.loaderReads[r] = true
						}
					}
				}
				return true
			})
		}
	}
	return a.loaderReads[access]
}

type loaderReading struct {
	names []string
	reads []*tsfront.Node
}

func (a *Analyzer) loaderUse(load *tsfront.Node) ([]string, []*tsfront.Node, bool) {
	arrow := loaderArrow(load)
	if arrow == nil {
		return nil, nil, false
	}
	var r loaderReading
	ok := a.tableUse(arrow, &r)
	if !ok {
		r = loaderReading{}
		ok = a.parameterUse(arrow, &r) || a.propertyUse(arrow, &r)
	}
	return r.names, r.reads, ok
}

// loaderArrow is the `() => import()` around a load.
func loaderArrow(load *tsfront.Node) *tsfront.Node {
	v := load
	for v.Parent != nil && v.Parent.Type == "parenthesized_expression" {
		v = v.Parent
	}
	arrow := v.Parent
	if arrow == nil || arrow.Type != "arrow_function" || arrow.ChildByField("body") != v || arrow.ChildByField("parameter") != nil {
		return nil
	}
	if params := arrow.ChildByField("parameters"); params != nil && len(params.NamedChildren()) > 0 {
		return nil
	}
	return arrow
}

// referencesTo are the identifiers in a file naming the binding declared at node.
func (a *Analyzer) referencesTo(node *tsfront.Node) ([]*tsfront.Node, bool) {
	var out []*tsfront.Node
	exported := false
	node.File.Root.Walk(func(n *tsfront.Node) bool {
		switch n.Type {
		case "identifier", "shorthand_property_identifier":
			if b := a.P.RawReference(n); b != nil && b.Node == node {
				out = append(out, n)
			}
			if n.Parent != nil && n.Parent.Type == "export_specifier" && n.Text() == node.Text() {
				exported = true
			}
		}
		return true
	})
	return out, !exported
}

// tableUse follows a loader held in a table that stays in its file.
func (a *Analyzer) tableUse(arrow *tsfront.Node, r *loaderReading) bool {
	v := arrow
	for v.Parent != nil && (v.Parent.Type == "pair" && v.Parent.ChildByField("value") == v || v.Parent.Type == "object") {
		v = v.Parent
	}
	d := v.Parent
	if v == arrow || d == nil || d.Type != "variable_declarator" || d.ChildByField("value") != v || d.Parent.Parent == nil || d.Parent.Parent.Type != "program" {
		return false
	}
	name := d.ChildByField("name")
	if name == nil || name.Type != "identifier" || d.ChildByField("type") != nil {
		return false
	}
	refs, private := a.referencesTo(name)
	if !private || len(refs) == 0 {
		return false
	}
	for _, ref := range refs {
		x := ref
		for p := x.Parent; p != nil && (p.Type == "member_expression" || p.Type == "subscript_expression") && p.ChildByField("object") == x; p = x.Parent {
			x = p
		}
		if x == ref || !a.calledLoader(x, r) {
			return false
		}
	}
	return true
}

// calledLoader requires x to be called, and the module it yields to be read in place.
func (a *Analyzer) calledLoader(x *tsfront.Node, r *loaderReading) bool {
	call := x.Parent
	if call == nil || call.Type != "call_expression" || call.ChildByField("function") != x {
		return false
	}
	v := call
	for v.Parent != nil && v.Parent.Type == "parenthesized_expression" {
		v = v.Parent
	}
	if v.Parent == nil || v.Parent.Type != "await_expression" {
		return false
	}
	// A cast or a computed access can reach any export.
	for v = v.Parent; v.Parent != nil && (v.Parent.Type == "parenthesized_expression" || v.Parent.Type == "non_null_expression"); v = v.Parent {
	}
	p := v.Parent
	switch {
	case p == nil:
		return false
	case p.Type == "member_expression" && p.ChildByField("object") == v:
		r.read(p)
		return true
	case p.Type != "variable_declarator" || p.ChildByField("value") != v:
		return false
	}
	name := p.ChildByField("name")
	switch name.Type {
	case "object_pattern":
		for _, c := range name.NamedChildren() {
			switch {
			case c.Type == "shorthand_property_identifier_pattern":
				r.names = append(r.names, c.Text())
			case c.Type == "pair_pattern" && c.ChildByField("key").Type == "property_identifier":
				r.names = append(r.names, c.ChildByField("key").Text())
			default:
				return false
			}
		}
		return true
	case "identifier":
		refs, private := a.referencesTo(name)
		for _, ref := range refs {
			m := ref.Parent
			if m == nil || m.Type != "member_expression" || m.ChildByField("object") != ref {
				return false
			}
			r.read(m)
		}
		return private
	}
	return false
}

func (r *loaderReading) read(member *tsfront.Node) {
	r.names = append(r.names, member.ChildByField("property").Text())
	r.reads = append(r.reads, member)
}

// onlyDefault says a loader typed to yield `default` is read for nothing else.
func (r *loaderReading) onlyDefault() bool {
	return len(r.names) > 0 && !slices.ContainsFunc(r.names, func(n string) bool { return n != "default" })
}

// parameterUse follows a loader passed to a function whose parameter is typed for it.
func (a *Analyzer) parameterUse(arrow *tsfront.Node, r *loaderReading) bool {
	list := arrow.Parent
	if list == nil || list.Type != "arguments" || list.Parent.Type != "call_expression" {
		return false
	}
	callee := list.Parent.ChildByField("function")
	if callee == nil || callee.Type != "identifier" {
		return false
	}
	b := a.P.Reference(callee)
	if b == nil || b.Decl == nil || !a.P.IsAppFile(b.File.Path) {
		return false
	}
	fn := declFunction(b.Decl)
	if fn == nil || fn.ChildByField("parameters") == nil {
		return false
	}
	params := fn.ChildByField("parameters").NamedChildren()
	i := slices.Index(list.NamedChildren(), arrow)
	if i < 0 || i >= len(params) {
		return false
	}
	name := params[i].ChildByField("pattern")
	if name == nil || name.Type != "identifier" || !a.P.LoadsDefaultOnly(params[i].ChildByField("type")) {
		return false
	}
	refs, _ := a.referencesTo(name)
	for _, ref := range refs {
		if !a.calledLoader(ref, r) {
			return false
		}
	}
	return r.onlyDefault()
}

// propertyUse follows a loader held in a property typed for it, through every call of that property.
func (a *Analyzer) propertyUse(arrow *tsfront.Node, r *loaderReading) bool {
	pair := arrow.Parent
	if pair == nil || pair.Type != "pair" || pair.ChildByField("value") != arrow {
		return false
	}
	key, computed := propName(pair)
	if computed || !a.P.LoadsDefaultOnly(a.P.ContextualMember(pair.Parent, key)) {
		return false
	}
	ok := true
	for _, f := range a.files {
		f.Root.Walk(func(n *tsfront.Node) bool {
			switch n.Type {
			case "member_expression":
				if p := n.ChildByField("property"); p != nil && p.Text() == key {
					ok = ok && a.calledLoader(n, r)
				}
			case "shorthand_property_identifier_pattern":
				ok = ok && n.Text() != key
			case "pair_pattern":
				ok = ok && n.ChildByField("key").Text() != key
			}
			return ok
		})
	}
	return ok && r.onlyDefault()
}
