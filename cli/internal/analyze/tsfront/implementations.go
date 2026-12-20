package tsfront

import "sort"

// Implementations are the app's members that a call through m may run instead of m: when m is declared on an
// interface, a type literal or a class, a value of that type can be any class instance or object literal with the
// same members, and a subclass can override a class's method. Types are matched by member names alone, so this
// can list more than the checker would; a member that holds no code, like a data property, lists nothing.
func (p *Project) Implementations(m *Node, within map[*File]bool) []*Node {
	if m == nil || m.Parent == nil || !p.IsAppFile(m.File.Path) {
		return nil
	}
	name := memberName(m)
	if name == "" || !codeMember(m) || staticMember(m) {
		return nil
	}
	required := ownerNames(m.Parent)
	if required == nil {
		return nil
	}
	var owner *Node
	if m.Parent.Type == "class_body" {
		owner = m.Parent.Parent
	}
	key := implementationKey{m, len(p.files)}
	found, ok := p.implementations[key]
	if !ok {
		for _, path := range p.appPaths() {
			f := p.files[path]
			f.Root.Walk(func(n *Node) bool {
				switch n.Type {
				case "class_declaration", "abstract_class_declaration", "class":
					if n != owner {
						found = append(found, p.classImplementations(n, name, required, owner)...)
					}
				case "object":
					if owner == nil {
						found = append(found, objectImplementations(n, name, required)...)
					}
				}
				return true
			})
		}
		if p.implementations == nil {
			p.implementations = map[implementationKey][]*Node{}
		}
		p.implementations[key] = found
	}
	var out []*Node
	for _, n := range found {
		if within == nil || within[n.File] {
			out = append(out, n)
		}
	}
	return out
}

// ImportClosure is a file and every app file its static and literal dynamic imports reach.
func (p *Project) ImportClosure(f *File) map[*File]bool {
	if c, ok := p.closures[f]; ok && c.files == len(p.files) {
		return c.set
	}
	set := map[*File]bool{}
	var visit func(f *File)
	visit = func(f *File) {
		if f == nil || set[f] {
			return
		}
		set[f] = true
		for _, spec := range moduleSpecifiers(f) {
			if path := p.Resolve(f.Path, spec); path != "" && p.IsAppFile(path) {
				visit(p.Load(path))
			}
		}
	}
	visit(f)
	if p.closures == nil {
		p.closures = map[*File]closureEntry{}
	}
	p.closures[f] = closureEntry{set, len(p.files)}
	return set
}

type closureEntry struct {
	set   map[*File]bool
	files int
}

func moduleSpecifiers(f *File) []string {
	var out []string
	f.Root.Walk(func(n *Node) bool {
		switch n.Type {
		case "import_statement", "export_statement":
			if spec, ok := n.ChildByField("source").StringValue(); ok {
				out = append(out, spec)
			} else if req := n.FirstChildOfType("import_require_clause"); req != nil {
				if spec, ok := req.ChildByField("source").StringValue(); ok {
					out = append(out, spec)
				}
			}
		case "call_expression":
			if fn := n.ChildByField("function"); fn != nil && (fn.Type == "import" || (fn.Type == "identifier" && fn.Text() == "require")) {
				if args := n.ChildByField("arguments"); args != nil {
					if named := args.NamedChildren(); len(named) > 0 {
						if spec, ok := named[0].StringValue(); ok {
							out = append(out, spec)
						}
					}
				}
			}
		}
		return true
	})
	return out
}

type implementationKey struct {
	member *Node
	files  int
}

func (p *Project) appPaths() []string {
	var paths []string
	for path, f := range p.files {
		if f != nil && p.IsAppFile(path) {
			paths = append(paths, path)
		}
	}
	sort.Strings(paths)
	return paths
}

// codeMember is a member a call can run: a method, or a property typed with a function.
func codeMember(m *Node) bool {
	switch m.Type {
	case "method_signature", "abstract_method_signature":
		return true
	case "method_definition":
		return !m.HasChildOfType("get") && !m.HasChildOfType("set")
	case "property_signature", "public_field_definition":
		if v := m.ChildByField("value"); v != nil && functionish[v.Unwrap().Type] {
			return true
		}
		t := annotatedType(m)
		for t != nil && t.Type == "parenthesized_type" && len(t.NamedChildren()) == 1 {
			t = t.NamedChildren()[0]
		}
		return t != nil && t.Type == "function_type"
	}
	return false
}

