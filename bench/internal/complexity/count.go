// Package complexity measures decoder source code for tests and benchmarks.
// It has no role during encoding or playback.
package complexity

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"strings"
)

// countNamed selects the listed functions and methods, e.g. "Open Voice.Read".
func countNamed(file, names string) (functions, decisions int, err error) {
	wanted := map[string]bool{}
	for _, name := range strings.Fields(names) {
		wanted[name] = true
	}
	err = inspect(file, func(name string, n int) {
		if wanted[name] {
			delete(wanted, name)
			functions++
			decisions += n
		}
	})
	if err == nil && len(wanted) > 0 {
		err = fmt.Errorf("update complexity scope in %s, missing %v", file, wanted)
	}
	return
}

func inspect(file string, visit func(string, int)) error {
	f, err := parser.ParseFile(token.NewFileSet(), file, nil, 0)
	if err != nil {
		return err
	}
	for _, decl := range f.Decls {
		fn, ok := decl.(*ast.FuncDecl)
		if !ok || fn.Body == nil {
			continue
		}
		name := fn.Name.Name
		if fn.Recv != nil {
			typ := fn.Recv.List[0].Type
			if ptr, ok := typ.(*ast.StarExpr); ok {
				typ = ptr.X
			}
			if id, ok := typ.(*ast.Ident); ok {
				name = id.Name + "." + name
			}
		}
		n := 0
		ast.Inspect(fn.Body, func(node ast.Node) bool {
			switch v := node.(type) {
			case *ast.IfStmt, *ast.ForStmt, *ast.RangeStmt:
				n++
			case *ast.CaseClause:
				if v.List != nil {
					n++
				}
			case *ast.BinaryExpr:
				if v.Op == token.LAND || v.Op == token.LOR {
					n++
				}
			}
			return true
		})
		visit(name, n)
	}
	return nil
}
