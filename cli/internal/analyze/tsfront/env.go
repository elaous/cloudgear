package tsfront

import (
	"fmt"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
)

// EnvVar is one environment variable a function reaches.
type EnvVar struct {
	Required bool
	Files    []string
}

// EnvUse is the environment variables reached from a function, the accesses too dynamic to name, and the places
// where the scan could not follow the code and so may have missed a variable.
type EnvUse struct {
	Variables map[string]EnvVar
	Dynamic   []string
	// Unresolved lists `file:line: name (kind)`: an identifier with no declaration, an import that leaves the
	// project without being a package, or a method call on an unknown receiver where project code declares a
	// method of that name.
	Unresolved []string
}

var (
	exitCall    = regexp.MustCompile(`^(process|Bun|Deno)\.exit$`)
	numericFns  = map[string]bool{"Number": true, "parseInt": true, "parseFloat": true}
	objectProps = map[string]bool{"hasOwnProperty": true, "toString": true, "valueOf": true, "isPrototypeOf": true, "propertyIsEnumerable": true, "toLocaleString": true}
	functionish = map[string]bool{
		"function_declaration": true, "generator_function_declaration": true, "function_expression": true, "generator_function": true,
		"arrow_function": true, "method_definition": true,
	}
)

// outer climbs out of parentheses, assertions and non-null marks.
func outer(n *Node) *Node {
	for n.Parent != nil {
		switch n.Parent.Type {
		case "parenthesized_expression", "as_expression", "non_null_expression", "type_assertion", "satisfies_expression":
			n = n.Parent
		default:
			return n
		}
	}
	return n
}

func operatorOf(n *Node) string {
	if op := n.ChildByField("operator"); op != nil {
		return op.Type
	}
	return ""
}

func lineOf(n *Node) int {
	return strings.Count(string(n.File.Src[:n.Start]), "\n") + 1
}

func isEnvAccess(n *Node) bool {
	if n.Type != "member_expression" {
		return false
	}
	prop, obj := n.ChildByField("property"), n.ChildByField("object")
	if prop == nil || obj == nil || prop.Text() != "env" {
		return false
	}
	owner := obj.Unwrap()
	switch owner.Type {
	case "meta_property":
		return true
	case "identifier":
		return owner.Text() == "process" || owner.Text() == "Bun"
	case "member_expression":
		inner, name := owner.ChildByField("object"), owner.ChildByField("property")
		return inner != nil && name != nil && inner.Text() == "globalThis" && (name.Text() == "process" || name.Text() == "Bun")
	}
	return false
}

func isGuardBranch(n *Node) bool {
	guard := false
	n.Walk(func(c *Node) bool {
		if c.Type == "throw_statement" {
			guard = true
		}
		if c.Type == "call_expression" {
			if fn := c.ChildByField("function"); fn != nil && exitCall.MatchString(fn.Text()) {
				guard = true
			}
		}
		return !guard
	})
	return guard
}

// isOptionalRead says whether a read tolerates the variable being unset: fallbacks, comparisons, checks.
func isOptionalRead(read *Node) bool {
	here := outer(read)
	for a := here.Parent; a != nil; a = a.Parent {
		if functionish[a.Type] || a.Type == "program" {
			break
		}
		if a.Type == "if_statement" {
			if cond := a.ChildByField("condition"); cond != nil && cond.Start <= here.Start && here.End <= cond.End {
				return !isGuardBranch(a.ChildByField("consequence"))
			}
		}
	}
	at := here
	numeric, wrapped := false, false
	for {
		args := at.Parent
		if args == nil || args.Type != "arguments" || args.Parent == nil || args.Parent.Type != "call_expression" {
			break
		}
		call := args.Parent
		fn := call.ChildByField("function")
		if fn == nil || (!numericFns[fn.Text()] && fn.Text() != "String") {
			break
		}
		named := args.NamedChildren()
		if len(named) == 0 || named[0] != at {
			break
		}
		numeric = numericFns[fn.Text()]
		wrapped = true
		at = outer(call)
	}
	if wrapped && !numeric {
		return false
	}
	parent := at.Parent
	if parent == nil {
		return false
	}
	switch parent.Type {
	case "assignment_expression":
		return parent.ChildByField("left") == at
	case "augmented_assignment_expression":
		switch operatorOf(parent) {
		case "??=", "||=", "&&=":
			return parent.ChildByField("left") == at
		}
		return false
	case "binary_expression":
		op := operatorOf(parent)
		if numeric && op == "??" {
			return false
		}
		switch op {
		case "??", "||", "&&":
			return parent.ChildByField("left") == at
		case "==", "===", "!=", "!==":
			return true
		}
		return false
	case "unary_expression":
		switch operatorOf(parent) {
		case "!", "typeof":
			return true
		}
		return false
	case "ternary_expression":
		return parent.ChildByField("condition") == at
	case "member_expression", "subscript_expression":
		return parent.ChildByField("object") == at && parent.HasChildOfType("optional_chain")
	case "arguments":
		if call := parent.Parent; call != nil && call.Type == "call_expression" {
			if fn := call.ChildByField("function"); fn != nil {
				for _, a := range parent.NamedChildren() {
					if a == at {
						return fn.Text() == "Boolean"
					}
				}
			}
		}
	}
	return false
}

