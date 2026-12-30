package analyze

import (
	"slices"

	"github.com/elaous/cloudgear/cli/internal/analyze/tsfront"
)

// narrowed is the exports read through a `() => import()` loader, when every read can be seen.
func (a *Analyzer) narrowed(load *tsfront.Node) ([]string, bool) {
	use, ok := a.loaderUse(load)
	return use.names, ok
}

// loaderReads says what an expression that calls a loader can read from.
type loaderReads int

const (
	// readsLoads sees only modules whose exports narrowing counted.
	readsLoads loaderReads = iota + 1
	// readsOthers can also see a value no `() => import()` yields.
	readsOthers
)

func (a *Analyzer) loaderReadsAt(n *tsfront.Node) loaderReads {
	if a.loaderReads == nil {
		a.loaderReads = map[*tsfront.Node]loaderReads{}
		for _, f := range a.files {
			f.Root.Walk(func(n *tsfront.Node) bool {
				if _, ok := tsfront.LoadedSpecifier(n); ok && !tsfront.LoadFollowed(n) {
					if use, ok := a.loaderUse(n); ok {
						for _, r := range use.reads {
							a.loaderReads[r.at] = max(a.loaderReads[r.at], r.sees)
						}
					}
				}
				return true
			})
		}
	}
	return a.loaderReads[n]
}

// readFromLoader says a member access reads only exports that narrowing counted.
func (a *Analyzer) readFromLoader(access *tsfront.Node) bool {
	return a.loaderReadsAt(access) == readsLoads
}

// sharedPattern declines a pattern taking code from a value that may not be a loaded module.
func (a *Analyzer) sharedPattern(n *tsfront.Node) error {
	if n.Type != "variable_declarator" || plainDeclarator(n) || a.resourceFree || a.P.ModuleWithout(n.File, "@cloudgear/") {
		return nil
	}
	call, ok := a.loaderCallOf(n.ChildByField("value"))
	if a.loaderReadsAt(n) != readsOthers && (!ok || a.onlyLoads(call.table, call.ref, call.path)) {
		return nil
	}
	pattern := n.ChildByField("name")
	names, ok := patternKeys(pattern)
	if !ok && pattern.Type == "object_pattern" {
		return unsupported("a pattern on a value whose type cannot be read (%s)", a.where(n))
	}
	for _, name := range names {
		if a.declaredName(name) {
			return unsupported("%q on a receiver whose type cannot be read (%s)", name, a.where(n))
		}
	}
	return nil
}

// loaderRead is a member access or a declarator that takes names from a loaded module.
type loaderRead struct {
	at   *tsfront.Node
	sees loaderReads
}

type loaderReading struct {
	names []string
	reads []loaderRead
	// sees is what the reads being collected can see.
	sees loaderReads
}

func (a *Analyzer) loaderUse(load *tsfront.Node) (loaderReading, bool) {
	arrow := loaderArrow(load)
	if arrow == nil {
		return loaderReading{}, false
	}
	for _, use := range []func(*tsfront.Node, *loaderReading) bool{a.tableUse, a.parameterUse, a.propertyUse} {
		var r loaderReading
		if use(arrow, &r) {
			return r, true
		}
	}
	return loaderReading{}, false
}

// yieldsLoad says v is a `() => import()` of a module the analyzer can read or need not.
func (a *Analyzer) yieldsLoad(v *tsfront.Node) bool {
	v = tsfront.Unwrapped(v)
	if v == nil || v.Type != "arrow_function" {
		return false
	}
	body := tsfront.Unwrapped(v.ChildByField("body"))
	spec, ok := tsfront.LoadedSpecifier(body)
	if !ok || tsfront.IsRequire(tsfront.Unwrapped(body.ChildByField("function"))) {
		return false
	}
	if path := a.P.Resolve(v.File.Path, spec); path != "" {
		return !a.P.IsAppFile(path) || a.P.Load(path) != nil
	}
	return a.P.LeavesApp(&tsfront.Binding{File: v.File, Kind: "import", Import: &tsfront.ImportRef{Specifier: spec, Imported: "*"}})
}

