package archtest

import (
	"go/ast"
	"go/parser"
	"go/token"
	"path/filepath"
	"slices"
	"testing"
)

// aloneScreens are the kinds of confirmation screens approved from their own screen only
// (openspec/changes/send-all design-approve.md 3 章): ApproveAll takes none of them, and so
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
