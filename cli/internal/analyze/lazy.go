package analyze

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/elaous/cloudgear/cli/internal/analyze/tsfront"
)

// reached is code to trace and declarations to count.
type reached struct{ code, decls []*tsfront.Node }

func (r *reached) add(more reached) {
	r.code, r.decls = append(r.code, more.code...), append(r.decls, more.decls...)
}

// loaded is what loading a module adds.
type loaded struct {
	reached
	// values are not functions: all their methods count.
	values reached
	// whole means every export counts, methods included.
	whole bool
}

// loadedFile is the app file a load names, when something in it can reach a resource.
func (a *Analyzer) loadedFile(from *tsfront.File, spec string) *tsfront.File {
	path := a.P.Resolve(from.Path, spec)
	if path == "" || !a.P.IsAppFile(path) {
		return nil
	}
	f := a.P.Load(path)
	if f == nil || !a.P.MayReach(f, "@cloudgear/") {
		return nil
	}
	return f
}

// loadedBy is what a `load` call or a use of its module runs beyond what references reach.
func (a *Analyzer) loadedBy(n *tsfront.Node) (loaded, error) {
	var out loaded
	if err := a.exportedValue(n, &out); err != nil {
		return out, err
	}
	if spec, ok := tsfront.LoadedSpecifier(n); ok {
		if f := a.loadedFile(n.File, spec); f != nil {
			out.code = append(out.code, a.loadTime(f)...)
			if !tsfront.LoadFollowed(n) {
				if names, ok := a.narrowed(n); ok {
					return out, a.namedExports(f, n, names, &out)
				}
				out.whole = true
				return out, a.everyExport(f, n, map[*tsfront.File]bool{}, &out.reached)
			}
		}
		return out, nil
	}
	if n.Type != "identifier" && n.Type != "shorthand_property_identifier" {
		return out, nil
	}
	b := a.P.RawReference(n)
	if b == nil || !b.Lazy {
		return out, nil
	}
	f := a.loadedFile(b.File, b.Import.Specifier)
	if f == nil {
		return out, nil
	}
	out.code = append(out.code, a.loadTime(f)...)
	if b.Import.Imported == "*" && a.namespaceValue(n) {
		out.whole = true
		return out, a.everyExport(f, n, map[*tsfront.File]bool{}, &out.reached)
	}
	return out, nil
}

// exportedValue adds a value taken from a module whose uses cannot be followed member by member.
func (a *Analyzer) exportedValue(n *tsfront.Node, out *loaded) error {
	use, lazy := n, false
	var b *tsfront.Binding
	switch n.Type {
	case "identifier", "shorthand_property_identifier":
		raw := a.P.RawReference(n)
		b, lazy = a.P.Ultimate(raw), raw != nil && raw.Lazy
	case "property_identifier":
		p := n.Parent
		if p == nil || p.Type != "member_expression" || p.ChildByField("property") != n {
			return nil
		}
		use = p
		b, lazy = a.P.Ultimate(a.P.Member(p)), a.lazyModule(p.ChildByField("object"))
	}
	if b == nil || plainFunction(b) || b.Kind != "default" && !lazy {
		return nil
	}
	switch b.Kind {
	case "default":
		if b.Init != nil && a.declares(b.Init) || plainMember(b.Init, use) {
			return nil
		}
	case "class", "const", "let", "var":
		if a.isStore(b.Decl) || a.followed(use, 0) {
			return nil
		}
	default:
		return nil
	}
	return a.bindingValue(b, n, map[*tsfront.File]bool{}, &out.values)
}

func (a *Analyzer) lazyModule(n *tsfront.Node) bool {
	if tsfront.LoadsModule(n) {
		return true
	}
	if n == nil || n.Type != "identifier" {
		return false
	}
	b := a.P.RawReference(n)
	return b != nil && b.Lazy
}

// isStore says decl declares a resource, whose uses are counted by operation.
func (a *Analyzer) isStore(decl *tsfront.Node) bool {
	return a.stores[decl] != nil || a.buses[decl] != nil || a.caches[decl] != nil || a.tables[decl] != nil || a.mailers[decl] != nil || a.secretStores[decl] != nil
}