// loaderArrow is the `() => import()` around a load.
func loaderArrow(load *tsfront.Node) *tsfront.Node {
	v := load
	for v.Parent != nil && v.Parent.Type == "parenthesized_expression" {
		v = v.Parent
	}
	arrow := v.Parent
	if arrow == nil || arrow.Type != "arrow_function" || arrow.ChildByField("body") != v || arrow.ChildByField("parameter") != nil {
		return nil
	}
	if params := arrow.ChildByField("parameters"); params != nil && len(params.NamedChildren()) > 0 {
		return nil
	}
	return arrow
}

// referencesTo are the identifiers in a file naming the binding declared at node.
func (a *Analyzer) referencesTo(node *tsfront.Node) ([]*tsfront.Node, bool) {
	var out []*tsfront.Node
	exported := exportedDeclaration(node)
	node.File.Root.Walk(func(n *tsfront.Node) bool {
		switch n.Type {
		case "identifier", "shorthand_property_identifier":
			if b := a.P.RawReference(n); b != nil && b.Node == node {
				out = append(out, n)
			}
			p := n.Parent
			for p != nil && (p.Type == "parenthesized_expression" || p.Type == "non_null_expression") {
				p = p.Parent
			}
			if p != nil && (p.Type == "export_statement" || p.Type == "export_specifier") && n.Text() == node.Text() {
				exported = true
			}
		}
		return true
	})
	return out, !exported
}

func exportedDeclaration(name *tsfront.Node) bool {
	d := name
	for d != nil && d.Type != "variable_declarator" {
		d = d.Parent
	}
	return d != nil && d.Parent.Parent != nil && d.Parent.Parent.Type == "export_statement"
}

// tableUse follows a loader held in a table that stays in its file.
func (a *Analyzer) tableUse(arrow *tsfront.Node, r *loaderReading) bool {
	v := arrow
	for v.Parent != nil && (v.Parent.Type == "pair" && v.Parent.ChildByField("value") == v || v.Parent.Type == "object") {
		v = v.Parent
	}
	d := v.Parent
	if v == arrow || d == nil || d.Type != "variable_declarator" || d.ChildByField("value") != v || d.Parent.Parent == nil || d.Parent.Parent.Type != "program" {
		return false
	}
	name := d.ChildByField("name")
	if name == nil || name.Type != "identifier" || d.ChildByField("type") != nil {
		return false
	}
	refs, private := a.referencesTo(name)
	if !private || len(refs) == 0 || !a.tableValues(v) {
		return false
	}
	for _, ref := range refs {
		x := ref
		for p := x.Parent; p != nil && (p.Type == "member_expression" || p.Type == "subscript_expression") && p.ChildByField("object") == x; p = x.Parent {
			x = p
		}
		r.sees = readsOthers
		if a.onlyLoads(v, ref, x) {
			r.sees = readsLoads
		}
		if x == ref || !a.calledLoader(x, r) {
			return false
		}
	}
	return true
}

// tableValues requires a table to hold only plain values and arrows, which cannot reach it through `this`.
func (a *Analyzer) tableValues(table *tsfront.Node) bool {
	for _, c := range table.NamedChildren() {
		v := c
		if c.Type == "pair" {
			v = tsfront.Unwrapped(c.ChildByField("value"))
		}
		switch {
		case c.Type == "comment" || plainLiteral(v) || v.Type == "arrow_function":
		case v.Type == "object" || v.Type == "array":
			if !a.tableValues(v) {
				return false
			}
		default:
			return false
		}
	}
	return true
}