// isWrite is an assignment to the variable or a delete of it.
func isWrite(read *Node) bool {
	at := outer(read)
	parent := at.Parent
	if parent == nil {
		return false
	}
	switch parent.Type {
	case "unary_expression":
		return operatorOf(parent) == "delete"
	case "assignment_expression":
		return parent.ChildByField("left") == at
	}
	return false
}

func isDeclarationOnly(s *Node) bool {
	switch s.Type {
	case "function_declaration", "generator_function_declaration", "function_signature", "class_declaration", "abstract_class_declaration",
		"interface_declaration", "type_alias_declaration", "enum_declaration", "import_statement", "ambient_declaration", "internal_module", "module":
		return true
	case "expression_statement":
		// A namespace is declared, not run, when its file is loaded.
		if c := s.NamedChildren(); len(c) == 1 && (c[0].Type == "internal_module" || c[0].Type == "module") {
			return true
		}
		return false
	case "export_statement":
		if d := s.ChildByField("declaration"); d != nil {
			return isDeclarationOnly(d)
		}
		return !s.HasChildOfType("default") && !s.HasChildOfType("=")
	case "lexical_declaration", "variable_declaration":
		for _, d := range s.Children {
			if d.Type != "variable_declarator" {
				continue
			}
			v := d.ChildByField("value")
			if v == nil || (v.Type != "arrow_function" && v.Type != "function_expression") {
				return false
			}
		}
		return true
	}
	return false
}

func declaresRouter(s *Node) bool {
	found := false
	s.Walk(func(n *Node) bool {
		if n.Type == "new_expression" {
			if c := n.ChildByField("constructor"); c != nil && c.Text() == "FunctionRouter" {
				found = true
			}
		}
		return !found
	})
	return found
}

type envScan struct {
	p *Project
	// within are the files implementations of what the code calls can come from.
	within  map[*File]bool
	files   map[*File]bool
	regions map[*Node]bool
	queue   []*Node
	aliases map[*Node]bool
	vars    map[string]*EnvVar
	dynamic map[string]bool
	// unresolved are certain; memberGuesses are checked against the methods of the reached files at the end.
	unresolved    map[string]bool
	memberGuesses []memberGuess
}

type memberGuess struct {
	where, name string
	// assigned keeps the guess only when some reached file assigns a member of that name.
	assigned bool
}

// globals are the names the runtime provides, so an identifier with one of them is not unresolved.
var globals = func() map[string]bool {
	m := map[string]bool{}
	for _, n := range []string{
		"console", "process", "Bun", "Deno", "globalThis", "JSON", "Math", "Date", "Promise", "Object", "Array", "Map", "Set",
		"WeakMap", "WeakSet", "WeakRef", "FinalizationRegistry", "Symbol", "Number", "String", "Boolean", "BigInt", "Error",
		"TypeError", "RangeError", "SyntaxError", "ReferenceError", "EvalError", "URIError", "AggregateError", "RegExp", "URL",
		"URLSearchParams", "Buffer", "fetch", "Request", "Response", "Headers", "FormData", "AbortController", "AbortSignal",
		"setTimeout", "setInterval", "clearTimeout", "clearInterval", "setImmediate", "clearImmediate", "queueMicrotask",
		"structuredClone", "TextEncoder", "TextDecoder", "crypto", "performance", "atob", "btoa", "require", "module", "exports",
		"__dirname", "__filename", "NaN", "Infinity", "parseInt", "parseFloat", "isNaN", "isFinite", "encodeURIComponent",
		"decodeURIComponent", "encodeURI", "decodeURI", "eval", "Function", "Proxy", "Reflect", "Intl", "ArrayBuffer",
		"SharedArrayBuffer", "DataView", "Atomics", "WebAssembly", "Int8Array", "Uint8Array", "Uint8ClampedArray", "Int16Array",
		"Uint16Array", "Int32Array", "Uint32Array", "Float32Array", "Float64Array", "BigInt64Array", "BigUint64Array",
		"ReadableStream", "WritableStream", "TransformStream", "Blob", "File", "EventTarget", "Event", "MessageChannel",
		"BroadcastChannel", "navigator", "arguments", "undefined", "Iterator", "CustomEvent", "WebSocket", "Worker",
		"document", "window", "self", "localStorage", "sessionStorage", "location", "history", "alert", "confirm", "prompt",
		"requestAnimationFrame", "cancelAnimationFrame", "requestIdleCallback", "HTMLElement", "Element", "Node", "Document",
		"Window", "NodeJS", "TextDecoderStream", "TextEncoderStream", "CompressionStream", "DecompressionStream", "ErrorEvent",
		"MessagePort", "MessageEvent", "PerformanceObserver", "escape", "unescape", "ReadableStreamDefaultReader", "Storage",
		"XMLHttpRequest", "FileReader", "Image", "Audio", "MutationObserver", "ResizeObserver", "IntersectionObserver",
	} {
		m[n] = true
	}
	return m
}()

