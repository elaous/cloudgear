package tsfront

import "sort"

// Line is the 1-based line a node starts on.
func (n *Node) Line() int { return lineOf(n) }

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

// ReferencesOf lists the expressions in the files that stand for a binding, in file order and then source order:
// identifiers, and `ns.name` accesses through a namespace import.
func (p *Project) ReferencesOf(b *Binding, files []*File) []*Node {
	var out []*Node
	for _, f := range files {
		var found []*Node
		for id := range f.refs {
			if got := p.Reference(id); got == b {
				found = append(found, id)
			}
		}
		f.Root.Walk(func(n *Node) bool {
			switch n.Type {
			case "member_expression":
				if got := p.Member(n); got != nil && p.Ultimate(got) == b {
					found = append(found, n)
				}
			case "import_clause":
				// The name a default import gives the binding is a reference to it.
				for _, c := range n.Children {
					if c.Type == "identifier" {
						if local := f.scope.names[c.Text()]; local != nil && local.Node == c && p.Ultimate(local) == b {
							found = append(found, c)
						}
					}
				}
			}
			return true
		})
		sort.Slice(found, func(i, j int) bool { return found[i].Start < found[j].Start })
		out = append(out, found...)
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
	// An optional parameter, or an unannotated one with a default, has a type the checker infers.
	if param.Type == "optional_parameter" {
		return nil, false, false
	}
	ann := param.ChildByField("type")
	if ann == nil {
		if param.ChildByField("value") != nil {
			return nil, false, false
		}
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
	if t.Type == "union_type" {
		return nil, false, false
	}
	s := p.typeNode(t)
	if s == nil || s.promised != nil || s.elem != nil || s.primitives {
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
	if body == nil || body.Type == "intersection_type" {
		return false
	}
	for _, m := range body.Children {
		switch m.Type {
		case "property_signature", "method_signature":
			names[memberName(m)] = true
		case "public_field_definition", "method_definition":
			// The instance type has neither static members nor the constructor.
			if !m.HasChildOfType("static") && memberName(m) != "constructor" {
				names[memberName(m)] = true
			}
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

// MemberNode is the declaration a property access names: a method, field or object-literal member of a known
// receiver, or the binding's declaration for a namespace member. It is nil when the access cannot be resolved.
func (p *Project) MemberNode(access *Node) *Node {
	if access.Type != "member_expression" {
		return nil
	}
	if b := p.Member(access); b != nil {
		if b = p.Ultimate(b); b != nil {
			return b.Decl
		}
		return nil
	}
	obj, prop := access.ChildByField("object"), access.ChildByField("property")
	if obj == nil || prop == nil {
		return nil
	}
	if m := p.findMember(p.typeOf(obj, 0), prop.Text(), 0); m != nil {
		return m.node
	}
	return nil
}

// ClassOfType is the class declaration a type reference names.
func (p *Project) ClassOfType(t *Node) *Node {
	if t != nil && t.Type == "nested_type_identifier" {
		if b, _ := p.NestedType(t); b != nil && b.Kind == "class" {
			return b.Decl
		}
		return nil
	}
	if b := p.typeName(t); b != nil && b.Kind == "class" {
		return b.Decl
	}
	return nil
}

// NestedType resolves `ns.Name` in a type: the binding the namespace exports under that name, and whether the
// name leaves the app's own source. A nil binding that stays in the app is unread.
func (p *Project) NestedType(t *Node) (b *Binding, outside bool) {
	if t == nil || t.Type != "nested_type_identifier" {
		return nil, false
	}
	module, name := t.ChildByField("module"), t.ChildByField("name")
	if module == nil || name == nil {
		return nil, false
	}
	if module.Type == "nested_identifier" {
		// `A.B.C`: only a root outside the app is read, as holding no app code.
		root := module
		for root != nil && root.Type == "nested_identifier" {
			root = root.NamedChildren()[0]
		}
		if root != nil && root.Type == "identifier" {
			if r := root.File.scopeAt(root).lookup(root.Text()); r == nil || (r.Kind == "import" && p.LeavesApp(r)) {
				return nil, true
			}
		}
		return nil, false
	}
	if module.Type != "identifier" {
		return nil, false
	}
	ns := module.File.scopeAt(module).lookup(module.Text())
	if ns == nil {
		// A global namespace such as Express holds no app code.
		return nil, true
	}
	if ns.Kind == "import" && ns.Import != nil && ns.Import.Imported != "*" {
		if p.LeavesApp(ns) {
			return nil, true
		}
		ns = p.Ultimate(ns)
		if ns == nil {
			return nil, false
		}
	}
	switch {
	case ns.Kind == "namespace":
		if body := ns.Decl.ChildByField("body"); body != nil {
			if sc := ns.File.scopeOf[body]; sc != nil {
				return p.Ultimate(sc.names[name.Text()]), false
			}
		}
		return nil, false
	case ns.Kind == "enum":
		// An enum member type is a number or string.
		return ns, false
	case ns.Kind != "import" || ns.Import == nil || ns.Import.Imported != "*":
		return nil, false
	}
	if target := p.Load(p.Resolve(ns.File.Path, ns.Import.Specifier)); target != nil && target.exportsAssigned() {
		return nil, false
	}
	hop := &Binding{Name: name.Text(), File: ns.File, Kind: "import", Import: &ImportRef{ns.Import.Specifier, name.Text()}}
	if p.LeavesApp(hop) {
		return nil, true
	}
	return p.Ultimate(hop), false
}

// exportsAssigned is a file whose exports are replaced with `export =` or `export import`.
func (f *File) exportsAssigned() bool {
	for _, st := range f.Root.Children {
		if st.Type == "export_statement" && (st.HasChildOfType("=") || st.HasChildOfType("import_alias")) {
			return true
		}
	}
	return false
}

// DeclarationOf is the declaration node a binding stands for.
func (b *Binding) DeclarationOf() *Node { return b.Decl }

// RawReference is the binding an identifier names in its own file, without following an import.
func (p *Project) RawReference(id *Node) *Binding { return id.File.refs[id] }

// ReferenceInType resolves an identifier that is only a reference in a type position, such as `typeof x`.
func (p *Project) ReferenceInType(id *Node) *Binding { return p.ReferenceAny(id) }

// ExportNames are the names a file exports.
func (f *File) ExportNames() []string { return append([]string{}, f.exportOrder...) }

// NamespaceTarget is the project file a namespace import names, with every binding it exports. ok is false when
// the module is not a project file, or re-exports with `export *` or `export * as`, so its members can't all be
// listed.
func (p *Project) NamespaceTarget(b *Binding) (exports []*Binding, ok bool) {
	if b == nil || b.Kind != "import" || b.Import == nil || b.Import.Imported != "*" {
		return nil, false
	}
	path := p.Resolve(b.File.Path, b.Import.Specifier)
	if path == "" || !p.IsAppFile(path) {
		return nil, false
	}
	f := p.Load(path)
	if f == nil || len(f.stars) > 0 {
		return nil, false
	}
	if f.exportsAssigned() {
		return nil, false
	}
	for _, name := range f.exportOrder {
		if e := f.exports[name]; e != nil && e.from != "" && e.name == "*" {
			return nil, false
		}
		x := p.ExportOf(f, name)
		if x == nil {
			return nil, false
		}
		if !traceableExport(x) {
			return nil, false
		}
		if x.Kind == "function" || x.Kind == "class" || x.Kind == "const" || x.Kind == "let" || x.Kind == "var" {
			exports = append(exports, x)
		}
	}
	return exports, true
}

// traceableExport is an export whose code a trace from its declaration reaches in full: a function, a class whose
// members are plain methods and fields, a variable declared by name, or a type with no code.
func traceableExport(b *Binding) bool {
	switch b.Kind {
	case "type", "interface":
		return true
	case "function":
		return b.Decl != nil
	case "const":
		return b.Decl != nil && b.Decl.Type == "variable_declarator" && b.Decl.ChildByField("name") == b.Node
	case "class":
		body := b.Decl.ChildByField("body")
		if body == nil {
			return false
		}
		for _, m := range body.Children {
			if m.Type == "class_static_block" || (m.Type == "method_definition" && (m.HasChildOfType("get") || m.HasChildOfType("set"))) {
				return false
			}
		}
		return true
	}
	return false
}

// BindingIdentity is what a resolved binding is: a library declaration or a project one.
func (p *Project) BindingIdentity(b *Binding) *Identity { return p.identityOf(b, "") }

// RefIdentity is what an identifier or `ns.name` expression refers to.
func (p *Project) RefIdentity(n *Node) *Identity {
	if n == nil || (n.Type != "identifier" && n.Type != "member_expression") {
		return nil
	}
	return p.calleeIdentity(n)
}