// followed says every use of a value is a member whose declaration is known.
func (a *Analyzer) followed(v *tsfront.Node, depth int) bool {
	for v.Parent != nil && (v.Parent.Type == "parenthesized_expression" || v.Parent.Type == "non_null_expression") {
		v = v.Parent
	}
	p := v.Parent
	if p == nil || depth > 8 {
		return false
	}
	switch p.Type {
	case "new_expression":
		return p.ChildByField("constructor") == v
	case "binary_expression":
		return instanceofTarget(v)
	case "extends_clause", "class_heritage":
		return true
	case "variable_declarator":
		name := p.ChildByField("name")
		if name == nil || name.Type != "identifier" || p.ChildByField("value") != v {
			return false
		}
		refs, private := a.referencesTo(name)
		for _, ref := range refs {
			private = private && a.followed(ref, depth+1)
		}
		return private
	case "member_expression":
		m := a.P.MemberNode(p)
		if p.ChildByField("object") != v || m == nil {
			return false
		}
		if value := m.ChildByField("value"); m.Type == "pair" && value != nil && plainLiteral(value) {
			return true
		}
		called := p.Parent != nil && p.Parent.Type == "call_expression" && p.Parent.ChildByField("function") == p
		return called || declFunction(m) != nil || a.followed(p, depth+1)
	}
	return false
}

// plainMember says use reads a member an object literal gives a plain value.
func plainMember(object, use *tsfront.Node) bool {
	object = tsfront.Unwrapped(object)
	p := use.Parent
	if object == nil || object.Type != "object" || p == nil || p.Type != "member_expression" || p.ChildByField("object") != use {
		return false
	}
	found := false
	for _, c := range object.NamedChildren() {
		if c.Type == "comment" {
			continue
		}
		name, computed := propName(c)
		if computed || c.Type == "spread_element" {
			return false
		}
		if name == p.ChildByField("property").Text() {
			found = c.Type == "pair" && plainLiteral(c.ChildByField("value"))
		}
	}
	return found
}

// plainFunction says b holds a function and nothing else.
func plainFunction(b *tsfront.Binding) bool {
	if b == nil {
		return false
	}
	switch b.Kind {
	case "function":
		return true
	case "const":
		return b.Init != nil && isFunction(tsfront.Unwrapped(b.Init))
	case "default":
		if b.Init != nil {
			return isFunction(tsfront.Unwrapped(b.Init))
		}
		return isFunction(b.Decl)
	}
	return false
}

func isFunction(n *tsfront.Node) bool {
	switch n.Type {
	case "function_declaration", "generator_function_declaration", "arrow_function", "function_expression", "generator_function":
		return true
	}
	return false
}

// laterValues are the values a variable gets other than by a plain initializer.
func (a *Analyzer) laterValues(b *tsfront.Binding) []*tsfront.Node {
	if b.Decl == nil || b.Decl.Type != "variable_declarator" {
		return nil
	}
	var out []*tsfront.Node
	if v := b.Decl.ChildByField("value"); v != nil && !plainDeclarator(b.Decl) {
		out = append(out, v)
	}
	if b.Kind == "const" {
		return out
	}
	b.File.Root.Walk(func(n *tsfront.Node) bool {
		if n.Type == "assignment_expression" || n.Type == "augmented_assignment_expression" {
			if left := n.ChildByField("left"); left != nil && left.Type == "identifier" {
				if to := a.P.RawReference(left); to != nil && to.Node == b.Node {
					out = append(out, n.ChildByField("right"))
				}
			}
		}
		return true
	})
	return out
}

// declarationClasses have no method that reads or writes data.
var declarationClasses = []string{"FunctionRouter", "CDN", "Cert", "DNS"}

var promiseMethods = []string{"then", "catch", "finally"}

func called(n *tsfront.Node) bool {
	p := n.Parent
	return p != nil && p.Type == "call_expression" && p.ChildByField("function") == n
}

