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

// msgTakers are the functions that take messages, by the program whose messages they are:
// only a case there counts. One elsewhere looks at a message on its way (saidLeaving,
// gotPeek's removal of an editor's folder), and would hide that nothing takes it.
var msgTakers = map[string]string{
	"*Model.update":         "repository",
	"*webKeys.update":       "repository",
	"*CrossModel.Update":    "cross",
	"*CrossModel.updateMsg": "cross",
	"*CrossModel.gotInner":  "cross",
	"*CrossModel.gotHere":   "cross",
	"*glyphProbe.Update":    "probe",
}

// takenByAssert are the type assertions that take a message, "function message": any other
// only looks at it on its way (CrossModel.Update's at crossTickMsg) and counts for nothing.
// Each must be there: one of two is not made up for by the other.
var takenByAssert = map[string]bool{
	"*CrossModel.Update quitMsg":     true,
	"*CrossModel.gotInner navOutMsg": true,
	"*CrossModel.gotHere navOutMsg":  true,
}

// takenByBoth are the messages the repository's screen and the cross-repo view each take on
// their own, either being the program: a taking away of one is not made up for by the other.
var takenByBoth = map[string]bool{"nudgeTickMsg": true, "wkMsg": true}

// Every message of the package is taken: by its apply (Model.update's), or by a case of a
// type switch of msgTakers, or by an assertion of takenByAssert. One with neither would be dropped without a
// word, and so would one whose apply is not the applier's. One with both an apply and a case
// in Model.update would have one of them that never runs.
func TestMsgsAreTaken(t *testing.T) {
	t.Parallel()
	fset := token.NewFileSet()
	pkgs, err := parser.ParseDir(fset, ".", func(i fs.FileInfo) bool { return !strings.HasSuffix(i.Name(), "_test.go") }, 0)
	if err != nil {
		t.Fatal(err)
	}
	msgs := map[string]token.Pos{}
	applies, updateCases := map[string]bool{}, map[string]bool{}
	takenBy := map[string]map[string]bool{} // message → programs
	take := func(name, program string) {
		if takenBy[name] == nil {
			takenBy[name] = map[string]bool{}
		}
		takenBy[name][program] = true
	}
	found, asserted := map[string]bool{}, map[string]bool{}
	for _, f := range pkgs["tui"].Files {
		for _, d := range f.Decls {
			fn, _ := d.(*ast.FuncDecl)
			recv, name := "", ""
			if fn != nil && fn.Recv != nil {
				recv = types.ExprString(fn.Recv.List[0].Type)
				name = recv + "." + fn.Name.Name
			}
			program, taker := msgTakers[name]
			if taker {
				found[name] = true
			}
			if fn != nil && fn.Name.Name == "apply" && strings.HasSuffix(recv, "Msg") {
				msg := strings.TrimPrefix(recv, "*")
				applies[msg] = true
				take(msg, "repository")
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
					if n.Type == nil { // a type switch's
						return true
					}
					if msg := types.ExprString(n.Type); takenByAssert[name+" "+msg] {
						asserted[name+" "+msg] = true
						take(msg, program)
					}
				case *ast.TypeSwitchStmt:
					if !taker {
						return true
					}
					for _, c := range n.Body.List {
						for _, x := range c.(*ast.CaseClause).List {
							take(types.ExprString(x), program)
							if name == "*Model.update" {
								updateCases[types.ExprString(x)] = true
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
	for name := range msgTakers {
		if !found[name] {
			t.Errorf("msgTakers has %s, which is no more", name)
		}
	}
	for name := range takenByAssert {
		if !asserted[name] {
			t.Errorf("takenByAssert has %s, which is no more", name)
		}
	}
	for name := range takenByBoth {
		if _, ok := msgs[name]; !ok {
			t.Errorf("takenByBoth has %s, which is no more", name)
		}
	}
	for name, pos := range msgs {
		both := takenBy[name]["repository"] && takenBy[name]["cross"]
		switch {
		case len(takenBy[name]) == 0:
			t.Errorf("%s: %s is taken nowhere: give it an apply method (applier), or put the function that takes it in msgTakers", fset.Position(pos), name)
		case applies[name] && updateCases[name]:
			t.Errorf("%s: %s has an apply and a case in Model.update: only one of them runs", fset.Position(pos), name)
		case takenByBoth[name] && !both:
			t.Errorf("%s: %s is taken by only one of the repository's screen and the cross-repo view (takenByBoth)", fset.Position(pos), name)
		case !takenByBoth[name] && both:
			t.Errorf("%s: %s is taken by the repository's screen and by the cross-repo view: put it in takenByBoth", fset.Position(pos), name)
		}
	}
}
