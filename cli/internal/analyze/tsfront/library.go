package tsfront

import (
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

// LibraryTyped reports whether e's declared type is a non-@cloudgear package type.
func (p *Project) LibraryTyped(e *Node) bool { return p.libraryTyped(e, 0) }

func (p *Project) libraryTyped(e *Node, depth int) bool {
	if e == nil || depth > 16 {
		return false
	}
	switch e.Type {
	case "parenthesized_expression", "non_null_expression", "satisfies_expression":
		return p.libraryTyped(e.wrapped(), depth+1)
	case "as_expression", "type_assertion":
		return p.libraryType(assertedType(e))
	case "binary_expression":
		return emptyDefault(e) && p.libraryTyped(e.ChildByField("left"), depth+1)
	case "ternary_expression":
		return emptyObject(e.ChildByField("alternative")) && p.libraryTyped(e.ChildByField("consequence"), depth+1)
	case "identifier":
		b := p.Reference(e)
		if b == nil {
			return p.runtimeGlobal(e)
		}
		if b.Decl == nil {
			return false
		}
		if p.unknownNarrowedToRuntime(b) {
			return true
		}
		switch b.Kind {
		case "param":
			if b.Decl.ChildByField("pattern") != b.Node {
				return false
			}
		case "const", "let", "var":
			if b.Decl.ChildByField("name") != b.Node {
				return false
			}
		default:
			return false
		}
		if t := annotatedType(b.Decl); t != nil || b.Kind != "const" || b.Init == nil {
			return p.libraryType(t) && !p.narrowed(b)
		}
		return p.libraryTyped(b.Init, depth+1) && !p.narrowed(b)
	case "await_expression":
		if named := e.NamedChildren(); len(named) == 1 {
			return p.libraryTyped(named[0], depth+1)
		}
		return false
	case "new_expression":
		ctor := e.ChildByField("constructor")
		return ctor != nil && ctor.Type == "identifier" && runtimeConstructors[ctor.Text()] && e.ChildByField("type_arguments") == nil && p.untouchedGlobal(ctor)
	case "member_expression":
		prop := e.ChildByField("property")
		return prop != nil && prop.Type == "property_identifier" && !p.guardedPath(e) && p.libraryTyped(e.ChildByField("object"), depth+1)
	case "subscript_expression":
		return !p.guardedPath(e) && p.libraryTyped(e.ChildByField("object"), depth+1)
	case "call_expression":
		fn := e.ChildByField("function")
		if fn == nil || e.ChildByField("type_arguments") != nil {
			return false
		}
		if fn.Type == "identifier" {
			return p.libraryCall(fn, depth+1)
		}
		if fn.Type != "member_expression" {
			return false
		}
		if obj := fn.ChildByField("object"); anyResults[fn.Text()] && obj != nil && obj.Type == "identifier" && p.Reference(obj) == nil && p.runtimeGlobal(obj) {
			return true
		}
		return p.inertArguments(e, depth+1) && p.libraryTyped(fn, depth+1)
	}
	return false
}

// emptyDefault is `x || {}` or `x ?? {}`.
func emptyDefault(e *Node) bool {
	op, right := e.ChildByField("operator"), e.ChildByField("right")
	return op != nil && (op.Text() == "||" || op.Text() == "??") && emptyObject(right)
}

func emptyObject(n *Node) bool {
	return n != nil && n.Type == "object" && len(n.NamedChildren()) == 0
}

// anyResults are runtime calls typed `any`, whatever their arguments.
var anyResults = map[string]bool{"JSON.parse": true}

// runtimeFunctions are global functions whose results are runtime library types.
var runtimeFunctions = map[string]bool{"fetch": true}

// libraryCall says whether calling the named function yields a library type.
func (p *Project) libraryCall(fn *Node, depth int) bool {
	if imported := fn.File.refs[fn]; imported != nil && imported.Kind == "import" && p.libraryBinding(imported) {
		return p.inertArguments(fn.Parent, depth)
	}
	b := p.Reference(fn)
	if b == nil {
		return runtimeFunctions[fn.Text()] && p.ReferenceAny(fn) == nil && !p.ambientNames(fn.File.Path)[fn.Text()] && !p.augmentationsNear(fn.File.Path).global
	}
	if p.declaredAsFetch(b) {
		return true
	}
	decl := b.Decl
	switch {
	case b.Kind == "function":
	case b.Kind == "const" && decl != nil && decl.Type == "variable_declarator" && annotatedType(decl) == nil:
		decl = decl.ChildByField("value")
	default:
		return false
	}
	if decl == nil || decl.ChildByField("type_parameters") != nil {
		return false
	}
	switch decl.Type {
	case "function_declaration", "function_expression", "arrow_function":
	default:
		return false
	}
	if ret := decl.ChildByField("return_type"); ret != nil {
		return p.libraryType(annotatedType(ret))
	}
	return p.libraryReturns(decl, depth)
}

// declaredAsFetch is a parameter typed `typeof fetch`, possibly destructured and defaulting to fetch.
func (p *Project) declaredAsFetch(b *Binding) bool {
	if b.Kind != "param" || b.Decl == nil || b.Node == nil {
		return false
	}
	t := annotatedType(b.Decl)
	if pattern := b.Decl.ChildByField("pattern"); pattern != b.Node {
		name := b.Node
		if d := name.Parent; d != nil && d.Type == "object_assignment_pattern" && d.ChildByField("left") == name {
			if value := d.ChildByField("right"); value == nil || value.Text() != "fetch" || p.Reference(value) != nil {
				return false
			}
			name = d
		}
		if t == nil || pattern == nil || name.Parent != pattern {
			return false
		}
		m := p.findMember(p.typeNode(t), b.Node.Text(), 0)
		if m == nil {
			return false
		}
		t = annotatedType(m.node)
	}
	if t == nil || t.Type != "type_query" {
		return false
	}
	named := t.NamedChildren()
	return len(named) == 1 && named[0].Text() == "fetch" && p.untouchedGlobal(named[0]) && !p.augmentationsNear(t.File.Path).global
}

// libraryReturns says whether every value a function returns is library-typed.
func (p *Project) libraryReturns(fn *Node, depth int) bool {
	body := fn.ChildByField("body")
	if body == nil {
		return false
	}
	if body.Type != "statement_block" {
		return p.libraryTyped(body, depth+1)
	}
	found, ok := false, true
	var visit func(n *Node)
	visit = func(n *Node) {
		if !ok || (n != body && functionish[n.Type]) {
			return
		}
		if n.Type == "return_statement" {
			for _, c := range n.NamedChildren() {
				if c.Type == "comment" {
					continue
				}
				found = true
				ok = ok && p.libraryTyped(c, depth+1)
			}
			return
		}
		for _, c := range n.Children {
			visit(c)
		}
	}
	visit(body)
	return found && ok
}

// LibraryMembers reports whether every member of e is a library declaration.
func (p *Project) LibraryMembers(e *Node) bool {
	if p.LibraryTyped(e) {
		return true
	}
	t := p.declaredType(e)
	return t != nil && p.builtinType(t) && !p.augmentationsNear(e.File.Path).global
}

// IndexedMember is a property only an index signature of primitive or unknown values names.
func (p *Project) IndexedMember(access *Node) bool {
	obj, prop := access.ChildByField("object"), access.ChildByField("property")
	if obj == nil || prop == nil || p.augmentationsNear(access.File.Path).global {
		return false
	}
	if obj.Type == "identifier" {
		if b := p.Reference(obj); b == nil || p.narrowed(b) {
			return false
		}
	}
	return p.indexOnly(p.typeOf(obj, 0), prop.Text(), 0)
}

// indexOnly says whether a shape admits name through an index signature and declares it nowhere.
func (p *Project) indexOnly(s *shape, name string, depth int) bool {
	if s == nil || depth > 16 || s.elem != nil || s.promised != nil || s.primitives || p.findMember(s, name, 0) != nil {
		return false
	}
	var parts *Node
	switch {
	case s.decl == nil:
		parts = s.lit
	case s.decl.Kind == "type":
		parts = s.decl.Decl.ChildByField("value")
	case s.decl.Kind == "interface" && len(p.bases(s.decl)) == 0:
		body := s.decl.Decl.ChildByField("body")
		if body == nil {
			return false
		}
		for _, m := range body.NamedChildren() {
			if m.Type == "index_signature" {
				v := annotatedType(m)
				return v != nil && inertValue(v)
			}
		}
		return false
	}
	if parts == nil || parts.Type != "intersection_type" {
		return false
	}
	open := false
	for _, c := range intersectionParts(parts) {
		if p.openRecord(c) {
			open = true
			continue
		}
		part := p.typeNode(c)
		if part == nil {
			return false
		}
		if names := map[string]bool{}; p.collectProperties(part, names, 0) && !names[name] {
			continue
		}
		if !p.indexOnly(part, name, depth+1) {
			return false
		}
		open = true
	}
	return open
}

func inertValue(t *Node) bool {
	return primitiveType(t) || t.Text() == "unknown"
}

// PresenceChecked is a property of an `unknown` parameter tested with `in`.
func (p *Project) PresenceChecked(access *Node) bool {
	obj, prop := access.ChildByField("object"), access.ChildByField("property")
	if obj == nil || prop == nil || obj.Type != "identifier" || p.augmentationsNear(access.File.Path).global {
		return false
	}
	b := p.Reference(obj)
	if b == nil || b.Kind != "param" || b.Decl == nil || b.Decl.ChildByField("pattern") != b.Node {
		return false
	}
	if t := annotatedType(b.Decl); t == nil || t.Text() != "unknown" {
		return false
	}
	found := false
	b.File.Root.Walk(func(n *Node) bool {
		if op := n.ChildByField("operator"); n.Type == "binary_expression" && op != nil && op.Text() == "in" {
			key, ok := n.ChildByField("left").StringValue()
			found = found || ok && key == prop.Text() && p.isBinding(n.ChildByField("right"), b)
		}
		return !found
	})
	return found
}

// PrimitiveRead is a property only asked its type, or read once proven primitive.
func (p *Project) PrimitiveRead(access *Node) bool {
	if isTypeof(access.Parent) {
		return true
	}
	for n := access; n.Parent != nil && !functionish[n.Type]; n = n.Parent {
		if parent := n.Parent; parent.Type == "if_statement" && parent.ChildByField("consequence") == n && provesPrimitive(parent.ChildByField("condition"), access.Text()) {
			return true
		}
	}
	return false
}

func isTypeof(n *Node) bool {
	if n == nil || n.Type != "unary_expression" {
		return false
	}
	op := n.ChildByField("operator")
	return op != nil && op.Text() == "typeof"
}

// provesPrimitive is a condition with a conjunct `typeof path === "string"` or alike.
func provesPrimitive(cond *Node, path string) bool {
	for cond != nil && cond.Type == "parenthesized_expression" {
		cond = cond.wrapped()
	}
	if cond == nil || cond.Type != "binary_expression" {
		return false
	}
	op, left, right := cond.ChildByField("operator"), cond.ChildByField("left"), cond.ChildByField("right")
	switch {
	case op == nil || left == nil || right == nil:
		return false
	case op.Text() == "&&":
		return provesPrimitive(left, path) || provesPrimitive(right, path)
	case op.Text() != "===" && op.Text() != "==" || !isTypeof(left):
		return false
	}
	kind, ok := right.StringValue()
	argument := left.ChildByField("argument")
	return ok && (kind == "string" || kind == "number" || kind == "boolean") && argument != nil && argument.Text() == path
}

// isBinding says whether n is the variable itself.
func (p *Project) isBinding(n *Node, b *Binding) bool {
	n = n.Unwrap()
	return n != nil && n.Type == "identifier" && p.Reference(n) == b
}

// declaredType is the type expression an expression is declared with.
func (p *Project) declaredType(e *Node) *Node { return p.declaredTypeAt(e, 0) }

func (p *Project) declaredTypeAt(e *Node, depth int) *Node {
	for e != nil && (e.Type == "parenthesized_expression" || e.Type == "non_null_expression") {
		e = e.wrapped()
	}
	if e == nil || depth > 16 {
		return nil
	}
	switch e.Type {
	case "as_expression", "type_assertion":
		return assertedType(e)
	case "identifier":
		b := p.Reference(e)
		if b == nil || b.Decl == nil || p.narrowed(b) {
			return nil
		}
		switch b.Kind {
		case "param":
			if b.Decl.ChildByField("pattern") != b.Node {
				return nil
			}
		case "const", "let", "var":
			if b.Decl.ChildByField("name") != b.Node {
				return nil
			}
		default:
			return nil
		}
		if t := annotatedType(b.Decl); t != nil || b.Kind != "const" || b.Init == nil {
			return t
		}
		return p.declaredTypeAt(b.Init, depth+1)
	case "await_expression":
		named := e.NamedChildren()
		if len(named) != 1 {
			return nil
		}
		t := p.declaredTypeAt(named[0], depth+1)
		if t == nil {
			return nil
		}
		if t.Type == "generic_type" {
			if name, args := t.ChildByField("name"), t.ChildByField("type_arguments"); name != nil && args != nil && (name.Text() == "Promise" || name.Text() == "PromiseLike") && len(args.NamedChildren()) == 1 {
				return args.NamedChildren()[0]
			}
		}
		if strings.Contains(t.Text(), "Promise") {
			return nil
		}
		return t
	case "call_expression":
		fn := e.ChildByField("function")
		if fn == nil || fn.Type != "identifier" || e.ChildByField("type_arguments") != nil {
			return nil
		}
		b := p.Reference(fn)
		if b == nil || b.Decl == nil {
			return nil
		}
		f := b.Decl
		if b.Kind == "const" && f.Type == "variable_declarator" && annotatedType(f) == nil {
			if f = f.ChildByField("value"); f == nil || f.Type != "arrow_function" {
				return nil
			}
		} else if b.Kind != "function" {
			return nil
		}
		if f.ChildByField("type_parameters") == nil {
			return annotatedType(f.ChildByField("return_type"))
		}
	case "member_expression":
		prop := e.ChildByField("property")
		if prop == nil || prop.Type != "property_identifier" {
			return nil
		}
		if p.pathNarrowed(e) {
			return nil
		}
		if m := p.findMember(p.typeOf(e.ChildByField("object"), 0), prop.Text(), 0); m != nil {
			switch m.node.Type {
			case "property_signature", "public_field_definition", "required_parameter":
				return annotatedType(m.node)
			}
		}
	}
	return nil
}

// pathNarrowed reports whether a check could narrow a property path.
func (p *Project) pathNarrowed(e *Node) bool {
	root := e
	for root != nil && (root.Type == "member_expression" || root.Type == "subscript_expression" || root.Type == "non_null_expression" || root.Type == "parenthesized_expression") {
		if root.Type == "member_expression" || root.Type == "subscript_expression" {
			root = root.ChildByField("object")
		} else {
			root = root.wrapped()
		}
	}
	if root == nil {
		return true
	}
	if root.Type == "identifier" {
		b := p.Reference(root)
		if b == nil || p.narrowed(b) {
			return true
		}
		for n := e; n != nil && n != root; {
			if p.guardedPath(n) {
				return true
			}
			switch n.Type {
			case "member_expression", "subscript_expression":
				n = n.ChildByField("object")
			default:
				n = n.wrapped()
			}
		}
		return false
	}
	if root.Type != "this" {
		return true
	}
	thisPath := func(n *Node) bool { return n != nil && strings.HasPrefix(n.Unwrap().Text(), "this.") }
	found := false
	e.File.Root.Walk(func(n *Node) bool {
		switch n.Type {
		case "binary_expression":
			op := n.ChildByField("operator")
			if op == nil {
				break
			}
			for _, side := range []*Node{n.ChildByField("left"), n.ChildByField("right")} {
				switch {
				case op.Text() == "instanceof" || op.Text() == "in":
					found = found || thisPath(side)
				case narrowingOperators[op.Text()]:
					if u := side.Unwrap(); u != nil && u.Type == "member_expression" && isConstructorRead(u) && thisPath(u) {
						found = true
					}
				}
			}
		case "call_expression":
			if args := n.ChildByField("arguments"); args != nil {
				for _, arg := range args.NamedChildren() {
					if thisPath(arg) && p.thisGuard(n.ChildByField("function")) {
						found = true
					}
				}
			}
		}
		return !found
	})
	return found
}

// thisGuard is a callee that may narrow a `this` path passed to it.
func (p *Project) thisGuard(callee *Node) bool {
	if callee == nil || callee.Type != "identifier" {
		return callee == nil || callee.Type != "member_expression" || p.MemberNode(callee) == nil || p.guardDeclaration(p.MemberNode(callee))
	}
	b := p.Reference(callee)
	if b == nil {
		return !globals[callee.Text()]
	}
	return b.Kind == "import" || p.guardDeclaration(b.Decl)
}

// isConstructorRead is `x.constructor`.
func isConstructorRead(n *Node) bool {
	prop := n.ChildByField("property")
	return prop != nil && prop.Text() == "constructor"
}

// narrowingOperators can narrow an operand's type.
var narrowingOperators = map[string]bool{"instanceof": true, "in": true, "==": true, "===": true, "!=": true, "!==": true}

// builtinGenerics are global generic types whose own members are library declarations.
var builtinGenerics = map[string]bool{
	"Record": true, "Array": true, "ReadonlyArray": true, "Map": true, "ReadonlyMap": true, "Set": true,
	"ReadonlySet": true, "Promise": true, "PromiseLike": true,
}

// builtinType is a primitive, array, global collection or package type.
func (p *Project) builtinType(t *Node) bool {
	switch t.Type {
	case "predefined_type":
		switch t.Text() {
		case "string", "number", "boolean", "bigint", "symbol":
			return true
		}
		return false
	case "literal_type":
		return t.Text() != "null" && t.Text() != "undefined"
	case "array_type":
		return true
	case "parenthesized_type":
		if named := t.NamedChildren(); len(named) == 1 {
			return p.builtinType(named[0])
		}
		return false
	case "union_type":
		found := false
		for _, c := range t.NamedChildren() {
			if (c.Type == "predefined_type" || c.Type == "literal_type") && (c.Text() == "undefined" || c.Text() == "null") {
				continue
			}
			if !p.builtinType(c) {
				return false
			}
			found = true
		}
		return found
	case "generic_type":
		name, args := t.ChildByField("name"), t.ChildByField("type_arguments")
		if name != nil && args != nil && name.Text() == "ReturnType" && name.File.scopeAt(name).lookup(name.Text()) == nil {
			ret := p.queriedReturn(args)
			if ret == nil || p.querying[ret] || strings.Contains(ret.Text(), "Promise") {
				return false
			}
			defer p.query(ret)()
			return p.builtinType(ret)
		}
		return name != nil && name.Type == "type_identifier" && builtinGenerics[name.Text()] && name.File.scopeAt(name).lookup(name.Text()) == nil
	case "type_identifier":
		if b := p.typeName(t); b != nil && b.Kind == "type" && b.Decl.ChildByField("type_parameters") == nil && !p.aliasing[b.Decl] {
			if p.aliasing == nil {
				p.aliasing = map[*Node]bool{}
			}
			p.aliasing[b.Decl] = true
			builtin := p.builtinType(b.Decl.ChildByField("value"))
			delete(p.aliasing, b.Decl)
			if builtin {
				return true
			}
		}
	}
	return p.libraryType(t)
}

// runtimeGlobals are runtime objects whose members never run project code.
var runtimeGlobals = map[string]bool{
	"console": true, "Math": true, "JSON": true, "Object": true, "Array": true, "Number": true, "String": true,
	"Boolean": true, "Promise": true, "Reflect": true, "Date": true, "Intl": true, "Symbol": true, "URL": true,
	"URLSearchParams": true, "Buffer": true,
}

// runtimeConstructors build non-generic runtime objects.
var runtimeConstructors = map[string]bool{
	"URL": true, "URLSearchParams": true, "Date": true, "AbortController": true, "Headers": true, "FormData": true,
	"Request": true, "Response": true, "Blob": true, "TextEncoder": true, "TextDecoder": true, "RegExp": true,
	"Error": true, "TypeError": true, "RangeError": true,
}

// runtimeGlobal is an undeclared runtime global the project does not redeclare.
func (p *Project) runtimeGlobal(id *Node) bool {
	return runtimeGlobals[id.Text()] && p.untouchedGlobal(id)
}

// untouchedGlobal is a global name the project neither redeclares nor merges.
func (p *Project) untouchedGlobal(id *Node) bool {
	if p.ReferenceAny(id) != nil || p.ambientNames(id.File.Path)[id.Text()] {
		return false
	}
	for n := id.Parent; n != nil; n = n.Parent {
		if n.Type == "internal_module" || n.Type == "module" {
			return false
		}
	}
	a := p.augmentationsNear(id.File.Path)
	if a.global {
		return false
	}
	for m := range a.modules {
		if runtimeTypeModules[m] || nodeBuiltins[strings.Split(strings.TrimPrefix(m, "node:"), "/")[0]] {
			return false
		}
	}
	return true
}

// runtimeTypeModules declare the classes behind runtime globals such as Response.
var runtimeTypeModules = map[string]bool{"undici-types": true, "undici": true, "bun": true, "bun-types": true}

// inertArguments says whether no argument of a call can carry a project type.
func (p *Project) inertArguments(call *Node, depth int) bool {
	if call == nil || call.Type != "call_expression" {
		return false
	}
	if args := call.ChildByField("arguments"); args != nil {
		for _, arg := range args.NamedChildren() {
			if arg.Type != "comment" && !p.inertArgument(arg, depth) {
				return false
			}
		}
	}
	return true
}

// primitiveType is a primitive, a literal type, or a union of them.
func primitiveType(t *Node) bool {
	switch t.Type {
	case "predefined_type":
		switch t.Text() {
		case "string", "number", "boolean", "bigint", "null", "undefined":
			return true
		}
	case "literal_type":
		return true
	case "parenthesized_type":
		named := t.NamedChildren()
		return len(named) == 1 && primitiveType(named[0])
	case "union_type":
		for _, c := range t.NamedChildren() {
			if !primitiveType(c) {
				return false
			}
		}
		return true
	}
	return false
}

// inertArgument cannot carry a project type into a generic method's result.
func (p *Project) inertArgument(a *Node, depth int) bool {
	switch a.Type {
	case "string", "number", "true", "false", "null", "undefined", "regex":
		return true
	case "template_string":
		// An untagged template is always a string; a tagged one is a call.
		return true
	case "call_expression":
		if p.primitiveCall(a, depth) {
			return true
		}
	case "as_expression", "type_assertion":
		if t := assertedType(a); t != nil && primitiveType(t) {
			return true
		}
	case "unary_expression":
		arg := a.ChildByField("argument")
		return arg != nil && arg.Type == "number"
	case "object":
		if depth > 16 {
			return false
		}
		for _, c := range a.NamedChildren() {
			switch c.Type {
			case "comment":
			case "pair":
				key, value := c.ChildByField("key"), c.ChildByField("value")
				if key == nil || key.Type == "computed_property_name" || value == nil || !p.inertArgument(value, depth+1) {
					return false
				}
			case "shorthand_property_identifier":
				if !p.inertArgument(c, depth+1) {
					return false
				}
			default:
				return false
			}
		}
		return true
	case "identifier", "shorthand_property_identifier":
		if b := p.Reference(a); b != nil && b.Decl != nil && (b.Kind == "param" || b.Kind == "const" || b.Kind == "let" || b.Kind == "var") {
			if t := annotatedType(b.Decl); t != nil && primitiveType(t) {
				return true
			}
		}
		if b := p.Reference(a); b != nil && b.Kind == "const" && b.Init != nil && b.Decl != nil && b.Decl.ChildByField("name") == b.Node && annotatedType(b.Decl) == nil && depth < 16 {
			switch b.Init.unwrapKeepingType().Type {
			case "object", "array":
			default:
				if p.inertArgument(b.Init.unwrapKeepingType(), depth+1) {
					return true
				}
			}
		}
		if a.Type == "shorthand_property_identifier" {
			return false
		}
	}
	return p.libraryTyped(a, depth)
}

// primitiveCall is a call of a project function that returns only primitives.
func (p *Project) primitiveCall(call *Node, depth int) bool {
	fn := call.ChildByField("function")
	if fn == nil || fn.Type != "identifier" || call.ChildByField("type_arguments") != nil || depth > 16 {
		return false
	}
	b := p.Reference(fn)
	if b == nil || b.Overloaded || b.Decl == nil {
		return false
	}
	var decl *Node
	switch {
	case b.Kind == "function" && b.Decl.Type == "function_declaration":
		decl = b.Decl
	case b.Kind == "const" && b.Init != nil && b.Decl.ChildByField("name") == b.Node && annotatedType(b.Decl) == nil:
		if v := b.Init.unwrapKeepingType(); v.Type == "arrow_function" || v.Type == "function_expression" {
			decl = v
		}
	}
	if decl == nil {
		return false
	}
	if v, ok := p.primitiveFns[decl]; ok {
		return v
	}
	if p.primitiveFns == nil {
		p.primitiveFns = map[*Node]bool{}
	}
	p.primitiveFns[decl] = false
	v := p.returnsPrimitives(decl, depth)
	if v || depth == 0 {
		p.primitiveFns[decl] = v
	} else {
		delete(p.primitiveFns, decl)
	}
	return v
}

// returnsPrimitives says whether a function's annotation or every value it returns is a primitive.
func (p *Project) returnsPrimitives(decl *Node, depth int) bool {
	if decl.ChildByField("type_parameters") != nil || decl.HasChildOfType("async") || decl.HasChildOfType("*") {
		return false
	}
	if t := annotatedType(decl.ChildByField("return_type")); t != nil {
		return primitiveType(t)
	}
	if decl.ChildByField("return_type") != nil {
		return false
	}
	body := decl.ChildByField("body")
	if body == nil {
		return false
	}
	if body.Type != "statement_block" {
		return p.inertArgument(body.unwrapKeepingType(), depth+1)
	}
	returns, inert := 0, true
	var visit func(n *Node)
	visit = func(n *Node) {
		if !inert || (n != body && functionish[n.Type]) {
			return
		}
		if n.Type == "return_statement" {
			returns++
			var value *Node
			for _, c := range n.NamedChildren() {
				value = c
			}
			if value == nil || !p.inertArgument(value.unwrapKeepingType(), depth+1) {
				inert = false
			}
			return
		}
		for _, c := range n.Children {
			visit(c)
		}
	}
	visit(body)
	return inert && returns > 0
}

// runtimeClasses are global classes `instanceof` can narrow an unknown value to.
var runtimeClasses = map[string]bool{
	"Error": true, "TypeError": true, "RangeError": true, "SyntaxError": true, "ReferenceError": true, "EvalError": true,
	"URIError": true, "AggregateError": true, "Date": true, "RegExp": true, "URL": true, "URLSearchParams": true,
	"ArrayBuffer": true, "Uint8Array": true, "Response": true, "Request": true, "Headers": true, "Buffer": true,
}

// unknownNarrowedToRuntime is an unknown or any variable only narrowed by instanceof runtime classes.
func (p *Project) unknownNarrowedToRuntime(b *Binding) bool {
	switch b.Kind {
	case "catch":
		if b.Decl.ChildByField("parameter") != b.Node {
			return false
		}
	case "param":
		if b.Decl.ChildByField("pattern") != b.Node {
			return false
		}
	default:
		return false
	}
	t := annotatedType(b.Decl)
	if t == nil && b.Kind != "catch" {
		return false
	}
	if t != nil && (t.Type != "predefined_type" || (t.Text() != "unknown" && t.Text() != "any")) {
		return false
	}
	found, ok := false, true
	b.File.Root.Walk(func(n *Node) bool {
		switch n.Type {
		case "binary_expression":
			op := n.ChildByField("operator")
			if op == nil {
				break
			}
			left, right := n.ChildByField("left"), n.ChildByField("right")
			if !p.rootedAt(left, b) && !p.rootedAt(right, b) {
				break
			}
			if op.Text() == "instanceof" {
				l := left.Unwrap()
				if l != nil && l.Type == "identifier" && right != nil && right.Type == "identifier" && p.runtimeClass(right) {
					found = true
					break
				}
				ok = false
			} else if op.Text() == "in" || narrowingOperators[op.Text()] && (isConstructorSide(left) || isConstructorSide(right)) {
				ok = false
			}
		case "call_expression":
			if args := n.ChildByField("arguments"); args != nil {
				for _, arg := range args.NamedChildren() {
					if arg.Type != "comment" && p.rootedAt(arg, b) && p.mayGuard(n.ChildByField("function"), b) {
						ok = false
					}
				}
			}
		}
		return ok
	})
	return found && ok
}

// runtimeClass is a runtime class the project neither redeclares nor merges.
func (p *Project) runtimeClass(id *Node) bool {
	return runtimeClasses[id.Text()] && p.untouchedGlobal(id)
}

// isConstructorSide is a `x.constructor` operand.
func isConstructorSide(n *Node) bool {
	n = n.Unwrap()
	return n != nil && n.Type == "member_expression" && isConstructorRead(n)
}

// narrowed reports whether a check could give the variable a project type.
func (p *Project) narrowed(b *Binding) bool {
	if done, ok := p.narrowing[b]; ok && done.files == len(p.files) {
		return done.found
	}
	if p.narrowing == nil {
		p.narrowing = map[*Binding]narrowState{}
	}
	p.narrowing[b] = narrowState{found: true, files: len(p.files)}
	delete(p.guardedPaths, b)
	rooted := func(n *Node) bool { return p.rootedAt(n, b) }
	found := false
	// Importing files can narrow the binding too.
	files := []*File{b.File}
	for _, f := range p.files {
		if f != nil && f != b.File {
			files = append(files, f)
		}
	}
	for _, f := range files {
		if found {
			break
		}
		p.narrowIn(f, b, rooted, &found)
	}
	p.narrowing[b] = narrowState{found: found, files: len(p.files)}
	return found
}

// narrowState memoizes narrowed for the set of files loaded when it ran.
type narrowState struct {
	found bool
	files int
}

func (p *Project) narrowIn(f *File, b *Binding, rooted func(*Node) bool, out *bool) {
	found := false
	f.Root.Walk(func(n *Node) bool {
		switch n.Type {
		case "binary_expression":
			if op := n.ChildByField("operator"); op != nil && (op.Text() == "instanceof" || op.Text() == "in") {
				found = found || rooted(n.ChildByField("left")) || rooted(n.ChildByField("right"))
			} else if op != nil && narrowingOperators[op.Text()] {
				for _, side := range []*Node{n.ChildByField("left"), n.ChildByField("right")} {
					if side = side.Unwrap(); side != nil && side.Type == "member_expression" && isConstructorRead(side) && rooted(side) {
						found = true
					}
				}
			}
		case "call_expression":
			fn := n.ChildByField("function")
			if fn != nil && fn.Type == "member_expression" && n.ChildByField("type_arguments") != nil && rooted(fn.ChildByField("object")) {
				found = true
			}
			if args := n.ChildByField("arguments"); args != nil && !awaited(n) {
				for _, arg := range args.NamedChildren() {
					if arg.Type == "comment" || !rooted(arg) || !p.mayGuard(fn, b) {
						continue
					}
					// A guard on a property path narrows only that path.
					if path := pathSegments(arg); path != nil {
						if p.guardedPaths == nil {
							p.guardedPaths = map[*Binding][][]string{}
						}
						p.guardedPaths[b] = append(p.guardedPaths[b], path)
						continue
					}
					found = true
				}
			}
		}
		return !found
	})
	*out = *out || found
}

// awaited calls cannot narrow: predicates do not pass through await.
func awaited(call *Node) bool {
	n := call.Parent
	for n != nil && n.Type == "parenthesized_expression" {
		n = n.Parent
	}
	return n != nil && n.Type == "await_expression"
}

// pathSegments splits a property path such as `r.status`, `r["status"]` or `r[0]` into its keys after the root,
// with "*" for a computed index; it is nil for anything that is not a property path.
func pathSegments(n *Node) []string {
	n = n.Unwrap()
	if n == nil {
		return nil
	}
	var key string
	switch n.Type {
	case "member_expression":
		prop := n.ChildByField("property")
		if prop == nil {
			return nil
		}
		key = prop.Text()
	case "subscript_expression":
		index := n.ChildByField("index")
		if index == nil {
			return nil
		}
		key = "*"
		if v, ok := index.StringValue(); ok {
			key = v
		} else if index.Type == "number" {
			key = index.Text()
		}
	default:
		return nil
	}
	object := n.ChildByField("object").Unwrap()
	if object != nil && object.Type == "identifier" {
		return []string{key}
	}
	prefix := pathSegments(object)
	if prefix == nil {
		return nil
	}
	return append(prefix, key)
}

// samePath compares two paths key by key, with "*" matching any key.
func samePath(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] && a[i] != "*" && b[i] != "*" {
			return false
		}
	}
	return true
}

