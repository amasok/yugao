package archtest

import (
	"go/ast"
	"go/importer"
	"go/parser"
	"go/token"
	"go/types"
	"path/filepath"
	"strconv"
	"testing"
)

// An approval's operations go into the store signed, and are thrown away with their
// approval revoked first, only in app's approval core (#330, ADR 0100): an operation
// discarded elsewhere would leave a signature that is good and not revoked, and whoever can
// write the store could bring the operation back.

const approvalCoreFile = "approval_core.go"

// opStoreRules keep the store's writes of the operations in app, whose files
// TestOnlyTheApprovalCorePutsAndDiscardsOps looks at.
var opStoreRules = []selectorRule{
	{pkg: "", names: []string{"InsertOp", "UpdateOp"}, allowed: []string{"internal/app", "internal/store"},
		why: "the operations are written by app's use cases only"},
}

func TestOpsAreWrittenByAppOnly(t *testing.T) {
	bad, err := selectorViolations(filepath.Join("..", ".."), opStoreRules)
	if err != nil {
		t.Fatal(err)
	}
	report(t, bad, "the outbox's operations are written outside internal/app")
}

func TestOnlyTheApprovalCorePutsAndDiscardsOps(t *testing.T) {
	l := loadSources(t, []string{"internal/app"})
	p := l.pkgs[0]
	var bad []string
	core := map[string]int{}
	for _, u := range opUses(l.fset, p.files, p.info) {
		if u.file == approvalCoreFile {
			core[u.what]++
			continue
		}
		bad = append(bad, "internal/app/"+u.file+":"+strconv.Itoa(u.line)+": "+u.what)
	}
	report(t, bad, "an operation is put or discarded outside app's approval core (approve with approvalCore.queue, throw away with discardOp)")
	for _, what := range []string{"InsertOp", "Op.Discard"} {
		if core[what] != 1 {
			t.Errorf("the approval core uses %s %d times, want once (queueAll, discardOp)", what, core[what])
		}
	}
}

// opUse is a place that puts an operation, or discards one.
type opUse struct {
	file string
	line int
	what string
}

// opUses are the places of files that put an operation (InsertOp, of whatever interface) or
// discard one: outbox's Op.Discard, a method of its shape behind an interface, and the state
// outbox.Discarded used but to be compared with (==, != and case). A call, or the function
// as a value.
func opUses(fset *token.FileSet, files []*ast.File, info *types.Info) []opUse {
	var out []opUse
	for _, f := range files {
		compared := map[ast.Node]bool{} // the names only compared with
		compare := func(es ...ast.Expr) {
			for _, e := range es {
				if s, ok := e.(*ast.SelectorExpr); ok {
					compared[s.Sel] = true
				}
			}
		}
		ast.Inspect(f, func(n ast.Node) bool {
			switch x := n.(type) {
			case *ast.BinaryExpr:
				if x.Op == token.EQL || x.Op == token.NEQ {
					compare(x.X, x.Y)
				}
			case *ast.CaseClause:
				compare(x.List...)
			}
			id, ok := n.(*ast.Ident)
			if !ok || info.Uses[id] == nil || compared[id] {
				return true
			}
			what := ""
			switch obj := info.Uses[id].(type) {
			case *types.Func:
				if obj.Name() == "InsertOp" {
					what = "InsertOp"
				} else if obj.Name() == "Discard" && discardsOp(obj) {
					what = "Op.Discard"
				}
			case *types.Const:
				if obj.Name() == "Discarded" && obj.Pkg() != nil && obj.Pkg().Path() == outboxPath {
					what = "outbox.Discarded"
				}
			}
			if what != "" {
				pos := fset.Position(id.Pos())
				out = append(out, opUse{filepath.Base(pos.Filename), pos.Line, what})
			}
			return true
		})
	}
	return out
}

// discardsOp reports whether fn, named Discard, is outbox.Op's, or may be it behind an
// interface: its one parameter is a time.
func discardsOp(fn *types.Func) bool {
	sig := fn.Type().(*types.Signature)
	return sig.Recv() != nil && sig.Params().Len() == 1 && types.TypeString(sig.Params().At(0).Type(), nil) == "time.Time"
}

// TestOpUsesFinds checks the check.
func TestOpUsesFinds(t *testing.T) {
	fset := token.NewFileSet()
	const outboxSrc = `package outbox
import "time"
type State string
const (
	Held      State = "held"
	Discarded State = "discarded"
)
type Op struct{ State State }
func (o *Op) Discard(now time.Time) error { o.State = Discarded; return nil }
`
	std := importer.ForCompiler(fset, "source", nil)
	parse := func(name, src string) *ast.File {
		f, err := parser.ParseFile(fset, name, src, parser.SkipObjectResolution)
		if err != nil {
			t.Fatal(err)
		}
		return f
	}
	outbox, err := (&types.Config{Importer: std}).Check(outboxPath, fset, []*ast.File{parse("outbox.go", outboxSrc)}, nil)
	if err != nil {
		t.Fatal(err)
	}
	imp := importerFunc(func(path string) (*types.Package, error) {
		if path == outboxPath {
			return outbox, nil
		}
		return std.Import(path)
	})
	const head = `package app
import (
	"time"
	ob "` + outboxPath + `"
)
type Tx interface{ InsertOp(ob.Op) error; UpdateOp(ob.Op) error }
type thread struct{}
func (thread) Discard(id string) error { return nil }
var _ time.Time
`
	for src, want := range map[string]int{
		`func f(tx Tx, o ob.Op) error { return tx.InsertOp(o) }`:                                            1,
		`func f(tx Tx) func(ob.Op) error { return tx.InsertOp }`:                                            1,
		`func f(tx any, o ob.Op) { tx.(interface{ InsertOp(ob.Op) error }).InsertOp(o) }`:                   1,
		`func f(tx Tx, o ob.Op) error { return tx.UpdateOp(o) }`:                                            0,
		`func f(o ob.Op, now time.Time) error { return o.Discard(now) }`:                                    1,
		`var f = (*ob.Op).Discard`:                                                                          1,
		`func f(o interface{ Discard(time.Time) error }, now time.Time) error { return o.Discard(now) }`:    1,
		`func f(o ob.Op) ob.Op { o.State = ob.Discarded; return o }`:                                        1,
		`func f(o ob.Op) ob.Op { o.State = ob.Held; return o }`:                                             0,
		`func f(o ob.Op) bool { return o.State != ob.Discarded }`:                                           0,
		`func f(o ob.Op) bool { switch o.State { case ob.Held, ob.Discarded: return true }; return false }`: 0,
		`func f(x thread) error {return x.Discard("t") }`:                                                   0,
	} {
		file := parse("x.go", head+src)
		info := newInfo()
		if _, err := (&types.Config{Importer: imp}).Check("app", fset, []*ast.File{file}, info); err != nil {
			t.Fatalf("%q: %v", src, err)
		}
		if got := opUses(fset, []*ast.File{file}, info); len(got) != want {
			t.Errorf("%q: found %v, want %d", src, got, want)
		}
	}
	if got := fileViolations(fset, parse("y.go", "package wire\nfunc f(tx interface{ UpdateOp() }) { tx.UpdateOp() }"),
		"internal/wire", "internal/wire/y.go", opStoreRules); len(got) != 1 {
		t.Errorf("wire writing an operation: found %q", got)
	}
}

// importerFunc is a function as a types.Importer.
type importerFunc func(path string) (*types.Package, error)

func (f importerFunc) Import(path string) (*types.Package, error) { return f(path) }
