package tui

import (
	"go/ast"
	"go/parser"
	"go/token"
	"go/types"
	"io/fs"
	"strings"
	"testing"
)

// Every message of the package is taken somewhere: by its apply, or by a case of a type
// switch or a type assertion. One with neither would be dropped by Model.update without a word, and so would one
// whose apply is not the applier's. One with both would have a case that never runs.
func TestMsgsAreTaken(t *testing.T) {
	t.Parallel()
	fset := token.NewFileSet()
	pkgs, err := parser.ParseDir(fset, ".", func(i fs.FileInfo) bool { return !strings.HasSuffix(i.Name(), "_test.go") }, 0)
	if err != nil {
		t.Fatal(err)
	}
	msgs := map[string]token.Pos{}
	applies, cases, updateCases := map[string]bool{}, map[string]bool{}, map[string]bool{}
	for _, f := range pkgs["tui"].Files {
		for _, d := range f.Decls {
			fn, _ := d.(*ast.FuncDecl)
			recv := ""
			if fn != nil && fn.Recv != nil {
				recv = types.ExprString(fn.Recv.List[0].Type)
			}
			if fn != nil && fn.Name.Name == "apply" && strings.HasSuffix(recv, "Msg") {
				applies[strings.TrimPrefix(recv, "*")] = true
				if sig := types.ExprString(fn.Type); strings.HasPrefix(recv, "*") ||
					sig != "func(m *Model) tea.Cmd" && sig != "func(*Model) tea.Cmd" {
					t.Errorf("%s: (%s) apply is %s: not what applier asks of the message, so it is never called", fset.Position(fn.Pos()), recv, sig)
				}
			}
			ast.Inspect(d, func(n ast.Node) bool {
				switch n := n.(type) {
				case *ast.TypeSpec:
					if strings.HasSuffix(n.Name.Name, "Msg") {
						msgs[n.Name.Name] = n.Pos()
					}
				case *ast.TypeAssertExpr:
					if n.Type != nil { // (nil: a type switch's)
						cases[types.ExprString(n.Type)] = true
					}
				case *ast.TypeSwitchStmt:
					for _, c := range n.Body.List {
						for _, x := range c.(*ast.CaseClause).List {
							name := types.ExprString(x)
							cases[name] = true
							if recv == "*Model" && fn.Name.Name == "update" {
								updateCases[name] = true
							}
						}
					}
				}
				return true
			})
		}
	}
	if len(applies) == 0 || !updateCases["applier"] {
		t.Fatal("no apply found, or Model.update does not call it")
	}
	for name, pos := range msgs {
		switch {
		case !applies[name] && !cases[name]:
			t.Errorf("%s: %s is taken nowhere: give it an apply method (applier)", fset.Position(pos), name)
		case applies[name] && updateCases[name]:
			t.Errorf("%s: %s has an apply and a case in Model.update: only one of them runs", fset.Position(pos), name)
		}
	}
}
