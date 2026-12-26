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

// openFilers are the production files that may call os.OpenFile without a flag that keeps it
// from following a link (noFollowFlags), and why. A new one: read the file with
// safefile.Read, give the flag, or add it here with the reason it is safe.
var openFilers = map[string]string{
	"internal/gitrepo/pushruns.go":  "hashes the hook git would run, which may be a link (git follows it too)",
	"internal/filelock/filelock.go": "makes the flags above the call, noFollow among them",
	"internal/store/store.go":       "Open by a path, which only the tests call (production opens a Location, location.go)",
}

// noFollowFlags are the names that, in os.OpenFile's flags, keep it from following a link:
// O_NOFOLLOW, where the system has it. O_CREATE with O_EXCL does too: it makes a new file.
var noFollowFlags = map[string]bool{"O_NOFOLLOW": true, "noFollow": true, "openFlags": true}

func TestOpenFileFollowsNoLink(t *testing.T) {
	var bad []string
	used := map[string]bool{}
	productionFiles(t, func(fset *token.FileSet, f *ast.File, pkg, rel string) {
		uses := followingOpenFiles(fset, f, rel)
		if len(uses) == 0 {
			return
		}
		used[rel] = true
		if _, ok := openFilers[rel]; !ok {
			bad = append(bad, uses...)
		}
	})
	for rel := range openFilers {
		if !used[rel] {
			bad = append(bad, rel+": in the table openFilers, but has no such os.OpenFile (delete it)")
		}
	}
	sort.Strings(bad)
	report(t, bad, "os.OpenFile that may follow a link, outside the table openFilers (Issue #128)")
}

// followingOpenFiles are the uses of os.OpenFile in the file f but for the calls whose flags
// name one of noFollowFlags (a dot import of os is openUses's to refuse).
func followingOpenFiles(fset *token.FileSet, f *ast.File, rel string) []string {
	name := ""
	for n, p := range importNames(f) {
		if p == "os" {
			name = n
		}
	}
	isOpenFile := func(n ast.Node) bool {
		sel, ok := n.(*ast.SelectorExpr)
		if !ok || sel.Sel.Name != "OpenFile" {
			return false
		}
		x, ok := sel.X.(*ast.Ident)
		return ok && name != "" && x.Name == name
	}
	fine := map[ast.Node]bool{}
	var out []string
	ast.Inspect(f, func(n ast.Node) bool {
		if call, ok := n.(*ast.CallExpr); ok && isOpenFile(call.Fun) && len(call.Args) == 3 {
			flags := map[string]bool{}
			ast.Inspect(call.Args[1], func(a ast.Node) bool {
				if id, ok := a.(*ast.Ident); ok {
					flags[id.Name] = true
					fine[call.Fun] = fine[call.Fun] || noFollowFlags[id.Name]
				}
				return true
			})
			fine[call.Fun] = fine[call.Fun] || flags["O_CREATE"] && flags["O_EXCL"]
		}
		if n != nil && isOpenFile(n) && !fine[n] {
			out = append(out, rel+":"+strconv.Itoa(fset.Position(n.Pos()).Line)+" os.OpenFile")
		}
		return true
	})
	return out
}

func TestFollowingOpenFilesFindsBreaks(t *testing.T) {
	for src, want := range map[string]int{
		`import "os"
func f() { os.OpenFile("x", os.O_RDONLY, 0) }`: 1,
		`import o "os"
func f() { o.OpenFile("x", o.O_CREATE|o.O_RDWR, 0o600) }`: 1,
		`import "os"
var open = os.OpenFile`: 1,
		`import "os"
func f() { os.OpenFile("x", os.O_RDWR|os.O_EXCL, 0) }`: 1,
		`import "os"
func f() { os.OpenFile("x", os.O_RDONLY|noFollow, 0); os.OpenFile("x", os.O_CREATE|os.O_EXCL, 0) }`: 0,
		`import "os"
func f() { os.OpenFile("x", os.O_RDONLY|syscall.O_NOFOLLOW, 0); os.OpenFile("O_EXCL", 0, 0) }`: 1,
		`import os "example.com/other"
func f() { os.OpenFile("x", 0, 0) }`: 0,
	} {
		fset := token.NewFileSet()
		f, err := parser.ParseFile(fset, "p.go", "package p\n"+src, parser.SkipObjectResolution)
		if err != nil {
			t.Fatal(err)
		}
		if got := followingOpenFiles(fset, f, "p.go"); len(got) != want {
			t.Errorf("%q: found %q, want %d", src, got, want)
		}
	}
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