// guardedPath is a property path that was passed to a possible type guard.
func (p *Project) guardedPath(n *Node) bool {
	path := pathSegments(n)
	if path == nil {
		return false
	}
	root := n.Unwrap()
	for root != nil && (root.Type == "member_expression" || root.Type == "subscript_expression") {
		root = root.ChildByField("object").Unwrap()
	}
	if root == nil || root.Type != "identifier" {
		return false
	}
	b := p.Reference(root)
	if b == nil {
		return false
	}
	if p.narrowed(b) {
		return true
	}
	for _, g := range p.guardedPaths[b] {
		if samePath(g, path) {
			return true
		}
	}
	return false
}

// rootedAt says whether n is the variable or a property path from it.
func (p *Project) rootedAt(n *Node, b *Binding) bool {
	n = n.Unwrap()
	for n != nil && (n.Type == "member_expression" || n.Type == "subscript_expression") {
		n = n.ChildByField("object").Unwrap()
	}
	return n != nil && n.Type == "identifier" && p.Reference(n) == b
}

// mayGuard is a callee that may be a type guard for the variable.
func (p *Project) mayGuard(callee *Node, b *Binding) bool {
	if callee == nil {
		return true
	}
	switch callee.Type {
	case "identifier":
		ref := p.Reference(callee)
		switch {
		case ref == nil:
			return !globals[callee.Text()]
		case ref.Kind == "import":
			return p.genericCall(callee.Parent, b)
		}
		return p.guardDeclaration(ref.Decl)
	case "member_expression":
		if decl := p.MemberNode(callee); decl != nil {
			return p.guardDeclaration(decl)
		}
		obj := callee.ChildByField("object")
		if obj != nil && obj.Type == "identifier" && p.Reference(obj) == nil && globals[obj.Text()] {
			return false
		}
		if p.rootedAt(obj, b) || p.LibraryTyped(obj) {
			return p.genericCall(callee.Parent, b)
		}
	}
	return true
}

