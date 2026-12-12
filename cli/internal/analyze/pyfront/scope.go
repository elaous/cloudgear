package pyfront

import "strings"

type bindKind int

const (
	bindDef bindKind = iota
	bindClass
	bindAssign
	bindImport
	bindOther
	bindParam
)

// Binding is one place a name is bound.
type Binding struct {
	Kind bindKind
	Name string
	Node *Node
	// Value is the right side of a plain `name = value`; nil otherwise.
	Value    *Node
	TopLevel bool
	Import   *ImportRef
	Scope    *Scope
}

// Scope holds the names bound directly in a module, class, function or lambda.
type Scope struct {
	Node    *Node
	Module  bool
	Class   bool
	names   map[string][]*Binding
	globals map[string]bool
}

func isScopeNode(n *Node) bool {
	switch n.Type {
	case "module", "function_definition", "class_definition", "lambda":
		return true
	}
	return false
}

func (p *Project) scopeOf(n *Node) *Scope {
	if s, ok := p.scopes[n]; ok {
		return s
	}
	s := &Scope{Node: n, Module: n.Type == "module", Class: n.Type == "class_definition", names: map[string][]*Binding{}, globals: map[string]bool{}}
	p.scopes[n] = s
	p.buildScope(s)
	return s
}

func (s *Scope) add(b *Binding) {
	b.Scope = s
	s.names[b.Name] = append(s.names[b.Name], b)
}

func (p *Project) buildScope(s *Scope) {
	n := s.Node
	switch n.Type {
	case "function_definition":
		if params := n.Child("parameters"); params != nil {
			p.bindParams(s, params)
		}
		p.bindBody(s, n.Child("body"), false)
	case "lambda":
		if params := n.Child("parameters"); params != nil {
			p.bindParams(s, params)
		}
	case "class_definition":
		p.bindBody(s, n.Child("body"), false)
	case "module":
		for name := range n.Mod.globals {
			s.add(&Binding{Kind: bindOther, Name: name, Node: n})
		}
		for _, c := range n.Children {
			p.bindBody(s, c, true)
		}
	}
	for name := range s.globals {
		delete(s.names, name)
	}
}

func (p *Project) bindParams(s *Scope, params *Node) {
	var visit func(n *Node)
	visit = func(n *Node) {
		switch n.Type {
		case "identifier":
			s.add(&Binding{Kind: bindParam, Name: n.Text(), Node: n})
		case "default_parameter", "typed_default_parameter":
			if name := n.Child("name"); name != nil {
				visit(name)
			}
		case "typed_parameter", "list_splat_pattern", "dictionary_splat_pattern", "tuple_pattern", "keyword_separator", "positional_separator", "parameters", "lambda_parameters":
			for _, c := range n.Children {
				if c.Type != "type" {
					visit(c)
				}
			}
		}
	}
	for _, c := range params.Children {
		visit(c)
	}
}

func (p *Project) bindTargets(s *Scope, n *Node, kind bindKind, owner *Node, value *Node, top bool) {
	switch n.Type {
	case "identifier":
		s.add(&Binding{Kind: kind, Name: n.Text(), Node: owner, Value: value, TopLevel: top})
	case "pattern_list", "tuple_pattern", "list_pattern", "list_splat_pattern", "as_pattern_target", "tuple", "list", "parenthesized_expression":
		for _, c := range n.Children {
			p.bindTargets(s, c, bindOther, owner, nil, false)
		}
	}
}

// bindBody records the bindings of a statement list or expression without entering nested scopes.
func (p *Project) bindBody(s *Scope, n *Node, module bool) {
	if n == nil {
		return
	}
	switch n.Type {
	case "function_definition", "class_definition":
		kind := bindDef
		if n.Type == "class_definition" {
			kind = bindClass
		}
		if name := n.Child("name"); name != nil {
			s.add(&Binding{Kind: kind, Name: name.Text(), Node: n, TopLevel: n.Parent != nil && (n.Parent.Type == "module" || n.Parent.Type == "decorated_definition" && n.Parent.Parent != nil && n.Parent.Parent.Type == "module")})
		}
		for _, d := range n.Children {
			if d.Type == "decorator" {
				p.bindBody(s, d, false)
			}
		}
		if params := n.Child("parameters"); params != nil {
			p.bindBody(s, params, false)
		}
		return
	case "lambda":
		return
	case "decorated_definition":
		for _, c := range n.Children {
			p.bindBody(s, c, false)
		}
		return
	case "global_statement", "nonlocal_statement":
		for _, c := range n.Children {
			if c.Type == "identifier" {
				if s.Module {
					continue
				}
				s.globals[c.Text()] = true
			}
		}
		return
	case "assignment":
		left, right := n.Child("left"), n.Child("right")
		if left != nil {
			top := n.Parent != nil && n.Parent.Type == "expression_statement" && n.Parent.Parent != nil && n.Parent.Parent.Type == "module"
			var value *Node
			if right != nil && right.Type != "assignment" {
				value = right
			}
			p.bindTargets(s, left, bindAssign, n, value, top)
		}
		if right != nil {
			if right.Type == "assignment" {
				p.bindBody(s, right, false)
			} else {
				p.bindBody(s, right, false)
			}
		}
		return
	case "augmented_assignment":
		if left := n.Child("left"); left != nil {
			p.bindTargets(s, left, bindOther, n, nil, false)
		}
	case "for_statement", "for_in_clause":
		if left := n.Child("left"); left != nil {
			p.bindTargets(s, left, bindOther, n, nil, false)
		}
	case "as_pattern":
		if alias := n.Child("alias"); alias != nil {
			p.bindTargets(s, alias, bindOther, n, nil, false)
		}
	case "named_expression":
		if name := n.Child("name"); name != nil {
			p.bindTargets(s, name, bindOther, n, nil, false)
		}
	case "type_alias_statement":
		for _, c := range n.Children {
			if c.Type == "type" {
				p.bindTargets(s, firstIdentifier(c), bindOther, n, nil, false)
				break
			}
		}
	case "case_pattern":
		n.Walk(func(c *Node) bool {
			if c.Type == "identifier" {
				s.add(&Binding{Kind: bindOther, Name: c.Text(), Node: n})
			}
			return true
		})
		return
	case "import_statement", "import_from_statement":
		for _, ib := range n.Mod.imports[n] {
			s.add(&Binding{Kind: bindImport, Name: ib.Name, Node: n, Import: ib.Ref, TopLevel: n.Parent != nil && n.Parent.Type == "module"})
		}
		return
	}
	for _, c := range n.Children {
		p.bindBody(s, c, false)
	}
}

