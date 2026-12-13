package pyfront

var callbackFunctions = map[string]bool{
	"map": true, "filter": true, "reduce": true, "starmap": true, "takewhile": true, "dropwhile": true, "filterfalse": true,
}

var keyFunctions = map[string]bool{"sorted": true, "min": true, "max": true, "sort": true, "nsmallest": true, "nlargest": true}

func calleeName(call *Node) string {
	f := call.Child("function")
	switch {
	case f == nil:
		return ""
	case f.Type == "identifier":
		return f.Text()
	case f.Type == "attribute":
		return f.Child("attribute").Text()
	}
	return ""
}

func isIterationCallback(n *Node) bool {
	p := n.Parent
	if p != nil && p.Type == "keyword_argument" && p.Child("value") == n && p.Child("name") != nil && p.Child("name").Text() == "key" {
		args := p.Parent
		return args != nil && args.Type == "argument_list" && args.Parent != nil && args.Parent.Type == "call" && keyFunctions[calleeName(args.Parent)]
	}
	if p == nil || p.Type != "argument_list" || p.Parent == nil || p.Parent.Type != "call" || !callbackFunctions[calleeName(p.Parent)] {
		return false
	}
	named := p.NamedChildren()
	return len(named) > 0 && named[0] == n
}

var comprehensions = map[string]bool{"list_comprehension": true, "set_comprehension": true, "dictionary_comprehension": true, "generator_expression": true}

func ownerOf(n *Node) *Node {
	for p := n.Parent; p != nil; p = p.Parent {
		if p.Type == "function_definition" {
			return p
		}
	}
	return nil
}

// inLoop excludes a loop's first iterable, which runs once.
func inLoop(n *Node) bool {
	var below *Node
	for child := n; child.Parent != nil; below, child = child, child.Parent {
		if isIterationCallback(child) {
			return true
		}
		p := child.Parent
		switch {
		case p.Type == "function_definition":
			return false
		case p.Type == "for_statement":
			if child.Field == "body" {
				return true
			}
		case p.Type == "while_statement":
			if child.Field != "alternative" {
				return true
			}
		case comprehensions[p.Type]:
			if first := firstOfType(p, "for_in_clause"); child != first || below == nil || below.Field != "right" {
				return true
			}
		}
	}
	return false
}

func firstOfType(n *Node, t string) *Node {
	for _, c := range n.Children {
		if c.Type == t {
			return c
		}
	}
	return nil
}