func (s *envScan) note(name string, required bool, file string) {
	v := s.vars[name]
	if v == nil {
		v = &EnvVar{}
		s.vars[name] = v
	}
	v.Required = v.Required || required
	for _, f := range v.Files {
		if f == file {
			return
		}
	}
	v.Files = append(v.Files, file)
}

func (s *envScan) addRegion(n *Node) {
	if !s.regions[n] {
		s.regions[n] = true
		s.queue = append(s.queue, n)
	}
}

func (s *envScan) addFile(f *File) {
	if f == nil || s.files[f] || !s.p.IsAppFile(f.Path) {
		return
	}
	s.files[f] = true
	for _, st := range f.Root.Children {
		switch st.Type {
		case "import_statement":
			if valueImport(st) {
				s.followModule(f, st)
			}
		case "export_statement":
			if st.ChildByField("source") != nil && !st.HasChildOfType("type") {
				s.followModule(f, st)
			}
		}
	}
	f.Root.Walk(func(n *Node) bool {
		if n.Type == "variable_declarator" {
			if v := n.ChildByField("value"); v != nil && isEnvAccess(v.Unwrap()) {
				if name := n.ChildByField("name"); name != nil && name.Type == "identifier" {
					s.aliases[n] = true
				}
			}
		}
		return true
	})
	for _, st := range f.Root.Children {
		if isDeclarationOnly(st) || declaresRouter(st) {
			continue
		}
		s.addRegion(st)
	}
}

// followModule adds the file a statement imports from, and notes an import that should resolve but does not.
func (s *envScan) followModule(from *File, st *Node) {
	spec := sourceOf(st)
	target := s.p.Resolve(from.Path, spec)
	if target == "" {
		if s.p.isDataFile(from.Path, spec) {
			return
		}
		if s.p.isProjectSpecifier(from.Path, spec) {
			s.unresolved[fmt.Sprintf("%s:%d: %s (import)", s.p.relative(from.Path), lineOf(st), spec)] = true
		}
		return
	}
	s.addFile(s.p.Load(target))
}

func sourceOf(n *Node) string {
	v, _ := n.ChildByField("source").StringValue()
	return v
}

// valueImport is an import that is not type-only.
func valueImport(st *Node) bool {
	if st.HasChildOfType("type") {
		return false
	}
	clause := st.FirstChildOfType("import_clause")
	if clause == nil {
		return true
	}
	named := clause.FirstChildOfType("named_imports")
	if named == nil {
		return true
	}
	specs := 0
	for _, c := range named.Children {
		if c.Type == "import_specifier" {
			specs++
			if !c.HasChildOfType("type") {
				return true
			}
		}
	}
	return specs == 0
}

func (s *envScan) addWholeFile(f *File) {
	if f == nil || !s.p.IsAppFile(f.Path) {
		return
	}
	s.addFile(f)
	for _, st := range f.Root.Children {
		s.addRegion(st)
	}
}

