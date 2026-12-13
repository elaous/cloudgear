package pyfront

// iterationBuiltins call their function argument once per element.
var iterationBuiltins = map[string]bool{"map": true, "filter": true}

func isIterationCallback(n *Node) bool {
	args := n.Parent
	if args == nil || args.Type != "argument_list" || args.Parent == nil || args.Parent.Type != "call" {
		return false
	}
	callee := args.Parent.Child("function")
	if callee == nil || callee.Type != "identifier" || !iterationBuiltins[callee.Text()] {
		return false
	}
	named := args.NamedChildren()
	return len(named) > 0 && named[0] == n
}

var comprehensions = map[string]bool{"list_comprehension": true, "set_comprehension": true, "dictionary_comprehension": true, "generator_expression": true}

// inLoop says whether n runs repeatedly within its function: in a loop's body or condition, in a comprehension, or
// in a function that map or filter calls per element. The iterable a loop starts from runs once.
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