// onlyLoads says calling x, a path into the table from ref, runs nothing but a `() => import()`.
func (a *Analyzer) onlyLoads(table, ref, x *tsfront.Node) bool {
	v := table
	for at := ref; at != x && v != nil && v.Type == "object"; {
		at = at.Parent
		if at.Type != "member_expression" && at.Type != "subscript_expression" {
			continue
		}
		key := at.ChildByField("property")
		if at.Type == "subscript_expression" {
			key = at.ChildByField("index")
		}
		name, literal := a.P.LiteralKey(key)
		var next *tsfront.Node
		for _, c := range v.NamedChildren() {
			if c.Type != "pair" {
				continue
			}
			if held, known := a.P.LiteralKey(c.ChildByField("key")); !literal || !known {
				return a.everyValueLoads(table)
			} else if held == name {
				next = tsfront.Unwrapped(c.ChildByField("value"))
			}
		}
		v = next
	}
	return v != nil && a.yieldsLoad(v)
}

func (a *Analyzer) everyValueLoads(n *tsfront.Node) bool {
	every := a.tableValues(n)
	n.Walk(func(n *tsfront.Node) bool {
		if n.Type == "arrow_function" {
			every = every && a.yieldsLoad(n)
			return false
		}
		return every
	})
	return every
}

// loaderCall is the table path an awaited call runs, when the table holds an `import()`.
type loaderCall struct{ table, ref, path *tsfront.Node }

func (a *Analyzer) loaderCallOf(v *tsfront.Node) (loaderCall, bool) {
	v = tsfront.Unwrapped(v)
	if v != nil && v.Type == "identifier" {
		if b := a.P.Reference(v); b != nil && b.Kind == "const" {
			v = tsfront.Unwrapped(b.Init)
		}
	}
	if v == nil || v.Type != "await_expression" || len(v.NamedChildren()) != 1 {
		return loaderCall{}, false
	}
	call := tsfront.Unwrapped(v.NamedChildren()[0])
	if call.Type != "call_expression" {
		return loaderCall{}, false
	}
	path := tsfront.Unwrapped(call.ChildByField("function"))
	ref := path
	for ref != nil && (ref.Type == "member_expression" || ref.Type == "subscript_expression") {
		ref = tsfront.Unwrapped(ref.ChildByField("object"))
	}
	if ref == nil || ref.Type != "identifier" {
		return loaderCall{}, false
	}
	b := a.P.Reference(ref)
	if b == nil || b.Init == nil {
		return loaderCall{}, false
	}
	table, loads := tsfront.Unwrapped(b.Init), false
	table.Walk(func(n *tsfront.Node) bool {
		_, ok := tsfront.LoadedSpecifier(n)
		loads = loads || ok
		return !loads
	})
	return loaderCall{table, ref, path}, loads && table.Type == "object"
}

// calledLoader requires x to be called, and the module it yields to be read in place.
func (a *Analyzer) calledLoader(x *tsfront.Node, r *loaderReading) bool {
	call := x.Parent
	if call == nil || call.Type != "call_expression" || call.ChildByField("function") != x {
		return false
	}
	v := call
	for v.Parent != nil && v.Parent.Type == "parenthesized_expression" {
		v = v.Parent
	}
	if v.Parent == nil || v.Parent.Type != "await_expression" {
		return false
	}
	// A cast or a computed access can reach any export.
	for v = v.Parent; v.Parent != nil && (v.Parent.Type == "parenthesized_expression" || v.Parent.Type == "non_null_expression"); v = v.Parent {
	}
	p := v.Parent
	switch {
	case p == nil:
		return false
	case p.Type == "member_expression" && p.ChildByField("object") == v:
		r.read(p)
		return true
	case p.Type != "variable_declarator" || p.ChildByField("value") != v:
		return false
	}
	name := p.ChildByField("name")
	switch name.Type {
	case "object_pattern":
		return r.take(p)
	case "identifier":
		refs, private := a.referencesTo(name)
		for _, ref := range refs {
			m := ref.Parent
			if m != nil && m.Type == "variable_declarator" && m.ChildByField("value") == ref && m.ChildByField("name").Type == "object_pattern" {
				if !r.take(m) {
					return false
				}
				continue
			}
			if m == nil || m.Type != "member_expression" || m.ChildByField("object") != ref {
				return false
			}
			r.read(m)
		}
		return private
	}
	return false
}