// declarations are the function, method, class and variable declarations an identifier-like node names.
func (s *envScan) declarations(n *Node) []*Node {
	var b *Binding
	switch n.Type {
	case "identifier", "shorthand_property_identifier":
		b = s.p.Reference(n)
		if b == nil {
			// Declaration names and base classes are names too.
			b = s.p.ReferenceAny(n)
		}
		if b != nil && b.Kind == "import" && b.Import != nil && b.Import.Imported == "*" {
			if parent := n.Parent; parent != nil && (parent.Type != "member_expression" || parent.ChildByField("object") != n) && parent.Type != "nested_type_identifier" && parent.Type != "nested_identifier" && parent.Type != "type_query" {
				// A module namespace used as a value may reach any of its exports.
				exports, ok := s.p.NamespaceTarget(b)
				if !ok {
					rel, err := filepath.Rel(s.p.Root, n.File.Path)
					if err != nil {
						rel = n.File.Path
					}
					s.unresolved[fmt.Sprintf("%s:%d: %s (namespace value)", filepath.ToSlash(rel), lineOf(n), n.Text())] = true
				}
				var out []*Node
				for _, x := range exports {
					out = append(out, s.bindingRegion(x)...)
				}
				return out
			}
		}
	case "type_identifier":
		b = s.p.typeName(n)
	case "nested_type_identifier":
		var outside bool
		if b, outside = s.p.NestedType(n); b == nil && !outside {
			s.unresolvedAt(n, "type")
		}
	case "property_identifier":
		parent := n.Parent
		if parent == nil || parent.Type != "member_expression" || parent.ChildByField("property") != n {
			return nil
		}
		if ns := s.p.Member(parent); ns != nil {
			b = s.p.Ultimate(ns)
			break
		}
		recv := s.p.typeOf(parent.ChildByField("object"), 0)
		m := s.p.findMember(recv, n.Text(), 0)
		if m == nil {
			return nil
		}
		var out []*Node
		if m.node.Type == "method_definition" {
			out = append(out, m.node)
		}
		obj := parent.ChildByField("object")
		if s.p.ExactReceiver(obj) {
			return out
		}
		thisOnly := obj != nil && obj.Type == "this"
		impls := s.p.Implementations(m.node, s.within, thisOnly)
		if ReadOnlyAccess(parent) {
			impls = s.p.ImplementationsRead(m.node, s.within, thisOnly)
		}
		if len(impls) == 0 && m.node.Type == "abstract_method_signature" {
			s.unresolvedAt(n, "abstract method")
		}
		for _, impl := range impls {
			if impl.Type == "shorthand_property_identifier" {
				out = append(out, s.bindingRegion(s.p.Reference(impl))...)
				continue
			}
			out = append(out, impl)
		}
		return out
	}
	return s.bindingRegion(b)
}

// unresolvedAt records a name the scan could not follow.
func (s *envScan) unresolvedAt(n *Node, what string) {
	rel, err := filepath.Rel(s.p.Root, n.File.Path)
	if err != nil {
		rel = n.File.Path
	}
	s.unresolved[fmt.Sprintf("%s:%d: %s (%s)", filepath.ToSlash(rel), lineOf(n), n.Text(), what)] = true
}

// bindingRegion is the declaration a function, class or variable binding scans.
func (s *envScan) bindingRegion(b *Binding) []*Node {
	if b == nil || b.Decl == nil {
		return nil
	}
	switch b.Kind {
	case "function", "class", "const", "let", "var":
		switch b.Decl.Type {
		case "function_declaration", "generator_function_declaration", "function_signature", "class_declaration", "abstract_class_declaration", "variable_declarator", "function_expression", "class":
			return []*Node{b.Decl}
		}
	}
	return nil
}

// AllFunctionLikes lists every function with a body in a file, by where it starts: methods, handlers and nested
// functions as well as top-level ones. An exported declaration starts at its `export`.
func AllFunctionLikes(f *File) map[uint32]*Node {
	out := map[uint32]*Node{}
	f.Root.Walk(func(n *Node) bool {
		switch n.Type {
		case "function_declaration", "generator_function_declaration", "method_definition", "arrow_function", "function_expression", "generator_function":
			if n.ChildByField("body") == nil || (n.Type == "method_definition" && (memberName(n) == "constructor" || n.HasChildOfType("get") || n.HasChildOfType("set"))) {
				return true
			}
			start := n.Start
			// An exported function starts at its `export`, a default-exported arrow at the arrow.
			if p := n.Parent; p != nil && p.Type == "export_statement" && n.Type != "arrow_function" {
				start = p.Start
			}
			// Decorators in a class body come before the method they decorate.
			if n.Type == "method_definition" && n.Parent != nil {
				for i, c := range n.Parent.Children {
					if c == n {
						for j := i - 1; j >= 0 && n.Parent.Children[j].Type == "decorator"; j-- {
							start = n.Parent.Children[j].Start
						}
					}
				}
			}
			out[start] = n
		}
		return true
	})
	return out
}

