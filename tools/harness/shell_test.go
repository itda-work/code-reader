package main

import (
	"go/ast"
	"go/parser"
	"go/token"
	"slices"
	"testing"
)

// The harness's window.go.main.App has the names of the app's own: what a
// script in the page could call is what the tests try.
func TestBoundIsWhatTheAppBinds(t *testing.T) {
	f, err := parser.ParseFile(token.NewFileSet(), "../../app.go", nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	var app []string
	for _, d := range f.Decls {
		fn, ok := d.(*ast.FuncDecl)
		if !ok || fn.Recv == nil || !fn.Name.IsExported() {
			continue
		}
		if star, ok := fn.Recv.List[0].Type.(*ast.StarExpr); ok && star.X.(*ast.Ident).Name == "App" {
			app = append(app, fn.Name.Name)
		}
	}
	have := slices.Clone(bound)
	slices.Sort(app)
	slices.Sort(have)
	if len(app) == 0 || !slices.Equal(app, have) {
		t.Fatalf("app.go binds\n%v\nthe harness\n%v", app, have)
	}
}