// patternKeys are the names an object pattern takes; ok is false when it may take others.
func patternKeys(pattern *tsfront.Node) (names []string, ok bool) {
	ok = true
	for _, c := range pattern.NamedChildren() {
		switch {
		case c.Type == "comment":
		case c.Type == "shorthand_property_identifier_pattern":
			names = append(names, c.Text())
		case c.Type == "pair_pattern" && c.ChildByField("key").Type == "property_identifier":
			names = append(names, c.ChildByField("key").Text())
		default:
			ok = false
		}
	}
	return names, ok
}

func (r *loaderReading) read(member *tsfront.Node) {
	r.names = append(r.names, member.ChildByField("property").Text())
	r.reads = append(r.reads, loaderRead{member, r.sees})
}

// take reads what a declarator's pattern names; false means it may take more.
func (r *loaderReading) take(declarator *tsfront.Node) bool {
	names, ok := patternKeys(declarator.ChildByField("name"))
	r.names = append(r.names, names...)
	r.reads = append(r.reads, loaderRead{declarator, r.sees})
	return ok
}

// onlyDefault says a loader typed to yield `default` is read for nothing else.
func (r *loaderReading) onlyDefault() bool {
	return len(r.names) > 0 && !slices.ContainsFunc(r.names, func(n string) bool { return n != "default" })
}

// parameterUse follows a loader passed to a function whose parameter is typed for it.
func (a *Analyzer) parameterUse(arrow *tsfront.Node, r *loaderReading) bool {
	list := arrow.Parent
	if list == nil || list.Type != "arguments" || list.Parent.Type != "call_expression" {
		return false
	}
	callee := list.Parent.ChildByField("function")
	if callee == nil || callee.Type != "identifier" {
		return false
	}
	b := a.P.Reference(callee)
	if b == nil || b.Decl == nil || !a.P.IsAppFile(b.File.Path) {
		return false
	}
	fn := declFunction(b.Decl)
	if fn == nil || fn.ChildByField("parameters") == nil {
		return false
	}
	var params []*tsfront.Node
	for _, p := range fn.ChildByField("parameters").NamedChildren() {
		if pattern := p.ChildByField("pattern"); pattern != nil && pattern.Type != "this" {
			params = append(params, p)
		}
	}
	args := arguments(list.Parent)
	i := slices.Index(args, arrow)
	if i < 0 || i >= len(params) || slices.ContainsFunc(args[:i], isSpread) || b.Overloaded || usesArguments(fn) {
		return false
	}
	name := params[i].ChildByField("pattern")
	if name == nil || name.Type != "identifier" || !a.P.LoadsDefaultOnly(params[i].ChildByField("type")) {
		return false
	}
	r.sees = readsOthers
	if params[i].ChildByField("value") == nil && a.onlyLoadsPassed(b, params[i], i) {
		r.sees = readsLoads
	}
	refs, _ := a.referencesTo(name)
	for _, ref := range refs {
		if !a.calledLoader(ref, r) {
			return false
		}
	}
	return r.onlyDefault()
}

func isSpread(n *tsfront.Node) bool { return n.Type == "spread_element" }

func usesArguments(fn *tsfront.Node) bool {
	found := false
	fn.Walk(func(n *tsfront.Node) bool {
		found = found || n.Type == "identifier" && n.Text() == "arguments"
		return !found
	})
	return found
}

// onlyLoadsPassed says every call of b passes a `() => import()` as argument i, and b is only called.
func (a *Analyzer) onlyLoadsPassed(b *tsfront.Binding, param *tsfront.Node, i int) bool {
	if known, ok := a.argLoaders[param]; ok {
		return known
	}
	only := !a.handedOut(b)
	for _, ref := range a.P.ReferencesOf(b, a.files) {
		p := ref.Parent
		if p == nil || p.Type == "import_clause" || p.Type == "export_statement" {
			continue
		}
		if p.Type != "call_expression" || p.ChildByField("function") != ref {
			only = false
			break
		}
		args := arguments(p)
		if slices.ContainsFunc(args, isSpread) || i < len(args) && !a.yieldsLoad(args[i]) {
			only = false
			break
		}
	}
	if a.argLoaders == nil {
		a.argLoaders = map[*tsfront.Node]bool{}
	}
	a.argLoaders[param] = only
	return only
}

