package tsfront

import (
	"path/filepath"
	"strings"
)

// Identity is what a call or `new` expression resolves to: a library export or a project declaration.
type Identity struct {
	// Package is set for @cloudgear libraries; File (relative to the project root) for project declarations.
	Package string
	File    string
	Name    string
	Kind    string
	// Owner is the class of a method.
	Owner string
}

// CallIdentity is the identity of a call site.
type CallIdentity struct {
	At  uint32
	New bool
	Identity
}

var kindNames = map[string]string{
	"class": "ClassDeclaration", "function": "FunctionDeclaration", "const": "VariableDeclaration", "let": "VariableDeclaration",
	"var": "VariableDeclaration", "param": "Parameter", "enum": "EnumDeclaration", "interface": "InterfaceDeclaration",
}

// Calls lists the calls and `new` expressions in a file whose callee is a name or a property access and resolves to
// a library export or a project declaration.
func (p *Project) Calls(f *File) []CallIdentity {
	var out []CallIdentity
	f.Root.Walk(func(n *Node) bool {
		var callee *Node
		switch n.Type {
		case "new_expression":
			callee = n.ChildByField("constructor")
		case "call_expression":
			// A tagged template is not a call to the type checker.
			if args := n.ChildByField("arguments"); args != nil && args.Type == "template_string" {
				return true
			}
			callee = n.ChildByField("function")
		default:
			return true
		}
		at := n.Start
		// `await a.b<T>(x)` parses as a call of an await; the type checker's call starts at `a`.
		if callee != nil && callee.Type == "await_expression" {
			if named := callee.NamedChildren(); len(named) == 1 {
				callee = named[0]
				at = callee.Start
			}
		}
		if callee == nil || (callee.Type != "identifier" && callee.Type != "member_expression") {
			return true
		}
		if id := p.calleeIdentity(callee); id != nil {
			out = append(out, CallIdentity{At: at, New: n.Type == "new_expression", Identity: *id})
		}
		return true
	})
	return out
}

func (p *Project) identityOf(b *Binding, owner string) *Identity {
	if b == nil || b.Kind == "import" {
		return nil
	}
	kind := kindNames[b.Kind]
	if kind == "" {
		return nil
	}
	return p.identify(b.File.Path, b.Name, kind, owner)
}

func (p *Project) identify(path, name, kind, owner string) *Identity {
	if pkg := p.PackageOf(path); strings.HasPrefix(pkg, "@cloudgear/") {
		return &Identity{Package: pkg, Name: name, Kind: kind, Owner: owner}
	}
	if !p.IsAppFile(path) {
		return nil
	}
	rel, err := filepath.Rel(p.Root, path)
	if err != nil {
		rel = path
	}
	return &Identity{File: filepath.ToSlash(rel), Name: name, Kind: kind, Owner: owner}
}

func (p *Project) calleeIdentity(callee *Node) *Identity {
	if callee.Type == "identifier" {
		return p.identityOf(p.Reference(callee), "")
	}
	if b := p.Member(callee); b != nil {
		return p.identityOf(p.Ultimate(b), "")
	}
	obj, prop := callee.ChildByField("object"), callee.ChildByField("property")
	if obj == nil || prop == nil {
		return nil
	}
	recv := p.typeOf(obj, 0)
	if recv == nil {
		return nil
	}
	m := p.findMember(recv, prop.Text(), 0)
	if m == nil {
		return nil
	}
	return p.memberIdentity(m)
}

// A shape is what members are looked up in: a class or interface, a type literal or an object literal.
type shape struct {
	decl *Binding
	lit  *Node
}

func (s *shape) file() *File {
	if s.decl != nil {
		return s.decl.File
	}
	return s.lit.File
}

// A member is a declaration in a shape, with the shape it was found in.
type member struct {
	node  *Node
	owner *shape
}

