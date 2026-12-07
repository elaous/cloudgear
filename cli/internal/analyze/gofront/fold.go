package gofront

import (
	"fmt"
	"go/ast"
	"go/token"
	"strconv"
)

var httpMethods = map[string]string{
	"MethodGet": "GET", "MethodHead": "HEAD", "MethodPost": "POST", "MethodPut": "PUT", "MethodPatch": "PATCH",
	"MethodDelete": "DELETE", "MethodOptions": "OPTIONS",
}

// fold evaluates a string literal, a constant of the same file, http.MethodX and `+` over those.
func (p *Project) fold(f *File, e ast.Expr, what string) (string, error) {
	if s, ok := p.foldString(f, e, 0); ok {
		return s, nil
	}
	return "", fmt.Errorf("%s: %s must be a string literal or a constant declared in the same file", p.pos(e), what)
}

func (p *Project) foldString(f *File, e ast.Expr, depth int) (string, bool) {
	if depth > 16 {
		return "", false
	}
	switch x := e.(type) {
	case *ast.BasicLit:
		if x.Kind != token.STRING {
			return "", false
		}
		s, err := strconv.Unquote(x.Value)
		return s, err == nil
	case *ast.ParenExpr:
		return p.foldString(f, x.X, depth+1)
	case *ast.BinaryExpr:
		if x.Op != token.ADD {
			return "", false
		}
		l, lok := p.foldString(f, x.X, depth+1)
		r, rok := p.foldString(f, x.Y, depth+1)
		return l + r, lok && rok
	case *ast.SelectorExpr:
		if importOf(f, x.X) == "net/http" {
			m, ok := httpMethods[x.Sel.Name]
			return m, ok
		}
	case *ast.Ident:
		d := p.resolveIdent(f, x)
		if d == nil || d.Kind != declConst || d.File != f || d.Index >= len(d.Spec.Values) {
			return "", false
		}
		return p.foldString(f, d.Spec.Values[d.Index], depth+1)
	}
	return "", false
}
