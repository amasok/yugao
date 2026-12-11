package archtest

import (
	"go/ast"
	"go/parser"
	"go/token"
	"sort"
	"strconv"
	"testing"
)

// A small file someone else may change is read through internal/safefile (Issue #131):
// os.Open and os.ReadFile follow a link and wait on a FIFO. openers are the production
// files that may call them, and why. A new one: read the file with safefile.Read, or add
// it here with the reason it is safe.
var openers = map[string]string{
	"internal/wire/enter.go":              "opens a folder to read its names",
	"internal/workspace/scan.go":          "opens the registered folder to read its names",
	"internal/approvalkey/approvalkey.go": "opens yugao's own folder to sync it",
	"internal/store/store.go":             "reads the copy it has just made in its own temporary folder",
	"internal/tui/input.go":               "reads back the file the user's editor wrote",
	"internal/cli/cli.go":                 "reads --body-file, a file the caller names",
}

// openCalls are the functions that open a file by name and follow a link.
var openCalls = map[string]bool{"Open": true, "ReadFile": true}

func TestOpenIsInTheTable(t *testing.T) {
	var bad []string
	used := map[string]bool{}
	productionFiles(t, func(fset *token.FileSet, f *ast.File, pkg, rel string) {
		uses := openUses(fset, f, rel)
		if len(uses) == 0 {
			return
		}
		used[rel] = true
		if _, ok := openers[rel]; !ok {
			bad = append(bad, uses...)
		}
	})
	for rel := range openers {
		if !used[rel] {
			bad = append(bad, rel+": in the table, but calls neither os.Open nor os.ReadFile (delete it)")
		}
	}
	sort.Strings(bad)
	report(t, bad, "os.Open or os.ReadFile outside the table openers: read a small file with safefile.Read (Issue #131)")
}

// openUses are the calls of os.Open and os.ReadFile in the file f (through a renamed
// import too).
func openUses(fset *token.FileSet, f *ast.File, rel string) []string {
	name := ""
	for _, imp := range f.Imports {
		if p, _ := strconv.Unquote(imp.Path.Value); p == "os" {
			name = "os"
			if imp.Name != nil {
				name = imp.Name.Name
			}
		}
	}
	if name == "" {
		return nil
	}
	var out []string
	if name == "." {
		return []string{rel + ": a dot import of os"}
	}
	ast.Inspect(f, func(n ast.Node) bool {
		sel, ok := n.(*ast.SelectorExpr)
		if !ok {
			return true
		}
		if x, ok := sel.X.(*ast.Ident); ok && x.Name == name && openCalls[sel.Sel.Name] {
			out = append(out, rel+":"+strconv.Itoa(fset.Position(sel.Pos()).Line)+" os."+sel.Sel.Name)
		}
		return true
	})
	return out
}

// The rule sees a call through a renamed import, and a function value.
func TestOpenUsesFindsBreaks(t *testing.T) {
	src := `package p
import o "os"
var read = o.ReadFile
func f() { o.Open("x"); o.OpenFile("x", 0, 0) }
`
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, "p.go", src, parser.SkipObjectResolution)
	if err != nil {
		t.Fatal(err)
	}
	got := openUses(fset, f, "p.go")
	if len(got) != 2 {
		t.Fatalf("openUses = %q, want os.ReadFile and os.Open", got)
	}
}
