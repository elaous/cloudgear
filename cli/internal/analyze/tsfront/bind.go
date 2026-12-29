package tsfront

// File is a parsed and bound source file.
type File struct {
	Path     string
	Src      []byte
	Root     *Node
	HasError bool

	scope   *Scope
	scopeOf map[*Node]*Scope
	sites   map[*Node]bool
	exports map[string]*export
	// exportOrder lists exported names in the order the compiler's symbol table holds them: exported function
	// declarations first, then the rest in source order.
	exportOrder []string
	fnExports   []string
	stars       []string
	// refs maps a value-reference identifier to the binding it names in this file.
	refs      map[*Node]*Binding
	thenLoads map[*Node]string
}

// Binding is a name declared in a scope.
type Binding struct {
	Name string
	File *File
	Kind string // function, class, enum, const, let, var, param, catch, import, default
	// Node is the declaring identifier; Decl the declaration that owns it.
	Node *Node
	Decl *Node
	// Init is the initializer of a variable declared with a plain name.
	Init *Node
	// Import is set for import bindings.
	Import *ImportRef
	// Lazy marks an import made by `import()` or `require()`.
	Lazy bool
	// Overloaded is set for a function declared with overload signatures; the checker reports the first one.
	Overloaded bool
	// Overloads are the names of the signatures before the implementation.
	Overloads []*Node
}

type ImportRef struct {
	Specifier string
	// Imported is the exported name, "default", or "*" for a namespace import.
	Imported string
}

type Scope struct {
	parent *Scope
	fn     bool
	names  map[string]*Binding
}

func newScope(parent *Scope, fn bool) *Scope {
	return &Scope{parent: parent, fn: fn, names: map[string]*Binding{}}
}

func (s *Scope) lookup(name string) *Binding {
	for c := s; c != nil; c = c.parent {
		if b, ok := c.names[name]; ok {
			return b
		}
	}
	return nil
}

// scopeAt is the innermost scope that contains a node.
func (f *File) scopeAt(n *Node) *Scope {
	for c := n; c != nil; c = c.Parent {
		if s, ok := f.scopeOf[c]; ok {
			return s
		}
	}
	return f.scope
}

func (s *Scope) functionScope() *Scope {
	c := s
	for !c.fn && c.parent != nil {
		c = c.parent
	}
	return c
}

type export struct {
	binding *Binding
	// For a re-export: the module and the name it exports.
	from, name string
}

var blockScopes = map[string]bool{
	"statement_block": true, "for_statement": true, "for_in_statement": true, "switch_body": true, "class_static_block": true,
}

// Bind builds the scopes and declarations of a file; references resolve later, once exports are known.
func bind(f *File) {
	f.scope = newScope(nil, true)
	f.scopeOf = map[*Node]*Scope{f.Root: f.scope}
	f.sites = map[*Node]bool{}
	f.exports = map[string]*export{}
	f.refs = map[*Node]*Binding{}
	f.collect(f.Root, f.scope)
	f.orderExports()
	f.resolveRefs(f.Root, f.scope)
}

func (f *File) setExport(name string, e *export) {
	if _, seen := f.exports[name]; !seen {
		f.exportOrder = append(f.exportOrder, name)
	}
	f.exports[name] = e
}

// orderExports puts exported function declarations first, as the compiler binds them before other statements.
func (f *File) orderExports() {
	isFn := map[string]bool{}
	for _, n := range f.fnExports {
		isFn[n] = true
	}
	ordered := append([]string{}, f.fnExports...)
	for _, n := range f.exportOrder {
		if !isFn[n] {
			ordered = append(ordered, n)
		}
	}
	f.exportOrder = ordered
}

func (f *File) declare(s *Scope, b *Binding) {
	f.sites[b.Node] = true
	// A second declaration of a `var` or function in a scope merges: the checker reports every declaration.
	if prev, ok := s.names[b.Name]; ok && prev.Node != b.Node && (b.Kind == "var" || b.Kind == "function") && prev.Kind == b.Kind {
		b.Overloaded = true
		if b.Kind == "var" {
			b.Overloads = append(append(b.Overloads, prev.Overloads...), prev.Node)
		}
	}
	s.names[b.Name] = b
}

