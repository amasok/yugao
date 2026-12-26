package archtest

import (
	"go/ast"
	"go/parser"
	"go/token"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// aloneScreens are the kinds of confirmation screens approved from their own screen only
// (openspec/changes/archive/2026-12-26-send-all design-approve.md 3 章): ApproveAll takes none of them, and so
// nothing says what the user must have seen of one.
var aloneScreens = []string{"MergePreview", "AlignBasePreview"}

// Every kind of approval says what the user must have seen of it before ApproveAll takes it
// (design-approve.md 2.2): a row of app's table writes seen, and nil only for aloneScreens.
func TestEveryApprovalSaysWhatIsSeen(t *testing.T) {
	f, err := parser.ParseFile(token.NewFileSet(), filepath.Join("..", "app", "approval_kinds.go"), nil, parser.SkipObjectResolution)
	if err != nil {
		t.Fatal(err)
	}
	rows, bad := seenRows(f)
	if len(rows) < 8 {
		t.Fatalf("only %d rows of screenRow found: %v", len(rows), rows)
	}
	for _, b := range bad {
		t.Error(b)
	}
}

// seenRows are the screens of the screenRow literals of f, and what is wrong with their seen.
func seenRows(f *ast.File) (rows, bad []string) {
	ast.Inspect(f, func(n ast.Node) bool {
		lit, ok := n.(*ast.CompositeLit)
		if !ok {
			return true
		}
		ix, ok := lit.Type.(*ast.IndexExpr)
		if !ok {
			return true
		}
		if id, ok := ix.X.(*ast.Ident); !ok || id.Name != "screenRow" {
			return true
		}
		sel, ok := ix.Index.(*ast.SelectorExpr)
		if !ok {
			bad = append(bad, "a screenRow of a type that is not readmodel's")
			return true
		}
		screen := sel.Sel.Name
		rows = append(rows, screen)
		written, isNil := false, false
		for _, e := range lit.Elts {
			kv, ok := e.(*ast.KeyValueExpr)
			if !ok {
				continue
			}
			if k, ok := kv.Key.(*ast.Ident); ok && k.Name == "seen" {
				written = true
				v, ok := kv.Value.(*ast.Ident)
				isNil = ok && v.Name == "nil"
			}
		}
		switch alone := slices.Contains(aloneScreens, screen); {
		case !written:
			bad = append(bad, screen+": its row does not say what is seen of it (seen)")
		case isNil != alone:
			bad = append(bad, screen+": seen is nil for, and only for, a screen approved alone (aloneScreens)")
		}
		return true
	})
	return rows, bad
}

// proofMakers are the functions of app that make a seenProof, and who calls each
// (design-approve.md 2.2・4.3): the TUI's signed records, what the browser's page was given,
// and the TUI's screens of a merge and of several layers.
var proofMakers = map[string][]string{
	"recorded":    {"ApproveAll"},
	"given":       {"ApproveVerified", "ApproveVerifiedGroup"},
	"onOwnScreen": {"ApproveMerge", "ApproveLayers"},
}

// proofPasses are the functions of approvalCore an approval is queued by, and the place of
// its proof among the arguments; queueAll takes it in approveOnce.
var proofPasses = map[string]int{"queue": 3, "queueGroup": 5}

// No approval is queued without a proof of what the user saw: every approveOnce has one, the
// calls that queue give one of proofMakers as it is made, and no other function makes one.
func TestEveryApprovalIsProven(t *testing.T) {
	paths, err := filepath.Glob(filepath.Join("..", "app", "*.go"))
	if err != nil {
		t.Fatal(err)
	}
	var files []*ast.File
	fset := token.NewFileSet()
	for _, path := range paths {
		if strings.HasSuffix(path, "_test.go") {
			continue
		}
		f, err := parser.ParseFile(fset, path, nil, parser.SkipObjectResolution)
		if err != nil {
			t.Fatal(err)
		}
		files = append(files, f)
	}
	n, bad := unproven(files)
	if n != 7 {
		t.Errorf("%d places queue an approval, want 7: look at the new one, and count it here", n)
	}
	for _, b := range bad {
		t.Error(b)
	}
}

// unproven is how many places of files queue an approval, and what is wrong with them.
func unproven(files []*ast.File) (n int, bad []string) {
	called := map[string][]string{}
	for _, f := range files {
		for _, d := range f.Decls {
			fn, ok := d.(*ast.FuncDecl)
			if !ok {
				continue
			}
			name := fn.Name.Name
			if r := fn.Type.Results; r != nil && len(r.List) > 0 {
				if id, ok := r.List[0].Type.(*ast.Ident); ok && id.Name == "seenProof" && proofMakers[name] == nil {
					bad = append(bad, name+" makes a seenProof: not in proofMakers")
				}
			}
			_, passes := proofPasses[name]
			// proof reports whether e is a proof made here, or the one a function of
			// proofPasses was given.
			proof := func(e ast.Expr) bool {
				if id, ok := e.(*ast.Ident); ok {
					return passes && id.Name == "seen"
				}
				call, ok := e.(*ast.CallExpr)
				return ok && proofMakers[calledName(call)] != nil
			}
			ast.Inspect(fn, func(x ast.Node) bool {
				switch x := x.(type) {
				case *ast.CompositeLit:
					if id, ok := x.Type.(*ast.Ident); !ok || id.Name != "approveOnce" {
						return true
					}
					n++
					if !slices.ContainsFunc(x.Elts, func(e ast.Expr) bool {
						kv, ok := e.(*ast.KeyValueExpr)
						if !ok {
							return false
						}
						k, ok := kv.Key.(*ast.Ident)
						return ok && k.Name == "seen" && proof(kv.Value)
					}) {
						bad = append(bad, name+": an approveOnce with no proof of what was seen (seen)")
					}
				case *ast.CallExpr:
					by := calledName(x)
					if proofMakers[by] != nil && !slices.Contains(called[by], name) {
						called[by] = append(called[by], name)
					}
					if at, ok := proofPasses[by]; ok {
						n++
						if len(x.Args) <= at || !proof(x.Args[at]) {
							bad = append(bad, name+": "+by+" with no proof of what was seen")
						}
					}
				}
				return true
			})
		}
	}
	for by, want := range proofMakers {
		for _, name := range called[by] {
			if !slices.Contains(want, name) {
				bad = append(bad, name+" is proven by "+by+": not in proofMakers")
			}
		}
	}
	slices.Sort(bad)
	return n, bad
}

// calledName is the name of the function or the method call calls.
func calledName(call *ast.CallExpr) string {
	switch f := call.Fun.(type) {
	case *ast.Ident:
		return f.Name
	case *ast.SelectorExpr:
		return f.Sel.Name
	}
	return ""
}

// The check itself finds an approval with no proof, one of another's, and a new maker.
func TestUnprovenFinds(t *testing.T) {
	const src = `package app
func (a approvalCore) queue(ctx, by, pl int, seen seenProof, check int) { a.queueAll(ctx, by, approveOnce{seen: seen}) }
func (p *Publish) ApproveAll()   { p.core().queueAll(ctx, by, approveOnce{seen: p.recorded(a, b)}) }
func (p *Publish) ApproveMerge() { p.core().queue(ctx, by, pl, onOwnScreen(by), nil) }
func (p *Publish) ApproveNone()  { p.core().queue(ctx, by, pl, nil, nil) }
func (p *Publish) ApproveBare()  { p.core().queueAll(ctx, by, approveOnce{}) }
func (p *Publish) ApproveOwn(seen seenProof) { p.core().queueGroup(ctx, by, g, rev, plans, seen, now) }
func (p *Publish) ApproveOther() { p.core().queue(ctx, by, pl, onOwnScreen(by), nil) }
func anything() seenProof        { return nil }
`
	f, err := parser.ParseFile(token.NewFileSet(), "x.go", src, 0)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{
		"ApproveBare: an approveOnce with no proof of what was seen (seen)",
		"ApproveNone: queue with no proof of what was seen",
		"ApproveOther is proven by onOwnScreen: not in proofMakers",
		"ApproveOwn: queueGroup with no proof of what was seen",
		"anything makes a seenProof: not in proofMakers",
	}
	if n, bad := unproven([]*ast.File{f}); n != 7 || !slices.Equal(bad, want) {
		t.Errorf("%d places, wrong %q", n, bad)
	}
}

// The check itself finds a row with no seen, and a nil one that should not be.
func TestSeenRowsFindsWhatIsMissing(t *testing.T) {
	const src = `package app
var _ = []any{
	screenRow[readmodel.EditPreview]{op: 1},
	screenRow[readmodel.LinkPreview]{seen: nil},
	screenRow[readmodel.MergePreview]{seen: seeOps},
	screenRow[readmodel.AlignBasePreview]{seen: nil},
	screenRow[readmodel.ReviewPreview]{seen: seeReview},
}`
	f, err := parser.ParseFile(token.NewFileSet(), "x.go", src, 0)
	if err != nil {
		t.Fatal(err)
	}
	if rows, bad := seenRows(f); len(rows) != 5 || len(bad) != 3 {
		t.Errorf("rows %v, wrong %v", rows, bad)
	}
}