func (p *Project) memberIdentity(m *member) *Identity {
	path := m.owner.file().Path
	class := ""
	if m.owner.decl != nil && m.owner.decl.Kind == "class" {
		class = m.owner.decl.Name
	}
	name := memberName(m.node)
	switch m.node.Type {
	case "method_definition":
		return p.identify(path, name, "MethodDeclaration", class)
	case "public_field_definition":
		return p.identify(path, name, "PropertyDeclaration", class)
	case "method_signature":
		// An overload in a class body is a method declaration.
		if class != "" {
			return p.identify(path, name, "MethodDeclaration", class)
		}
		return p.identify(path, name, "MethodSignature", "")
	case "property_signature":
		return p.identify(path, name, "PropertySignature", "")
	}
	return nil
}

func memberName(n *Node) string {
	if name := n.ChildByField("name"); name != nil {
		return name.Text()
	}
	return ""
}

// findMember looks a name up in a shape and the classes it extends.
func (p *Project) findMember(s *shape, name string, depth int) *member {
	if s == nil || depth > 16 {
		return nil
	}
	body := s.lit
	if s.decl != nil {
		body = s.decl.Decl.ChildByField("body")
		if s.decl.Kind == "type" {
			body = aliasLiteral(s.decl)
		}
	}
	if body != nil {
		for _, m := range body.Children {
			switch m.Type {
			case "method_definition", "public_field_definition", "method_signature", "property_signature":
				if memberName(m) == name {
					return &member{node: m, owner: s}
				}
			case "pair":
				if key := m.ChildByField("key"); key != nil && key.Text() == name {
					return &member{node: m, owner: s}
				}
			case "shorthand_property_identifier":
				if m.Text() == name {
					return &member{node: m, owner: s}
				}
			}
		}
		// Constructor parameter properties: `constructor(private readonly x: T)`.
		for _, m := range body.Children {
			if m.Type == "method_definition" && memberName(m) == "constructor" {
				if params := m.ChildByField("parameters"); params != nil {
					for _, param := range params.NamedChildren() {
						if pat := param.ChildByField("pattern"); param.Type == "required_parameter" && param.HasChildOfType("accessibility_modifier") && pat != nil && pat.Text() == name {
							return &member{node: param, owner: s}
						}
					}
				}
			}
		}
	}
	if s.decl != nil {
		for _, base := range p.bases(s.decl) {
			if found := p.findMember(&shape{decl: base}, name, depth+1); found != nil {
				return found
			}
		}
	}
	return nil
}

// aliasLiteral is the object type a type alias names, if it names one.
func aliasLiteral(b *Binding) *Node {
	if v := b.Decl.ChildByField("value"); v != nil && v.Type == "object_type" {
		return v
	}
	return nil
}

// bases are the classes and interfaces a declaration extends.
func (p *Project) bases(owner *Binding) []*Binding {
	var out []*Binding
	owner.Decl.Walk(func(n *Node) bool {
		if n != owner.Decl && (n.Type == "class_body" || n.Type == "interface_body" || n.Type == "object_type") {
			return false
		}
		switch n.Type {
		case "extends_clause", "extends_type_clause":
			for _, c := range n.Children {
				switch c.Type {
				case "identifier":
					if b := p.Reference(c); b != nil {
						out = append(out, b)
					}
				case "type_identifier":
					if b := p.typeName(c); b != nil {
						out = append(out, b)
					}
				}
			}
		}
		return true
	})
	return out
}

// typeName resolves a type reference to the class, interface or alias it names.
func (p *Project) typeName(t *Node) *Binding {
	if t == nil || t.Type != "type_identifier" {
		return nil
	}
	b := p.Ultimate(t.File.scopeAt(t).lookup(t.Text()))
	if b != nil && (b.Kind == "class" || b.Kind == "interface" || b.Kind == "type") {
		return b
	}
	return nil
}

// annotation is the shape named by a `: T` annotation, when it is a plain reference or a type literal.
func (p *Project) annotation(holder *Node) *shape {
	if holder == nil {
		return nil
	}
	ann := holder
	if holder.Type != "type_annotation" {
		ann = holder.ChildByField("type")
		if ann == nil {
			ann = holder.FirstChildOfType("type_annotation")
		}
	}
	if ann == nil {
		return nil
	}
	for _, c := range ann.Children {
		switch c.Type {
		case "type_identifier":
			if b := p.typeName(c); b != nil {
				return &shape{decl: b}
			}
		case "object_type":
			return &shape{lit: c}
		}
	}
	return nil
}