func propertyText(member *tsfront.Node) string {
	if p := member.ChildByField("property"); p != nil {
		return p.Text()
	}
	return ""
}

// dispatchMethods run a route's handler in process.
var dispatchMethods = []string{"fetch", "fetchVia", "invoke"}

// dispatches says n calls a router method that runs route handlers.
func (a *Analyzer) dispatches(n *tsfront.Node) bool {
	dispatch := false
	for depth := 0; n != nil && depth < 64; depth++ {
		n = tsfront.Unwrapped(n)
		switch n.Type {
		case "new_expression":
			id := a.P.NewIdentity(n)
			return dispatch && id != nil && id.Name == "FunctionRouter"
		case "call_expression":
			n = n.ChildByField("function")
		case "member_expression", "subscript_expression":
			name := propertyText(n)
			if n.Type == "subscript_expression" {
				name, _ = a.P.LiteralKey(n.ChildByField("index"))
			}
			dispatch = dispatch || slices.Contains(dispatchMethods, name)
			n = n.ChildByField("object")
		case "identifier":
			b := a.P.Reference(n)
			if b == nil {
				return false
			}
			n = b.Init
		default:
			return false
		}
	}
	return false
}

// inert says a constructor argument is data that cannot run code of the app.
func (a *Analyzer) inert(v *tsfront.Node, seen map[*tsfront.Node]bool) bool {
	v = tsfront.Unwrapped(v)
	if v == nil {
		return false
	}
	switch v.Type {
	case "string", "number", "true", "false", "null", "undefined", "comment":
		return true
	case "template_string", "array", "template_substitution":
		return !slices.ContainsFunc(v.NamedChildren(), func(c *tsfront.Node) bool {
			return c.Type != "string_fragment" && c.Type != "escape_sequence" && !a.inert(c, seen)
		})
	case "object":
		return !slices.ContainsFunc(v.NamedChildren(), func(c *tsfront.Node) bool {
			switch c.Type {
			case "comment":
				return false
			case "pair":
				key, computed := propName(c)
				return computed || key == "driver" || !a.inert(c.ChildByField("value"), seen)
			case "shorthand_property_identifier":
				return c.Text() == "driver" || !a.inert(c, seen)
			}
			return true
		})
	case "identifier", "shorthand_property_identifier":
		b := a.P.Ultimate(a.P.Reference(v))
		if b == nil || b.Kind != "const" || b.Init == nil || len(a.laterValues(b)) > 0 || seen[b.Init] {
			return false
		}
		seen[b.Init] = true
		defer delete(seen, b.Init)
		return a.inert(b.Init, seen)
	case "new_expression":
		id := a.P.NewIdentity(v)
		return id != nil && strings.HasPrefix(id.Package, "@cloudgear/") && a.inertArguments(v, seen)
	case "member_expression", "subscript_expression":
		_, ok := envName(v)
		return ok
	case "binary_expression":
		// Both sides: generate resolves a default without reading the side it does not take.
		operator := v.FirstChildOfType("??") != nil || v.FirstChildOfType("||") != nil || v.FirstChildOfType("+") != nil
		return operator && a.inert(v.ChildByField("left"), seen) && a.inert(v.ChildByField("right"), seen)
	case "call_expression":
		if _, bad, ok := a.envReference(v); ok || bad != "" {
			return true
		}
		ref, err := a.refOf(v)
		return err == nil && ref != nil
	}
	return false
}

func (a *Analyzer) inertArguments(created *tsfront.Node, seen map[*tsfront.Node]bool) bool {
	args := created.ChildByField("arguments")
	return args == nil || !slices.ContainsFunc(args.NamedChildren(), func(v *tsfront.Node) bool { return !a.inert(v, seen) })
}

// offLambda says n sits in a branch that a Lambda never takes.
func (a *Analyzer) offLambda(n *tsfront.Node) bool {
	for p := n.Parent; p != nil; n, p = p, p.Parent {
		if p.Type != "if_statement" {
			continue
		}
		condition := tsfront.Unwrapped(p.ChildByField("condition"))
		switch n.Type {
		case "else_clause":
			if a.trueInLambda(condition, 0) {
				return true
			}
		default:
			if n != p.ChildByField("condition") && a.falseInLambda(condition, 0) {
				return true
			}
		}
	}
	return false
}