func (s *envScan) isEnvObject(n *Node) bool {
	if isEnvAccess(n) {
		return true
	}
	if n.Type != "identifier" {
		return false
	}
	if b := s.p.Reference(n); b != nil && b.Decl != nil {
		return s.aliases[b.Decl]
	}
	return false
}

func (s *envScan) scan(region *Node) {
	file := region.File
	rel, err := filepath.Rel(s.p.Root, file.Path)
	if err != nil {
		rel = file.Path
	}
	rel = filepath.ToSlash(rel)
	at := func(n *Node) string { return fmt.Sprintf("%s:%d", rel, lineOf(n)) }
	region.Walk(func(n *Node) bool {
		if n.Type == "call_expression" {
			if fn := n.ChildByField("function"); fn != nil && (fn.Type == "import" || (fn.Type == "identifier" && fn.Text() == "require" && file.scope.lookup("require") == nil)) {
				kind := "dynamic import"
				if fn.Type == "identifier" {
					kind = "require"
				}
				var named []*Node
				if args := n.ChildByField("arguments"); args != nil {
					named = args.NamedChildren()
				}
				spec := ""
				ok := false
				if len(named) > 0 {
					spec, ok = named[0].StringValue()
				}
				switch {
				case !ok:
					s.unresolved[fmt.Sprintf("%s:%d: %s (%s)", rel, lineOf(n), kind, kind)] = true
				case s.p.Resolve(file.Path, spec) == "":
					if !s.p.isDataFile(file.Path, spec) && s.p.isProjectSpecifier(file.Path, spec) {
						s.unresolved[fmt.Sprintf("%s:%d: %s (%s)", rel, lineOf(n), spec, kind)] = true
					}
				default:
					s.addWholeFile(s.p.Load(s.p.Resolve(file.Path, spec)))
				}
			}
		}
		if n.Type == "import_specifier" {
			s.followImport(n)
		}
		s.noteUnresolved(n, region, rel)
		switch n.Type {
		case "identifier", "type_identifier", "nested_type_identifier", "property_identifier", "shorthand_property_identifier":
			if n != region {
				for _, d := range s.declarations(n) {
					if s.p.IsAppFile(d.File.Path) {
						s.addFile(d.File)
						s.addRegion(d)
					}
				}
			}
		}
		if !s.isEnvObject(n) {
			return true
		}
		if p := n.Parent; p != nil && p.Type == "variable_declarator" && p.ChildByField("name") == n {
			return true
		}
		top := outer(n)
		parent := top.Parent
		if parent == nil {
			return true
		}
		switch {
		case parent.Type == "variable_declarator" && parent.ChildByField("name") != nil && parent.ChildByField("name").Type == "identifier" && parent.ChildByField("value") == top:
		case parent.Type == "member_expression" && parent.ChildByField("object") == top:
			prop := parent.ChildByField("property")
			if call := outer(parent).Parent; objectProps[prop.Text()] && call != nil && call.Type == "call_expression" && call.ChildByField("function") == outer(parent) {
				break
			}
			if !isWrite(parent) {
				s.note(prop.Text(), !isOptionalRead(parent), rel)
			}
		case parent.Type == "subscript_expression" && parent.ChildByField("object") == top:
			index := parent.ChildByField("index")
			if name, ok := index.StringValue(); ok {
				if !isWrite(parent) {
					s.note(name, !isOptionalRead(parent), rel)
				}
			} else {
				s.dynamic[at(parent)] = true
			}
		case parent.Type == "variable_declarator" && parent.ChildByField("name") != nil && parent.ChildByField("name").Type == "object_pattern" && parent.ChildByField("value") == top:
			for _, el := range parent.ChildByField("name").NamedChildren() {
				switch el.Type {
				case "rest_pattern":
					s.dynamic[at(el)] = true
				case "shorthand_property_identifier_pattern":
					s.note(el.Text(), true, rel)
				case "object_assignment_pattern":
					s.note(el.ChildByField("left").Text(), false, rel)
				case "pair_pattern":
					key := strings.Trim(el.ChildByField("key").Text(), `"'`)
					s.note(key, el.ChildByField("value").Type != "assignment_pattern", rel)
				}
			}
		case parent.Type == "binary_expression" && operatorOf(parent) == "in":
		case parent.Type == "assignment_expression" && parent.ChildByField("left") == top:
		default:
			s.dynamic[at(n)] = true
		}
		return true
	})
}

