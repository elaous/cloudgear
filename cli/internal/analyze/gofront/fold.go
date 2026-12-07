package gofront

import (
	"errors"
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
	s, err := p.foldExpr(f, e, 0)
	if err == nil {
		return s, nil
	}
	if errors.Is(err, errFoldDepth) {
		return "", fmt.Errorf("%s: %s is nested more than %d levels deep", p.pos(e), what, maxFoldDepth)
	}
	return "", fmt.Errorf("%s: %s must be a string literal or a constant declared in the same file", p.pos(e), what)
}

const maxFoldDepth = 256

var (
	errFoldDepth = errors.New("constant nested too deeply")
	errNotString = errors.New("not a string")
)

func (p *Project) foldString(f *File, e ast.Expr, depth int) (string, bool) {
	s, err := p.foldExpr(f, e, depth)
	return s, err == nil
}

func (p *Project) foldExpr(f *File, e ast.Expr, depth int) (string, error) {
	if depth > maxFoldDepth {
		return "", errFoldDepth
	}
	switch x := e.(type) {
	case *ast.BasicLit:
		if x.Kind != token.STRING {
			return "", errNotString
		}
		return strconv.Unquote(x.Value)
	case *ast.ParenExpr:
		return p.foldExpr(f, x.X, depth+1)
	case *ast.BinaryExpr:
		if x.Op != token.ADD {
			return "", errNotString
		}
		l, err := p.foldExpr(f, x.X, depth+1)
		if err != nil {
			return "", err
		}
		r, err := p.foldExpr(f, x.Y, depth+1)
		return l + r, err
	case *ast.SelectorExpr:
		if importOf(f, x.X) == "net/http" {
			if m, ok := httpMethods[x.Sel.Name]; ok {
				return m, nil
			}
		}
	case *ast.Ident:
		d := p.resolveIdent(f, x)
		if d == nil || d.Kind != declConst || d.File != f || d.Index >= len(d.Spec.Values) {
			return "", errNotString
		}
		return p.foldExpr(f, d.Spec.Values[d.Index], depth+1)
	}
	return "", errNotString
}