const lambdaName = "process.env.AWS_LAMBDA_FUNCTION_NAME"

// trueInLambda says the condition tests that the function name is set, perhaps through a const.
func (a *Analyzer) trueInLambda(condition *tsfront.Node, depth int) bool {
	condition = tsfront.Unwrapped(condition)
	switch text := condition.Text(); {
	case text == lambdaName || text == "!!"+lambdaName || text == "Boolean("+lambdaName+")":
		return true
	case condition.Type == "identifier" && depth < 8:
		b := a.P.Reference(condition)
		return b != nil && b.Kind == "const" && b.Init != nil && a.trueInLambda(b.Init, depth+1)
	}
	return false
}

func (a *Analyzer) falseInLambda(condition *tsfront.Node, depth int) bool {
	condition = tsfront.Unwrapped(condition)
	text := condition.Text()
	switch {
	case text == "import.meta.main" || text == "require.main === module" || text == lambdaName+" === undefined":
		return true
	case condition.Type == "identifier" && depth < 8:
		b := a.P.Reference(condition)
		return b != nil && b.Kind == "const" && b.Init != nil && a.falseInLambda(b.Init, depth+1)
	case condition.Type == "unary_expression" && condition.FirstChildOfType("!") != nil:
		return a.trueInLambda(condition.ChildByField("argument"), depth)
	case condition.Type != "binary_expression":
		return false
	case condition.FirstChildOfType("===") != nil:
		// A bundle run by Lambda is not the script node was started with.
		return strings.Contains(text, "process.argv[1]") && strings.Contains(text, "import.meta.url")
	}
	return condition.FirstChildOfType("&&") != nil &&
		(a.falseInLambda(condition.ChildByField("left"), depth) || a.falseInLambda(condition.ChildByField("right"), depth))
}

// declares says n only sets up infrastructure: a `new` of a cloudgear class or a call on a declaration.
func (a *Analyzer) declares(n *tsfront.Node) bool {
	if n.Type == "expression_statement" && len(n.NamedChildren()) == 1 {
		n = n.NamedChildren()[0]
	}
	method := ""
	call := n
	for depth, chained := 0, false; n != nil && depth < 64; depth++ {
		n = tsfront.Unwrapped(n)
		switch n.Type {
		case "new_expression":
			id := a.P.NewIdentity(n)
			if id == nil || !strings.HasPrefix(id.Package, "@cloudgear/") {
				return false
			}
			return !chained || method == "on" || slices.Contains(declarationClasses, id.Name) &&
				(id.Name == "FunctionRouter" && (!a.dispatches(call) || a.offLambda(call)) || id.Name != "FunctionRouter" && a.inertArguments(n, map[*tsfront.Node]bool{}))
		case "call_expression":
			n = n.ChildByField("function")
		case "member_expression":
			// A property or a promise handler leads away from the declaration.
			if !called(n) || slices.Contains(promiseMethods, propertyText(n)) {
				return false
			}
			if p := n.ChildByField("property"); p != nil && method == "" {
				method = p.Text()
			}
			chained = true
			n = n.ChildByField("object")
		case "identifier":
			b := a.P.Reference(n)
			if !chained || b == nil || b.Init == nil || len(a.laterValues(b)) > 0 {
				return false
			}
			n = b.Init
		default:
			return false
		}
	}
	return false
}

