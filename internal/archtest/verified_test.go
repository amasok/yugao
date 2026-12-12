package archtest

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"sort"
	"strings"
	"testing"
)

// The Remote's methods take an outbox.Verified (Issue #141): an operation reaches GitHub
// only once its signature and its revocations were checked with the key only the host
// has. outbox.Verify takes the checker it is given, so the one production call of it is
// app's approval core, which hands it the Signer.

// verifyCallers are the production files allowed to call outbox.Verify.
var verifyCallers = map[string]bool{
	"internal/app/approval_core.go": true,
}

func TestOnlyTheApprovalCoreVerifies(t *testing.T) {
	root, err := filepath.Abs(filepath.Join("..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	var bad []string
	found := 0
	for _, dir := range []string{"cmd", "internal"} {
		err := filepath.WalkDir(filepath.Join(root, dir), func(path string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			n := d.Name()
			if d.IsDir() || !strings.HasSuffix(n, ".go") || strings.HasSuffix(n, "_test.go") {
				return nil
			}
			rel, err := filepath.Rel(root, path)
			if err != nil {
				return err
			}
			rel = filepath.ToSlash(rel)
			f, err := parser.ParseFile(token.NewFileSet(), path, nil, parser.SkipObjectResolution)
			if err != nil {
				return err
			}
			for _, c := range verifyCalls(f) {
				if verifyCallers[rel] {
					found++
					continue
				}
				bad = append(bad, rel+": "+c)
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	sort.Strings(bad)
	report(t, bad, "outbox.Verify is called outside app's approval core")
	if found == 0 {
		t.Error("the approval core calls outbox.Verify nowhere: the check looks at nothing")
	}
}

// TestVerifyCallsFinds checks the check.
func TestVerifyCallsFinds(t *testing.T) {
	for src, want := range map[string]int{
		`package x
func f() { outbox.Verify(o, c) }`: 1,
		`package x
func f() { v, _ := outbox.Verify(o, c); _ = v }`: 1,
		`package x
var g = outbox.Verify`: 1,
		`package x
func f() { s.signer.Verify(m, sig) }`: 0,
		`package x
func f() { outbox.Verified{}.Op() }`: 0,
		`package x
import ob "github.com/amasok/yugao/internal/domain/outbox"
func f() { ob.Verify(o, c) }`: 1,
		`package x
import . "github.com/amasok/yugao/internal/domain/outbox"
func f() { Verify(o, c) }`: 1,
	} {
		f, err := parser.ParseFile(token.NewFileSet(), "x.go", src, parser.SkipObjectResolution)
		if err != nil {
			t.Fatal(err)
		}
		if got := len(verifyCalls(f)); got != want {
			t.Errorf("%q: %d found, want %d", src, got, want)
		}
	}
}

// outboxPath is the import path of the outbox package.
const outboxPath = "github.com/amasok/yugao/internal/domain/outbox"

// verifyCalls are the uses of outbox.Verify in f (a call, or the function as a value),
// under whatever name f imports outbox; a dot import of outbox counts as one.
func verifyCalls(f *ast.File) []string {
	names := map[string]bool{"outbox": true}
	var out []string
	for _, im := range f.Imports {
		if strings.Trim(im.Path.Value, "`\"") != outboxPath || im.Name == nil {
			continue
		}
		if im.Name.Name == "." {
			out = append(out, "import . outbox")
		}
		names[im.Name.Name] = true
	}
	ast.Inspect(f, func(n ast.Node) bool {
		sel, ok := n.(*ast.SelectorExpr)
		if !ok || sel.Sel.Name != "Verify" {
			return true
		}
		if x, ok := sel.X.(*ast.Ident); ok && names[x.Name] {
			out = append(out, "outbox.Verify")
		}
		return true
	})
	return out
}
