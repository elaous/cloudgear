package tsfront

// LoadsDefaultOnly says an annotation is `() => Promise<{ default: T }>`.
func (p *Project) LoadsDefaultOnly(annotation *Node) bool {
	t := annotation
	if t != nil && t.Type == "type_annotation" {
		t = annotatedType(t)
	}
	if t == nil || t.Type != "function_type" {
		return false
	}
	out := t.ChildByField("return_type")
	if out == nil || out.Type != "generic_type" || out.ChildByField("name").Text() != "Promise" {
		return false
	}
	args := out.ChildByField("type_arguments")
	if args == nil || len(args.NamedChildren()) != 1 || args.NamedChildren()[0].Type != "object_type" {
		return false
	}
	members := args.NamedChildren()[0].NamedChildren()
	return len(members) == 1 && members[0].Type == "property_signature" && memberName(members[0]) == "default"
}

func (p *Project) annotatedShape(annotation *Node) *shape {
	if t := annotatedType(annotation); t != nil {
		return p.typeNode(t)
	}
	return nil
}

// ContextualMember is the declared type of a property of an object literal, from the annotation around it.
func (p *Project) ContextualMember(object *Node, key string) *Node {
	s := p.contextualShape(object, 0)
	if s == nil {
		return nil
	}
	if m := p.findMember(s, key, 0); m != nil {
		return m.node.ChildByField("type")
	}
	return nil
}

func (p *Project) contextualShape(object *Node, depth int) *shape {
	if object == nil || object.Type != "object" || depth > 8 {
		return nil
	}
	v := object
	for v.Parent != nil && v.Parent.Type == "parenthesized_expression" {
		v = v.Parent
	}
	parent := v.Parent
	switch {
	case parent == nil:
	case parent.Type == "variable_declarator":
		return p.annotatedShape(parent.ChildByField("type"))
	case parent.Type == "arrow_function" && parent.ChildByField("body") == v:
		return p.annotatedShape(parent.ChildByField("return_type"))
	case parent.Type == "pair":
		outer := p.contextualShape(parent.Parent, depth+1)
		if outer == nil {
			return nil
		}
		if outer.record {
			return outer.elem
		}
		if m := p.findMember(outer, keyName(parent.ChildByField("key")), 0); m != nil {
			return p.annotatedShape(m.node.ChildByField("type"))
		}
	}
	return nil
}