func (f *File) collect(n *Node, scope *Scope) {
	inner := scope
	switch n.Type {
	case "function_declaration", "generator_function_declaration":
		if name := n.ChildByField("name"); name != nil {
			b := &Binding{Name: name.Text(), File: f, Kind: "function", Node: name, Decl: n}
			if prev, ok := scope.names[name.Text()]; ok && prev.Kind == "function" && prev.Decl != nil && prev.Decl.Type == "function_signature" {
				b.Overloaded = true
				b.Overloads = append(append(b.Overloads, prev.Overloads...), prev.Node)
			}
			f.declare(scope, b)
		}
		inner = f.functionScope(n, scope)
	case "function_signature":
		inner = f.functionScope(n, scope)
		if name := n.ChildByField("name"); name != nil {
			if prev, taken := scope.names[name.Text()]; !taken {
				f.declare(scope, &Binding{Name: name.Text(), File: f, Kind: "function", Node: name, Decl: n})
			} else {
				f.sites[name] = true
				prev.Overloaded = true
				prev.Overloads = append(prev.Overloads, name)
			}
		}
	case "function_expression", "generator_function":
		inner = f.functionScope(n, scope)
		if name := n.ChildByField("name"); name != nil {
			f.declare(inner, &Binding{Name: name.Text(), File: f, Kind: "function", Node: name, Decl: n})
		}
	case "arrow_function", "method_definition":
		inner = f.functionScope(n, scope)
	case "method_signature", "call_signature", "construct_signature", "function_type", "abstract_method_signature", "constructor_type":
		// Parameter names in a type are declared in the type's own scope.
		inner = f.functionScope(n, scope)
	case "class_declaration", "abstract_class_declaration":
		if name := n.ChildByField("name"); name != nil {
			f.declare(scope, &Binding{Name: name.Text(), File: f, Kind: "class", Node: name, Decl: n})
		}
	case "class":
		inner = newScope(scope, false)
		f.scopeOf[n] = inner
		if name := n.ChildByField("name"); name != nil {
			f.declare(inner, &Binding{Name: name.Text(), File: f, Kind: "class", Node: name, Decl: n})
		}
	case "enum_declaration":
		if name := n.ChildByField("name"); name != nil {
			f.declare(scope, &Binding{Name: name.Text(), File: f, Kind: "enum", Node: name, Decl: n})
		}
	case "internal_module":
		if name := n.ChildByField("name"); name != nil && name.Type == "identifier" {
			if _, taken := scope.names[name.Text()]; !taken {
				f.declare(scope, &Binding{Name: name.Text(), File: f, Kind: "namespace", Node: name, Decl: n})
			}
		}
	case "type_alias_declaration":
		if name := n.ChildByField("name"); name != nil {
			if _, taken := scope.names[name.Text()]; !taken {
				f.declare(scope, &Binding{Name: name.Text(), File: f, Kind: "type", Node: name, Decl: n})
			}
		}
	case "interface_declaration":
		if name := n.ChildByField("name"); name != nil {
			if _, taken := scope.names[name.Text()]; !taken {
				f.declare(scope, &Binding{Name: name.Text(), File: f, Kind: "interface", Node: name, Decl: n})
			}
		}
	case "lexical_declaration", "variable_declaration":
		kind := "var"
		target := scope.functionScope()
		if n.Type == "lexical_declaration" {
			kind, target = n.ChildByField("kind").Text(), scope
		}
		for _, d := range n.Children {
			if d.Type == "variable_declarator" {
				if spec, ok := loadedModule(d.ChildByField("value")); ok && kind == "const" && f.bindLoad(d.ChildByField("name"), target, d, spec) {
					continue
				}
				if kind == "const" && f.bindAll(d, target) {
					continue
				}
				f.declarePattern(d.ChildByField("name"), target, kind, d, d.ChildByField("value"))
			}
		}
	case "call_expression":
		if cb, spec := thenCallback(n); cb != nil {
			if f.thenLoads == nil {
				f.thenLoads = map[*Node]string{}
			}
			f.thenLoads[cb] = spec
		}
	case "import_statement":
		f.collectImport(n, scope)
	case "export_statement":
		// An export inside a namespace is a member of that namespace, not of the file.
		if !insideNamespace(n) {
			f.collectExport(n, scope)
		}
	case "catch_clause":
		inner = newScope(scope, false)
		f.scopeOf[n] = inner
		if p := n.ChildByField("parameter"); p != nil {
			f.declarePattern(p, inner, "catch", n, nil)
		}
	case "for_in_statement":
		inner = newScope(scope, false)
		f.scopeOf[n] = inner
		if k := n.ChildByField("kind"); k != nil {
			target := inner
			if k.Text() == "var" {
				target = scope.functionScope()
			}
			f.declarePattern(n.ChildByField("left"), target, k.Text(), n, nil)
		}
	default:
		if blockScopes[n.Type] {
			inner = newScope(scope, false)
			f.scopeOf[n] = inner
		}
	}
	for _, c := range n.Children {
		f.collect(c, inner)
	}
}

