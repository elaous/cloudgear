package analyze

import (
	"bytes"
	"fmt"
	"sort"

	"github.com/elaous/cloudgear/cli/internal/analyze/callgraph"
	"github.com/elaous/cloudgear/cli/internal/analyze/tsfront"
)

// StoreCall counts one operation on one store in the code a function reaches.
type StoreCall struct {
	// Kind is "blob", "secret" or "table".
	Kind     string
	Resource string
	// Operation is the method's TypeScript name, such as "get", "getJson" or "put".
	Operation string
	// Count is the number of call sites; a callee reached from several places counts once.
	Count int
	// InLoop is how many of those sites run inside a loop or an iteration callback, here or in a caller.
	InLoop int
	// LoopSites are the positions of the sites counted in InLoop, sorted.
	LoopSites []string
}

func storeCalls(calls []callgraph.Call, resourceOf func(callgraph.Call) string) []StoreCall {
	out := make([]StoreCall, 0, len(calls))
	for _, c := range calls {
		resource := c.Resource
		if resourceOf != nil {
			if name := resourceOf(c); name != "" {
				resource = name
			}
		}
		out = append(out, StoreCall{Kind: c.Kind, Resource: resource, Operation: c.Operation, Count: c.Count, InLoop: c.InLoop, LoopSites: c.LoopSites})
	}
	sort.Slice(out, func(i, j int) bool {
		a, b := out[i], out[j]
		if a.Kind != b.Kind {
			return a.Kind < b.Kind
		}
		if a.Resource != b.Resource {
			return a.Resource < b.Resource
		}
		return a.Operation < b.Operation
	})
	return out
}

// iterationMethods call their callback once per element.
var iterationMethods = map[string]bool{
	"forEach": true, "map": true, "filter": true, "flatMap": true, "reduce": true, "reduceRight": true,
	"some": true, "every": true, "find": true, "findIndex": true, "findLast": true, "findLastIndex": true,
}

func isIterationCallback(n *tsfront.Node) bool {
	args := n.Parent
	if args == nil || args.Type != "arguments" || args.Parent == nil || args.Parent.Type != "call_expression" {
		return false
	}
	call := args.Parent
	callee := call.ChildByField("function")
	if callee == nil || callee.Type != "member_expression" || !iterationMethods[callee.ChildByField("property").Text()] {
		return false
	}
	list := arguments(call)
	return len(list) > 0 && list[0] == n
}

// inLoop says whether n runs repeatedly within root: under a loop body or condition, or in a callback an
// iteration method calls per element. A loop's iterable and initializer run once.
func inLoop(n, root *tsfront.Node) bool {
	for child := n; child != root && child.Parent != nil; child = child.Parent {
		if isIterationCallback(child) {
			return true
		}
		p := child.Parent
		if p == root {
			break
		}
		switch p.Type {
		case "for_statement":
			if child != p.ChildByField("initializer") {
				return true
			}
		case "for_in_statement":
			if child == p.ChildByField("body") {
				return true
			}
		case "while_statement", "do_statement":
			return true
		}
	}
	return false
}

// storeCall is the call `store.method(...)` whose receiver is start, with the method name.
func storeCall(start *tsfront.Node) (*tsfront.Node, string) {
	node := start
	if o := start.Parent; o != nil && o.Type == "member_expression" && o.ChildByField("property") == start {
		node = o
	}
	member := node.Parent
	if member == nil || member.Type != "member_expression" || member.ChildByField("object") != node {
		return nil, ""
	}
	call := member.Parent
	if call == nil || call.Type != "call_expression" || call.ChildByField("function") != member {
		return nil, ""
	}
	return call, member.ChildByField("property").Text()
}

func (a *Analyzer) whereAt(n *tsfront.Node) string {
	column := int(n.Start) - bytes.LastIndexByte(n.File.Src[:n.Start], '\n')
	return fmt.Sprintf("%s:%d", a.where(n), column)
}
