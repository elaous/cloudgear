package tsfront

import (
	"path/filepath"
	"sort"
	"strings"
)

// Ref is a value reference to a declaration.
type Ref struct {
	File string
	At   uint32
}

// TopLevelAt maps the position of each top-level declaration name to its binding; the name of every overload
// signature maps to the one binding the checker sees.
func TopLevelAt(f *File) map[uint32]*Binding {
	out := map[uint32]*Binding{}
	for _, b := range TopLevel(f) {
		out[b.Node.Start] = b
		for _, o := range b.Overloads {
			out[o.Start] = b
		}
	}
	return out
}

// TopLevel lists the names a file declares at its top level: functions, classes, enums and variables.
func TopLevel(f *File) []*Binding {
	var out []*Binding
	var add func(decl *Node)
	add = func(decl *Node) {
		switch decl.Type {
		case "ambient_declaration":
			for _, c := range decl.Children {
				add(c)
			}
		case "function_declaration", "generator_function_declaration", "function_signature", "class_declaration", "abstract_class_declaration", "enum_declaration":
			if name := decl.ChildByField("name"); name != nil {
				if b := f.scope.names[name.Text()]; b != nil && b.Node == name {
					out = append(out, b)
				}
			}
		case "lexical_declaration", "variable_declaration":
			for _, d := range decl.Children {
				if d.Type != "variable_declarator" {
					continue
				}
				if name := d.ChildByField("name"); name != nil && name.Type == "identifier" {
					if b := f.scope.names[name.Text()]; b != nil && b.Node == name {
						out = append(out, b)
					}
				}
			}
		}
	}
	for _, s := range f.Root.Children {
		if s.Type == "export_statement" {
			if d := s.ChildByField("declaration"); d != nil {
				add(d)
			}
			continue
		}
		add(s)
	}
	return out
}

// References finds every value reference to each binding across the files, the way a find-references does
// without a type checker: names, imports and namespace members.
func (p *Project) References(files []*File) map[*Binding][]Ref {
	out := map[*Binding][]Ref{}
	for _, f := range files {
		var ids []*Node
		for id := range f.refs {
			ids = append(ids, id)
		}
		sort.Slice(ids, func(i, j int) bool { return ids[i].Start < ids[j].Start })
		for _, id := range ids {
			if b := p.Reference(id); b != nil && b.Kind != "import" {
				out[b] = append(out[b], Ref{f.Path, id.Start})
			}
		}
		f.Root.Walk(func(n *Node) bool {
			if n.Type == "member_expression" {
				if b := p.Member(n); b != nil {
					if b = p.Ultimate(b); b != nil && b.Kind != "import" {
						out[b] = append(out[b], Ref{f.Path, n.ChildByField("property").Start})
					}
				}
			}
			return true
		})
	}
	for b := range out {
		refs := out[b]
		sort.Slice(refs, func(i, j int) bool {
			if refs[i].File != refs[j].File {
				return refs[i].File < refs[j].File
			}
			return refs[i].At < refs[j].At
		})
	}
	return out
}

// PackageOf is the name in the nearest package.json above a file.
func (p *Project) PackageOf(path string) string {
	dir := filepath.Dir(path)
	if name, ok := p.packageNames[dir]; ok {
		return name
	}
	name := ""
	if pkg := findUp(dir, "package.json"); pkg != "" {
		var raw struct {
			Name string `json:"name"`
		}
		if readJSONC(pkg, &raw) == nil {
			name = raw.Name
		}
	}
	if p.packageNames == nil {
		p.packageNames = map[string]string{}
	}
	p.packageNames[dir] = name
	return name
}

// IsAppFile is a project source file: not a declaration file, not in node_modules, not a cloudgear package.
func (p *Project) IsAppFile(path string) bool {
	return !strings.HasSuffix(path, ".d.ts") && !strings.Contains(path, "/node_modules/") && !strings.HasPrefix(p.PackageOf(path), "@cloudgear/")
}

// AccessIdentity is the identity of a property access name.
type AccessIdentity struct {
	At uint32
	Identity
}

// Accesses lists the property accesses in a file whose name resolves to a library or project declaration: methods
// and fields of known receivers, namespace members, `this.x` and `super.x`.
func (p *Project) Accesses(f *File) []AccessIdentity {
	var out []AccessIdentity
	f.Root.Walk(func(n *Node) bool {
		if n.Type != "member_expression" {
			return true
		}
		if prop := n.ChildByField("property"); prop != nil && prop.Type == "property_identifier" {
			if id := p.accessIdentity(n); id != nil {
				out = append(out, AccessIdentity{At: prop.Start, Identity: *id})
			}
		}
		return true
	})
	return out
}