func firstIdentifier(n *Node) *Node {
	if n.Type == "identifier" {
		return n
	}
	for _, c := range n.Children {
		if id := firstIdentifier(c); id != nil {
			return id
		}
	}
	return n
}

// lookup finds the bindings a name has at the place of n, following Python's rules: the innermost function or lambda,
// the enclosing ones, then the module; a class scope is seen only from its own body.
func (p *Project) lookup(n *Node, name string) (*Scope, []*Binding) {
	child := n
	crossed := false
	var module *Scope
	for a := n.Parent; a != nil; child, a = a, a.Parent {
		if !isScopeNode(a) {
			continue
		}
		s := p.scopeOf(a)
		if s.Module {
			module = s
			break
		}
		inside := child.Field == "body"
		if a.Type == "lambda" {
			inside = child.Field == "body" || child.Field == "parameters"
		}
		if !inside {
			continue
		}
		if s.Class {
			if crossed {
				continue
			}
		} else {
			crossed = true
		}
		if s.globals[name] {
			continue
		}
		if bs := s.names[name]; len(bs) > 0 {
			return s, bs
		}
	}
	if module == nil {
		return nil, nil
	}
	return module, module.names[name]
}

type refKind int

const (
	refNone refKind = iota
	refExternal
	refModule
	refDecl
	refLocal
	refBuiltin
	refAmbiguous
)

// Ref is what a name or a chain of attributes stands for.
type Ref struct {
	Kind   refKind
	Dotted string
	Mod    *Module
	Binds  []*Binding
}

var builtins = map[string]bool{}

func init() {
	for _, name := range strings.Fields(`abs aiter all anext any ascii bin bool breakpoint bytearray bytes callable chr classmethod
		compile complex copyright credits delattr dict dir divmod enumerate eval exec exit filter float format frozenset getattr
		globals hasattr hash help hex id input int isinstance issubclass iter len license list locals map max memoryview min
		next object oct open ord pow print property quit range repr reversed round set setattr slice sorted staticmethod str sum
		super tuple type vars zip __import__ __name__ __file__ __doc__ __builtins__ __spec__ __package__ __loader__
		BaseException BaseExceptionGroup Exception ExceptionGroup ArithmeticError AssertionError AttributeError BlockingIOError
		BrokenPipeError BufferError BytesWarning ChildProcessError ConnectionAbortedError ConnectionError ConnectionRefusedError
		ConnectionResetError DeprecationWarning EOFError Ellipsis EnvironmentError FileExistsError FileNotFoundError
		FloatingPointError FutureWarning GeneratorExit IOError ImportError ImportWarning IndentationError IndexError
		InterruptedError IsADirectoryError KeyError KeyboardInterrupt LookupError MemoryError ModuleNotFoundError NameError
		NotADirectoryError NotImplemented NotImplementedError OSError OverflowError PendingDeprecationWarning PermissionError
		ProcessLookupError RecursionError ReferenceError ResourceWarning RuntimeError RuntimeWarning StopAsyncIteration
		StopIteration SyntaxError SyntaxWarning SystemError SystemExit TabError TimeoutError TypeError UnboundLocalError
		UnicodeDecodeError UnicodeEncodeError UnicodeError UnicodeTranslateError UnicodeWarning UserWarning ValueError Warning
		ZeroDivisionError True False None`) {
		builtins[name] = true
	}
}

const maxResolveDepth = 32

// resolveExpr resolves an identifier or a chain of attributes written at n.
func (p *Project) resolveExpr(n *Node) Ref { return p.resolve(n, 0) }