// genericCall is a library call that could yield a project type.
func (p *Project) genericCall(call *Node, b *Binding) bool {
	if call == nil || call.Type != "call_expression" || call.ChildByField("type_arguments") != nil {
		return true
	}
	if args := call.ChildByField("arguments"); args != nil {
		for _, arg := range args.NamedChildren() {
			if arg.Type != "comment" && !p.rootedAt(arg, b) && !p.inertArgument(arg, 0) {
				return true
			}
		}
	}
	return false
}

// guardDeclaration says whether a declaration may return a type predicate.
func (p *Project) guardDeclaration(decl *Node) bool {
	if decl == nil {
		return true
	}
	if decl.Type == "variable_declarator" {
		if v := decl.ChildByField("value"); v != nil && annotatedType(decl) == nil {
			decl = v
		}
	}
	ret := decl.ChildByField("return_type")
	if ret == nil {
		if t := p.functionType(annotatedType(decl)); t != nil {
			ret = t.ChildByField("return_type")
		} else if annotatedType(decl) != nil {
			return true
		}
	}
	if ret != nil {
		text := strings.TrimSpace(strings.TrimPrefix(ret.Text(), ":"))
		return strings.HasPrefix(text, "asserts ") || strings.Contains(text, " is ")
	}
	body := decl.ChildByField("body")
	if body == nil {
		return true
	}
	// TypeScript infers predicates from instanceof and in checks.
	inferred := false
	body.Walk(func(n *Node) bool {
		if n.Type == "binary_expression" {
			if op := n.ChildByField("operator"); op != nil && (op.Text() == "instanceof" || op.Text() == "in") {
				inferred = true
			}
		}
		return !inferred
	})
	return inferred
}

