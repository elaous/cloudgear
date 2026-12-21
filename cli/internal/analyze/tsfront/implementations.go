package tsfront

import "sort"

// Implementations are the app's members that a call through m may run instead of m: when m is declared on an
// interface, a type literal or a class, a value of that type can be any class instance or object literal with the
// same members, and a subclass can override a class's method. Types are matched by member names alone, so this
// can list more than the checker would; a member that holds no code, like a data property, lists nothing. Only
// members in within count; nil means every loaded app file. With subclassesOnly, as for a call on `this`, only
// overrides in subclasses of m's class count.
func (p *Project) Implementations(m *Node, within map[*File]bool, subclassesOnly bool) []*Node {
	return p.implementationsOf(m, within, subclassesOnly, false)
}

// ImplementationsRead are the implementations a read of m as a value, not a call, can take: only when m is plainly
// a function, and only implementations that are code, since other values ran where their object was built.
func (p *Project) ImplementationsRead(m *Node, within map[*File]bool, subclassesOnly bool) []*Node {
	if m == nil {
		return nil
	}
	if p.plainlyFunction(m) {
		return p.implementationsOf(m, within, subclassesOnly, true)
	}
	if !p.codeMember(m) {
		return nil
	}
	// A member that may or may not be a function keeps only implementations that are plainly code.
	var out []*Node
	for _, n := range p.implementationsOf(m, within, subclassesOnly, true) {
		if p.codeShaped(n) {
			out = append(out, n)
		}
	}
	return out
}

// codeShaped is an implementation that is plainly code: a method, or a pair, field or shorthand member whose value
// is a function or a class, or names one.
func (p *Project) codeShaped(n *Node) bool {
	var v *Node
	switch n.Type {
	case "method_definition":
		return true
	case "pair", "public_field_definition":
		v = n.ChildByField("value")
	case "shorthand_property_identifier":
		v = n
	}
	if v == nil {
		return false
	}
	v = v.Unwrap()
	if functionish[v.Type] || v.Type == "class" {
		return true
	}
	if v.Type == "identifier" || v.Type == "shorthand_property_identifier" {
		b := p.Ultimate(v.File.refs[v])
		return b != nil && (b.Kind == "function" || b.Kind == "class")
	}
	return false
}

