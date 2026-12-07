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
	switch {
	case errors.Is(err, errFoldNodes):
		return "", fmt.Errorf("%s: %s is too complex to fold (more than %d evaluations)", p.pos(e), what, maxFoldNodes)
	case errors.Is(err, errFoldBytes):
		return "", fmt.Errorf("%s: %s is longer than %d KB once folded", p.pos(e), what, maxFoldBytes>>10)
	}
	if errors.Is(err, errFoldDepth) {
		return "", fmt.Errorf("%s: %s is nested more than %d levels deep", p.pos(e), what, maxFoldDepth)
	}
	return "", fmt.Errorf("%s: %s must be a string literal or a constant declared in the same file", p.pos(e), what)
}

const (
	maxFoldDepth = 256
	maxFoldNodes = 10000
	maxFoldBytes = 64 << 10
)

var (
	errFoldDepth = errors.New("constant nested too deeply")
	errNotString = errors.New("not a string")
	errFoldNodes = errors.New("constant too complex")
	errFoldBytes = errors.New("constant too long")
)

func (p *Project) foldString(f *File, e ast.Expr, depth int) (string, bool) {
	s, err := p.foldExpr(f, e, depth)
	return s, err == nil
}

func (p *Project) foldExpr(f *File, e ast.Expr, depth int) (string, error) {
	if depth > maxFoldDepth {
		return "", errFoldDepth
	}
	if p.foldBudget--; p.foldBudget < 0 {
		return "", errFoldNodes
	}
	switch x := e.(type) {
	case *ast.BasicLit:
		if x.Kind != token.STRING {
			return "", errNotString
		}
		v, err := strconv.Unquote(x.Value)
		if err == nil && len(v) > maxFoldBytes {
			err = errFoldBytes
		}
		return v, err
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
		if err == nil && len(l)+len(r) > maxFoldBytes {
			err = errFoldBytes
		}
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