// functionType is a function type, directly or through a local type alias.
func (p *Project) functionType(t *Node) *Node {
	for depth := 0; t != nil && depth < 8; depth++ {
		switch t.Type {
		case "function_type":
			return t
		case "parenthesized_type":
			if named := t.NamedChildren(); len(named) == 1 {
				t = named[0]
				continue
			}
		case "type_identifier":
			if b := p.typeName(t); b != nil && b.Kind == "type" {
				t = b.Decl.ChildByField("value")
				continue
			}
		}
		return nil
	}
	return nil
}

// assertedType is the type an `as` or `<T>` assertion names.
func assertedType(e *Node) *Node {
	var typ *Node
	for _, c := range e.NamedChildren() {
		if c.Type == "comment" {
			continue
		}
		switch {
		case e.Type == "type_assertion" && c.Type == "type_arguments":
			if named := c.NamedChildren(); len(named) == 1 {
				typ = named[0]
			}
		case e.Type == "as_expression":
			typ = c
		}
	}
	return typ
}

// annotatedType is a declaration's `: T` type, or nil.
func annotatedType(holder *Node) *Node {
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
	for _, c := range ann.NamedChildren() {
		if c.Type != "comment" {
			return c
		}
	}
	return nil
}

// libraryType is a package-declared type reference, optionally nullable.
func (p *Project) libraryType(t *Node) bool {
	if t == nil {
		return false
	}
	switch t.Type {
	case "parenthesized_type":
		if named := t.NamedChildren(); len(named) == 1 {
			return p.libraryType(named[0])
		}
	case "union_type":
		found := false
		for _, c := range t.NamedChildren() {
			if (c.Type == "predefined_type" || c.Type == "literal_type") && (c.Text() == "undefined" || c.Text() == "null") {
				continue
			}
			if !p.libraryType(c) {
				return false
			}
			found = true
		}
		return found
	case "type_identifier":
		if typeParameter(t) {
			return false
		}
		b := t.File.scopeAt(t).lookup(t.Text())
		if b == nil && (runtimeConstructors[t.Text()] || runtimeClasses[t.Text()]) {
			return p.untouchedGlobal(t)
		}
		if u := p.Ultimate(b); u != nil && u.Kind == "type" && u.Decl != nil && p.IsAppFile(u.File.Path) {
			b = u
			if b.Decl.ChildByField("type_parameters") != nil || p.aliasing[b.Decl] {
				return false
			}
			if p.aliasing == nil {
				p.aliasing = map[*Node]bool{}
			}
			p.aliasing[b.Decl] = true
			defer delete(p.aliasing, b.Decl)
			return p.libraryType(b.Decl.ChildByField("value"))
		}
		return p.libraryBinding(b)
	case "generic_type":
		// Literal or primitive arguments cannot name project code.
		name, args := t.ChildByField("name"), t.ChildByField("type_arguments")
		if name == nil || args == nil || name.Type != "type_identifier" {
			return false
		}
		for _, a := range args.NamedChildren() {
			switch a.Type {
			case "predefined_type", "literal_type", "comment":
			default:
				return false
			}
		}
		return p.libraryBinding(name.File.scopeAt(name).lookup(name.Text()))
	}
	return false
}