// noteUnresolved records what the scan could not follow at this node.
func (s *envScan) noteUnresolved(n, region *Node, rel string) {
	switch n.Type {
	case "identifier", "shorthand_property_identifier":
		if n.File.sites[n] || (n.Parent != nil && notReference[n.Parent.Type] && n.Parent.Type != "extends_clause" && n.Parent.Type != "implements_clause") {
			return
		}
		if globals[n.Text()] || s.p.Reference(n) != nil || s.p.ReferenceAny(n) != nil || s.p.ambientNames(n.File.Path)[n.Text()] {
			return
		}
		if n.Parent != nil && n.Parent.Type == "jsx_namespace_name" {
			return
		}
		if p := n.Parent; p != nil && (p.Type == "jsx_opening_element" || p.Type == "jsx_closing_element" || p.Type == "jsx_self_closing_element") && n.Text() != "" && n.Text()[0] >= 'a' && n.Text()[0] <= 'z' {
			return
		}
		s.unresolved[fmt.Sprintf("%s:%d: %s (identifier)", rel, lineOf(n), n.Text())] = true
	case "subscript_expression":
		// `x[key]()` calls something the scan cannot name.
		if call := n.Parent; call != nil && call.Type == "call_expression" && call.ChildByField("function") == n && !isEnvAccess(n.ChildByField("object")) {
			if s.p.typeOf(n.ChildByField("object"), 0) == nil || func() bool { _, lit := n.ChildByField("index").StringValue(); return !lit }() {
				s.unresolved[fmt.Sprintf("%s:%d: computed call (member)", rel, lineOf(n))] = true
			}
		}
	case "property_identifier":
		parent := n.Parent
		if parent == nil || parent.Type != "member_expression" || parent.ChildByField("property") != n {
			return
		}
		obj := parent.ChildByField("object")
		if s.p.Member(parent) != nil {
			return
		}
		recv := s.p.typeOf(obj, 0)
		switch {
		case recv != nil && recv.record:
			// A record's key may hold any of its values, functions included.
			if isWrite(parent) {
				return
			}
		case recv != nil && recv.decl == nil && recv.lit == nil:
			return
		case recv != nil && !recv.primitives:
			m := s.p.findMember(recv, n.Text(), 0)
			if m == nil && s.p.libraryAlias(recv, n.Text()) {
				return
			}
			if m != nil && m.node.Type == "method_definition" && !staticMember(m.node) {
				// A method a reached file may replace by assignment.
				s.memberGuesses = append(s.memberGuesses, memberGuess{fmt.Sprintf("%s:%d", rel, lineOf(n)), n.Text(), true})
				return
			}
			if m != nil && !s.p.valueElsewhere(m.node) {
				return
			}
		case recv == nil && s.p.callableRecord(s.p.declaredType(obj)):
		case recv == nil && s.p.LibraryMembers(obj):
			return
		}
		s.memberGuesses = append(s.memberGuesses, memberGuess{fmt.Sprintf("%s:%d", rel, lineOf(n)), n.Text(), false})
	}
}

// followImport reaches the declaration an import specifier names, as the compiler's alias resolution does.
func (s *envScan) followImport(spec *Node) {
	name := spec.ChildByField("name")
	local := name
	if alias := spec.ChildByField("alias"); alias != nil {
		local = alias
	}
	b := local.File.scopeAt(spec).lookup(local.Text())
	if b == nil || b.Node != local {
		return
	}
	b = s.p.Ultimate(b)
	if b == nil || b.Decl == nil || b.Kind == "import" {
		return
	}
	switch b.Kind {
	case "function", "class", "const", "let", "var":
		if s.p.IsAppFile(b.File.Path) {
			s.addFile(b.File)
			s.addRegion(b.Decl)
		}
	}
}

// ScanEnvUse finds the environment variables a function reaches: its own code, the project code it uses, and the
// top-level code of the files that code imports.
func (p *Project) ScanEnvUse(fn *Node) EnvUse {
	return p.ScanEnvUseWithin(fn, p.ImportClosure(fn.File))
}