func (p *Project) resolve(n *Node, depth int) Ref {
	if depth > maxResolveDepth {
		return Ref{}
	}
	n = n.Unparen()
	switch n.Type {
	case "identifier":
		name := n.Text()
		scope, binds := p.lookup(n, name)
		if len(binds) == 0 {
			if builtins[name] {
				return Ref{Kind: refBuiltin, Dotted: name}
			}
			return Ref{}
		}
		return p.fromBindings(scope, binds, depth)
	case "attribute":
		object, attr := n.Child("object"), n.Child("attribute")
		if object == nil || attr == nil {
			return Ref{}
		}
		return p.step(p.resolve(object, depth+1), attr.Text(), depth+1)
	}
	return Ref{}
}

func (p *Project) fromBindings(scope *Scope, binds []*Binding, depth int) Ref {
	if len(binds) == 1 && binds[0].Kind == bindImport {
		return p.fromImport(binds[0].Import, depth+1)
	}
	if len(binds) > 1 {
		if r, handled := p.envBindings(binds, depth); handled {
			return r
		}
	}
	if scope.Module {
		return Ref{Kind: refDecl, Mod: scope.Node.Mod, Binds: binds}
	}
	return Ref{Kind: refLocal, Binds: binds}
}

// envBindings resolves a name with several bindings when one of them is an import of an environment-relevant module:
// the import wins when the others are identical imports or plain literals, and the name is ambiguous otherwise.
func (p *Project) envBindings(binds []*Binding, depth int) (Ref, bool) {
	var env Ref
	found := false
	for _, b := range binds {
		if b.Kind != bindImport {
			continue
		}
		if r := p.fromImport(b.Import, depth+1); r.Kind == refExternal && envModules[strings.SplitN(r.Dotted, ".", 2)[0]] {
			env, found = r, true
			break
		}
	}
	if !found {
		return Ref{}, false
	}
	for _, b := range binds {
		switch {
		case b.Kind == bindImport:
			if r := p.fromImport(b.Import, depth+1); r.Kind != env.Kind || r.Dotted != env.Dotted || r.Mod != env.Mod {
				return Ref{Kind: refAmbiguous, Binds: binds}, true
			}
		case b.Kind == bindAssign && b.Value != nil && isLiteral(b.Value):
		default:
			return Ref{Kind: refAmbiguous, Binds: binds}, true
		}
	}
	return env, true
}

func isLiteral(n *Node) bool {
	switch n.Unparen().Type {
	case "none", "true", "false", "integer", "float", "string":
		return true
	}
	return false
}

func (p *Project) fromImport(ir *ImportRef, depth int) Ref {
	switch {
	case ir == nil:
		return Ref{}
	case ir.Mod != nil:
		return Ref{Kind: refModule, Mod: ir.Mod}
	case ir.From != nil:
		return p.step(Ref{Kind: refModule, Mod: ir.From}, ir.Attr, depth+1)
	}
	return Ref{Kind: refExternal, Dotted: ir.Dotted}
}

// step is one attribute access on a resolved name.
func (p *Project) step(base Ref, attr string, depth int) Ref {
	if depth > maxResolveDepth {
		return Ref{}
	}
	switch base.Kind {
	case refAmbiguous:
		return base
	case refExternal:
		return Ref{Kind: refExternal, Dotted: base.Dotted + "." + attr}
	case refModule:
		m := base.Mod
		if m.Root != nil {
			if binds := p.scopeOf(m.Root).names[attr]; len(binds) > 0 {
				return p.fromBindings(p.scopeOf(m.Root), binds, depth+1)
			}
		}
		if sub, ok := p.byName[m.Name+"."+attr]; ok {
			return Ref{Kind: refModule, Mod: sub}
		}
	}
	return Ref{}
}

// isLoad says whether an identifier is read as a value, and is not a name being bound or an attribute or keyword name.
func isLoad(n *Node) bool {
	p := n.Parent
	if p == nil {
		return true
	}
	switch p.Type {
	case "attribute":
		return n.Field != "attribute"
	case "keyword_argument":
		return n.Field != "name"
	case "function_definition", "class_definition", "default_parameter", "typed_default_parameter", "named_expression":
		return n.Field != "name"
	case "as_pattern":
		return n.Field != "alias"
	case "parameters", "lambda_parameters", "typed_parameter", "global_statement", "nonlocal_statement", "dotted_name", "aliased_import",
		"import_prefix", "case_pattern", "type_alias_statement", "as_pattern_target":
		return false
	}
	return !inStore(n)
}

// inStore says whether a node is, or sits in a pattern that is, the target of an assignment or a loop, or a parameter.
func inStore(n *Node) bool {
	for c := n; c.Parent != nil; c = c.Parent {
		switch c.Parent.Type {
		case "pattern_list", "tuple_pattern", "list_pattern", "list_splat_pattern", "dictionary_splat_pattern":
			continue
		case "assignment", "for_statement", "for_in_clause":
			return c.Field == "left"
		case "parameters", "lambda_parameters":
			return true
		}
		return false
	}
	return false
}
