package tsfront

import "sort"

// Implementations are the app's members that a call through m may run instead of m: when m is declared on an
// interface, a type literal or a class, a value of that type can be any class instance or object literal with the
// same members, and a subclass can override a class's method. Types are matched by member names alone, so this
// can list more than the checker would; a member that holds no code, like a data property, lists nothing. Only
// members in within count; nil means every loaded app file.
func (p *Project) Implementations(m *Node, within map[*File]bool) []*Node {
	if m == nil || m.Parent == nil || !p.IsAppFile(m.File.Path) {
		return nil
	}
	name := memberName(m)
	if name == "" || !codeMember(m) || staticMember(m) {
		return nil
	}
	required, closed := ownerNames(m.Parent)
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
			idx := p.shapesOf(p.files[path])
			for _, c := range idx.classes {
				if c == owner {
					continue
				}
				if owner != nil {
					if sub, extends := p.overridesBelow(c, owner, name); extends {
						found = append(found, sub...)
						continue
					}
					// A class that does not extend the owner can stand for it only if the owner has no private
					// member, which a value of the owner's type must share.
					if closed {
						continue
					}
				}
				found = append(found, p.classImplementations(c, name, required)...)
			}
			if owner == nil || !closed {
				for _, o := range idx.objects {
					found = append(found, objectImplementations(o, name, required)...)
				}
			}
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

type implementationKey struct {
	member *Node
	files  int
}

// fileShapes are the classes and object literals of a file, found once.
type fileShapes struct {
	classes, objects []*Node
}

func (p *Project) shapesOf(f *File) *fileShapes {
	if s, ok := p.shapes[f]; ok {
		return s
	}
	s := &fileShapes{}
	f.Root.Walk(func(n *Node) bool {
		switch n.Type {
		case "class_declaration", "abstract_class_declaration", "class":
			s.classes = append(s.classes, n)
		case "object":
			s.objects = append(s.objects, n)
		}
		return true
	})
	if p.shapes == nil {
		p.shapes = map[*File]*fileShapes{}
	}
	p.shapes[f] = s
	return s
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

// ownerNames are the required instance member names a value must have to be of the type that declares a member,
// and whether the type has a private member, which only the type itself and its subclasses can have.
func ownerNames(body *Node) (map[string]bool, bool) {
	switch body.Type {
	case "interface_body", "object_type", "class_body":
	default:
		return nil, false
	}
	names := map[string]bool{}
	closed := false
	for _, c := range body.Children {
		switch c.Type {
		case "method_signature", "property_signature", "abstract_method_signature", "method_definition", "public_field_definition":
			if staticMember(c) {
				continue
			}
			if privateMember(c) {
				closed = true
				continue
			}
			n := memberName(c)
			if c.Type == "method_definition" && n == "constructor" {
				for _, prop := range parameterProperties(c) {
					if privateMember(prop) {
						closed = true
					} else if pat := prop.ChildByField("pattern"); pat != nil {
						names[pat.Text()] = true
					}
				}
				continue
			}
			if n != "" && !c.HasChildOfType("?") {
				names[n] = true
			}
		}
	}
	return names, closed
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

// parameterProperties are a constructor's parameters that declare members, like `constructor(readonly id: string)`.
func parameterProperties(ctor *Node) []*Node {
	params := ctor.ChildByField("parameters")
	if params == nil {
		return nil
	}
	var out []*Node
	for _, q := range params.NamedChildren() {
		if q.HasChildOfType("accessibility_modifier") || q.HasChildOfType("readonly") || q.HasChildOfType("override_modifier") {
			out = append(out, q)
		}
	}
	return out
}

// classShape is a class's instance member names along its readable bases, and whether a base could not be read.
type classShape struct {
	names map[string]bool
	open  bool
	chain []*Node
}

func (p *Project) classShapeOf(class *Node) *classShape {
	if s, ok := p.classShapes[class]; ok {
		return s
	}
	s := &classShape{names: map[string]bool{}}
	seen := map[*Node]bool{}
	for c := class; c != nil && !seen[c]; {
		seen[c] = true
		s.chain = append(s.chain, c)
		if body := c.ChildByField("body"); body != nil {
			for _, m := range body.Children {
				switch m.Type {
				case "method_definition", "public_field_definition", "abstract_method_signature":
					if staticMember(m) {
						continue
					}
					s.names[memberName(m)] = true
					if m.Type == "method_definition" && memberName(m) == "constructor" {
						for _, prop := range parameterProperties(m) {
							if pat := prop.ChildByField("pattern"); pat != nil {
								s.names[pat.Text()] = true
							}
						}
					}
				}
			}
		}
		next, readable := p.baseClass(c)
		if !readable {
			s.open = true
		}
		c = next
	}
	if p.classShapes == nil {
		p.classShapes = map[*Node]*classShape{}
	}
	p.classShapes[class] = s
	return s
}

// ownMembers are a class's own instance members named name that hold code.
func ownMembers(class *Node, name string) []*Node {
	var out []*Node
	if body := class.ChildByField("body"); body != nil {
		for _, m := range body.Children {
			switch m.Type {
			case "method_definition", "public_field_definition":
				if !staticMember(m) && memberName(m) == name && codeMember(m) {
					out = append(out, m)
				}
			}
		}
	}
	return out
}

// overridesBelow are the members named name in class and its bases below owner, and whether class extends owner
// or has a base that cannot be read, which may be owner.
func (p *Project) overridesBelow(class, owner *Node, name string) ([]*Node, bool) {
	s := p.classShapeOf(class)
	reached := false
	var members []*Node
	for _, c := range s.chain {
		if c == owner {
			reached = true
			break
		}
		members = append(members, ownMembers(c, name)...)
	}
	return members, reached || s.open
}

// classImplementations are a class's members named name, along its bases, when it has every required name.
func (p *Project) classImplementations(class *Node, name string, required map[string]bool) []*Node {
	s := p.classShapeOf(class)
	if !s.open {
		if !s.names[name] {
			return nil
		}
		for r := range required {
			if !s.names[r] {
				return nil
			}
		}
	}
	var members []*Node
	for _, c := range s.chain {
		members = append(members, ownMembers(c, name)...)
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
		case "pair":
			n = keyName(c.ChildByField("key"))
		case "method_definition":
			n = memberName(c)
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