// handedOut says a module exporting b is used as a value, so b may be called out of sight.
func (a *Analyzer) handedOut(b *tsfront.Binding) bool {
	out := false
	for _, f := range a.files {
		f.Root.Walk(func(n *tsfront.Node) bool {
			spec, ok := tsfront.LoadedSpecifier(n)
			ok = ok && !tsfront.LoadFollowed(n)
			from := n.File
			if a.namespaceValue(n) {
				ns := a.P.Reference(n)
				spec, from, ok = ns.Import.Specifier, ns.File, true
			}
			if ok {
				if path := a.P.Resolve(from.Path, spec); path != "" && a.P.IsAppFile(path) {
					out = out || a.exports(a.P.Load(path), b, map[*tsfront.File]bool{})
				}
			}
			return !out
		})
	}
	return out
}

func (a *Analyzer) exports(f *tsfront.File, b *tsfront.Binding, seen map[*tsfront.File]bool) bool {
	if f == nil || seen[f] {
		return false
	}
	seen[f] = true
	for _, name := range f.ExportNames() {
		if x := a.P.Ultimate(a.P.ExportOf(f, name)); x != nil && x.Node == b.Node {
			return true
		}
	}
	for _, star := range f.StarSources() {
		if path := a.P.Resolve(f.Path, star); path != "" && a.exports(a.P.Load(path), b, seen) {
			return true
		}
	}
	return false
}

// propertyUse follows a loader held in a property typed for it, through every call of that property.
func (a *Analyzer) propertyUse(arrow *tsfront.Node, r *loaderReading) bool {
	pair := arrow.Parent
	if pair == nil || pair.Type != "pair" || pair.ChildByField("value") != arrow {
		return false
	}
	key, computed := propName(pair)
	if computed || !a.P.LoadsDefaultOnly(a.P.ContextualMember(pair.Parent, key)) || !a.holderStays(pair.Parent, key) {
		return false
	}
	r.sees = readsOthers
	if a.onlyLoadsHeld(key) {
		r.sees = readsLoads
	}
	ok := true
	for _, f := range a.files {
		f.Root.Walk(func(n *tsfront.Node) bool {
			switch n.Type {
			case "member_expression":
				if p := n.ChildByField("property"); p != nil && p.Text() == key {
					ok = ok && a.calledLoader(n, r)
				}
			case "subscript_expression":
				if at, literal := a.P.LiteralKey(n.ChildByField("index")); literal && at == key {
					ok = ok && a.calledLoader(n, r)
				}
			case "shorthand_property_identifier_pattern":
				ok = ok && n.Text() != key
			case "pair_pattern":
				taken, literal := a.P.LiteralKey(n.ChildByField("key"))
				ok = ok && literal && taken != key
			}
			return ok
		})
	}
	return ok && r.onlyDefault()
}

// onlyLoadsHeld says every property written with this name holds a `() => import()` or a plain value.
func (a *Analyzer) onlyLoadsHeld(key string) bool {
	if known, ok := a.keyLoaders[key]; ok {
		return known
	}
	only := true
	for _, f := range a.files {
		f.Root.Walk(func(n *tsfront.Node) bool {
			switch n.Type {
			case "pair", "public_field_definition":
				at := n.ChildByField("key")
				if n.Type != "pair" {
					at = n.ChildByField("name")
				}
				name, literal := a.P.LiteralKey(at)
				v := n.ChildByField("value")
				if literal && name != key || v == nil && at.Type != "property_identifier" {
					break
				}
				if v == nil {
					only = false
					break
				}
				v = tsfront.Unwrapped(v)
				only = only && (v.Type == "object" || v.Type == "array" || plainLiteral(v) || a.yieldsLoad(v))
			case "method_definition":
				only = only && memberNameOf(n) != key
			case "shorthand_property_identifier":
				only = only && n.Text() != key
			case "required_parameter", "optional_parameter":
				pattern := n.ChildByField("pattern")
				held := n.HasChildOfType("accessibility_modifier") || n.HasChildOfType("readonly") || n.HasChildOfType("override_modifier")
				only = only && !(held && pattern != nil && pattern.Text() == key)
			}
			return only
		})
	}
	if a.keyLoaders == nil {
		a.keyLoaders = map[string]bool{}
	}
	a.keyLoaders[key] = only
	return only
}