// ScanEnvUseWithin scans like ScanEnvUse, counting implementations of what the code calls only from within, or
// from every loaded app file when within is nil.
func (p *Project) ScanEnvUseWithin(fn *Node, within map[*File]bool) EnvUse {
	s := &envScan{p: p, within: within, files: map[*File]bool{}, regions: map[*Node]bool{}, aliases: map[*Node]bool{}, vars: map[string]*EnvVar{}, dynamic: map[string]bool{}, unresolved: map[string]bool{}}
	s.addFile(fn.File)
	s.addRegion(fn)
	// Instance methods also run constructor and field initializers.
	if owner := fn.Parent; owner != nil && owner.Type == "class_body" {
		for _, m := range owner.Children {
			if m.Type == "public_field_definition" || (m.Type == "method_definition" && memberName(m) == "constructor") {
				s.addRegion(m)
			}
		}
	}
	for len(s.queue) > 0 {
		next := s.queue[len(s.queue)-1]
		s.queue = s.queue[:len(s.queue)-1]
		s.scan(next)
	}
	declared, assigned := map[string]bool{}, map[string]bool{}
	anyAssigned := false
	// Only the files the scan reached count; code nothing imports is not part of the function.
	for f := range s.files {
		f.Root.Walk(func(n *Node) bool {
			switch n.Type {
			case "assignment_expression":
				switch left := n.ChildByField("left"); {
				case left != nil && left.Type == "member_expression":
					if prop := left.ChildByField("property"); prop != nil {
						assigned[prop.Text()] = true
					}
				case left != nil && left.Type == "subscript_expression":
					if key, ok := left.ChildByField("index").StringValue(); ok {
						assigned[key] = true
					} else if s.replaceable(left.ChildByField("object")) {
						anyAssigned = true
					}
				}
			case "call_expression":
				s.noteReplacements(n, assigned, &anyAssigned)
			case "method_definition":
				declared[memberName(n)] = true
			case "public_field_definition", "pair":
				v := n.ChildByField("value")
				if v != nil && (v.Type == "arrow_function" || v.Type == "function_expression") {
					name := memberName(n)
					if n.Type == "pair" {
						name = memberKey(n)
					}
					declared[name] = true
				}
			}
			return true
		})
	}
	for _, g := range s.memberGuesses {
		if declared[g.name] && (!g.assigned || anyAssigned || assigned[g.name]) {
			s.unresolved[fmt.Sprintf("%s: %s (member)", g.where, g.name)] = true
		}
	}
	out := EnvUse{Variables: map[string]EnvVar{}}
	for name, v := range s.vars {
		sort.Strings(v.Files)
		out.Variables[name] = *v
	}
	for d := range s.dynamic {
		out.Dynamic = append(out.Dynamic, d)
	}
	sort.Strings(out.Dynamic)
	for u := range s.unresolved {
		out.Unresolved = append(out.Unresolved, u)
	}
	sort.Strings(out.Unresolved)
	return out
}

// FunctionLikes lists the top-level functions of a file: declarations and variables bound to a function.
func FunctionLikes(f *File) map[string]*Node {
	out := map[string]*Node{}
	add := func(st *Node) {
		switch st.Type {
		case "function_declaration", "generator_function_declaration", "function_signature":
			if name := st.ChildByField("name"); name != nil {
				out[name.Text()] = st
			}
		case "lexical_declaration", "variable_declaration":
			for _, d := range st.Children {
				if d.Type != "variable_declarator" {
					continue
				}
				name, v := d.ChildByField("name"), d.ChildByField("value")
				if name != nil && name.Type == "identifier" && v != nil && (v.Type == "arrow_function" || v.Type == "function_expression") {
					out[name.Text()] = v
				}
			}
		}
	}
	for _, st := range f.Root.Children {
		if st.Type == "export_statement" {
			if d := st.ChildByField("declaration"); d != nil {
				add(d)
			}
			continue
		}
		if st.Type == "ambient_declaration" {
			for _, c := range st.Children {
				add(c)
			}
			continue
		}
		add(st)
	}
	return out
}

// callableRecord is `Record<K, V>` whose values may be functions, so a key read may run app code.
func (p *Project) callableRecord(t *Node) bool {
	if t == nil || t.Type != "generic_type" {
		return false
	}
	name, args := t.ChildByField("name"), t.ChildByField("type_arguments")
	if name == nil || args == nil || name.Text() != "Record" || p.typeName(name) != nil {
		return false
	}
	named := args.NamedChildren()
	return len(named) == 2 && p.mayBeCallable(named[1], 0)
}