// loadTime is the code that runs when f and its static imports are first loaded.
func (a *Analyzer) loadTime(f *tsfront.File) []*tsfront.Node {
	if code, ok := a.loadTimes[f]; ok {
		return code
	}
	var out []*tsfront.Node
	seen := map[*tsfront.File]bool{}
	var visit func(f *tsfront.File)
	visit = func(f *tsfront.File) {
		if f == nil || seen[f] {
			return
		}
		seen[f] = true
		for _, c := range f.Root.Children {
			source, ok := c.ChildByField("source").StringValue()
			if !ok || c.FirstChildOfType("type") != nil {
				continue
			}
			if path := a.P.Resolve(f.Path, source); path != "" && a.P.IsAppFile(path) {
				visit(a.P.Load(path))
			}
		}
		for _, c := range f.Root.Children {
			runsOnLoad(c, &out)
		}
	}
	visit(f)
	var pruned []*tsfront.Node
	for _, n := range out {
		pruned = append(pruned, a.prune(n)...)
	}
	out = pruned
	if a.loadTimes == nil {
		a.loadTimes = map[*tsfront.File][]*tsfront.Node{}
	}
	a.loadTimes[f] = out
	return out
}

// skippedCall returns what a module-level declaration call still runs.
// Deciding by node keeps grants independent of trace order.
func (a *Analyzer) skippedCall(n *tsfront.Node) ([]*tsfront.Node, bool) {
	if work, ok := a.skipped[n]; ok {
		return work, true
	}
	if n.Type != "call_expression" || insideFunction(n) || !a.declares(n) {
		return nil, false
	}
	a.skip(n)
	return a.skipped[n], true
}

func (a *Analyzer) skip(call *tsfront.Node) {
	if a.skipped == nil {
		a.skipped = map[*tsfront.Node][]*tsfront.Node{}
	}
	a.skipped[call] = a.prune(call)
}

func insideFunction(n *tsfront.Node) bool {
	for p := n.Parent; p != nil; p = p.Parent {
		if isFunction(p) || p.Type == "method_definition" {
			return true
		}
	}
	return false
}

// prune returns the load-time code of n, marking the declarations inside it to be skipped.
func (a *Analyzer) prune(n *tsfront.Node) []*tsfront.Node {
	if a.declares(n) {
		var out []*tsfront.Node
		for _, work := range a.argumentWork(n) {
			out = append(out, a.prune(work)...)
		}
		return out
	}
	n.Walk(func(c *tsfront.Node) bool {
		if c.Type != "call_expression" || !a.declares(c) {
			return !isFunction(c)
		}
		a.skip(c)
		return false
	})
	return []*tsfront.Node{n}
}

// registers says the arguments along n's chain are kept for later, not run now.
func (a *Analyzer) registers(n *tsfront.Node) bool {
	chained := false
	for depth := 0; n != nil && depth < 64; depth++ {
		n = tsfront.Unwrapped(n)
		switch n.Type {
		case "new_expression":
			id := a.P.NewIdentity(n)
			return !chained || id == nil || !slices.Contains([]string{"CDN", "Cert", "DNS"}, id.Name)
		case "expression_statement":
			if len(n.NamedChildren()) != 1 {
				return true
			}
			n = n.NamedChildren()[0]
		case "call_expression":
			n = n.ChildByField("function")
		case "member_expression":
			chained = true
			n = n.ChildByField("object")
		case "identifier":
			b := a.P.Reference(n)
			if b == nil || b.Init == nil {
				return true
			}
			n = b.Init
		default:
			return true
		}
	}
	return true
}

// runsValue says passing c to a call may run code that c holds.
func (a *Analyzer) runsValue(c *tsfront.Node) bool {
	var b *tsfront.Binding
	switch c.Type {
	case "identifier", "shorthand_property_identifier":
		b = a.P.Ultimate(a.P.Reference(c))
	case "member_expression":
		return true
	default:
		return isFunction(c)
	}
	return b != nil
}

// argumentWork is what the arguments along a declaration's chain can run.
func (a *Analyzer) argumentWork(n *tsfront.Node) []*tsfront.Node {
	var out []*tsfront.Node
	a.collectWork(n, a.registers(n), map[*tsfront.Node]bool{}, &out)
	return out
}