// holderStays says the object holding the loader sits in a const table that is only indexed, tested and called.
func (a *Analyzer) holderStays(object *tsfront.Node, key string) bool {
	v, level := object, 0
	for p := v.Parent; p != nil; p = v.Parent {
		switch p.Type {
		case "pair", "array":
			level++
		case "object", "parenthesized_expression", "satisfies_expression", "as_expression":
		default:
			name := p.ChildByField("name")
			if p.Type != "variable_declarator" || name == nil || name.Type != "identifier" || !topLevel(p) || !a.tableValues(v) {
				return false
			}
			refs, ok := a.tableReferences(name)
			for _, ref := range refs {
				ok = ok && a.staysIn(ref, level, key, 0)
			}
			return ok
		}
		v = p
	}
	return false
}

func topLevel(declarator *tsfront.Node) bool {
	d := declarator.Parent.Parent
	if d != nil && d.Type == "export_statement" {
		d = d.Parent
	}
	return d != nil && d.Type == "program"
}

// tableReferences are the uses of a top-level const, in every file when it is exported.
func (a *Analyzer) tableReferences(name *tsfront.Node) ([]*tsfront.Node, bool) {
	refs, private := a.referencesTo(name)
	if private {
		return refs, true
	}
	b := a.P.Ultimate(a.P.ExportOf(name.File, name.Text()))
	if len(refs) > 0 {
		b = a.P.Reference(refs[0])
	}
	if b == nil || b.Node != name || a.handedOut(b) {
		return nil, false
	}
	return append(refs, a.P.ReferencesOf(b, a.files)...), true
}

// staysIn follows x, `level` accesses above the object holding the loader.
func (a *Analyzer) staysIn(x *tsfront.Node, level int, key string, depth int) bool {
	for x.Parent != nil && (x.Parent.Type == "parenthesized_expression" || x.Parent.Type == "non_null_expression") {
		x = x.Parent
	}
	p := x.Parent
	if p == nil || depth > 8 {
		return false
	}
	switch p.Type {
	case "import_clause", "import_specifier", "export_specifier", "export_statement", "if_statement":
		return true
	case "unary_expression":
		return p.FirstChildOfType("!") != nil || p.FirstChildOfType("typeof") != nil
	case "binary_expression":
		for _, op := range []string{"===", "!==", "==", "!=", "in"} {
			if p.FirstChildOfType(op) != nil {
				return true
			}
		}
	case "ternary_expression":
		return p.ChildByField("condition") == x
	case "member_expression", "subscript_expression":
		if p.ChildByField("object") != x {
			return p.Type == "subscript_expression"
		}
		if level > 0 {
			return a.staysIn(p, level-1, key, depth)
		}
		at := p.ChildByField("property")
		if p.Type == "subscript_expression" {
			at = p.ChildByField("index")
		}
		name, literal := a.P.LiteralKey(at)
		called := p.Parent != nil && p.Parent.Type == "call_expression" && p.Parent.ChildByField("function") == p
		// Another method could hand the object back.
		return literal && (name == key) == called
	case "variable_declarator":
		name := p.ChildByField("name")
		if p.ChildByField("value") != x || name == nil || name.Type != "identifier" {
			return false
		}
		refs, private := a.referencesTo(name)
		for _, ref := range refs {
			private = private && a.staysIn(ref, level, key, depth+1)
		}
		return private
	}
	return false
}