// typeParameter reports whether an enclosing declaration binds the name as a type parameter.
func typeParameter(t *Node) bool {
	return typeParameterOf(t) != nil
}

// typeParameterOf is the type parameter declaration a type name refers to, if any.
func typeParameterOf(t *Node) *Node {
	for n := t.Parent; n != nil; n = n.Parent {
		if params := n.ChildByField("type_parameters"); params != nil {
			for _, tp := range params.NamedChildren() {
				if name := tp.ChildByField("name"); tp.Type == "type_parameter" && name != nil && name.Text() == t.Text() {
					return tp
				}
			}
		}
	}
	return nil
}

// libraryBinding follows imports and re-exports to the declaration.
func (p *Project) libraryBinding(b *Binding) bool {
	from := ""
	if b != nil && b.File != nil {
		from = b.File.Path
	}
	for depth := 0; b != nil && depth < 32; depth++ {
		if b.Kind != "import" {
			switch b.Kind {
			case "class", "interface", "type":
				return b.File != nil && p.libraryFile(b.File.Path) && !p.augmented(from, b.File.Path, p.PackageOf(b.File.Path))
			}
			return false
		}
		if b.Import == nil || b.Import.Imported == "*" {
			return false
		}
		spec := b.Import.Specifier
		path := p.Resolve(b.File.Path, spec)
		switch {
		case path == "":
			if p.isProjectSpecifier(b.File.Path, spec) || !p.installedPackage(b.File.Path, spec) {
				return false
			}
			if p.typesPackage(b.File.Path, spec) {
				return !p.augmented(from, "")
			}
			return !p.shimmed(from, spec)
		case !p.IsAppFile(path):
			return p.libraryFile(path) && !p.augmented(from, path, spec, p.PackageOf(path))
		}
		target := p.Load(path)
		if target == nil {
			return false
		}
		b = p.ExportOf(target, b.Import.Imported)
	}
	return false
}