func (a *Analyzer) collectWork(n *tsfront.Node, registers bool, followed map[*tsfront.Node]bool, out *[]*tsfront.Node) {
	if a.handedOver == nil {
		a.handedOver = map[*tsfront.Node]bool{}
	}
	for n != nil {
		if args := n.ChildByField("arguments"); args != nil {
			args.Walk(func(c *tsfront.Node) bool {
				runs := c.Type == "call_expression" || c.Type == "new_expression" || !registers && a.runsValue(c)
				if runs {
					*out = append(*out, c)
					if !registers && c.Type != "call_expression" {
						a.handedOver[c] = true
					}
				}
				if !runs {
					a.namedWork(c, followed, out)
				}
				return !runs && !isFunction(c)
			})
		}
		switch n.Type {
		case "call_expression":
			n = n.ChildByField("function")
		case "member_expression":
			n = n.ChildByField("object")
		case "identifier":
			// The constructor's arguments are read by whatever uses the declaration.
			b := a.P.Reference(n)
			if b == nil || b.Init == nil || followed[b.Init] || tsfront.Unwrapped(b.Init).Type != "new_expression" {
				return
			}
			followed[b.Init] = true
			registers, n = true, tsfront.Unwrapped(b.Init)
		case "expression_statement", "parenthesized_expression":
			children := n.NamedChildren()
			if len(children) != 1 {
				return
			}
			n = children[0]
		default:
			return
		}
	}
}

// namedWork follows an argument naming a const built by a call or a declaration.
func (a *Analyzer) namedWork(c *tsfront.Node, followed map[*tsfront.Node]bool, out *[]*tsfront.Node) {
	if c.Type != "identifier" && c.Type != "shorthand_property_identifier" {
		return
	}
	b := a.P.Reference(c)
	if b == nil || b.Init == nil || followed[b.Init] {
		return
	}
	followed[b.Init] = true
	switch value := tsfront.Unwrapped(b.Init); {
	case value.Type == "call_expression":
		*out = append(*out, value)
	case value.Type == "new_expression" && a.declares(value):
		a.collectWork(value, true, followed, out)
	}
}

// runsOnLoad collects the parts of a top-level statement that do not wait for a call.
func runsOnLoad(n *tsfront.Node, out *[]*tsfront.Node) {
	switch n.Type {
	case "function_declaration", "generator_function_declaration", "arrow_function", "function_expression", "generator_function", "method_definition",
		"import_statement", "interface_declaration", "type_alias_declaration", "ambient_declaration", "function_signature", "export_clause",
		"identifier", "property_identifier", "shorthand_property_identifier", "string", "number", "comment":
	case "export_statement":
		if n.FirstChildOfType("=") != nil {
			*out = append(*out, n)
			return
		}
		for _, c := range n.NamedChildren() {
			runsOnLoad(c, out)
		}
	case "variable_declarator":
		v, name := n.ChildByField("value"), n.ChildByField("name")
		switch {
		case v == nil:
		case name != nil && name.Type != "identifier":
			// What a pattern takes out cannot be followed.
			*out = append(*out, v)
		default:
			runsOnLoad(v, out)
		}
	case "if_statement", "else_clause", "statement_block",
		"lexical_declaration", "variable_declaration", "object", "array", "pair", "parenthesized_expression", "as_expression", "satisfies_expression":
		for _, c := range n.NamedChildren() {
			runsOnLoad(c, out)
		}
	case "class_declaration", "abstract_class_declaration", "class":
		for _, c := range n.NamedChildren() {
			switch c.Type {
			case "class_heritage", "decorator":
				*out = append(*out, c)
			case "class_body":
				for _, m := range c.NamedChildren() {
					switch {
					case m.Type == "class_static_block":
						*out = append(*out, m)
					case m.Type == "public_field_definition" && m.FirstChildOfType("static") != nil:
						if v := m.ChildByField("value"); v != nil {
							runsOnLoad(v, out)
						}
					}
				}
			}
		}
	default:
		*out = append(*out, n)
	}
}

