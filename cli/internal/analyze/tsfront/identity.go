package tsfront

import (
	"maps"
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
	"class": "ClassDeclaration", "function": "FunctionDeclaration", "namespace": "ModuleDeclaration", "const": "VariableDeclaration", "let": "VariableDeclaration",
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
	if b.Kind == "default" {
		kind, name := "ExportAssignment", ""
		node := b.Decl
		if b.Init != nil {
			node = b.Init
		}
		switch node.Type {
		case "function_declaration", "generator_function_declaration", "function_expression", "generator_function":
			kind = "FunctionDeclaration"
		case "class_declaration", "abstract_class_declaration", "class":
			kind = "ClassDeclaration"
		}
		return p.identify(b.File.Path, name, kind, owner)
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
	return p.accessIdentity(callee)
}

// accessIdentity resolves `object.name`: a namespace member, or a member of the object's shape.
func (p *Project) accessIdentity(access *Node) *Identity {
	if b := p.Member(access); b != nil {
		return p.identityOf(p.Ultimate(b), "")
	}
	obj, prop := access.ChildByField("object"), access.ChildByField("property")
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
	// promised and elem are set for `Promise<T>` and `T[]`: the type of what they hold.
	promised, elem *shape
	// static means the class value itself, whose members are the static ones; otherwise an instance.
	static bool
	// record marks an elem read through an index signature, not an array.
	record bool
	// primitives marks a mapped type such as Partial<T>: only its members typed with a primitive are read.
	primitives bool
}

// staticMember reports a class member declared `static`.
func staticMember(m *Node) bool {
	for _, c := range m.Children {
		if c.Type == "static" {
			return true
		}
	}
	return false
}

func (s *shape) file() *File {
	if s.decl != nil {
		return s.decl.File
	}
	return s.lit.File
}

func sameShape(a, b *shape) bool {
	return a != nil && b != nil && a.decl == b.decl && a.lit == b.lit && a.static == b.static && a.primitives == b.primitives && a.promised == nil && b.promised == nil && a.elem == nil && b.elem == nil
}

// destructuredKey is the property a top-level `{ key }` or `{ key: name }` pattern binds to node.
func destructuredKey(pattern, node *Node) string {
	if pattern == nil || pattern.Type != "object_pattern" || node == nil || node.Parent == nil {
		return ""
	}
	switch parent := node.Parent; {
	case node.Type == "shorthand_property_identifier_pattern" && parent == pattern:
		return node.Text()
	case parent.Type == "pair_pattern" && parent.Parent == pattern && parent.ChildByField("value") == node:
		if key := parent.ChildByField("key"); key != nil && key.Type != "computed_property_name" {
			return keyName(key)
		}
	}
	return ""
}

// evolvedShape is the one shape a `let` starting empty is ever assigned.
func (p *Project) evolvedShape(b *Binding, depth int) *shape {
	var found *shape
	consistent := true
	b.File.Root.Walk(func(n *Node) bool {
		if !consistent || depth > 16 {
			return false
		}
		var target *Node
		switch n.Type {
		case "assignment_expression", "augmented_assignment_expression", "for_in_statement":
			target = n.ChildByField("left")
		}
		if target == nil || !p.binds(target, b) {
			return true
		}
		value := n.ChildByField("right")
		if n.Type != "assignment_expression" || target.Type != "identifier" || value == nil {
			consistent = false
		} else if !p.nullish(value) {
			s := p.typeOf(value, depth+1)
			consistent = s != nil && (found == nil || sameType(found, s))
			found = s
		}
		return consistent
	})
	if !consistent || depth > 16 {
		return nil
	}
	return found
}

// binds says whether an assignment target writes the variable itself.
func (p *Project) binds(target *Node, b *Binding) bool {
	switch target.Type {
	case "member_expression", "subscript_expression":
		return false
	}
	writes := false
	target.Walk(func(n *Node) bool {
		switch n.Type {
		case "member_expression", "subscript_expression":
			return false
		case "identifier", "shorthand_property_identifier_pattern":
			writes = writes || p.Reference(n) == b
		}
		return !writes
	})
	return writes
}

// awaitedAll types `const [a, b] = await Promise.all([x, y])` by position.
func (p *Project) awaitedAll(decl, name *Node, depth int) (*shape, bool) {
	value := decl.ChildByField("value")
	if value == nil || value.Type != "await_expression" || len(value.NamedChildren()) != 1 || annotatedType(decl) != nil {
		return nil, false
	}
	call := value.NamedChildren()[0]
	fn := call.ChildByField("function")
	if call.Type != "call_expression" || fn == nil || fn.Text() != "Promise.all" || !p.untouchedGlobal(fn.ChildByField("object")) {
		return nil, false
	}
	list := firstArgument(call)
	if list == nil || list.Type != "array" {
		return nil, false
	}
	index := 0
	for _, c := range name.Parent.Children {
		if c == name {
			break
		}
		if c.Type == "," {
			index++
		}
	}
	items := list.NamedChildren()
	for i, item := range items {
		if item.Type == "spread_element" || item.Type == "comment" {
			return nil, true
		}
		if i == index {
			s := p.typeOf(item, depth+1)
			if s != nil && s.promised != nil {
				return s.promised, true
			}
			return s, true
		}
	}
	return nil, true
}

// SetProgram names the files the analyzed program holds.
func (p *Project) SetProgram(files []*File) {
	p.program, p.untraced = files, fileMemo{}
}

// untracedImports says the program has an `import()` no trace follows.
func (p *Project) untracedImports() bool {
	if p.untraced.known {
		return p.untraced.found
	}
	found := false
	for _, f := range p.program {
		if found || !p.IsAppFile(f.Path) {
			continue
		}
		f.Root.Walk(func(n *Node) bool {
			if fn := n.ChildByField("function"); n.Type == "call_expression" && fn != nil && fn.Type == "import" {
				arg := firstArgument(n)
				literal := false
				if arg != nil {
					_, literal = arg.StringValue()
				}
				found = found || !literal || atLoadTime(n)
			}
			return !found
		})
	}
	p.untraced = fileMemo{known: true, found: found}
	return found
}

// atLoadTime is code a top-level statement runs without declaring anything.
func atLoadTime(n *Node) bool {
	for n.Parent != nil && n.Parent.Parent != nil {
		n = n.Parent
	}
	return n.Type == "expression_statement"
}

// elementPattern is a top-level `[name]` pattern binding node.
func elementPattern(pattern, node *Node) bool {
	return pattern != nil && pattern.Type == "array_pattern" && node != nil && node.Parent == pattern && node.Type == "identifier"
}

// spreadAfter reports a spread later in the same object literal, which may replace the member.
func spreadAfter(m *Node) bool {
	seen := false
	for _, c := range m.Parent.Children {
		if c == m {
			seen = true
		} else if seen && c.Type == "spread_element" {
			return true
		}
	}
	return false
}

// notBufferShape types a const declared `T | Buffer` where `!Buffer.isBuffer(x) && ...` has ruled Buffer out.
func (p *Project) notBufferShape(e *Node, b *Binding) *shape {
	if b == nil || b.Kind != "const" || b.Decl == nil || b.Decl.Type != "variable_declarator" || b.Decl.ChildByField("name") != b.Node || !p.bufferExcluded(e, b) {
		return nil
	}
	t, awaited := annotatedType(b.Decl), false
	if t == nil {
		init := b.Decl.ChildByField("value")
		for init != nil && init.Type == "parenthesized_expression" {
			init = init.wrapped()
		}
		if init != nil && init.Type == "await_expression" {
			awaited = true
			if named := init.NamedChildren(); len(named) == 1 {
				init = named[0]
			}
		}
		if init == nil || init.Type != "call_expression" || init.ChildByField("type_arguments") != nil {
			return nil
		}
		fn := init.ChildByField("function")
		if fn == nil || fn.Type != "member_expression" {
			return nil
		}
		prop := fn.ChildByField("property")
		recv := p.typeOf(fn.ChildByField("object"), 0)
		if prop == nil || recv == nil {
			return nil
		}
		m := p.findMember(recv, prop.Text(), 0)
		if m == nil || m.node.ChildByField("type_parameters") != nil || signatureFor(m.node, -1) == nil {
			return nil
		}
		t = annotatedType(m.node.ChildByField("return_type"))
	}
	if t != nil && awaited && t.Type == "generic_type" {
		name, args := t.ChildByField("name"), t.ChildByField("type_arguments")
		if name == nil || name.Text() != "Promise" || p.typeName(name) != nil || args == nil || len(args.NamedChildren()) != 1 {
			return nil
		}
		t = args.NamedChildren()[0]
	} else if awaited {
		return nil
	}
	if t == nil || t.Type != "union_type" {
		return nil
	}
	var only *Node
	buffer := false
	for _, c := range t.NamedChildren() {
		switch {
		case (c.Type == "predefined_type" || c.Type == "literal_type") && (c.Text() == "null" || c.Text() == "undefined"):
		case c.Type == "type_identifier" && c.Text() == "Buffer" && c.File.scopeAt(c).lookup("Buffer") == nil && p.untouchedGlobal(c):
			buffer = true
		case only == nil:
			only = c
		default:
			return nil
		}
	}
	if !buffer || only == nil {
		return nil
	}
	return p.typeNode(only)
}

// bufferExcluded says e is read on the right of `!Buffer.isBuffer(x) && ...` for the same x.
func (p *Project) bufferExcluded(e *Node, b *Binding) bool {
	for child, n := e, e.Parent; n != nil && !functionish[n.Type] && !classScopes[n.Type]; child, n = n, n.Parent {
		if n.Type != "binary_expression" || n.ChildByField("right") != child {
			continue
		}
		if op := n.ChildByField("operator"); op == nil || op.Text() != "&&" {
			continue
		}
		left := n.ChildByField("left")
		for left != nil && left.Type == "parenthesized_expression" {
			left = left.wrapped()
		}
		if left == nil || left.Type != "unary_expression" {
			continue
		}
		if op := left.ChildByField("operator"); op == nil || op.Text() != "!" {
			continue
		}
		call := left.ChildByField("argument")
		for call != nil && call.Type == "parenthesized_expression" {
			call = call.wrapped()
		}
		if call == nil || call.Type != "call_expression" {
			continue
		}
		fn, args := call.ChildByField("function"), call.ChildByField("arguments")
		if fn == nil || fn.Type != "member_expression" || args == nil {
			continue
		}
		obj, prop := fn.ChildByField("object"), fn.ChildByField("property")
		if obj == nil || obj.Type != "identifier" || obj.Text() != "Buffer" || prop == nil || prop.Text() != "isBuffer" || p.Reference(obj) != nil || !p.untouchedGlobal(obj) {
			continue
		}
		named := args.NamedChildren()
		if len(named) == 1 && named[0].Type == "identifier" && p.Reference(named[0]) == b {
			return true
		}
	}
	return false
}

// classScopes start code that runs apart from the expression around the class.
var classScopes = map[string]bool{"class_body": true, "public_field_definition": true, "class_static_block": true}

// signatureFor is nil when fitting overloads differ; args -1 means unknown.
func signatureFor(m *Node, args int) *Node {
	if m.Parent == nil {
		return m
	}
	var all, fitting []*Node
	for _, c := range m.Parent.Children {
		switch c.Type {
		case "method_signature", "method_definition", "abstract_method_signature":
			if memberName(c) == memberName(m) && c.ChildByField("body") == nil {
				all = append(all, c)
				if args >= 0 && accepts(c, args) {
					fitting = append(fitting, c)
				}
			}
		}
	}
	if len(all) == 0 {
		return m
	}
	if len(fitting) > 0 {
		all = fitting
	}
	for _, c := range all[1:] {
		if returnText(c) != returnText(all[0]) {
			return nil
		}
	}
	return all[0]
}

func accepts(signature *Node, args int) bool {
	params := signature.ChildByField("parameters")
	if params == nil {
		return false
	}
	required, total := 0, 0
	for _, c := range params.Children {
		if c.Type != "required_parameter" && c.Type != "optional_parameter" {
			continue
		}
		pattern := c.ChildByField("pattern")
		if pattern != nil && pattern.Type == "this" {
			continue
		}
		if pattern != nil && pattern.Type == "rest_pattern" {
			return args >= required
		}
		total++
		if c.Type == "required_parameter" && c.ChildByField("value") == nil {
			required = total
		}
	}
	return args >= required && args <= total
}

// argumentCount is -1 when a spread hides the count.
func argumentCount(call *Node) int {
	list := call.ChildByField("arguments")
	if list == nil {
		return -1
	}
	count := 0
	for _, c := range list.NamedChildren() {
		switch c.Type {
		case "comment":
		case "spread_element":
			return -1
		default:
			count++
		}
	}
	return count
}

func returnText(m *Node) string {
	if r := m.ChildByField("return_type"); r != nil {
		return strings.Join(strings.Fields(r.Text()), " ")
	}
	return ""
}

// unionMember is a data-only member: any declaration stands for all.
func (p *Project) unionMember(u *Node, name string, depth int) *member {
	var found *member
	for _, c := range unionMembers(u) {
		if (c.Type == "predefined_type" || c.Type == "literal_type") && (c.Text() == "null" || c.Text() == "undefined") {
			continue
		}
		// Only an object type written out in full shows every member it has.
		alt := p.typeNode(c)
		if alt == nil || alt.elem != nil || alt.promised != nil {
			return nil
		}
		lit := alt.lit
		if alt.decl != nil {
			if alt.decl.Kind != "type" {
				return nil
			}
			lit = aliasLiteral(alt.decl)
		}
		if lit == nil || lit.Type != "object_type" {
			return nil
		}
		for _, m := range lit.NamedChildren() {
			switch m.Type {
			case "property_signature", "method_signature", "comment":
			default:
				return nil
			}
		}
		m := p.findMember(alt, name, depth+1)
		if m == nil {
			continue
		}
		if m.node.Type != "property_signature" {
			return nil
		}
		if t := annotatedType(m.node); t == nil || !p.dataType(t, depth+1) {
			return nil
		}
		if found != nil && strings.Join(strings.Fields(annotatedType(found.node).Text()), " ") != strings.Join(strings.Fields(annotatedType(m.node).Text()), " ") && !primitiveType(annotatedType(m.node)) {
			return nil
		}
		if found == nil {
			found = m
		}
	}
	return found
}

// primitiveOrAlias is a primitive type, or a plain alias of one.
func (p *Project) primitiveOrAlias(t *Node) bool {
	if t.Type == "type_identifier" {
		if b := p.typeName(t); b != nil && b.Kind == "type" && b.Decl.ChildByField("type_parameters") == nil {
			t = b.Decl.ChildByField("value")
		}
	}
	return t != nil && primitiveType(t)
}

// dataType is a primitive, or an array or plain object type holding only data.
func (p *Project) dataType(t *Node, depth int) bool {
	if t == nil || depth > 16 {
		return false
	}
	if primitiveType(t) {
		return true
	}
	var body *Node
	switch t.Type {
	case "array_type":
		named := t.NamedChildren()
		return len(named) == 1 && p.dataType(named[0], depth+1)
	case "object_type":
		body = t
	case "type_identifier":
		b := p.typeName(t)
		if b == nil || len(p.bases(b)) > 0 || b.Decl.ChildByField("type_parameters") != nil {
			return false
		}
		switch b.Kind {
		case "interface":
			body = b.Decl.ChildByField("body")
		case "type":
			return p.dataType(b.Decl.ChildByField("value"), depth+1)
		}
	}
	if body == nil {
		return false
	}
	for _, m := range body.NamedChildren() {
		if m.Type != "comment" && (m.Type != "property_signature" || !p.dataType(annotatedType(m), depth+1)) {
			return false
		}
	}
	return true
}

// intersectionMember is the member only one part declares.
func (p *Project) intersectionMember(t *Node, name string, depth int) *member {
	var found *member
	for _, c := range intersectionParts(t) {
		if p.openRecord(c) {
			continue
		}
		if !p.readablePart(c, depth+1) {
			return nil
		}
		m := p.findMember(p.typeNode(c), name, depth+1)
		if m == nil {
			continue
		}
		if found != nil {
			return nil
		}
		found = m
	}
	return found
}

// readablePart is an intersection part whose declared members can all be found.
func (p *Project) readablePart(t *Node, depth int) bool {
	if depth > 16 {
		return false
	}
	if p.openRecord(t) {
		return true
	}
	part := p.typeNode(t)
	if part == nil || part.elem != nil || part.promised != nil || part.primitives {
		return false
	}
	if part.decl == nil || part.decl.Kind != "type" || aliasLiteral(part.decl) != nil {
		return true
	}
	v := part.decl.Decl.ChildByField("value")
	if v == nil || v.Type != "intersection_type" {
		return false
	}
	for _, c := range intersectionParts(v) {
		if !p.readablePart(c, depth+1) {
			return false
		}
	}
	return true
}

// intersectionParts flattens `A & B & C`.
func intersectionParts(t *Node) []*Node {
	var out []*Node
	for _, c := range t.NamedChildren() {
		switch c.Type {
		case "comment":
		case "intersection_type":
			out = append(out, intersectionParts(c)...)
		default:
			out = append(out, c)
		}
	}
	return out
}

// unionMembers flattens `A | B | C`, which parses as nested unions.
func unionMembers(u *Node) []*Node {
	var out []*Node
	for _, c := range u.NamedChildren() {
		switch c.Type {
		case "comment":
		case "union_type":
			out = append(out, unionMembers(c)...)
		default:
			out = append(out, c)
		}
	}
	return out
}

// sameType compares shapes through arrays and promises.
func sameType(a, b *shape) bool {
	for a != nil && b != nil {
		switch {
		case a.elem != nil && b.elem != nil:
			if a.record != b.record {
				return false
			}
			a, b = a.elem, b.elem
		case a.promised != nil && b.promised != nil:
			a, b = a.promised, b.promised
		default:
			return sameShape(a, b)
		}
	}
	return false
}

// A member is a declaration in a shape, with the shape it was found in.
type member struct {
	node  *Node
	owner *shape
}

func (p *Project) memberIdentity(m *member) *Identity {
	path := m.owner.file().Path
	class := ""
	if d := m.owner.decl; d != nil && d.Kind == "class" && d.Decl.Type != "class" {
		class = d.Name
	}
	name := memberName(m.node)
	if m.node.Type == "required_parameter" {
		if pat := m.node.ChildByField("pattern"); pat != nil {
			name = pat.Text()
		}
	}
	switch m.node.Type {
	case "pair":
		return p.identify(path, memberKey(m.node), "PropertyAssignment", "")
	case "shorthand_property_identifier":
		return p.identify(path, m.node.Text(), "ShorthandPropertyAssignment", "")
	case "required_parameter":
		return p.identify(path, name, "Parameter", "")
	case "method_definition":
		if m.node.HasChildOfType("get") {
			return p.identify(path, name, "GetAccessor", class)
		}
		if m.node.HasChildOfType("set") {
			return p.identify(path, name, "SetAccessor", class)
		}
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

func memberKey(n *Node) string {
	return keyName(n.ChildByField("key"))
}

func memberName(n *Node) string {
	return keyName(n.ChildByField("name"))
}

// keyName is a property key's name, with a quoted key unquoted.
func keyName(key *Node) string {
	if key == nil {
		return ""
	}
	switch key.Type {
	case "string":
		if v, ok := key.StringValue(); ok {
			return v
		}
		return ""
	case "number", "computed_property_name":
		return ""
	}
	return key.Text()
}

// findMember looks a name up in a shape and the classes it extends.
func (p *Project) findMember(s *shape, name string, depth int) *member {
	if s == nil || depth > 16 {
		return nil
	}
	if s.primitives {
		inner := *s
		inner.primitives = false
		m := p.findMember(&inner, name, depth+1)
		if m == nil || (m.node.Type != "property_signature" && m.node.Type != "public_field_definition") {
			return nil
		}
		if t := annotatedType(m.node); t == nil || !p.primitiveOrAlias(t) && t.Text() != "unknown" {
			return nil
		}
		return m
	}
	body := s.lit
	if s.decl == nil && body != nil && body.Type == "intersection_type" {
		return p.intersectionMember(body, name, depth)
	}
	if s.decl != nil {
		body = s.decl.Decl.ChildByField("body")
		if s.decl.Kind == "type" {
			if v := s.decl.Decl.ChildByField("value"); v != nil && v.Type == "union_type" {
				return p.unionMember(v, name, depth)
			} else if v != nil && v.Type == "intersection_type" {
				return p.intersectionMember(v, name, depth)
			}
			body = aliasLiteral(s.decl)
		}
	}
	if body != nil {
		for _, m := range body.Children {
			switch m.Type {
			case "method_definition", "public_field_definition", "method_signature", "property_signature", "abstract_method_signature":
				if s.decl != nil && s.decl.Kind == "class" {
					if staticMember(m) != s.static || (m.Type == "method_definition" && memberName(m) == "constructor") {
						continue
					}
				}
				if memberName(m) == name {
					if s.decl == nil && spreadAfter(m) {
						return nil
					}
					return &member{node: m, owner: s}
				}
			case "pair":
				if key := m.ChildByField("key"); key != nil && keyName(key) == name {
					if spreadAfter(m) {
						return nil
					}
					return &member{node: m, owner: s}
				}
			case "shorthand_property_identifier":
				if m.Text() == name {
					if spreadAfter(m) {
						return nil
					}
					return &member{node: m, owner: s}
				}
			}
		}
		// Constructor parameter properties: `constructor(private readonly x: T)`.
		for _, m := range body.Children {
			if !s.static && m.Type == "method_definition" && memberName(m) == "constructor" {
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
			if found := p.findMember(&shape{decl: base, static: s.static}, name, depth+1); found != nil {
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
					if b := p.ReferenceAny(c); b != nil {
						out = append(out, b)
					}
				case "type_identifier":
					if b := p.typeName(c); b != nil {
						out = append(out, b)
					}
				case "generic_type":
					if b := p.typeName(c.ChildByField("name")); b != nil && p.listedMembers(b, 0) {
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
	if t == nil || t.Type != "type_identifier" || typeParameter(t) {
		return nil
	}
	// The name in `ns.Type` is an export of ns, not a name in scope.
	if p := t.Parent; p != nil && p.Type == "nested_type_identifier" && p.ChildByField("name") == t {
		return nil
	}
	b := p.Ultimate(t.File.scopeAt(t).lookup(t.Text()))
	if b != nil && (b.Kind == "class" || b.Kind == "interface" || b.Kind == "type") {
		return b
	}
	return nil
}

// annotation is the shape named by a `: T` annotation: a plain reference, a type literal, `Promise<T>`, `T[]`, or a
// union with only one type besides undefined and null.
func (p *Project) annotation(holder *Node) *shape {
	if t := annotatedType(holder); t != nil {
		return p.typeNode(t)
	}
	return nil
}

// typeNode reads a type expression as a shape.
func (p *Project) typeNode(t *Node) *shape {
	switch t.Type {
	case "type_identifier":
		if b := p.typeName(t); b != nil {
			return &shape{decl: b}
		}
	case "nested_type_identifier":
		// `ns.Type` where ns is a namespace import.
		module, name := t.ChildByField("module"), t.ChildByField("name")
		if module == nil || name == nil || module.Type != "identifier" {
			return nil
		}
		b := p.Ultimate(module.File.scopeAt(module).lookup(module.Text()))
		if b == nil || b.Kind != "import" || b.Import == nil || b.Import.Imported != "*" {
			return nil
		}
		if target := p.Load(p.Resolve(b.File.Path, b.Import.Specifier)); target != nil {
			if e := p.Ultimate(p.ExportOf(target, name.Text())); e != nil && (e.Kind == "class" || e.Kind == "interface" || e.Kind == "type") {
				return &shape{decl: e}
			}
		}
	case "object_type", "intersection_type":
		return &shape{lit: t}
	case "parenthesized_type", "readonly_type":
		if named := t.NamedChildren(); len(named) == 1 {
			return p.typeNode(named[0])
		}
	case "array_type":
		if named := t.NamedChildren(); len(named) >= 1 {
			if inner := p.typeNode(named[0]); inner != nil {
				return &shape{elem: inner}
			}
		}
	case "generic_type":
		name, args := t.ChildByField("name"), t.ChildByField("type_arguments")
		if name == nil || args == nil {
			return nil
		}
		if name.Text() == "Record" && p.typeName(name) == nil {
			return p.recordValues(args)
		}
		if name.Text() == "ReturnType" && name.File.scopeAt(name).lookup(name.Text()) == nil {
			t := p.queriedReturn(args)
			if t == nil || p.querying[t] {
				return nil
			}
			defer p.query(t)()
			return p.typeNode(t)
		}
		// These keep the declarations of the type they map, so its members resolve as before.
		if (name.Text() == "Pick" || name.Text() == "Omit") && len(args.NamedChildren()) == 2 && p.typeName(name) == nil {
			return mappedShape(p.typeNode(args.NamedChildren()[0]))
		}
		if b := p.typeName(name); b != nil {
			if p.plainGeneric(b) {
				return &shape{decl: b}
			}
			return nil
		}
		if len(args.NamedChildren()) != 1 {
			return nil
		}
		inner := p.typeNode(args.NamedChildren()[0])
		switch name.Text() {
		case "Promise", "PromiseLike":
			if inner != nil {
				return &shape{promised: inner}
			}
		case "Array", "ReadonlyArray":
			if inner != nil {
				return &shape{elem: inner}
			}
		case "Partial", "Required", "Readonly":
			return mappedShape(inner)
		}
	case "union_type":
		var only *Node
		for _, c := range unionMembers(t) {
			if c.Type == "predefined_type" && (c.Text() == "undefined" || c.Text() == "null") {
				continue
			}
			if c.Type == "literal_type" && (c.Text() == "null" || c.Text() == "undefined") {
				continue
			}
			// Primitives add no declarations of their own.
			if p.primitiveOrAlias(c) {
				continue
			}
			if only != nil {
				return nil
			}
			only = c
		}
		if only != nil {
			return p.typeNode(only)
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
	// Parentheses may hold an assertion, which Unwrap would strip.
	for e.Type == "parenthesized_expression" || e.Type == "non_null_expression" {
		inner := e.wrapped()
		if inner == nil {
			break
		}
		e = inner
	}
	// An assertion gives the expression the asserted type; one this cannot read leaves it unknown.
	if e.Type == "as_expression" || e.Type == "type_assertion" {
		typ := assertedType(e)
		if typ == nil || typ.Text() == "const" {
			return p.typeOf(e.wrapped(), depth+1)
		}
		return p.typeNode(typ)
	}
	e = e.Unwrap()
	switch e.Type {
	case "object":
		return &shape{lit: e}
	case "class":
		name := ""
		if n := e.ChildByField("name"); n != nil {
			name = n.Text()
		}
		return &shape{decl: &Binding{Name: name, File: e.File, Kind: "class", Decl: e}, static: true}
	case "array":
		var elem *shape
		for _, c := range e.NamedChildren() {
			s := p.typeOf(c, depth+1)
			switch {
			case s == nil || elem != nil && !sameShape(elem, s) && !p.alikeLiterals(elem, s, depth+1):
				return nil
			case elem == nil:
				elem = s
			}
		}
		if elem != nil {
			return &shape{elem: elem}
		}
		return nil
	case "await_expression":
		if named := e.NamedChildren(); len(named) == 1 {
			if inner := p.typeOf(named[0], depth+1); inner != nil {
				if inner.promised != nil {
					return inner.promised
				}
				return inner
			}
		}
		return nil
	case "subscript_expression":
		if recv := p.typeOf(e.ChildByField("object"), depth+1); recv != nil {
			if recv.elem != nil {
				return recv.elem
			}
			if index := e.ChildByField("index"); index != nil {
				if key, ok := index.StringValue(); ok {
					return p.memberType(p.findMember(recv, key, 0), depth+1)
				}
			}
		}
		return nil
	case "binary_expression":
		// `x || {}`, `x || []` and `x ?? {}` only add an empty default.
		if op := e.ChildByField("operator"); op != nil && (op.Text() == "||" || op.Text() == "??") {
			right := e.ChildByField("right")
			for right != nil && right.Type == "parenthesized_expression" {
				right = right.wrapped()
			}
			if right != nil && right.Type == "subscript_expression" {
				if left := p.typeOf(e.ChildByField("left"), depth+1); sameType(left, p.typeOf(right, depth+1)) {
					return left
				}
			}
			if right != nil && right.Type == "object" {
				left := p.typeOf(e.ChildByField("left"), depth+1)
				if left != nil && p.inertDefault(left, right) {
					return left
				}
			}
			if right != nil && right.Type == "array" && len(right.NamedChildren()) == 0 {
				if left := p.typeOf(e.ChildByField("left"), depth+1); left != nil && left.elem != nil && !left.record {
					return left
				}
			}
		}
		return nil
	case "ternary_expression":
		yes, no := e.ChildByField("consequence"), e.ChildByField("alternative")
		if yes == nil || no == nil {
			return nil
		}
		if p.nullish(yes) {
			return p.typeOf(no, depth+1)
		}
		if p.nullish(no) {
			return p.typeOf(yes, depth+1)
		}
		a, b := p.typeOf(yes, depth+1), p.typeOf(no, depth+1)
		if sameType(a, b) {
			return a
		}
		if p.alikeLiterals(a, b, depth+1) {
			return a
		}
		return nil
	case "this":
		return p.thisShape(e)
	case "super":
		if self := p.thisShape(e); self != nil && self.decl != nil {
			for _, base := range p.bases(self.decl) {
				if base.Kind == "class" {
					return &shape{decl: base}
				}
			}
		}
		return nil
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
		if s := p.notBufferShape(e, b); s != nil {
			return s
		}
		return p.bindingShape(b, depth)
	case "member_expression":
		if ns := p.Member(e); ns != nil {
			return p.bindingShape(p.Ultimate(ns), depth)
		}
		recv := p.typeOf(e.ChildByField("object"), depth+1)
		prop := e.ChildByField("property")
		if recv == nil || prop == nil {
			return nil
		}
		if recv.record {
			return recv.elem
		}
		return p.memberType(p.findMember(recv, prop.Text(), 0), depth+1)
	case "call_expression":
		fn := e.ChildByField("function")
		if fn == nil {
			return nil
		}
		switch fn.Type {
		case "member_expression":
			if b := p.Ultimate(p.Member(fn)); b != nil {
				if b.Kind == "function" && !b.Overloaded {
					return p.returnOf(b.Decl, depth+1)
				}
				return nil
			}
			recv := p.typeOf(fn.ChildByField("object"), depth+1)
			prop := fn.ChildByField("property")
			if recv == nil || prop == nil {
				return nil
			}
			if recv.elem != nil && !recv.record && e.ChildByField("type_arguments") == nil && !p.augmentationsNear(e.File.Path).global {
				name := prop.Text()
				if narrowingCallbacks[name] {
					if t := p.callbackPredicate(e); t != nil {
						s := p.typeNode(t)
						if s == nil || !sameArray[name] {
							return s
						}
						return &shape{elem: s}
					}
					if !p.plainCallback(e, depth+1) {
						return nil
					}
				}
				if sameArray[name] {
					return recv
				}
				if oneElement[name] {
					return recv.elem
				}
				if name == "map" || name == "flatMap" {
					return p.mapped(e, name == "flatMap", depth+1)
				}
			}
			m := p.findMember(recv, prop.Text(), 0)
			if m == nil {
				return nil
			}
			return p.returnType(m, recv, argumentCount(e))
		case "identifier":
			b := p.Reference(fn)
			if b != nil && b.Kind == "function" && !b.Overloaded {
				return p.returnOf(b.Decl, depth+1)
			}
			return p.declaredReturn(b)
		}
	}
	return nil
}

// declaredReturn is what calling a variable or parameter of a function type returns.
func (p *Project) declaredReturn(b *Binding) *shape {
	if b == nil || b.Decl == nil {
		return nil
	}
	field := "name"
	switch b.Kind {
	case "param":
		field = "pattern"
	case "const", "let", "var":
	default:
		return nil
	}
	if b.Decl.ChildByField(field) != b.Node {
		return nil
	}
	t := p.functionType(annotatedType(b.Decl))
	if t == nil || t.ChildByField("type_parameters") != nil || p.untracedImports() {
		return nil
	}
	if ret := t.ChildByField("return_type"); ret != nil {
		return p.typeNode(ret)
	}
	return nil
}

// mappedShape reads a mapped type's members through the type it maps. Its methods and object members are left
// unread, since a call on one could run any implementation.
func mappedShape(s *shape) *shape {
	if s == nil || s.decl == nil {
		return nil
	}
	return &shape{decl: s.decl, primitives: true}
}

// recordValues is the element shape of `Record<string, V>` or `Record<number, V>`.
func (p *Project) recordValues(args *Node) *shape {
	named := args.NamedChildren()
	if len(named) != 2 || named[0].Type != "predefined_type" || (named[0].Text() != "string" && named[0].Text() != "number") {
		return nil
	}
	if v := p.typeNode(named[1]); v != nil {
		return &shape{elem: v, record: true}
	}
	return nil
}

// queriedReturn is the return annotation `ReturnType<typeof f>` names, for an unoverloaded function.
func (p *Project) queriedReturn(args *Node) *Node {
	named := args.NamedChildren()
	if len(named) != 1 || named[0].Type != "type_query" {
		return nil
	}
	of := named[0].NamedChildren()
	if len(of) != 1 || of[0].Type != "identifier" {
		return nil
	}
	b := p.Ultimate(p.ReferenceInType(of[0]))
	if b == nil || b.Kind != "function" || b.Overloaded || b.Decl.ChildByField("type_parameters") != nil {
		return nil
	}
	return annotatedType(b.Decl.ChildByField("return_type"))
}

// query marks a return type as being read, until the result is called.
func (p *Project) query(t *Node) func() {
	if p.querying == nil {
		p.querying = map[*Node]bool{}
	}
	p.querying[t] = true
	return func() { delete(p.querying, t) }
}

// inertDefault is an object literal of primitive values whose keys the shape already declares.
func (p *Project) inertDefault(s *shape, lit *Node) bool {
	for _, c := range lit.NamedChildren() {
		switch c.Type {
		case "comment":
		case "pair":
			key, value := c.ChildByField("key"), c.ChildByField("value")
			if key == nil || value == nil || key.Type != "property_identifier" || p.findMember(s, key.Text(), 0) == nil {
				return false
			}
			switch value.Unwrap().Type {
			case "number", "string", "true", "false", "null", "undefined":
			case "array":
				if len(value.Unwrap().NamedChildren()) > 0 {
					return false
				}
			default:
				return false
			}
		default:
			return false
		}
	}
	return true
}

// nullish is a `null` or an unshadowed `undefined`.
func (p *Project) nullish(e *Node) bool {
	for e != nil && e.Type == "parenthesized_expression" {
		e = e.wrapped()
	}
	if e == nil {
		return false
	}
	switch e.Type {
	case "null", "undefined":
		return true
	case "identifier":
		return e.Text() == "undefined" && p.Reference(e) == nil
	}
	return false
}

// bindingShape is the shape of the value a binding holds.
func (p *Project) bindingShape(b *Binding, depth int) *shape {
	if b == nil {
		return nil
	}
	switch b.Kind {
	case "class":
		// A static member is looked up on the class itself.
		return &shape{decl: b, static: true}
	case "const", "let", "var":
		if b.Decl != nil && b.Decl.Type == "for_in_statement" {
			if b.Decl.ChildByField("left") != b.Node || !b.Decl.HasChildOfType("of") {
				return nil
			}
			if s := p.typeOf(b.Decl.ChildByField("right"), depth+1); s != nil {
				if s.elem != nil && s.elem.promised != nil && b.Decl.HasChildOfType("await") {
					return s.elem.promised
				}
				return s.elem
			}
			return nil
		}
		if b.Decl != nil && b.Decl.Type == "variable_declarator" {
			if key := destructuredKey(b.Decl.ChildByField("name"), b.Node); key != "" {
				var recv *shape
				if annotatedType(b.Decl) != nil {
					recv = p.annotation(b.Decl)
				} else {
					recv = p.typeOf(b.Decl.ChildByField("value"), depth+1)
				}
				return p.memberType(p.findMember(recv, key, 0), depth+1)
			}
		}
		if b.Decl != nil && elementPattern(b.Decl.ChildByField("name"), b.Node) {
			if s, ok := p.awaitedAll(b.Decl, b.Node, depth+1); ok {
				return s
			}
			recv := p.annotation(b.Decl)
			if annotatedType(b.Decl) == nil {
				recv = p.typeOf(b.Decl.ChildByField("value"), depth+1)
			}
			if recv == nil || recv.record {
				return nil
			}
			return recv.elem
		}
		if b.Decl == nil || b.Decl.ChildByField("name") != b.Node {
			return nil
		}
		if declared := p.annotation(b.Decl); declared != nil {
			return declared
		}
		if b.Kind != "const" && (b.Init == nil || p.nullish(b.Init)) {
			return p.evolvedShape(b, depth+1)
		}
		return p.typeOf(b.Init, depth+1)
	case "param":
		if b.Decl == nil {
			return nil
		}
		if b.Decl.Type == "arrow_function" && b.Decl.ChildByField("parameter") == b.Node {
			return p.callbackElement(b.Decl, 0, depth+1)
		}
		if key := destructuredKey(b.Decl.ChildByField("pattern"), b.Node); key != "" && annotatedType(b.Decl) != nil {
			return p.memberType(p.findMember(p.annotation(b.Decl), key, 0), depth+1)
		}
		if b.Decl.ChildByField("pattern") != b.Node {
			return nil
		}
		if declared := p.annotation(b.Decl); declared != nil {
			return declared
		}
		if params := b.Decl.Parent; params != nil && params.Parent != nil && (params.Parent.Type == "arrow_function" || params.Parent.Type == "function_expression") {
			index, i := -1, 0
			for _, c := range params.NamedChildren() {
				if c.Type == "comment" || (c.Type == "required_parameter" && c.ChildByField("pattern") != nil && c.ChildByField("pattern").Type == "this") {
					continue
				}
				if c == b.Decl {
					index = i
				}
				i++
			}
			return p.callbackElement(params.Parent, index, depth+1)
		}
		return nil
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
func (p *Project) returnType(m *member, recv *shape, args int) *shape {
	node := signatureFor(m.node, args)
	if node == nil {
		return nil
	}
	ret := node.ChildByField("return_type")
	field := ret == nil
	if field {
		ret = node.ChildByField("type")
	}
	if ret == nil {
		return nil
	}
	if strings.TrimSpace(strings.TrimPrefix(ret.Text(), ":")) == "this" {
		return recv
	}
	// A property typed `() => T` returns T when called.
	if t := annotatedType(ret); field && t != nil && t.Type == "function_type" {
		r := t.ChildByField("return_type")
		if r == nil || t.ChildByField("type_parameters") != nil {
			return nil
		}
		if r.Text() == "this" {
			return recv
		}
		return p.typeNode(r)
	}
	return p.annotation(ret)
}

// sameArray are array methods that return an array of the same elements.
var sameArray = map[string]bool{"filter": true, "slice": true, "sort": true, "reverse": true, "toSorted": true, "toReversed": true}

// oneElement are array methods that return one of the elements.
var oneElement = map[string]bool{"find": true, "findLast": true, "at": true, "pop": true, "shift": true}

// narrowingCallbacks are array methods whose result a type-predicate callback narrows.
var narrowingCallbacks = map[string]bool{"filter": true, "find": true, "findLast": true}

// mapped is the array `map` or `flatMap` builds from an expression-bodied callback.
func (p *Project) mapped(call *Node, flatten bool, depth int) *shape {
	cb := firstArgument(call)
	if cb == nil || cb.Type != "arrow_function" || cb.ChildByField("return_type") != nil {
		return nil
	}
	body := cb.ChildByField("body")
	if body == nil || body.Type == "statement_block" {
		return nil
	}
	inner := p.typeOf(body, depth+1)
	switch {
	case inner == nil:
		return nil
	case !flatten:
		return &shape{elem: inner}
	case inner.elem != nil && !inner.record:
		return &shape{elem: inner.elem}
	}
	return nil
}

// alikeLiterals are two object literals either of which can stand for both.
func (p *Project) alikeLiterals(a, b *shape, depth int) bool {
	return a != nil && b != nil && a.lit != nil && b.lit != nil && a.lit.Type == "object" && b.lit.Type == "object" && p.sameDataLiterals(a.lit, b.lit, depth)
}

// sameDataLiterals says whether two object literals have the same keys, each holding only data.
func (p *Project) sameDataLiterals(a, b *Node, depth int) bool {
	keys := func(lit *Node) map[string]bool {
		out := map[string]bool{}
		for _, c := range lit.NamedChildren() {
			switch c.Type {
			case "comment":
			case "pair":
				key, value := c.ChildByField("key"), c.ChildByField("value")
				if key == nil || key.Type != "property_identifier" || !p.dataExpression(value, depth+1) {
					return nil
				}
				out[key.Text()] = true
			default:
				return nil
			}
		}
		return out
	}
	x, y := keys(a), keys(b)
	return x != nil && y != nil && maps.Equal(x, y)
}

// dataExpression is a value that is plainly a primitive.
func (p *Project) dataExpression(v *Node, depth int) bool {
	if v == nil || depth > 16 {
		return false
	}
	switch v.Type {
	case "string", "number", "true", "false", "null", "undefined":
		return true
	case "call_expression":
		fn := v.ChildByField("function")
		return fn != nil && fn.Type == "identifier" && plainGlobals[fn.Text()] && p.Reference(fn) == nil && p.untouchedGlobal(fn)
	case "member_expression":
		return p.primitiveMember(v, depth+1)
	}
	return p.nullish(v)
}

// callbackPredicate is the `T` of a `(x): x is T` callback.
func (p *Project) callbackPredicate(call *Node) *Node {
	cb := firstArgument(call)
	if cb != nil && cb.Type == "identifier" {
		if b := p.Ultimate(p.Reference(cb)); b != nil && b.Kind == "function" && !b.Overloaded {
			cb = b.Decl
		}
	}
	if cb == nil || (cb.Type != "arrow_function" && cb.Type != "function_expression" && cb.Type != "function_declaration") {
		return nil
	}
	ret := cb.ChildByField("return_type")
	if ret == nil || ret.Type != "type_predicate_annotation" {
		return nil
	}
	if predicate := ret.FirstChildOfType("type_predicate"); predicate != nil {
		return predicate.ChildByField("type")
	}
	return nil
}

// firstArgument is a call's first argument, skipping comments.
func firstArgument(call *Node) *Node {
	if args := call.ChildByField("arguments"); args != nil {
		for _, a := range args.NamedChildren() {
			if a.Type != "comment" {
				return a
			}
		}
	}
	return nil
}

// plainCallback is a call whose first argument is an inline callback that cannot be a type predicate.
func (p *Project) plainCallback(call *Node, depth int) bool {
	if depth > 16 {
		return false
	}
	if v, ok := p.plain[call]; ok {
		return v
	}
	if p.plain == nil {
		p.plain = map[*Node]bool{}
	}
	p.plain[call] = false
	v := p.plainCallbackOf(call, depth)
	p.plain[call] = v
	return v
}

func (p *Project) plainCallbackOf(call *Node, depth int) bool {
	cb := firstArgument(call)
	if cb == nil || (cb.Type != "arrow_function" && cb.Type != "function_expression") || cb.ChildByField("return_type") != nil {
		return false
	}
	body := cb.ChildByField("body")
	if body == nil {
		return false
	}
	return p.plainExpression(body, depth)
}

// plainExpression is a callback body that cannot narrow a parameter to another type: it holds no
// `instanceof`, `in`, assertion, nested function, or call other than a numeric global or a method of a
// primitive field with literal arguments.
func (p *Project) plainExpression(e *Node, depth int) bool {
	plain := true
	e.Walk(func(n *Node) bool {
		if !plain {
			return false
		}
		switch {
		case functionish[n.Type], n.Type == "as_expression", n.Type == "type_assertion", n.Type == "satisfies_expression":
			plain = false
		case n.Type == "binary_expression":
			if op := n.ChildByField("operator"); op == nil || op.Text() == "instanceof" || op.Text() == "in" {
				plain = false
			}
		case n.Type == "unary_expression":
			if op := n.ChildByField("operator"); op == nil || op.Text() == "typeof" {
				plain = false
			}
		case n.Type == "call_expression":
			plain = p.plainCall(n, depth)
		}
		return plain
	})
	return plain
}

// plainCall is a call that cannot be a type predicate.
func (p *Project) plainCall(call *Node, depth int) bool {
	fn := call.ChildByField("function")
	if fn == nil || call.ChildByField("type_arguments") != nil {
		return false
	}
	switch fn.Type {
	case "identifier":
		return p.Reference(fn) == nil && plainGlobals[fn.Text()] && p.untouchedGlobal(fn)
	case "member_expression":
		if p.membershipTest(fn) {
			return true
		}
		if !p.primitiveMember(fn.ChildByField("object"), depth+1) {
			return false
		}
		if args := call.ChildByField("arguments"); args != nil {
			for _, a := range args.NamedChildren() {
				switch a.Type {
				case "comment", "string", "number", "true", "false", "null", "regex":
				default:
					return false
				}
			}
		}
		return true
	}
	return false
}

// membershipMethods are array methods no overload declares as a predicate.
var membershipMethods = map[string]bool{"includes": true, "indexOf": true, "lastIndexOf": true}

// membershipTest searches a constant list of primitives.
func (p *Project) membershipTest(fn *Node) bool {
	obj, prop := fn.ChildByField("object"), fn.ChildByField("property")
	if obj == nil || prop == nil || obj.Type != "identifier" || !membershipMethods[prop.Text()] || p.augmentationsNear(fn.File.Path).global {
		return false
	}
	b := p.Ultimate(p.Reference(obj))
	if b == nil || b.Kind != "const" || b.Decl == nil || b.Decl.Type != "variable_declarator" || b.Decl.ChildByField("name") != b.Node {
		return false
	}
	if t := annotatedType(b.Decl); t != nil {
		if t.Type == "readonly_type" && len(t.NamedChildren()) == 1 {
			t = t.NamedChildren()[0]
		}
		return t.Type == "array_type" && len(t.NamedChildren()) == 1 && p.primitiveOrAlias(t.NamedChildren()[0])
	}
	list := b.Decl.ChildByField("value").Unwrap()
	if list == nil || list.Type != "array" {
		return false
	}
	for _, c := range list.NamedChildren() {
		switch c.Type {
		case "string", "number", "comment":
		default:
			return false
		}
	}
	return true
}

// primitiveMember is a property read whose declaration is annotated with a primitive type.
func (p *Project) primitiveMember(e *Node, depth int) bool {
	for e != nil && e.Type == "parenthesized_expression" {
		e = e.wrapped()
	}
	if e == nil || e.Type != "member_expression" || depth > 16 {
		return false
	}
	prop := e.ChildByField("property")
	if prop == nil {
		return false
	}
	m := p.findMember(p.typeOf(e.ChildByField("object"), depth+1), prop.Text(), 0)
	if m == nil || (m.node.Type != "property_signature" && m.node.Type != "public_field_definition") {
		return false
	}
	t := annotatedType(m.node)
	return t != nil && primitiveType(t)
}

// plainGlobals are global functions that are never type predicates.
var plainGlobals = map[string]bool{"Number": true, "String": true, "Boolean": true, "isNaN": true, "isFinite": true, "parseInt": true, "parseFloat": true}

// reducers are array methods whose callback takes an element second.
var reducers = map[string]bool{"reduce": true, "reduceRight": true}

// comparators are array methods whose callback takes two elements.
var comparators = map[string]bool{"sort": true, "toSorted": true}

var elementCallbacks = map[string]bool{"map": true, "forEach": true, "filter": true, "find": true, "some": true, "every": true, "flatMap": true}

// callbackElement types the first parameter of a callback given to an array method as the array's element.
func (p *Project) callbackElement(fn *Node, index int, depth int) *shape {
	args := fn.Parent
	if args == nil || args.Type != "arguments" || args.Parent == nil || args.Parent.Type != "call_expression" {
		return nil
	}
	if first := args.NamedChildren(); len(first) == 0 || first[0] != fn {
		return nil
	}
	callee := args.Parent.ChildByField("function")
	if callee == nil || callee.Type != "member_expression" {
		return nil
	}
	prop := callee.ChildByField("property")
	if prop == nil || !(index == 0 && elementCallbacks[prop.Text()] || (index == 0 || index == 1) && comparators[prop.Text()] || index == 1 && reducers[prop.Text()]) {
		return nil
	}
	if recv := p.typeOf(callee.ChildByField("object"), depth+1); recv != nil {
		return recv.elem
	}
	return nil
}

// returnOf is the shape a function returns: the annotated one, or the one every `return` agrees on. An async
// function returns a promise of it.
func (p *Project) returnOf(fn *Node, depth int) *shape {
	// A generator returns the library's Generator.
	if fn.HasChildOfType("*") || strings.HasPrefix(fn.Type, "generator_") {
		return nil
	}
	if declared := p.annotation(fn.ChildByField("return_type")); declared != nil {
		return declared
	}
	if fn.ChildByField("return_type") != nil {
		return nil
	}
	body := fn.ChildByField("body")
	if body == nil {
		return nil
	}
	var found *shape
	consistent := true
	var visit func(n *Node)
	visit = func(n *Node) {
		if !consistent {
			return
		}
		if n != body && functionish[n.Type] {
			return
		}
		if n.Type == "return_statement" {
			var value *Node
			for _, c := range n.NamedChildren() {
				value = c
			}
			if value == nil || p.nullish(value) {
				return
			}
			s := p.typeOf(value, depth+1)
			switch {
			case s == nil:
				consistent = false
			case found == nil:
				found = s
			case !sameShape(found, s):
				consistent = false
			}
			return
		}
		for _, c := range n.Children {
			visit(c)
		}
	}
	visit(body)
	if !consistent || found == nil {
		return nil
	}
	if fn.HasChildOfType("async") {
		return &shape{promised: found}
	}
	return found
}

// plainGeneric is a generic class, interface or object type alias whose members do not depend on its type
// arguments and can all be listed; a member typed with a type parameter stays unread.
func (p *Project) plainGeneric(b *Binding) bool {
	return p.listedMembers(b, 0)
}

// listedMembers is a declaration whose members all appear in it or in bases it can read: one declaration, no index
// signature, and every base a project class, interface or object type alias that is listed in turn.
func (p *Project) listedMembers(b *Binding, depth int) bool {
	if b == nil || b.Decl == nil || depth > 8 || !p.IsAppFile(b.File.Path) || p.merged(b) {
		return false
	}
	var body *Node
	switch b.Decl.Type {
	case "class_declaration", "abstract_class_declaration":
		if s := p.classShapeOf(b.Decl); s.open || s.foreign {
			return false
		}
		body = b.Decl.ChildByField("body")
	case "interface_declaration":
		body = b.Decl.ChildByField("body")
		if ext := b.Decl.FirstChildOfType("extends_type_clause"); ext != nil {
			for _, c := range ext.NamedChildren() {
				name := c
				if c.Type == "generic_type" {
					name = c.ChildByField("name")
				}
				if c.Type == "comment" {
					continue
				}
				if name == nil || name.Type != "type_identifier" || !p.listedMembers(p.typeName(name), depth+1) {
					return false
				}
			}
		}
	case "type_alias_declaration":
		body = b.Decl.ChildByField("value")
		if body == nil || body.Type != "object_type" {
			return false
		}
	default:
		return false
	}
	if body == nil {
		return false
	}
	for _, c := range body.NamedChildren() {
		if c.Type == "index_signature" {
			return false
		}
	}
	return true
}

// merged is a class or interface declared more than once in its scope, whose members are spread over the
// declarations.
func (p *Project) merged(b *Binding) bool {
	if p.mayBeAugmented(b.File) {
		return true
	}
	for n := b.Decl.Parent; n != nil; n = n.Parent {
		// A namespace may be reopened in another block.
		if n.Type == "internal_module" || n.Type == "module" {
			return true
		}
	}
	parent := b.Decl.Parent
	for parent != nil && (parent.Type == "export_statement" || parent.Type == "ambient_declaration") {
		parent = parent.Parent
	}
	if parent == nil {
		return true
	}
	count := 0
	var visit func(d *Node)
	visit = func(d *Node) {
		switch d.Type {
		case "export_statement":
			if inner := d.ChildByField("declaration"); inner != nil {
				visit(inner)
			}
		case "ambient_declaration":
			for _, c := range d.NamedChildren() {
				visit(c)
			}
		case "class_declaration", "abstract_class_declaration", "interface_declaration", "type_alias_declaration":
			if name := d.ChildByField("name"); name != nil && name.Text() == b.Name {
				count++
			}
		}
	}
	for _, st := range parent.Children {
		visit(st)
	}
	return count != 1
}

// mayBeAugmented is a file whose declarations other files can add to: a script, whose names are global, or a module
// in a package where some file augments a project module.
func (p *Project) mayBeAugmented(f *File) bool {
	if !f.Root.HasChildOfType("import_statement") && !f.Root.HasChildOfType("export_statement") {
		return true
	}
	near := []*augmentations{p.augmentationsNear(f.Path)}
	if p.Root != "" {
		// The app's own package may augment a module in a nested package.
		near = append(near, p.augmentationsNear(filepath.Join(p.Root, "package.json")))
	}
	for _, a := range near {
		for name := range a.modules {
			if p.isProjectSpecifier(f.Path, name) || strings.HasPrefix(name, ".") {
				return true
			}
			if target := p.Resolve(f.Path, name); target != "" && p.IsAppFile(target) {
				return true
			}
		}
	}
	return false
}

// openRecord is `Record<string, V>` with primitive or unknown values: it declares no names.
func (p *Project) openRecord(t *Node) bool {
	if t.Type != "generic_type" {
		return false
	}
	name, args := t.ChildByField("name"), t.ChildByField("type_arguments")
	if name == nil || args == nil || name.Text() != "Record" || name.File.scopeAt(name).lookup("Record") != nil {
		return false
	}
	named := args.NamedChildren()
	return len(named) == 2 && named[0].Text() == "string" && inertValue(named[1])
}

// CodeShaped is a member declaration that is plainly code.
func (p *Project) CodeShaped(n *Node) bool { return p.codeShaped(n) }
