package analyze

import (
	"bytes"
	"fmt"
	"sort"

	"github.com/elaous/cloudgear/cli/internal/analyze/callgraph"
	"github.com/elaous/cloudgear/cli/internal/analyze/tsfront"
)

type StoreCall struct {
	Kind     string
	Resource string
	// Operation uses the TypeScript method names.
	Operation string
	Count     int
	// InLoop counts sites that repeat.
	InLoop    int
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

// callbackArgument is the callback's index per method.
var callbackArgument = map[string]int{
	"forEach": 0, "map": 0, "filter": 0, "flatMap": 0, "reduce": 0, "reduceRight": 0, "some": 0, "every": 0,
	"find": 0, "findIndex": 0, "findLast": 0, "findLastIndex": 0, "sort": 0, "toSorted": 0,
}

func isIterationCallback(n *tsfront.Node) bool {
	args := n.Parent
	if args == nil || args.Type != "arguments" || args.Parent == nil || args.Parent.Type != "call_expression" {
		return false
	}
	call := args.Parent
	callee := call.ChildByField("function")
	if callee == nil || callee.Type != "member_expression" {
		return false
	}
	method := callee.ChildByField("property").Text()
	index, ok := callbackArgument[method]
	if object := callee.ChildByField("object"); method == "from" && object != nil && object.Text() == "Array" {
		index, ok = 1, true
	}
	list := arguments(call)
	return ok && len(list) > index && list[index] == n
}

func isBoundClosure(n *tsfront.Node) bool {
	switch n.Type {
	case "function_declaration", "generator_function_declaration", "method_definition":
		return true
	case "arrow_function", "function_expression":
		p := n.Parent
		return p != nil && (p.Type == "variable_declarator" || p.Type == "pair") && p.ChildByField("value") == n
	}
	return false
}

func scopeOf(n, root *tsfront.Node) *tsfront.Node {
	for p := n; p != nil && p != root; p = p.Parent {
		if isBoundClosure(p) && !isIterationCallback(p) {
			return p
		}
	}
	return root
}

// inLoop excludes a loop's iterable and initializer, which run once.
func inLoop(n, scope *tsfront.Node) bool {
	for child := n; child != scope && child.Parent != nil; child = child.Parent {
		if isIterationCallback(child) {
			return true
		}
		p := child.Parent
		if p == scope {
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

func (a *Analyzer) aliasOf(decl *tsfront.Node) (*Store, *Table) {
	for depth := 0; depth < 4; depth++ {
		if decl == nil || decl.Type != "variable_declarator" || !plainDeclarator(decl) || decl.ChildByField("value") == nil {
			return nil, nil
		}
		value := decl.ChildByField("value").Unwrap()
		if value.Type != "identifier" {
			return nil, nil
		}
		decls, err := a.usageDeclarations(value)
		if err != nil || len(decls) != 1 {
			return nil, nil
		}
		if s := a.stores[decls[0]]; s != nil {
			return s, nil
		}
		if tb := a.tables[decls[0]]; tb != nil {
			return nil, tb
		}
		decl = decls[0]
	}
	return nil, nil
}

func isAliasInit(n *tsfront.Node) bool {
	p := n.Parent
	return p != nil && p.Type == "variable_declarator" && p.ChildByField("value") == n && plainDeclarator(p)
}

// storeCall returns the call, the node its position is reported at, and the method.
func storeCall(start *tsfront.Node) (*tsfront.Node, *tsfront.Node, string) {
	node := start
	if o := start.Parent; o != nil && o.Type == "member_expression" && o.ChildByField("property") == start {
		node = o
	}
	member := node.Parent
	if member == nil || member.Type != "member_expression" || member.ChildByField("object") != node {
		return nil, nil, ""
	}
	callee := member
	// `await a.b<T>(x)` parses as a call of an await.
	if p := member.Parent; p != nil && p.Type == "await_expression" && len(p.NamedChildren()) == 1 {
		callee = p
	}
	call := callee.Parent
	if call == nil || call.Type != "call_expression" || call.ChildByField("function") != callee {
		return nil, nil, ""
	}
	at := call
	if callee != member {
		at = member
	}
	return call, at, member.ChildByField("property").Text()
}

func (a *Analyzer) whereAt(n *tsfront.Node) string {
	column := int(n.Start) - bytes.LastIndexByte(n.File.Src[:n.Start], '\n')
	return fmt.Sprintf("%s:%d", a.where(n), column)
}