// ownerNames are the instance member names a value must have to be of the type that declares a member.
func ownerNames(body *Node) map[string]bool {
	switch body.Type {
	case "interface_body", "object_type", "class_body":
	default:
		return nil
	}
	names := map[string]bool{}
	for _, c := range body.Children {
		switch c.Type {
		case "method_signature", "property_signature", "abstract_method_signature", "method_definition", "public_field_definition":
			if staticMember(c) || privateMember(c) {
				continue
			}
			if n := memberName(c); n != "" && n != "constructor" {
				names[n] = true
			}
		}
	}
	return names
}

func privateMember(m *Node) bool {
	if name := m.ChildByField("name"); name != nil && name.Type == "private_property_identifier" {
		return true
	}
	for _, c := range m.Children {
		if c.Type == "accessibility_modifier" && c.Text() != "public" {
			return true
		}
	}
	return false
}

// classImplementations are a class's members named name, along its bases, when it has every required name. For a
// member of the class owner, they are the overrides in classes that extend owner, below it.
func (p *Project) classImplementations(class *Node, name string, required map[string]bool, owner *Node) []*Node {
	names := map[string]bool{}
	var members []*Node
	open, reached := false, false
	seen := map[*Node]bool{}
	for c := class; c != nil && !seen[c]; {
		seen[c] = true
		if c == owner {
			reached = true
			break
		}
		if body := c.ChildByField("body"); body != nil {
			for _, m := range body.Children {
				switch m.Type {
				case "method_definition", "public_field_definition", "abstract_method_signature":
					if staticMember(m) {
						continue
					}
					n := memberName(m)
					names[n] = true
					if n == name && m.Type != "abstract_method_signature" && codeMember(m) {
						members = append(members, m)
					}
				}
			}
		}
		next, readable := p.baseClass(c)
		if !readable {
			// A base this cannot read may supply any member.
			open = true
		}
		c = next
	}
	if len(members) == 0 {
		return nil
	}
	if owner != nil {
		// An unread base may be owner itself.
		if reached || open {
			return members
		}
		return nil
	}
	if !open {
		for r := range required {
			if !names[r] {
				return nil
			}
		}
	}
	return members
}

// baseClass is the app class a class extends, and whether its base, if any, could be read.
func (p *Project) baseClass(class *Node) (*Node, bool) {
	h := class.FirstChildOfType("class_heritage")
	if h == nil {
		return nil, true
	}
	ext := h.FirstChildOfType("extends_clause")
	if ext == nil {
		return nil, true
	}
	v := ext.ChildByField("value")
	if v == nil || v.Type != "identifier" {
		return nil, false
	}
	b := p.ReferenceAny(v)
	switch {
	case b == nil:
		return nil, true
	case b.Kind == "class" && b.Decl != nil && p.IsAppFile(b.File.Path):
		return b.Decl, true
	case b.Decl != nil && !p.IsAppFile(b.File.Path), b.Kind == "import":
		return nil, true
	}
	return nil, false
}

// objectImplementations are an object literal's members named name, when it has every required name.
func objectImplementations(obj *Node, name string, required map[string]bool) []*Node {
	names := map[string]bool{}
	var members []*Node
	open := false
	for _, c := range obj.NamedChildren() {
		var n string
		switch c.Type {
		case "pair", "method_definition":
			n = memberName(c)
			if c.Type == "pair" {
				n = keyName(c.ChildByField("key"))
			}
		case "shorthand_property_identifier":
			n = c.Text()
		case "spread_element":
			open = true
			continue
		default:
			continue
		}
		names[n] = true
		if n == name {
			members = append(members, c)
		}
	}
	if len(members) == 0 {
		return nil
	}
	if !open {
		for r := range required {
			if !names[r] {
				return nil
			}
		}
	}
	return members
}
