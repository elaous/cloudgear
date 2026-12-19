package tsfront

import (
	"io/fs"
	"os"
	"path/filepath"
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
	case "identifier":
		b := p.Reference(e)
		if b == nil || b.Decl == nil {
			return false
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
		return p.libraryType(annotatedType(b.Decl)) && !p.narrowed(b)
	case "member_expression":
		prop := e.ChildByField("property")
		return prop != nil && prop.Type == "property_identifier" && p.libraryTyped(e.ChildByField("object"), depth+1)
	case "call_expression":
		fn := e.ChildByField("function")
		if fn == nil || fn.Type != "member_expression" || e.ChildByField("type_arguments") != nil {
			return false
		}
		if args := e.ChildByField("arguments"); args != nil {
			for _, arg := range args.NamedChildren() {
				if arg.Type != "comment" && !p.inertArgument(arg, depth+1) {
					return false
				}
			}
		}
		return p.libraryTyped(fn, depth+1)
	}
	return false
}

// inertArgument cannot carry a project type into a generic method's result.
func (p *Project) inertArgument(a *Node, depth int) bool {
	switch a.Type {
	case "string", "number", "true", "false", "null", "undefined", "regex":
		return true
	case "template_string":
		return !a.HasChildOfType("template_substitution")
	case "unary_expression":
		arg := a.ChildByField("argument")
		return arg != nil && arg.Type == "number"
	case "identifier":
		if b := p.Reference(a); b != nil && b.Decl != nil && (b.Kind == "param" || b.Kind == "const" || b.Kind == "let" || b.Kind == "var") {
			if t := annotatedType(b.Decl); t != nil && t.Type == "predefined_type" {
				switch t.Text() {
				case "string", "number", "boolean", "bigint":
					return true
				}
			}
		}
	}
	return p.libraryTyped(a, depth)
}

// narrowed reports whether an instanceof, in or type-guard check could give the variable a project type.
func (p *Project) narrowed(b *Binding) bool {
	names := func(n *Node) bool {
		n = n.Unwrap()
		return n != nil && n.Type == "identifier" && n.Text() == b.Name && p.Reference(n) == b
	}
	found := false
	b.File.Root.Walk(func(n *Node) bool {
		switch n.Type {
		case "binary_expression":
			if op := n.ChildByField("operator"); op != nil && (op.Text() == "instanceof" || op.Text() == "in") {
				found = found || names(n.ChildByField("left")) || names(n.ChildByField("right"))
			}
		case "call_expression":
			if args := n.ChildByField("arguments"); args != nil {
				for _, arg := range args.NamedChildren() {
					if names(arg) && p.mayGuard(n.ChildByField("function")) {
						found = true
					}
				}
			}
		}
		return !found
	})
	return found
}

// mayGuard is a callee declared to return `x is T` or `asserts x`, or one whose declaration cannot be read.
func (p *Project) mayGuard(callee *Node) bool {
	var decl *Node
	switch {
	case callee == nil:
		return true
	case callee.Type == "identifier":
		b := p.Reference(callee)
		if b == nil {
			return false
		}
		if b.Kind == "import" {
			return true
		}
		decl = b.Decl
		if decl != nil && decl.Type == "variable_declarator" {
			decl = decl.ChildByField("value")
		}
	case callee.Type == "member_expression":
		if decl = p.MemberNode(callee); decl == nil {
			return !p.LibraryTyped(callee.ChildByField("object"))
		}
	default:
		return true
	}
	if decl == nil {
		return false
	}
	ret := decl.ChildByField("return_type")
	if ret == nil {
		return false
	}
	text := strings.TrimSpace(strings.TrimPrefix(ret.Text(), ":"))
	return strings.HasPrefix(text, "asserts ") || strings.Contains(text, " is ")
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

// annotatedType is the type expression of a `: T` annotation on a declaration, or nil.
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

// libraryType is a type reference, or a union of them with null or undefined, that a library declares.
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
		return p.libraryBinding(t.File.scopeAt(t).lookup(t.Text()))
	}
	return false
}

// libraryBinding follows a type's imports and re-exports to where it is declared.
func (p *Project) libraryBinding(b *Binding) bool {
	from := ""
	if b != nil && b.File != nil {
		from = b.File.Path
	}
	for depth := 0; b != nil && depth < 32; depth++ {
		if b.Kind != "import" {
			switch b.Kind {
			case "class", "interface", "type":
				return b.File != nil && p.libraryFile(b.File.Path) && !p.augmented(from, p.PackageOf(b.File.Path))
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
			return !p.isProjectSpecifier(b.File.Path, spec) && p.installedPackage(b.File.Path, spec) && !p.augmented(from, spec)
		case !p.IsAppFile(path):
			return p.libraryFile(path) && !p.augmented(from, spec, p.PackageOf(path))
		}
		target := p.Load(path)
		if target == nil {
			return false
		}
		b = p.ExportOf(target, b.Import.Imported)
	}
	return false
}

// augmented reports whether project code augments one of the modules or merges a global a package could use.
func (p *Project) augmented(from string, modules ...string) bool {
	a := p.augmentationsNear(from)
	if a.global {
		return true
	}
	for _, m := range modules {
		if a.modules[m] {
			return true
		}
	}
	return false
}

// installedPackage is a non-@cloudgear package directory that stays in node_modules after following links.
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

// libraryFile is an installed package's file; a linked workspace package or @cloudgear's own is not.
func (p *Project) libraryFile(path string) bool {
	return strings.Contains(filepath.ToSlash(path), "/node_modules/") && !strings.HasPrefix(p.PackageOf(path), "@cloudgear/")
}

// augmentations are the modules project code declares or augments, and whether it merges into a global type a
// package type could build on.
type augmentations struct {
	modules map[string]bool
	global  bool
}

// harmlessGlobals are global types projects extend that server package types do not build on.
var harmlessGlobals = map[string]bool{"Window": true, "ImportMeta": true, "ImportMetaEnv": true}

// augmentationsNear scans the TypeScript files of the package that holds from.
func (p *Project) augmentationsNear(from string) *augmentations {
	root := filepath.Dir(from)
	if pkg := findUp(root, "package.json"); pkg != "" {
		root = filepath.Dir(pkg)
	} else if cfg := findUp(root, "tsconfig.json"); cfg != "" {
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
	_ = filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.IsDir() {
			if path != root && (d.Name() == "node_modules" || strings.HasPrefix(d.Name(), ".")) {
				return filepath.SkipDir
			}
			return nil
		}
		if strings.HasSuffix(path, ".ts") || strings.HasSuffix(path, ".tsx") {
			if f := p.Load(path); f != nil {
				a.collect(f)
			}
		}
		return nil
	})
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
			if body := c.FirstChildOfType("statement_block"); body != nil {
				for _, d := range body.NamedChildren() {
					a.merge(d)
				}
			}
			continue
		}
		for _, d := range c.NamedChildren() {
			if d.Type == "module" {
				if name, ok := d.ChildByField("name").StringValue(); ok {
					a.modules[name] = true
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
	}
}

// onlyProcessEnv is a NodeJS namespace that only adds environment variable names.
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