// functionScope opens the scope of a function and declares its parameters in it.
func (f *File) functionScope(n *Node, scope *Scope) *Scope {
	inner := newScope(scope, true)
	f.scopeOf[n] = inner
	if spec, ok := f.thenLoads[n]; ok && f.bindLoad(firstPattern(n), inner, n, spec) {
		return inner
	}
	if p := n.ChildByField("parameter"); p != nil {
		f.declarePattern(p, inner, "param", n, nil)
	}
	if params := n.ChildByField("parameters"); params != nil {
		for _, p := range params.NamedChildren() {
			if p.Type == "required_parameter" || p.Type == "optional_parameter" {
				f.declarePattern(p.ChildByField("pattern"), inner, "param", p, p.ChildByField("value"))
			}
		}
	}
	return inner
}

// declarePattern declares every name a binding pattern introduces.
func (f *File) declarePattern(p *Node, scope *Scope, kind string, decl, init *Node) {
	if p == nil {
		return
	}
	switch p.Type {
	case "identifier":
		b := &Binding{Name: p.Text(), File: f, Kind: kind, Node: p, Decl: decl}
		if init != nil {
			b.Init = init
		}
		f.declare(scope, b)
	case "shorthand_property_identifier_pattern":
		f.declare(scope, &Binding{Name: p.Text(), File: f, Kind: kind, Node: p, Decl: decl})
	case "object_pattern", "array_pattern":
		for _, c := range p.NamedChildren() {
			f.declarePattern(c, scope, kind, decl, nil)
		}
	case "pair_pattern":
		f.declarePattern(p.ChildByField("value"), scope, kind, decl, nil)
	case "object_assignment_pattern", "assignment_pattern":
		left := p.ChildByField("left")
		f.declarePattern(left, scope, kind, decl, nil)
	case "rest_pattern":
		for _, c := range p.NamedChildren() {
			f.declarePattern(c, scope, kind, decl, nil)
		}
	}
}

func (f *File) collectImport(n *Node, scope *Scope) {
	// `import R = require("./x")` makes R the module itself, like a namespace import.
	if req := n.FirstChildOfType("import_require_clause"); req != nil {
		if id := req.FirstChildOfType("identifier"); id != nil {
			spec, _ := req.ChildByField("source").StringValue()
			f.declare(scope, &Binding{Name: id.Text(), File: f, Kind: "import", Node: id, Decl: n, Import: &ImportRef{spec, "*"}})
		}
		return
	}
	source, _ := n.ChildByField("source").StringValue()
	clause := n.FirstChildOfType("import_clause")
	if clause == nil {
		return
	}
	for _, c := range clause.Children {
		switch c.Type {
		case "identifier":
			f.declare(scope, &Binding{Name: c.Text(), File: f, Kind: "import", Node: c, Decl: n, Import: &ImportRef{source, "default"}})
		case "namespace_import":
			if id := c.FirstChildOfType("identifier"); id != nil {
				f.declare(scope, &Binding{Name: id.Text(), File: f, Kind: "import", Node: id, Decl: n, Import: &ImportRef{source, "*"}})
			}
		case "named_imports":
			for _, spec := range c.Children {
				if spec.Type != "import_specifier" {
					continue
				}
				name := spec.ChildByField("name")
				local := name
				if alias := spec.ChildByField("alias"); alias != nil {
					local = alias
				}
				f.declare(scope, &Binding{Name: local.Text(), File: f, Kind: "import", Node: local, Decl: n, Import: &ImportRef{source, name.Text()}})
			}
		}
	}
}

func insideNamespace(n *Node) bool {
	for p := n.Parent; p != nil; p = p.Parent {
		if p.Type == "internal_module" {
			return true
		}
	}
	return false
}

