package gofront

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
)

// DeclaredArchitecture finds the literal argument of functions.WithArchitecture in the setup's directory. It parses
// every non-test file whatever its build constraints, so it does not depend on the architecture it looks for. It
// returns "" when none is declared; files that do not parse are skipped, and Load reports them.
func DeclaredArchitecture(root, entry string) (string, error) {
	absRoot, err := filepath.Abs(root)
	if err != nil {
		return "", err
	}
	dir := filepath.Dir(entry)
	entries, err := os.ReadDir(dir)
	if err != nil {
		return "", err
	}
	var names []string
	for _, e := range entries {
		if n := e.Name(); strings.HasSuffix(n, ".go") && !strings.HasSuffix(n, "_test.go") {
			names = append(names, n)
		}
	}
	sort.Strings(names)
	fset := token.NewFileSet()
	for _, name := range names {
		path := filepath.Join(dir, name)
		if _, err := within(absRoot, path); err != nil {
			return "", err
		}
		if st, err := os.Stat(path); err != nil || st.Size() > maxSourceBytes {
			continue
		}
		src, err := os.ReadFile(path)
		if err != nil {
			continue
		}
		tree, err := parser.ParseFile(fset, path, src, 0)
		if err != nil {
			continue
		}
		if arch := architectureIn(tree); arch != "" {
			return arch, nil
		}
	}
	return "", nil
}

func architectureIn(tree *ast.File) string {
	locals := map[string]bool{}
	for _, spec := range tree.Imports {
		path, _ := strconv.Unquote(spec.Path.Value)
		if path != libBase+"functions" {
			continue
		}
		name := "functions"
		if spec.Name != nil {
			name = spec.Name.Name
		}
		locals[name] = true
	}
	consts := map[string]string{}
	for _, decl := range tree.Decls {
		if gen, ok := decl.(*ast.GenDecl); ok && gen.Tok == token.CONST {
			for _, s := range gen.Specs {
				spec := s.(*ast.ValueSpec)
				for i, n := range spec.Names {
					if i < len(spec.Values) {
						if lit, ok := spec.Values[i].(*ast.BasicLit); ok && lit.Kind == token.STRING {
							consts[n.Name], _ = strconv.Unquote(lit.Value)
						}
					}
				}
			}
		}
	}
	found := ""
	ast.Inspect(tree, func(n ast.Node) bool {
		call, ok := n.(*ast.CallExpr)
		if !ok || found != "" || len(call.Args) != 1 {
			return found == ""
		}
		sel, ok := call.Fun.(*ast.SelectorExpr)
		pkg, isID := ast.Expr(nil), false
		if ok {
			pkg = sel.X
		}
		id, isID := pkg.(*ast.Ident)
		if !ok || !isID || !locals[id.Name] || sel.Sel.Name != "WithArchitecture" {
			return true
		}
		switch arg := call.Args[0].(type) {
		case *ast.BasicLit:
			if arg.Kind == token.STRING {
				found, _ = strconv.Unquote(arg.Value)
			}
		case *ast.Ident:
			found = consts[arg.Name]
		}
		return true
	})
	return found
}
