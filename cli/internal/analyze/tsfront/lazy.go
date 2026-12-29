package tsfront

// LoadedSpecifier is the literal a runtime `import()` or `require()` loads.
func LoadedSpecifier(call *Node) (string, bool) {
	if call == nil || call.Type != "call_expression" {
		return "", false
	}
	fn := Unwrapped(call.ChildByField("function"))
	if fn == nil || fn.Type != "import" && !IsRequire(fn) {
		return "", false
	}
	for p := call.Parent; p != nil; p = p.Parent {
		if p.Type == "type_query" || p.Type == "type_annotation" {
			return "", false
		}
	}
	args := call.ChildByField("arguments")
	if args == nil || len(args.NamedChildren()) == 0 {
		return "", false
	}
	return Unwrapped(args.NamedChildren()[0]).StringValue()
}

func IsRequire(n *Node) bool { return n != nil && n.Type == "identifier" && n.Text() == "require" }

var wrappers = map[string]bool{"parenthesized_expression": true, "as_expression": true, "satisfies_expression": true, "non_null_expression": true}

// Unwrapped strips parentheses and type assertions.
func Unwrapped(n *Node) *Node {
	for n != nil && wrappers[n.Type] {
		named := n.NamedChildren()
		if len(named) == 0 {
			return n
		}
		n = named[0]
	}
	return n
}

// loadedModule is the specifier an expression evaluates to the module of.
func loadedModule(n *Node) (string, bool) {
	n = Unwrapped(n)
	awaited := n != nil && n.Type == "await_expression"
	if awaited && len(n.NamedChildren()) == 1 {
		n = Unwrapped(n.NamedChildren()[0])
	}
	n = settled(n)
	spec, ok := LoadedSpecifier(n)
	return spec, ok && (awaited || IsRequire(Unwrapped(n.ChildByField("function"))))
}

// LoadsModule says an expression evaluates to a loaded module.
func LoadsModule(n *Node) bool {
	_, ok := loadedModule(n)
	return ok
}

// thenCallback is the callback a `load.then(cb)` hands the module to.
func thenCallback(call *Node) (*Node, string) {
	fn := call.ChildByField("function")
	if fn == nil || fn.Type != "member_expression" || fn.ChildByField("property").Text() != "then" {
		return nil, ""
	}
	spec, ok := LoadedSpecifier(settled(Unwrapped(fn.ChildByField("object"))))
	args := call.ChildByField("arguments")
	if !ok || args == nil || len(args.NamedChildren()) == 0 {
		return nil, ""
	}
	cb := args.NamedChildren()[0]
	if cb.Type != "arrow_function" && (cb.Type != "function_expression" || mentions(cb, "arguments")) {
		return nil, ""
	}
	return cb, spec
}

func firstPattern(fn *Node) *Node {
	if p := fn.ChildByField("parameter"); p != nil {
		return p
	}
	if params := fn.ChildByField("parameters"); params != nil {
		for _, p := range params.NamedChildren() {
			if p.Type == "required_parameter" || p.Type == "optional_parameter" {
				return p.ChildByField("pattern")
			}
		}
	}
	return nil
}

type importedName struct {
	local    *Node
	imported string
}

// importedNames reads a pattern taking a module apart as import specifiers would.
func importedNames(pattern *Node) ([]importedName, bool) {
	switch pattern.Type {
	case "identifier":
		return []importedName{{pattern, "*"}}, true
	case "object_pattern":
	default:
		return nil, false
	}
	var out []importedName
	for _, c := range pattern.NamedChildren() {
		switch c.Type {
		case "comment":
		case "shorthand_property_identifier_pattern":
			out = append(out, importedName{c, c.Text()})
		case "object_assignment_pattern":
			left := c.ChildByField("left")
			if left == nil || left.Type != "shorthand_property_identifier_pattern" {
				return nil, false
			}
			out = append(out, importedName{left, left.Text()})
		case "pair_pattern":
			key, value := c.ChildByField("key"), c.ChildByField("value")
			if key == nil || value == nil || value.Type != "identifier" || key.Type == "computed_property_name" {
				return nil, false
			}
			out = append(out, importedName{value, keyName(key)})
		default:
			return nil, false
		}
	}
	return out, true
}

// bindLoad declares what a pattern takes from a loaded module as imports of it.
func (f *File) bindLoad(pattern *Node, scope *Scope, decl *Node, spec string) bool {
	if pattern == nil {
		return false
	}
	names, ok := importedNames(pattern)
	for _, n := range names {
		f.declare(scope, &Binding{Name: n.local.Text(), File: f, Kind: "import", Node: n.local, Decl: decl, Import: &ImportRef{spec, n.imported}, Lazy: true})
	}
	return ok
}