func (f *File) collectExport(n *Node, scope *Scope) {
	source, hasSource := n.ChildByField("source").StringValue()
	if n.ChildByField("source") != nil && !hasSource {
		return
	}
	if n.HasChildOfType("*") && n.ChildByField("source") != nil {
		f.stars = append(f.stars, source)
		return
	}
	if ns := n.FirstChildOfType("namespace_export"); ns != nil {
		if id := ns.FirstChildOfType("identifier"); id != nil {
			f.setExport(id.Text(), &export{from: source, name: "*"})
		}
		return
	}
	if clause := n.FirstChildOfType("export_clause"); clause != nil {
		for _, spec := range clause.Children {
			if spec.Type != "export_specifier" {
				continue
			}
			name := spec.ChildByField("name")
			exported := name
			if alias := spec.ChildByField("alias"); alias != nil {
				exported = alias
			}
			key := exported.Text()
			if s, ok := exported.StringValue(); ok {
				key = s
			}
			if n.ChildByField("source") != nil {
				f.setExport(key, &export{from: source, name: name.Text()})
			} else {
				f.setExport(key, &export{name: name.Text()})
			}
		}
		return
	}
	isDefault := n.HasChildOfType("default")
	if decl := n.ChildByField("declaration"); decl != nil {
		f.exportDeclaration(decl, isDefault)
		return
	}
	if value := n.ChildByField("value"); value != nil && isDefault {
		value = value.Unwrap()
		if value.Type == "identifier" {
			f.setExport("default", &export{name: value.Text()})
			return
		}
		f.setExport("default", &export{binding: &Binding{Name: "default", File: f, Kind: "default", Node: value, Decl: n, Init: value}})
	}
}

func (f *File) exportDeclaration(decl *Node, isDefault bool) {
	switch decl.Type {
	case "internal_module":
		if name := decl.ChildByField("name"); name != nil && name.Type == "identifier" && !isDefault {
			f.setExport(name.Text(), &export{name: name.Text()})
		}
	case "function_declaration", "generator_function_declaration", "class_declaration", "abstract_class_declaration", "enum_declaration", "interface_declaration", "type_alias_declaration", "function_signature":
		if name := decl.ChildByField("name"); name != nil {
			key := name.Text()
			if isDefault {
				key = "default"
			}
			if decl.Type == "function_declaration" || decl.Type == "generator_function_declaration" {
				f.fnExports = append(f.fnExports, key)
			}
			f.setExport(key, &export{name: name.Text()})
		} else if isDefault {
			f.setExport("default", &export{binding: &Binding{Name: "default", File: f, Kind: "default", Node: decl, Decl: decl}})
		}
	case "lexical_declaration", "variable_declaration":
		for _, d := range decl.Children {
			if d.Type != "variable_declarator" {
				continue
			}
			f.exportNames(d.ChildByField("name"))
		}
	}
}

func (f *File) exportNames(p *Node) {
	if p == nil {
		return
	}
	switch p.Type {
	case "identifier", "shorthand_property_identifier_pattern":
		f.setExport(p.Text(), &export{name: p.Text()})
	case "object_pattern", "array_pattern", "rest_pattern":
		for _, c := range p.NamedChildren() {
			f.exportNames(c)
		}
	case "pair_pattern":
		f.exportNames(p.ChildByField("value"))
	case "object_assignment_pattern", "assignment_pattern":
		f.exportNames(p.ChildByField("left"))
	}
}

// notReference lists the parents under which an identifier is not a value reference.
var notReference = map[string]bool{
	"export_specifier": true, "import_specifier": true, "type_query": true, "extends_clause": true, "implements_clause": true,
	"namespace_export": true, "extends_type_clause": true,
}

func (f *File) resolveRefs(n *Node, scope *Scope) {
	if s, ok := f.scopeOf[n]; ok {
		scope = s
	}
	switch n.Type {
	case "identifier", "shorthand_property_identifier", "shorthand_property_identifier_pattern":
		if !f.sites[n] && (n.Parent == nil || !notReference[n.Parent.Type]) {
			if b := scope.lookup(n.Text()); b != nil {
				f.refs[n] = b
			}
		}
	}
	for _, c := range n.Children {
		f.resolveRefs(c, scope)
	}
}
