package main

import (
	"go/ast"
	"go/parser"
	"go/token"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

func TestUsageListsEveryParsedOption(t *testing.T) {
	file, err := parser.ParseFile(token.NewFileSet(), "main.go", nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, decl := range file.Decls {
		fn, ok := decl.(*ast.FuncDecl)
		if !ok || fn.Name.Name != "parse" {
			continue
		}
		ast.Inspect(fn, func(n ast.Node) bool {
			sw, ok := n.(*ast.SwitchStmt)
			if !ok {
				return true
			}
			if id, ok := sw.Tag.(*ast.Ident); !ok || id.Name != "name" {
				return true
			}
			for _, stmt := range sw.Body.List {
				for _, expr := range stmt.(*ast.CaseClause).List {
					lit, ok := expr.(*ast.BasicLit)
					if !ok {
						continue
					}
					name, err := strconv.Unquote(lit.Value)
					if err != nil {
						t.Fatal(err)
					}
					names = append(names, name)
				}
			}
			return false
		})
	}
	if len(names) < 20 {
		t.Fatalf("found only %d options in parse; the test no longer reads the switch", len(names))
	}
	_, options, found := strings.Cut(usage, "\nOptions:\n")
	if !found {
		t.Fatal("usage has no Options section")
	}
	for _, name := range append(names, "version") {
		entry := regexp.MustCompile(`(?m)^ +(-\w, )?--` + regexp.QuoteMeta(name) + `( |$)`)
		if !entry.MatchString(options) {
			t.Errorf("usage does not list --%s under Options", name)
		}
	}
	if !regexp.MustCompile(`(?m)^ +-h, --help `).MatchString(options) {
		t.Error("usage does not list -h under Options")
	}
}