// augmented reports whether project code could change the library's types.
func (p *Project) augmented(from, libFile string, names ...string) bool {
	a := p.augmentationsNear(from)
	if a.global {
		return true
	}
	if len(a.modules) == 0 {
		return false
	}
	if libFile == "" || !strings.HasSuffix(libFile, ".d.ts") {
		return true
	}
	reach := p.libraryImports(libFile)
	if reach.unknown {
		return true
	}
	reached := map[string]bool{}
	for _, n := range names {
		reached[n] = true
	}
	for spec := range reach.specs {
		reached[spec] = true
	}
	for m := range a.modules {
		if reach.builtin && nodeBuiltins[strings.Split(strings.TrimPrefix(m, "node:"), "/")[0]] {
			return true
		}
		for spec := range reached {
			if _, ok := matchPattern(m, spec); ok {
				return true
			}
		}
	}
	return false
}

// shimmed reports whether project code declares this untyped module or merges globals.
func (p *Project) shimmed(from, spec string) bool {
	a := p.augmentationsNear(from)
	if a.global {
		return true
	}
	for m := range a.modules {
		if _, ok := matchPattern(m, spec); ok {
			return true
		}
	}
	return false
}

// typesPackage reports whether an @types package declares the module.
func (p *Project) typesPackage(from, spec string) bool {
	name, _ := packageName(spec)
	types := "@types/" + strings.Replace(strings.TrimPrefix(name, "@"), "/", "__", 1)
	for c := filepath.Dir(from); ; c = filepath.Dir(c) {
		if st, err := os.Stat(filepath.Join(c, "node_modules", types)); err == nil && st.IsDir() {
			return true
		}
		if filepath.Dir(c) == c {
			return false
		}
	}
}

