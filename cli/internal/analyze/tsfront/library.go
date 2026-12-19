package tsfront

import "strings"

// LibraryTyped says whether an expression's declared type comes from an installed package other than
// @cloudgear's: a member it names is the package's declaration, which cannot run project code.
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
		return p.libraryType(annotatedType(b.Decl))
	case "member_expression":
		prop := e.ChildByField("property")
		return prop != nil && prop.Type == "property_identifier" && p.libraryTyped(e.ChildByField("object"), depth+1)
	case "call_expression":
		// A generic library method can return the type of a project value passed to it.
		fn := e.ChildByField("function")
		if fn == nil || fn.Type != "member_expression" || e.ChildByField("type_arguments") != nil {
			return false
		}
		if args := e.ChildByField("arguments"); args != nil {
			for _, arg := range args.NamedChildren() {
				if arg.Type == "spread_element" || p.typeOf(arg, 0) != nil {
					return false
				}
			}
		}
		return p.libraryTyped(fn, depth+1)
	}
	return false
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
	for depth := 0; b != nil && depth < 32; depth++ {
		if b.Kind != "import" {
			switch b.Kind {
			case "class", "interface", "type":
				return b.File != nil && p.libraryFile(b.File.Path)
			}
			return false
		}
		if b.Import == nil || b.Import.Imported == "*" {
			return false
		}
		spec := b.Import.Specifier
		path := p.Resolve(b.File.Path, spec)
		if path == "" {
			if p.isProjectSpecifier(b.File.Path, spec) {
				return false
			}
			name, _ := packageName(spec)
			return !strings.HasPrefix(name, "@cloudgear/") && p.IsExternalModule(b.File.Path, spec)
		}
		if !p.IsAppFile(path) {
			return p.libraryFile(path)
		}
		target := p.Load(path)
		if target == nil {
			return false
		}
		b = p.ExportOf(target, b.Import.Imported)
	}
	return false
}

// libraryFile is an installed package's file; a linked workspace package or @cloudgear's own is not.
func (p *Project) libraryFile(path string) bool {
	return strings.Contains(path, "/node_modules/") && !strings.HasPrefix(p.PackageOf(path), "@cloudgear/")
}