// everyExport counts all a module hands out, for a value whose uses cannot be followed.
func (a *Analyzer) everyExport(f *tsfront.File, at *tsfront.Node, seen map[*tsfront.File]bool, out *reached) error {
	if f == nil || seen[f] || !a.P.IsAppFile(f.Path) {
		return nil
	}
	seen[f] = true
	for _, name := range f.ExportNames() {
		if err := a.oneExport(f, name, at, seen, out); err != nil {
			return err
		}
	}
	for _, star := range f.StarSources() {
		if path := a.P.Resolve(f.Path, star); path != "" {
			if err := a.everyExport(a.P.Load(path), at, seen, out); err != nil {
				return err
			}
		}
	}
	return nil
}

// namedExports counts the exports a loader's consumers read.
func (a *Analyzer) namedExports(f *tsfront.File, at *tsfront.Node, names []string, out *loaded) error {
	for _, name := range names {
		x := a.P.ExportOf(f, name)
		if x == nil {
			continue
		}
		var one reached
		if err := a.oneExport(f, name, at, map[*tsfront.File]bool{f: true}, &one); err != nil {
			return err
		}
		if plainFunction(a.P.Ultimate(x)) {
			out.add(one)
		} else {
			out.values.add(one)
		}
	}
	return nil
}

func (a *Analyzer) oneExport(f *tsfront.File, name string, at *tsfront.Node, seen map[*tsfront.File]bool, out *reached) error {
	return a.bindingValue(a.P.Ultimate(a.P.ExportOf(f, name)), at, seen, out)
}

// bindingValue counts what holding the value of b can reach.
func (a *Analyzer) bindingValue(b *tsfront.Binding, at *tsfront.Node, seen map[*tsfront.File]bool, out *reached) error {
	cannotRead := func() error {
		return unsupported("an export of a lazily imported module that cannot be read (%s)", a.where(at))
	}
	switch {
	case b == nil:
		return cannotRead()
	case b.Kind == "import":
		path := a.P.Resolve(b.File.Path, b.Import.Specifier)
		if path == "" {
			if !a.P.LeavesApp(b) && !a.P.IsDataFile(b.File.Path, b.Import.Specifier) {
				return cannotRead()
			}
			return nil
		}
		if err := a.everyExport(a.P.Load(path), at, seen, out); err != nil {
			return err
		}
	case b.Kind == "default":
		if b.Init != nil {
			out.code = append(out.code, b.Init)
		} else {
			out.code = append(out.code, b.Decl)
		}
	default:
		out.decls = append(out.decls, a.bindingDecls(b)...)
		out.code = append(out.code, a.laterValues(b)...)
		if b.Kind == "class" {
			if body := b.Decl.ChildByField("body"); body != nil {
				for _, m := range body.Children {
					if m.Type == "method_definition" && memberNameOf(m) != "constructor" {
						out.decls = append(out.decls, m)
					}
				}
			}
		}
	}
	return nil
}

// requiredSpecifiers are loaded into the program but not checked for bundling.
func requiredSpecifiers(f *tsfront.File) []string {
	var out []string
	f.Root.Walk(func(n *tsfront.Node) bool {
		if n.Type == "call_expression" && tsfront.IsRequire(tsfront.Unwrapped(n.ChildByField("function"))) {
			if spec, ok := tsfront.LoadedSpecifier(n); ok {
				out = append(out, spec)
			}
		}
		return true
	})
	return out
}

// unreadScripts warns about required CommonJS files, which are not analyzed.
func (a *Analyzer) unreadScripts() []string {
	var out []string
	for _, f := range a.program {
		for _, spec := range requiredSpecifiers(f) {
			if a.appScript(f.Path, spec) {
				out = addUnique(out, fmt.Sprintf(`%s: require("%s") is not analyzed; any permission it needs is missing`, a.rel(f.Path), spec))
			}
		}
	}
	return out
}

// appScript says spec is a relative path to a .cjs file of the app, which Resolve does not follow.
func (a *Analyzer) appScript(from, spec string) bool {
	if !strings.HasPrefix(spec, ".") || !strings.HasSuffix(spec, ".cjs") {
		return false
	}
	target := filepath.Join(filepath.Dir(from), spec)
	info, err := os.Stat(target)
	return err == nil && !info.IsDir() && a.P.IsAppFile(target)
}