// libraryAlias is a type alias that names a built-in type or one imported from outside the app, whose member name
// holds no app code the scan could miss.
func (p *Project) libraryAlias(s *shape, name string) bool {
	if s.decl == nil || s.decl.Kind != "type" || s.decl.Decl == nil {
		return false
	}
	v := s.decl.Decl.ChildByField("value")
	if v == nil || (v.Type != "generic_type" && v.Type != "type_identifier") || p.callableRecord(v) {
		return false
	}
	ref := v
	if v.Type == "generic_type" {
		ref = v.ChildByField("name")
	}
	if ref == nil || ref.Type != "type_identifier" {
		return false
	}
	b := ref.File.scopeAt(ref).lookup(ref.Text())
	if b == nil {
		return p.builtinType(v) && !p.ambientNames(ref.File.Path)[ref.Text()] && !p.augmentationsNear(ref.File.Path).global
	}
	if b.Kind != "import" || !p.LeavesApp(b) {
		return false
	}
	// A library member that may hold code can be an app value.
	if target := p.Ultimate(b); target != nil && target.Decl != nil && (target.Kind == "interface" || target.Kind == "class" || target.Kind == "type") {
		if m := p.findMember(&shape{decl: target}, name, 0); m == nil || p.valueElsewhere(m.node) {
			return false
		}
	}
	return true
}

// valueElsewhere is a member that may hold a function whose code the scan does not find by name: one declared by a
// library type, which an app value may implement, or a class field or parameter property set from outside.
func (p *Project) valueElsewhere(m *Node) bool {
	switch m.Type {
	case "method_signature", "property_signature":
		return !p.IsAppFile(m.File.Path) && p.codeMember(m) && p.appMayImplement(m)
	case "public_field_definition":
		v := m.ChildByField("value")
		if v != nil && (m.HasChildOfType("readonly") || privateMember(m)) {
			return false
		}
		if t := annotatedType(m); t != nil {
			return p.mayBeCallable(t, 0)
		}
		return v != nil && functionish[v.Unwrap().Type]
	case "required_parameter", "optional_parameter":
		t := annotatedType(m)
		return t != nil && p.mayBeCallable(t, 0)
	}
	return false
}

// appMayImplement is a library interface member that some app object or class could stand for: one with every
// member the interface requires, or one whose members cannot all be listed.
func (p *Project) appMayImplement(m *Node) bool {
	body := m.Parent
	if body == nil {
		return false
	}
	required, _ := ownerNames(body)
	has := func(names map[string]bool) bool {
		for n := range required {
			if !names[n] {
				return false
			}
		}
		return true
	}
	idx := p.shapeIndex()
	for _, c := range append(append([]*Node{}, idx.byName[memberName(m)]...), idx.open...) {
		if c.Type == "object" {
			if names, open := p.objectNamesOf(c); open || has(names) {
				return true
			}
			continue
		}
		if cs := p.classShapeOf(c); cs.open || cs.foreign || has(cs.names) {
			return true
		}
	}
	return false
}

// replaceable is an object whose members an assignment may replace: not an array, record or object literal.
func (s *envScan) replaceable(obj *Node) bool {
	if obj == nil {
		return false
	}
	switch obj.Unwrap().Type {
	case "object", "array":
		return false
	case "identifier":
		if b := s.p.Reference(obj.Unwrap()); b != nil && b.Init != nil {
			switch b.Init.Unwrap().Type {
			case "object", "array":
				return false
			}
		}
	}
	recv := s.p.typeOf(obj, 0)
	return recv == nil || recv.decl != nil
}

// noteReplacements records the members Object.assign, Object.defineProperty and Reflect.set may replace.
func (s *envScan) noteReplacements(call *Node, assigned map[string]bool, any *bool) {
	fn := call.ChildByField("function")
	if fn == nil || fn.Type != "member_expression" {
		return
	}
	obj, prop := fn.ChildByField("object"), fn.ChildByField("property")
	if obj == nil || prop == nil || (obj.Text() != "Object" && obj.Text() != "Reflect") || s.p.Reference(obj) != nil {
		return
	}
	var args []*Node
	if a := call.ChildByField("arguments"); a != nil {
		for _, c := range a.NamedChildren() {
			if c.Type != "comment" {
				args = append(args, c)
			}
		}
	}
	if len(args) == 0 || !s.replaceable(args[0]) {
		return
	}
	switch prop.Text() {
	case "assign":
		for _, src := range args[1:] {
			lit := src.Unwrap()
			if lit.Type != "object" {
				*any = true
				return
			}
			names, open := s.p.objectNamesOf(lit)
			if open {
				*any = true
				return
			}
			for n := range names {
				assigned[n] = true
			}
		}
	case "defineProperty", "set":
		if len(args) > 1 {
			if key, ok := args[1].StringValue(); ok {
				assigned[key] = true
				return
			}
		}
		*any = true
	case "defineProperties", "setPrototypeOf":
		*any = true
	}
}