// typeOf finds the shape an expression has: a `new`, a variable initialized or annotated with one, a parameter or
// field annotated with one, `this`, an object literal, or the result of a method that returns `this` or names one.
func (p *Project) typeOf(e *Node, depth int) *shape {
	if e == nil || depth > 16 {
		return nil
	}
	e = e.Unwrap()
	switch e.Type {
	case "object":
		return &shape{lit: e}
	case "this":
		return p.thisShape(e)
	case "new_expression":
		ctor := e.ChildByField("constructor")
		if ctor == nil {
			return nil
		}
		var b *Binding
		switch ctor.Type {
		case "identifier":
			b = p.Reference(ctor)
		case "member_expression":
			b = p.Ultimate(p.Member(ctor))
		}
		if b != nil && b.Kind == "class" {
			return &shape{decl: b}
		}
	case "identifier", "shorthand_property_identifier":
		b := p.Reference(e)
		if b == nil {
			return nil
		}
		switch b.Kind {
		case "const", "let", "var":
			if b.Decl == nil || b.Decl.ChildByField("name") != b.Node {
				return nil
			}
			if declared := p.annotation(b.Decl); declared != nil {
				return declared
			}
			return p.typeOf(b.Init, depth+1)
		case "param":
			if b.Decl == nil || b.Decl.ChildByField("pattern") != b.Node {
				return nil
			}
			return p.annotation(b.Decl)
		}
	case "member_expression":
		recv := p.typeOf(e.ChildByField("object"), depth+1)
		prop := e.ChildByField("property")
		if recv == nil || prop == nil {
			return nil
		}
		return p.memberType(p.findMember(recv, prop.Text(), 0), depth+1)
	case "call_expression":
		fn := e.ChildByField("function")
		if fn == nil {
			return nil
		}
		switch fn.Type {
		case "member_expression":
			recv := p.typeOf(fn.ChildByField("object"), depth+1)
			prop := fn.ChildByField("property")
			if recv == nil || prop == nil {
				return nil
			}
			m := p.findMember(recv, prop.Text(), 0)
			if m == nil {
				return nil
			}
			return p.returnType(m, recv)
		case "identifier":
			if b := p.Reference(fn); b != nil && b.Kind == "function" {
				return p.annotation(b.Decl.ChildByField("return_type"))
			}
		}
	}
	return nil
}

// thisShape is the class or object literal whose method contains the expression.
func (p *Project) thisShape(e *Node) *shape {
	for n := e.Parent; n != nil; n = n.Parent {
		switch n.Type {
		case "arrow_function":
			continue
		case "method_definition", "function_expression", "function_declaration":
			if n.Parent == nil {
				return nil
			}
			switch n.Parent.Type {
			case "class_body":
				decl := n.Parent.Parent
				if name := decl.ChildByField("name"); name != nil {
					if b := p.Ultimate(decl.File.scopeAt(decl).lookup(name.Text())); b != nil && b.Kind == "class" {
						return &shape{decl: b}
					}
				}
			case "object":
				return &shape{lit: n.Parent}
			}
			return nil
		}
	}
	return nil
}

// memberType is the shape of a field, a constructor parameter property, or an object literal property.
func (p *Project) memberType(m *member, depth int) *shape {
	if m == nil {
		return nil
	}
	switch m.node.Type {
	case "public_field_definition", "property_signature", "required_parameter":
		if declared := p.annotation(m.node); declared != nil {
			return declared
		}
		if v := m.node.ChildByField("value"); v != nil {
			return p.typeOf(v, depth+1)
		}
	case "pair":
		return p.typeOf(m.node.ChildByField("value"), depth+1)
	case "shorthand_property_identifier":
		return p.typeOf(m.node, depth+1)
	}
	return nil
}

// returnType is the shape a method returns, when it says `this` or names one.
func (p *Project) returnType(m *member, recv *shape) *shape {
	ret := m.node.ChildByField("return_type")
	if ret == nil {
		ret = m.node.ChildByField("type")
	}
	if ret == nil {
		return nil
	}
	if strings.TrimSpace(strings.TrimPrefix(ret.Text(), ":")) == "this" {
		return recv
	}
	return p.annotation(ret)
}
