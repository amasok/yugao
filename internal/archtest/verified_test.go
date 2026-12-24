package archtest

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"testing"
)

// app.RemoteSender's methods take an outbox.Verified (Issue #141): an operation reaches GitHub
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

// TestOnlyVerifyMakesAVerified checks the outbox package itself, where the compiler lets any
// function make a Verified (#326): only Verify does, and nothing there calls it.
func TestOnlyVerifyMakesAVerified(t *testing.T) {
	paths, err := filepath.Glob(filepath.Join("..", "domain", "outbox", "*.go"))
	if err != nil {
		t.Fatal(err)
	}
	var bad []string
	declared := false
	for _, path := range paths {
		if strings.HasSuffix(path, "_test.go") {
			continue
		}
		f, err := parser.ParseFile(token.NewFileSet(), path, nil, parser.SkipObjectResolution)
		if err != nil {
			t.Fatal(err)
		}
		declared = declared || slices.ContainsFunc(f.Decls, isVerify)
		for _, p := range verifiedInside(f) {
			bad = append(bad, filepath.Base(path)+": "+p)
		}
	}
	report(t, bad, "internal/domain/outbox makes a Verified, or verifies, outside Verify")
	if !declared {
		t.Error("no function Verify in internal/domain/outbox: the check looks at nothing")
	}
}

func isVerify(d ast.Decl) bool {
	fd, ok := d.(*ast.FuncDecl)
	return ok && fd.Recv == nil && fd.Name.Name == "Verify"
}

// verifiedInside are the places in f, a file of the outbox package, that name the type
// Verified or the function Verify outside Verify's own declaration, but for the type's
// declaration and the methods a Verified has by value (which cannot change the one they are
// called on).
func verifiedInside(f *ast.File) []string {
	fine := map[*ast.Ident]bool{} // a name that is not the type's or the function's
	var out []string
	for _, d := range f.Decls {
		if isVerify(d) {
			continue
		}
		if fd, ok := d.(*ast.FuncDecl); ok && fd.Recv != nil {
			fine[fd.Name] = true
			if id, ok := fd.Recv.List[0].Type.(*ast.Ident); ok {
				fine[id] = true
			}
		}
		ast.Inspect(d, func(n ast.Node) bool {
			switch x := n.(type) {
			case *ast.TypeSpec:
				if _, ok := x.Type.(*ast.StructType); ok && !x.Assign.IsValid() {
					fine[x.Name] = true
				}
			case *ast.SelectorExpr:
				fine[x.Sel] = true
			case *ast.Field:
				for _, id := range x.Names {
					fine[id] = true
				}
			case *ast.KeyValueExpr:
				if id, ok := x.Key.(*ast.Ident); ok {
					fine[id] = true
				}
			case *ast.Ident:
				if !fine[x] && (x.Name == "Verified" || x.Name == "Verify") {
					out = append(out, x.Name)
				}
			}
			return true
		})
	}
	return out
}

// TestVerifiedInsideFinds checks the check.
func TestVerifiedInsideFinds(t *testing.T) {
	for src, want := range map[string]int{
		`type Verified struct { op *Op }
func Verify(o Op, c Checker) (Verified, error) { return Verified{op: &o}, nil }
func (v Verified) Op() Op { return *v.op }`: 0,
		`type Op struct { Verify bool }
type Checker interface { Verify(msg []byte) bool }
func (o *Op) again() { o.Verify = true; _ = Op{Verify: true} }`: 0,
		`func Trust(o Op) Verified { return Verified{op: &o} }`:                  2,
		`func trust(o Op) any { return Verified{op: &o} }`:                       1,
		`func trust(o Op) any { v := new(Verified); v.op = &o; return *v }`:      1,
		`func (v *Verified) set(o Op) { v.op = &o }`:                             1,
		`func (v Verified) with(o Op) Verified { v.op = &o; return v }`:          1,
		`func all(os []Op, c Checker) { for _, o := range os { Verify(o, c) } }`: 1,
		`var check = Verify`:    1,
		`type Sure = Verified`:  1,
		`type Sure Verified`:    1,
		`func (c key) Verify()`: 0,
	} {
		f, err := parser.ParseFile(token.NewFileSet(), "x.go", "package outbox\n"+src, parser.SkipObjectResolution)
		if err != nil {
			t.Fatal(err)
		}
		if got := verifiedInside(f); len(got) != want {
			t.Errorf("%q: found %q, want %d", src, got, want)
		}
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