// libraryReach is what a library's declarations can see.
type libraryReach struct {
	specs map[string]bool
	// builtin is set when Node's built-in module types are reached.
	builtin bool
	// unknown is set when a reached module cannot be read.
	unknown bool
}

var (
	moduleRef    = regexp.MustCompile(`(?:\bfrom\s*|\bimport\s*\(\s*|\brequire\s*\(\s*|\bimport\s+)["']([^"']+)["']`)
	referenceRef = regexp.MustCompile(`///\s*<reference\s+types\s*=\s*["']([^"']+)["']`)
)

// libraryImports follows a library file's module references, transitively.
func (p *Project) libraryImports(start string) *libraryReach {
	if got, ok := p.libImports[start]; ok {
		return got
	}
	out := &libraryReach{specs: map[string]bool{}}
	if p.libImports == nil {
		p.libImports = map[string]*libraryReach{}
	}
	p.libImports[start] = out
	seen := map[string]bool{}
	queue := []string{start}
	for len(queue) > 0 {
		if len(seen) >= 500 {
			out.unknown = true
			break
		}
		path := queue[0]
		queue = queue[1:]
		if seen[path] {
			continue
		}
		seen[path] = true
		raw, err := os.ReadFile(path)
		if err != nil {
			out.unknown = true
			continue
		}
		text := string(raw)
		for _, m := range referenceRef.FindAllStringSubmatch(text, -1) {
			if m[1] == "node" {
				out.builtin = true
				continue
			}
			out.unknown = true
		}
		for _, m := range moduleRef.FindAllStringSubmatch(text, -1) {
			spec := m[1]
			bare := strings.TrimPrefix(spec, "node:")
			if strings.HasPrefix(spec, "node:") || nodeBuiltins[strings.Split(bare, "/")[0]] {
				out.builtin = true
				out.specs[spec] = true
				out.specs[bare] = true
				continue
			}
			if !strings.HasPrefix(spec, ".") {
				out.specs[spec] = true
				name, _ := packageName(spec)
				out.specs[name] = true
			}
			next := p.Resolve(path, spec)
			if next == "" {
				out.unknown = true
				continue
			}
			queue = append(queue, next)
		}
	}
	return out
}

