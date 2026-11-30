package analyze

import (
	"fmt"
	"regexp"
	"strings"

	"github.com/elaous/cloudgear/cli/internal/analyze/tsfront"
)

// exportTarget is how a function is reached from outside its file.
type exportTarget struct {
	exportName string
	member     string
	// file is set when the exported thing lives in another file than the method (an exported instance).
	file string
}

var memberIdent = regexp.MustCompile(`^[A-Za-z_$][A-Za-z0-9_$]*$`)

// memberFunction is the function a member declaration is: a method, or a property holding a function.
func memberFunction(decl *tsfront.Node) *tsfront.Node {
	switch decl.Type {
	case "method_definition":
		if decl.HasChildOfType("get") || decl.HasChildOfType("set") {
			return nil
		}
		return decl
	case "pair":
		if v := decl.ChildByField("value"); v != nil && (v.Type == "arrow_function" || v.Type == "function_expression") {
			return v
		}
	}
	return nil
}

// overloadedMember reports a method declared more than once in its class.
func overloadedMember(decl *tsfront.Node) bool {
	if decl.Type != "method_definition" || decl.Parent == nil {
		return false
	}
	name := memberNameOf(decl)
	count := 0
	for _, sibling := range decl.Parent.Children {
		if (sibling.Type == "method_definition" || sibling.Type == "method_signature") && memberNameOf(sibling) == name {
			count++
		}
	}
	return count > 1
}

func isClassNode(n *tsfront.Node) bool {
	return n != nil && (n.Type == "class_declaration" || n.Type == "abstract_class_declaration")
}

// exportNameOfNode is the name a class or variable declaration is exported under, or "".
func (a *Analyzer) exportNameOfNode(decl *tsfront.Node) string {
	var name *tsfront.Node
	switch {
	case isClassNode(decl), decl.Type == "variable_declarator":
		name = decl.ChildByField("name")
	}
	if name == nil || (name.Type != "identifier" && name.Type != "type_identifier") {
		return ""
	}
	b := name.File.ScopeBinding(name)
	if b == nil {
		return ""
	}
	return a.P.ExportName(b)
}

// exportedInstances are the exported top-level variables initialized with `new` of the class.
func (a *Analyzer) exportedInstances(cls *tsfront.Node) []*tsfront.Node {
	var out []*tsfront.Node
	for _, f := range a.files {
		var declarators func(n *tsfront.Node)
		declarators = func(n *tsfront.Node) {
			for _, c := range n.Children {
				switch c.Type {
				case "export_statement":
					declarators(c)
				case "lexical_declaration", "variable_declaration":
					for _, d := range c.Children {
						if d.Type == "variable_declarator" {
							out = append(out, d)
						}
					}
				}
			}
		}
		declarators(f.Root)
	}
	var instances []*tsfront.Node
	for _, d := range out {
		init := d.ChildByField("value")
		if init == nil || init.Type != "new_expression" {
			continue
		}
		ctor := init.ChildByField("constructor")
		if ctor == nil {
			continue
		}
		b := a.P.BindingOf(ctor)
		if b == nil || b.Decl != cls || a.exportNameOfNode(d) == "" {
			continue
		}
		instances = append(instances, d)
	}
	return instances
}

func (a *Analyzer) instanceExport(cls, receiver *tsfront.Node) (name, file string, ok bool) {
	var receiverDecl *tsfront.Node
	if receiver != nil && receiver.Type == "identifier" {
		if b := a.P.Reference(receiver); b != nil {
			receiverDecl = b.Decl
		}
	}
	var chosen []*tsfront.Node
	for _, v := range a.exportedInstances(cls) {
		if receiver == nil || v == receiverDecl {
			chosen = append(chosen, v)
		}
	}
	if len(chosen) != 1 {
		return "", "", false
	}
	return a.exportNameOfNode(chosen[0]), a.rel(chosen[0].File.Path), true
}

func isStatic(method *tsfront.Node) bool {
	for _, c := range method.Children {
		if c.Type == "static" {
			return true
		}
		if c.Type == "property_identifier" || c.Type == "(" {
			break
		}
	}
	return false
}

// exportTargetOf is how a member is reached: through an exported object, a static method of an exported class, or a
// method of an exported instance.
func (a *Analyzer) exportTargetOf(member, receiver *tsfront.Node) (*exportTarget, error) {
	owner := member.Parent
	if owner == nil {
		return nil, nil
	}
	key := member.ChildByField("name")
	if member.Type == "pair" {
		key = member.ChildByField("key")
	}
	if key == nil || key.Type != "property_identifier" || !memberIdent.MatchString(key.Text()) {
		return nil, nil
	}
	name := key.Text()
	if member.Type == "method_definition" && owner.Type == "class_body" && isClassNode(owner.Parent) {
		cls := owner.Parent
		if isStatic(member) {
			if export := a.exportNameOfNode(cls); export != "" {
				return &exportTarget{exportName: export, member: name}, nil
			}
			return nil, nil
		}
		if export, file, ok := a.instanceExport(cls, receiver); ok {
			return &exportTarget{exportName: export, member: name, file: file}, nil
		}
		return nil, nil
	}
	if owner.Type == "object" && owner.Parent != nil && owner.Parent.Type == "variable_declarator" && owner.Parent.ChildByField("value") == owner {
		if export := a.exportNameOfNode(owner.Parent); export != "" {
			return &exportTarget{exportName: export, member: name}, nil
		}
	}
	return nil, nil
}

// instanceProblem explains why a method of a class has no exported instance to be reached through.
func (a *Analyzer) instanceProblem(decl, receiver *tsfront.Node) string {
	if decl.Type != "method_definition" || isStatic(decl) || decl.Parent == nil || !isClassNode(decl.Parent.Parent) {
		return ""
	}
	cls := decl.Parent.Parent
	className := ""
	if n := cls.ChildByField("name"); n != nil {
		className = n.Text()
	}
	var names []string
	for _, v := range a.exportedInstances(cls) {
		names = append(names, a.exportNameOfNode(v))
	}
	orName := func(fallback string) string {
		if className == "" {
			return fallback
		}
		return className
	}
	switch {
	case len(names) == 0:
		return fmt.Sprintf("no exported instance of %s; add `export const x = new %s(...)`", orName("the class"), orName("Class"))
	case receiver == nil && len(names) > 1:
		return fmt.Sprintf("%d exported instances of %s (%s); route the method through one of them", len(names), className, strings.Join(names, ", "))
	}
	return fmt.Sprintf("the receiver must be an exported instance variable itself (one of %s), not an alias or property", strings.Join(names, ", "))
}

// memberAccessMatches checks the access reaches the member from the right side: a static member through the class
// itself, an instance member through an instance. `Class.constructor` is the function's own, not a method.
func (a *Analyzer) memberAccessMatches(access, member *tsfront.Node) bool {
	owner := member.Parent
	if owner == nil || owner.Type != "class_body" {
		return true
	}
	obj := access.ChildByField("object")
	viaClass := false
	if obj != nil {
		if b := a.P.BindingOf(obj); b != nil && b.Kind == "class" {
			viaClass = true
		}
	}
	static := false
	switch member.Type {
	case "method_definition":
		static = isStatic(member)
	case "public_field_definition":
		static = member.HasChildOfType("static")
	}
	if viaClass && static && memberNameOf(member) == "constructor" {
		return false
	}
	return viaClass == static
}
