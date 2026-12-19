package analyze

import (
	"fmt"
	"strings"

	"github.com/elaous/cloudgear/cli/internal/analyze/tsfront"
)

type resolved struct {
	value string
	unset string
	bad   string
	ok    bool
}

var envObjects = map[string]bool{"process.env": true, "Bun.env": true, "import.meta.env": true}

// ConfigString reads a value setup code gives as a string literal, a constant, a template or concatenation of
// those, or an environment variable (with `??` or `||` defaults).
func (a *Analyzer) ConfigString(n *tsfront.Node, what string) (string, error) {
	value, err := a.ConfigStringRef(n, what)
	if err == nil && envReferenceSyntax.MatchString(value) {
		return "", fmt.Errorf("%s: env`...` is not supported here; it works in DNS domains and zones, BlobStore URIs, regions and secret paths", what)
	}
	return value, err
}

// ConfigStringRef is ConfigString for a value checked after env references are replaced.
func (a *Analyzer) ConfigStringRef(n *tsfront.Node, what string) (string, error) {
	if n != nil {
		r := a.resolve(n, map[*tsfront.Node]bool{})
		if r.bad != "" {
			return "", fmt.Errorf("%s: %s", what, r.bad)
		}
		if r.ok && r.unset == "" {
			return r.value, nil
		}
		if r.ok {
			return "", fmt.Errorf("%s: environment variable %s is unset or empty; export it, pass --env-file, or give a default with ??", what, r.unset)
		}
	}
	if undecodable(n) {
		return "", unsupported("a string the port cannot decode exactly")
	}
	got := "nothing"
	if n != nil {
		got = n.Text()
	}
	return "", fmt.Errorf("%s must be a string literal or an environment variable, got: %s", what, got)
}

func (a *Analyzer) resolve(n *tsfront.Node, seen map[*tsfront.Node]bool) resolved {
	if v, ok := n.StringValue(); ok {
		if strings.ContainsAny(v, "\x00\x01") {
			return resolved{ok: true, bad: "a string cannot contain the control characters U+0000 or U+0001"}
		}
		return resolved{value: v, ok: true}
	}
	switch n.Type {
	case "parenthesized_expression", "non_null_expression", "as_expression", "satisfies_expression":
		return a.resolve(n.Unwrap(), seen)
	case "template_string":
		var out string
		for _, c := range n.Children {
			switch c.Type {
			case "string_fragment":
				out += c.Text()
			case "escape_sequence":
				if v, ok := (&tsfront.Node{Type: "string", Children: []*tsfront.Node{c}}).StringValue(); ok {
					out += v
				} else {
					return resolved{}
				}
			case "template_substitution":
				named := c.NamedChildren()
				if len(named) != 1 {
					return resolved{}
				}
				part := a.resolve(named[0], seen)
				if !part.ok || part.unset != "" {
					return part
				}
				out += part.value
			}
		}
		return resolved{value: out, ok: true}
	case "binary_expression":
		return a.resolveBinary(n, seen)
	case "call_expression":
		if name, bad, ok := a.envReference(n); bad != "" {
			return resolved{bad: bad}
		} else if ok {
			return resolved{value: envReferenceText(name), ok: true}
		}
	}
	if name, ok := envName(n); ok {
		if v := a.Env[name]; v != "" {
			return resolved{value: v, ok: true}
		}
		return resolved{unset: name, ok: true}
	}
	if n.Type == "identifier" || n.Type == "shorthand_property_identifier" {
		// The first declaration of the name, without following an import to what it names.
		b := a.P.RawReference(n)
		if b == nil || b.Decl == nil || b.Decl.Type != "variable_declarator" || b.Decl.ChildByField("name") != b.Node || seen[b.Decl] {
			return resolved{}
		}
		init := b.Decl.ChildByField("value")
		if init == nil || b.Kind != "const" {
			return resolved{}
		}
		next := map[*tsfront.Node]bool{b.Decl: true}
		for k := range seen {
			next[k] = true
		}
		return a.resolve(init, next)
	}
	return resolved{}
}

func (a *Analyzer) resolveBinary(n *tsfront.Node, seen map[*tsfront.Node]bool) resolved {
	op := ""
	if o := n.ChildByField("operator"); o != nil {
		op = o.Type
	}
	left := a.resolve(n.ChildByField("left"), seen)
	switch op {
	case "+":
		right := a.resolve(n.ChildByField("right"), seen)
		if !left.ok || !right.ok {
			return resolved{}
		}
		if left.unset != "" {
			return left
		}
		if right.unset != "" {
			return right
		}
		return resolved{value: left.value + right.value, ok: true}
	case "??", "||":
		if !left.ok {
			return resolved{}
		}
		if left.unset != "" || (op == "||" && left.value == "") {
			return a.resolve(n.ChildByField("right"), seen)
		}
		return left
	}
	return resolved{}
}

// envName is the variable a `process.env.X`, `Bun.env.X` or `import.meta.env["X"]` read names.
func envName(n *tsfront.Node) (string, bool) {
	switch n.Type {
	case "member_expression":
		obj, prop := n.ChildByField("object"), n.ChildByField("property")
		if obj != nil && prop != nil && envObjects[obj.Text()] {
			return prop.Text(), true
		}
	case "subscript_expression":
		obj, idx := n.ChildByField("object"), n.ChildByField("index")
		if obj != nil && envObjects[obj.Text()] {
			if v, ok := idx.StringValue(); ok {
				return v, true
			}
		}
	}
	return "", false
}

// envReference is the variable an env`NAME` tagged template names, when `env` is the one @cloudgear/core exports.
// Its value stays a reference in the config and is read from the environment on each command.
func (a *Analyzer) envReference(n *tsfront.Node) (name, bad string, ok bool) {
	fn, args := n.ChildByField("function"), n.ChildByField("arguments")
	if fn == nil || args == nil || args.Type != "template_string" {
		return "", "", false
	}
	switch fn.Type {
	case "identifier":
		b := a.P.RawReference(fn)
		if b == nil || b.Kind != "import" || b.Import == nil || b.Import.Specifier != "@cloudgear/core" || b.Import.Imported != "env" {
			return "", "", false
		}
	case "member_expression":
		obj, prop := fn.ChildByField("object"), fn.ChildByField("property")
		if obj == nil || prop == nil || obj.Type != "identifier" || prop.Text() != "env" {
			return "", "", false
		}
		b := a.P.RawReference(obj)
		if b == nil || b.Kind != "import" || b.Import == nil || b.Import.Specifier != "@cloudgear/core" || b.Import.Imported != "*" {
			return "", "", false
		}
	default:
		return "", "", false
	}
	for _, c := range args.Children {
		switch c.Type {
		case "string_fragment":
			name += c.Text()
		case "template_substitution", "escape_sequence":
			return "", "env`...` takes a plain variable name, without ${} substitutions or escapes", false
		}
	}
	if !envVariableName.MatchString(name) {
		return "", "env`" + name + "` is not a variable name: use letters, digits and _, not starting with a digit", false
	}
	return name, "", true
}