// installedPackage is a non-@cloudgear package really inside node_modules.
func (p *Project) installedPackage(from, specifier string) bool {
	name, _ := packageName(specifier)
	if strings.HasPrefix(name, "@cloudgear/") {
		return false
	}
	for c := filepath.Dir(from); ; c = filepath.Dir(c) {
		dir := filepath.Join(c, "node_modules", name)
		if st, err := os.Stat(dir); err == nil && st.IsDir() {
			real, err := filepath.EvalSymlinks(dir)
			return err == nil && strings.Contains(filepath.ToSlash(real), "/node_modules/")
		}
		if filepath.Dir(c) == c {
			return false
		}
	}
}

// libraryFile is a non-@cloudgear file inside node_modules.
func (p *Project) libraryFile(path string) bool {
	return strings.Contains(filepath.ToSlash(path), "/node_modules/") && !strings.HasPrefix(p.PackageOf(path), "@cloudgear/")
}

// augmentations note project module declarations and global merges.
type augmentations struct {
	modules map[string]bool
	global  bool
}

var extendsRef = regexp.MustCompile(`"extends"\s*:\s*"([^"]+)"`)

// harmlessGlobals are merged globals server package types do not use.
var harmlessGlobals = map[string]bool{"Window": true, "ImportMeta": true, "ImportMetaEnv": true}

// augmentationsNear scans the package that holds from.
func (p *Project) augmentationsNear(from string) *augmentations {
	root := filepath.Dir(from)
	cfg := findUp(root, "tsconfig.json")
	if pkg := findUp(root, "package.json"); pkg != "" {
		root = filepath.Dir(pkg)
	} else if cfg != "" {
		root = filepath.Dir(cfg)
	}
	if a, ok := p.augments[root]; ok {
		return a
	}
	a := &augmentations{modules: map[string]bool{}}
	if p.augments == nil {
		p.augments = map[string]*augmentations{}
	}
	p.augments[root] = a
	roots := []string{root}
	for depth := 0; cfg != "" && strings.HasPrefix(cfg, root+string(filepath.Separator)) && depth < 8; depth++ {
		raw, err := os.ReadFile(cfg)
		if err != nil {
			break
		}
		text := string(raw)
		if strings.Contains(text, "typeRoots") || strings.Contains(text, `"../`) {
			a.global = true
			break
		}
		m := extendsRef.FindStringSubmatch(text)
		if m == nil {
			break
		}
		if !strings.HasPrefix(m[1], ".") {
			a.global = true
			break
		}
		cfg = filepath.Join(filepath.Dir(cfg), m[1])
		if !strings.HasSuffix(cfg, ".json") {
			cfg += ".json"
		}
	}
	for _, r := range roots {
		_ = filepath.WalkDir(r, func(path string, d fs.DirEntry, err error) error {
			if err != nil {
				return nil
			}
			if d.IsDir() {
				if path != r && (d.Name() == "node_modules" || strings.HasPrefix(d.Name(), ".")) {
					return filepath.SkipDir
				}
				return nil
			}
			for _, ext := range []string{".ts", ".tsx", ".mts", ".cts"} {
				if strings.HasSuffix(path, ext) {
					if f := p.Load(path); f != nil {
						a.collect(f)
					}
					break
				}
			}
			return nil
		})
	}
	return a
}

func (a *augmentations) collect(f *File) {
	script := !f.Root.HasChildOfType("import_statement") && !f.Root.HasChildOfType("export_statement")
	for _, c := range f.Root.Children {
		if c.Type != "ambient_declaration" {
			if script {
				a.merge(c)
			}
			continue
		}
		if c.HasChildOfType("global") || strings.HasPrefix(strings.TrimSpace(strings.TrimPrefix(c.Text(), "declare")), "global") {
			body := c.FirstChildOfType("statement_block")
			if body == nil {
				a.global = true
				continue
			}
			for _, d := range body.NamedChildren() {
				a.merge(d)
			}
			continue
		}
		for _, d := range c.NamedChildren() {
			if d.Type == "module" {
				if name, ok := d.ChildByField("name").StringValue(); ok {
					if !strings.HasPrefix(name, "*.") {
						a.modules[name] = true
					}
					continue
				}
			}
			if script {
				a.merge(d)
			}
		}
	}
}

// merge notes a declaration made in the global scope.
func (a *augmentations) merge(d *Node) {
	if d.Type == "export_statement" || d.Type == "ambient_declaration" || d.Type == "expression_statement" {
		for _, c := range d.NamedChildren() {
			a.merge(c)
		}
		return
	}
	name := ""
	if n := d.ChildByField("name"); n != nil {
		name = n.Text()
	}
	switch d.Type {
	case "interface_declaration", "class_declaration", "abstract_class_declaration":
		a.global = a.global || !harmlessGlobals[name]
	case "internal_module", "module":
		a.global = a.global || name != "NodeJS" || !onlyProcessEnv(d)
	case "function_signature", "function_declaration":
		a.global = a.global || runtimeGlobals[name] || runtimeFunctions[name] || runtimeConstructors[name]
	case "type_alias_declaration":
		a.global = a.global || runtimeConstructors[name] || runtimeClasses[name] || builtinGenerics[name]
	case "lexical_declaration", "variable_declaration":
		for _, v := range d.NamedChildren() {
			if n := v.ChildByField("name"); v.Type == "variable_declarator" && n != nil && (runtimeGlobals[n.Text()] || runtimeFunctions[n.Text()] || runtimeConstructors[n.Text()]) {
				a.global = true
			}
		}
	}
}

// onlyProcessEnv is a NodeJS namespace adding only ProcessEnv.
func onlyProcessEnv(ns *Node) bool {
	body := ns.ChildByField("body")
	if body == nil {
		return true
	}
	for _, d := range body.NamedChildren() {
		switch d.Type {
		case "export_statement":
			d = d.ChildByField("declaration")
		case "expression_statement":
			if named := d.NamedChildren(); len(named) == 1 {
				d = named[0]
			}
		}
		if d == nil || d.Type == "comment" {
			continue
		}
		if n := d.ChildByField("name"); d.Type != "interface_declaration" || n == nil || n.Text() != "ProcessEnv" {
			return false
		}
	}
	return true
}