func (p *Project) implementationsOf(m *Node, within map[*File]bool, subclassesOnly, codeOnly bool) []*Node {
	if m == nil || m.Parent == nil || !p.IsAppFile(m.File.Path) {
		return nil
	}
	name := memberName(m)
	if name == "" || !p.codeMember(m) || staticMember(m) {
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
	key := implementationKey{m, len(p.files), subclassesOnly}
	found, ok := p.implementations[key]
	if !ok {
		idx := p.shapeIndex()
		candidates := append(append([]*Node{}, idx.byName[name]...), idx.open...)
		seen := map[*Node]bool{}
		for _, c := range candidates {
			if seen[c] || c == owner {
				continue
			}
			seen[c] = true
			if c.Type == "object" {
				if !subclassesOnly && (owner == nil || !closed) {
					found = append(found, p.objectImplementations(c, name, required)...)
				}
				continue
			}
			if owner != nil {
				if sub, extends := p.overridesBelow(c, owner, name); extends {
					found = append(found, sub...)
					continue
				}
				// A class that does not extend the owner can stand for it only if the owner has no private
				// member, which a value of the owner's type must share.
				if closed || subclassesOnly {
					continue
				}
			}
			found = append(found, p.classImplementations(c, name, required)...)
		}
		sort.SliceStable(found, func(i, j int) bool {
			if found[i].File.Path != found[j].File.Path {
				return found[i].File.Path < found[j].File.Path
			}
			return found[i].Start < found[j].Start
		})
		if p.implementations == nil {
			p.implementations = map[implementationKey][]*Node{}
		}
		p.implementations[key] = found
	}
	var out []*Node
	for _, n := range found {
		if (within == nil || within[n.File]) && (!codeOnly || !holdsData(n)) {
			out = append(out, n)
		}
	}
	return out
}

// ReadOnlyAccess is `x.m` used as a value that is not called, such as `x.body` passed on.
func ReadOnlyAccess(access *Node) bool {
	for access.Parent != nil {
		switch access.Parent.Type {
		case "parenthesized_expression", "non_null_expression", "as_expression", "satisfies_expression", "type_assertion":
			access = access.Parent
			continue
		}
		break
	}
	p := access.Parent
	if p == nil {
		return true
	}
	switch p.Type {
	case "call_expression":
		return p.ChildByField("function") != access
	case "new_expression":
		return p.ChildByField("constructor") != access
	}
	return true
}

// plainlyFunction is a member whose declaration says it is a function: a method, or a property typed with a
// function or constructor type, a callable object type, `Function`, `typeof` a value, or an alias or union of one.
func (p *Project) plainlyFunction(m *Node) bool {
	switch m.Type {
	case "method_signature", "abstract_method_signature", "method_definition":
		return true
	}
	t := annotatedType(m)
	return t != nil && p.declaresFunction(t, 0)
}

func (p *Project) declaresFunction(t *Node, depth int) bool {
	if t == nil || depth > 8 {
		return false
	}
	switch t.Type {
	case "parenthesized_type":
		if named := t.NamedChildren(); len(named) == 1 {
			return p.declaresFunction(named[0], depth+1)
		}
	case "function_type", "constructor_type":
		return true
	case "type_query":
		return p.queriesFunction(t, depth)
	case "object_type":
		return t.HasChildOfType("call_signature") || t.HasChildOfType("construct_signature")
	case "union_type":
		// Every member but null and undefined must be a function, or reads of the data members would count.
		seen := false
		for _, c := range t.NamedChildren() {
			if txt := c.Text(); (c.Type == "literal_type" || c.Type == "predefined_type") && (txt == "undefined" || txt == "null" || txt == "void") {
				continue
			}
			if !p.declaresFunction(c, depth+1) {
				return false
			}
			seen = true
		}
		return seen
	case "intersection_type":
		for _, c := range t.NamedChildren() {
			if p.declaresFunction(c, depth+1) {
				return true
			}
		}
	case "nested_type_identifier":
		if b, outside := p.NestedType(t); b != nil && !outside {
			return p.namedFunctionType(b, depth)
		}
	case "type_identifier", "generic_type":
		name := t
		if t.Type == "generic_type" {
			name = t.ChildByField("name")
		}
		if name == nil || name.Type != "type_identifier" {
			return false
		}
		if tp := typeParameterOf(name); tp != nil {
			// `P extends Fn` is a function whatever P is.
			if c := tp.ChildByField("constraint"); c != nil {
				if named := c.NamedChildren(); len(named) == 1 {
					return p.declaresFunction(named[0], depth+1)
				}
			}
			return false
		}
		b := p.Ultimate(name.File.scopeAt(name).lookup(name.Text()))
		if b == nil {
			return name.Text() == "Function" || name.Text() == "CallableFunction" || name.Text() == "NewableFunction"
		}
		return p.namedFunctionType(b, depth)
	}
	return false
}

// queriesFunction is `typeof x` where x is a function, a class, or a const holding a function or class.
func (p *Project) queriesFunction(t *Node, depth int) bool {
	named := t.NamedChildren()
	if len(named) != 1 || named[0].Type != "identifier" {
		return false
	}
	b := p.Ultimate(named[0].File.scopeAt(named[0]).lookup(named[0].Text()))
	if b == nil {
		return false
	}
	switch b.Kind {
	case "function", "class":
		return true
	case "const", "let":
		if ann := annotatedType(b.Decl); ann != nil && b.Decl.ChildByField("name") == b.Node {
			return p.declaresFunction(ann, depth+1)
		}
		if b.Init != nil {
			v := b.Init.Unwrap()
			if v.Type == "identifier" {
				if r := p.Ultimate(v.File.refs[v]); r != nil {
					return r.Kind == "function" || r.Kind == "class"
				}
			}
			return functionish[v.Type] || v.Type == "class"
		}
	}
	return false
}

func (p *Project) namedFunctionType(b *Binding, depth int) bool {
	if b.Decl == nil {
		return false
	}
	switch b.Kind {
	case "type":
		return p.declaresFunction(b.Decl.ChildByField("value"), depth+1)
	case "interface":
		body := b.Decl.ChildByField("body")
		return body != nil && (body.HasChildOfType("call_signature") || body.HasChildOfType("construct_signature"))
	}
	return false
}

// holdsData is a pair or field whose value is a plain literal, which cannot be the function a read takes.
func holdsData(n *Node) bool {
	switch n.Type {
	case "pair", "public_field_definition":
		v := n.ChildByField("value")
		return v == nil || plainLiteral(v)
	}
	return false
}

// ExactReceiver is a receiver whose class is known exactly and typed as such: `super`, `new C()`, or a const with
// no annotation that holds `new C()`.
func (p *Project) ExactReceiver(obj *Node) bool {
	if obj == nil {
		return false
	}
	if obj.Type == "super" || obj.unwrapKeepingType().Type == "new_expression" {
		return true
	}
	if obj.Type == "identifier" {
		if b := p.Reference(obj); b != nil && b.Kind == "const" && b.Init != nil && b.Decl != nil && b.Decl.ChildByField("name") == b.Node {
			return annotatedType(b.Decl) == nil && b.Init.unwrapKeepingType().Type == "new_expression"
		}
	}
	return false
}

type implementationKey struct {
	member         *Node
	files          int
	subclassesOnly bool
}

// shapeIndex lists the app's classes and object literals by the member names they have; open lists those that
// may have any name, through a base that cannot be read, a spread or a computed key.
type shapeIndex struct {
	files  int
	byName map[string][]*Node
	open   []*Node
}

func (p *Project) shapeIndex() *shapeIndex {
	if p.index != nil && p.index.files == len(p.files) {
		return p.index
	}
	idx := &shapeIndex{files: len(p.files), byName: map[string][]*Node{}}
	for _, path := range p.appPaths() {
		shapes := p.shapesOf(p.files[path])
		for _, c := range shapes.classes {
			cs := p.classShapeOf(c)
			if cs.open || cs.foreign {
				idx.open = append(idx.open, c)
				continue
			}
			for n := range cs.names {
				idx.byName[n] = append(idx.byName[n], c)
			}
		}
		for _, o := range shapes.objects {
			names, open := p.objectNamesOf(o)
			if open {
				idx.open = append(idx.open, o)
				continue
			}
			for n := range names {
				idx.byName[n] = append(idx.byName[n], o)
			}
		}
	}
	p.index = idx
	return idx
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

// codeMember is a member a call can run: a method, or a property whose type may be a function.
func (p *Project) codeMember(m *Node) bool {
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
		if t == nil {
			return m.Type == "public_field_definition" && m.ChildByField("value") != nil && !plainLiteral(m.ChildByField("value"))
		}
		return p.mayBeCallable(t, 0)
	}
	return false
}

func plainLiteral(v *Node) bool {
	switch v.Unwrap().Type {
	case "string", "number", "true", "false", "null", "undefined", "template_string", "array", "object", "regex":
		return true
	}
	return false
}

// neverCalled are global types whose values cannot be called.
var neverCalled = map[string]bool{"Date": true, "Map": true, "Set": true, "WeakMap": true, "WeakSet": true, "Array": true, "ReadonlyArray": true, "Promise": true, "RegExp": true, "Error": true, "Buffer": true, "URL": true, "Uint8Array": true, "Record": true}

// mayBeCallable is a type that is not plainly data, such as a primitive, an array, a class instance or an object
// type with no call signature.
func (p *Project) mayBeCallable(t *Node, depth int) bool {
	if depth > 8 {
		return true
	}
	switch t.Type {
	case "parenthesized_type":
		if named := t.NamedChildren(); len(named) == 1 {
			return p.mayBeCallable(named[0], depth+1)
		}
	case "predefined_type":
		return t.Text() == "any" || t.Text() == "unknown"
	case "literal_type", "array_type", "tuple_type", "template_literal_type":
		return false
	case "object_type":
		return t.HasChildOfType("call_signature")
	case "union_type", "intersection_type":
		for _, c := range t.NamedChildren() {
			if p.mayBeCallable(c, depth+1) {
				return true
			}
		}
		return false
	case "type_identifier", "generic_type":
		name := t
		if t.Type == "generic_type" {
			name = t.ChildByField("name")
		}
		if name == nil || name.Type != "type_identifier" || typeParameter(name) {
			return true
		}
		b := p.Ultimate(name.File.scopeAt(name).lookup(name.Text()))
		switch {
		case b == nil:
			return !neverCalled[name.Text()]
		case b.Kind == "class":
			return false
		case b.Kind == "interface":
			body := b.Decl.ChildByField("body")
			return body == nil || body.HasChildOfType("call_signature") || b.Decl.FirstChildOfType("extends_type_clause") != nil
		case b.Kind == "type":
			if v := b.Decl.ChildByField("value"); v != nil {
				return p.mayBeCallable(v, depth+1)
			}
		case b.Kind == "enum":
			return false
		}
	}
	return true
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
	// foreign marks a class with a base outside the app, which may supply any member but holds no app code.
	foreign bool
	chain   []*Node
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
					if name := m.ChildByField("name"); name != nil && name.Type == "computed_property_name" {
						s.open = true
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
		next, readable, foreign := p.baseClass(c)
		if !readable {
			s.open = true
		}
		if foreign {
			s.foreign = true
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
func (p *Project) ownMembers(class *Node, name string) []*Node {
	var out []*Node
	if body := class.ChildByField("body"); body != nil {
		for _, m := range body.Children {
			switch m.Type {
			case "method_definition", "public_field_definition":
				if !staticMember(m) && memberName(m) == name && p.codeMember(m) {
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
		members = append(members, p.ownMembers(c, name)...)
	}
	return members, reached || s.open
}

// classImplementations are a class's members named name, along its bases, when it has every required name.
func (p *Project) classImplementations(class *Node, name string, required map[string]bool) []*Node {
	s := p.classShapeOf(class)
	if !s.open && !s.foreign {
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
		members = append(members, p.ownMembers(c, name)...)
	}
	return members
}

// baseClass is the app class a class extends, whether its base, if any, could be read, and whether the base is
// outside the app.
func (p *Project) baseClass(class *Node) (next *Node, readable, foreign bool) {
	h := class.FirstChildOfType("class_heritage")
	if h == nil {
		return nil, true, false
	}
	ext := h.FirstChildOfType("extends_clause")
	if ext == nil {
		return nil, true, false
	}
	v := ext.ChildByField("value")
	if v != nil && v.Type == "member_expression" {
		obj, prop := v.ChildByField("object"), v.ChildByField("property")
		if obj == nil || prop == nil || obj.Type != "identifier" {
			return nil, false, false
		}
		ns := obj.File.scopeAt(obj).lookup(obj.Text())
		switch {
		case ns == nil:
			return nil, false, false
		case ns.Kind == "import" && ns.Import != nil && ns.Import.Imported == "*":
			hop := &Binding{Name: prop.Text(), File: ns.File, Kind: "import", Import: &ImportRef{ns.Import.Specifier, prop.Text()}}
			if p.LeavesApp(hop) {
				return nil, true, true
			}
		case ns.Kind == "import" && p.LeavesApp(ns):
			return nil, true, true
		}
		if b := p.Ultimate(p.Member(v)); b != nil && b.Kind == "class" && b.Decl != nil && p.IsAppFile(b.File.Path) {
			return b.Decl, true, false
		}
		return nil, false, false
	}
	if v == nil || v.Type != "identifier" {
		return nil, false, false
	}
	b := p.ReferenceAny(v)
	switch {
	case b == nil:
		return nil, true, true
	case b.Kind == "class" && b.Decl != nil && p.IsAppFile(b.File.Path):
		return b.Decl, true, false
	case b.Decl != nil && !p.IsAppFile(b.File.Path):
		return nil, true, true
	case b.Kind == "import" && b.Import != nil && !p.isProjectSpecifier(b.File.Path, b.Import.Specifier):
		return nil, true, true
	}
	return nil, false, false
}

// objectNames are an object literal's member names, and whether it may have others through a spread or a
// computed key. A spread of a const that holds an object literal adds that literal's names.
func (p *Project) objectNames(obj *Node, depth int) (map[string]bool, bool) {
	names := map[string]bool{}
	open := false
	for _, c := range obj.NamedChildren() {
		if c.Type == "spread_element" {
			if inner := p.spreadLiteral(c); inner != nil && depth < 4 {
				more, o := p.objectNames(inner, depth+1)
				for n := range more {
					names[n] = true
				}
				open = open || o
			} else {
				open = true
			}
			continue
		}
		switch c.Type {
		case "pair":
			if key := c.ChildByField("key"); key != nil && key.Type == "computed_property_name" {
				open = true
				continue
			}
			names[keyName(c.ChildByField("key"))] = true
		case "method_definition":
			if key := c.ChildByField("name"); key != nil && key.Type == "computed_property_name" {
				open = true
				continue
			}
			names[memberName(c)] = true
		case "shorthand_property_identifier":
			names[c.Text()] = true
		}
	}
	return names, open
}

// spreadLiteral is the object literal a spread copies, when it names a const that holds one.
func (p *Project) spreadLiteral(spread *Node) *Node {
	named := spread.NamedChildren()
	if len(named) != 1 {
		return nil
	}
	var b *Binding
	switch v := named[0]; v.Type {
	case "identifier":
		b = p.Reference(v)
	case "member_expression":
		b = p.Ultimate(p.Member(v))
	}
	if b == nil || b.Kind != "const" || b.Init == nil || b.Decl == nil || b.Decl.ChildByField("name") != b.Node || annotatedType(b.Decl) != nil {
		return nil
	}
	// A cast or annotation lets the value hold names its literal does not show.
	if lit := b.Init.unwrapKeepingType(); lit.Type == "object" {
		return lit
	}
	return nil
}

// objectImplementations are an object literal's members named name, when it has every required name.
func (p *Project) objectImplementations(obj *Node, name string, required map[string]bool) []*Node {
	names, open := p.objectNamesOf(obj)
	if !open {
		for r := range required {
			if !names[r] {
				return nil
			}
		}
	}
	return p.objectMembers(obj, name, 0)
}

// objectMembers are an object literal's members named name, including those a spread of a const literal copies.
func (p *Project) objectMembers(obj *Node, name string, depth int) []*Node {
	var members []*Node
	for _, c := range obj.NamedChildren() {
		switch c.Type {
		case "spread_element":
			if inner := p.spreadLiteral(c); inner != nil && depth < 4 {
				members = append(members, p.objectMembers(inner, name, depth+1)...)
			}
		case "pair":
			if keyName(c.ChildByField("key")) == name {
				members = append(members, c)
			}
		case "method_definition":
			if memberName(c) == name {
				members = append(members, c)
			}
		case "shorthand_property_identifier":
			if c.Text() == name {
				members = append(members, c)
			}
		}
	}
	return members
}

func (p *Project) objectNamesOf(obj *Node) (map[string]bool, bool) {
	if e, ok := p.objectShapes[obj]; ok {
		return e.names, e.open
	}
	names, open := p.objectNames(obj, 0)
	if p.objectShapes == nil {
		p.objectShapes = map[*Node]objectShape{}
	}
	p.objectShapes[obj] = objectShape{names, open}
	return names, open
}

type objectShape struct {
	names map[string]bool
	open  bool
}