// LoadFollowed says every use of what a load returns is bound or read where it stands.
func LoadFollowed(call *Node) bool {
	v := call
	for v.Parent != nil && wrappers[v.Parent.Type] {
		v = v.Parent
	}
	for chained := settlingCall(v); chained != nil; chained = settlingCall(v) {
		v = chained
	}
	if pattern := allSlot(v); pattern != nil {
		_, ok := importedNames(pattern)
		return ok
	}
	awaited := IsRequire(Unwrapped(call.ChildByField("function")))
	if v.Parent != nil && v.Parent.Type == "await_expression" {
		awaited = true
		for v = v.Parent; v.Parent != nil && wrappers[v.Parent.Type]; v = v.Parent {
		}
	}
	p := v.Parent
	switch {
	case p == nil:
		return false
	case p.Type == "expression_statement":
		return true
	case p.Type == "member_expression" && p.ChildByField("object") == v:
		if awaited {
			return true
		}
		then := p.Parent
		if p.ChildByField("property").Text() != "then" || then == nil || then.Type != "call_expression" || then.ChildByField("function") != p {
			return false
		}
		cb, _ := thenCallback(then)
		if cb == nil {
			return false
		}
		pattern := firstPattern(cb)
		if pattern == nil {
			return true
		}
		_, ok := importedNames(pattern)
		return ok
	case p.Type == "variable_declarator" && p.ChildByField("value") == v && awaited:
		kind := p.Parent.ChildByField("kind")
		if kind == nil || kind.Text() != "const" {
			return false
		}
		_, ok := importedNames(p.ChildByField("name"))
		return ok
	}
	return false
}

// StarSources are the specifiers of a file's `export * from` statements.
func (f *File) StarSources() []string { return append([]string{}, f.stars...) }

// settlingCall is the `v.catch(f)` or `v.finally(f)` call around v.
func settlingCall(v *Node) *Node {
	m := v.Parent
	if m == nil || m.Type != "member_expression" || m.ChildByField("object") != v || !settles(m) {
		return nil
	}
	if call := m.Parent; call != nil && call.Type == "call_expression" && call.ChildByField("function") == m {
		return call
	}
	return nil
}

func settles(member *Node) bool {
	p := member.ChildByField("property")
	return p != nil && (p.Text() == "catch" || p.Text() == "finally")
}

// settled strips `.catch` and `.finally`, which hand the module on.
func settled(n *Node) *Node {
	for n != nil && n.Type == "call_expression" {
		fn := n.ChildByField("function")
		if fn == nil || fn.Type != "member_expression" || !settles(fn) {
			return n
		}
		n = Unwrapped(fn.ChildByField("object"))
	}
	return n
}

func mentions(n *Node, name string) bool {
	found := false
	n.Walk(func(c *Node) bool {
		found = found || c.Type == "identifier" && c.Text() == name
		return !found
	})
	return found
}

// allElements are the patterns and values of `const [..] = await Promise.all([..])`.
func allElements(declarator *Node) (patterns, values []*Node) {
	name, value := declarator.ChildByField("name"), Unwrapped(declarator.ChildByField("value"))
	if name == nil || name.Type != "array_pattern" || value == nil || value.Type != "await_expression" || len(value.NamedChildren()) != 1 {
		return nil, nil
	}
	call := Unwrapped(value.NamedChildren()[0])
	if call.Type != "call_expression" || call.ChildByField("function") == nil || call.ChildByField("function").Text() != "Promise.all" {
		return nil, nil
	}
	args := call.ChildByField("arguments")
	if args == nil || len(args.NamedChildren()) != 1 || args.NamedChildren()[0].Type != "array" {
		return nil, nil
	}
	patterns, ok := positions(name)
	values, fixed := positions(args.NamedChildren()[0])
	if !ok || !fixed {
		return nil, nil
	}
	return patterns, values
}

// positions are an array's elements by index; ok is false when a hole or a spread shifts them.
func positions(array *Node) (elements []*Node, ok bool) {
	previous := ""
	for _, c := range array.Children {
		switch {
		case c.Type == "comment":
			continue
		case c.Type == "spread_element", c.Type == "," && (previous == "," || previous == "["):
			return nil, false
		case c.Named:
			elements = append(elements, c)
		}
		previous = c.Type
	}
	return elements, true
}

// allSlot is the pattern that receives the module a `Promise.all` element loads.
func allSlot(v *Node) *Node {
	array := v.Parent
	if array == nil || array.Type != "array" {
		return nil
	}
	n := array
	for n != nil && n.Type != "variable_declarator" {
		n = n.Parent
	}
	if n == nil || n.Parent.ChildByField("kind") == nil || n.Parent.ChildByField("kind").Text() != "const" {
		return nil
	}
	patterns, values := allElements(n)
	for i, value := range values {
		if value == v && i < len(patterns) && value.Parent == array {
			return patterns[i]
		}
	}
	return nil
}

// bindAll binds what a pattern takes from modules loaded together.
func (f *File) bindAll(declarator *Node, scope *Scope) bool {
	patterns, values := allElements(declarator)
	bound := false
	for i, pattern := range patterns {
		var spec string
		ok := false
		if i < len(values) {
			spec, ok = LoadedSpecifier(settled(Unwrapped(values[i])))
		}
		if ok && f.bindLoad(pattern, scope, declarator, spec) {
			bound = true
		} else {
			f.declarePattern(pattern, scope, "const", declarator, nil)
		}
	}
	return bound
}
