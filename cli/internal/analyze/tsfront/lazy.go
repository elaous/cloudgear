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
	spec, ok := LoadedSpecifier(n)
	return spec, ok && (awaited || IsRequire(Unwrapped(n.ChildByField("function"))))
}

// thenCallback is the callback a `load.then(cb)` hands the module to.
func thenCallback(call *Node) (*Node, string) {
	fn := call.ChildByField("function")
	if fn == nil || fn.Type != "member_expression" || fn.ChildByField("property").Text() != "then" {
		return nil, ""
	}
	spec, ok := LoadedSpecifier(Unwrapped(fn.ChildByField("object")))
	args := call.ChildByField("arguments")
	if !ok || args == nil || len(args.NamedChildren()) == 0 {
		return nil, ""
	}
	cb := args.NamedChildren()[0]
	if cb.Type != "arrow_function" && cb.Type != "function_expression" {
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
