package archtest

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"go/types"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// Every use case that is given its writer (an actor.Actor) and writes to the store checks
// the writer before it writes (ADR 0101, #326): with actor.Check, or by handing the writer
// to a function that does. It is followed by type through the functions of internal/app:
//   - a write is a call of a function app.Tx has and app.ReadTx has not, a call of a function
//     that comes to one, or a transaction handed to a function not known here (a callback);
//   - the check comes before the write, in the write's block or one around it, with the
//     function's own writer, and a refusal returns.
//
// Which operation is checked is not looked at: the use cases' own tests do that. Nor are
// these followed: a write called through a function kept in a field or a map (opHandlers), a
// refusal that a function on the way takes and does not return, and a second writer inside a
// struct that is given.

// loopCheckers are the functions taken as a check of their writer though they check it in a
// loop (which may go round no times), and why that is enough.
var loopCheckers = map[string]string{
	"groupMay": "checks the writer for the operation of every screen of the group, and refuses a group of none",
}

// writerless are the use cases that write and are given no writer, and why.
var writerless = map[string]string{
	"Publish.Send":         "sends what is approved already: each operation's signature is checked, and the approval has its writer",
	"Publish.FollowMerges": "records what became of the merges GitHub was asked for: approved and checked as Publish.Send's",
}

func TestEveryWriterIsChecked(t *testing.T) {
	l := loadSources(t, []string{"internal/app"})
	p := l.pkgs[0]
	w := newWriters(l.fset, p.files, p.info)
	entries, bad := w.problems()
	if len(entries) < 50 {
		t.Errorf("only %d use cases with a writer come to a write: the check looks at too little: %v", len(entries), entries)
	}
	var out []string
	for name, why := range bad {
		out = append(out, name+": "+strings.Join(why, "; "))
	}
	nameless := map[string]bool{}
	for fn := range w.decls {
		if fn.Exported() && w.writing[fn] && !takesActor(fn) {
			nameless[funcName(fn)] = true
		}
	}
	for name := range nameless {
		if writerless[name] == "" {
			out = append(out, name+": writes and is given no writer (give it an actor.Actor, or say why not in writerless)")
		}
	}
	for name := range writerless {
		if !nameless[name] {
			out = append(out, name+": in writerless, but it writes nothing, is given a writer, or is gone (take it out)")
		}
	}
	for name := range loopCheckers {
		if !w.checksInLoop(name) {
			out = append(out, name+": in loopCheckers, but it does not check its writer in a loop (take it out)")
		}
	}
	report(t, out, "use cases that write to the store with a writer not checked (call actor.Check first: at the start of the function, with the parameter itself and not a copy, returning the refusal; ADR 0101)")
}

// writers is what is known of the functions of one package (internal/app).
type writers struct {
	fset  *token.FileSet
	info  *types.Info
	decls map[*types.Func]*ast.FuncDecl
	// named are the package's types that are not interfaces, to follow a call through an
	// interface to every type that may be behind it.
	named   []*types.Named
	tx      *types.Named
	txOnly  map[string]bool // the functions of Tx that ReadTx has not
	writing map[*types.Func]bool
	open    map[string][]string // openWrites' answers, by function and parameter
}

func newWriters(fset *token.FileSet, files []*ast.File, info *types.Info) *writers {
	w := &writers{fset: fset, info: info, decls: map[*types.Func]*ast.FuncDecl{}, txOnly: map[string]bool{},
		writing: map[*types.Func]bool{}, open: map[string][]string{}}
	var readTx *types.Named
	for _, f := range files {
		for _, d := range f.Decls {
			if fd, ok := d.(*ast.FuncDecl); ok && fd.Body != nil {
				if fn, ok := info.Defs[fd.Name].(*types.Func); ok {
					w.decls[fn] = fd
				}
			}
		}
	}
	for _, obj := range info.Defs {
		tn, ok := obj.(*types.TypeName)
		if !ok || tn.Parent() != tn.Pkg().Scope() {
			continue
		}
		n, ok := tn.Type().(*types.Named)
		if !ok {
			continue
		}
		switch tn.Name() {
		case "Tx":
			w.tx = n
		case "ReadTx":
			readTx = n
		}
		if !types.IsInterface(n) {
			w.named = append(w.named, n)
		}
	}
	if w.tx == nil || readTx == nil {
		panic("archtest: no Tx and ReadTx in the package")
	}
	for f := range w.tx.Underlying().(*types.Interface).Methods() {
		w.txOnly[f.Name()] = true
	}
	for f := range readTx.Underlying().(*types.Interface).Methods() {
		delete(w.txOnly, f.Name())
	}
	for again := true; again; {
		again = false
		for fn, fd := range w.decls {
			if !w.writing[fn] && len(w.writes(fd)) > 0 {
				w.writing[fn], again = true, true
			}
		}
	}
	return w
}

// problems are the exported functions and methods that are given a writer and come to a
// write (entries), and the writes of those not checked (bad).
func (w *writers) problems() (entries []string, bad map[string][]string) {
	bad = map[string][]string{}
	for fn := range w.decls {
		if !fn.Exported() || !w.writing[fn] || !takesActor(fn) {
			continue
		}
		name := funcName(fn)
		entries = append(entries, name)
		if open := w.openFor(fn, actorParams(fn)); len(open) > 0 {
			bad[name] = open
		}
	}
	slices.Sort(entries)
	return entries, bad
}

// openFor are fn's writes not checked with one of params (their places).
func (w *writers) openFor(fn *types.Func, params []int) []string {
	if len(params) == 0 {
		return []string{"its writer is inside another argument (give it as an actor.Actor of its own)"}
	}
	var open []string
	for _, i := range params { // each writer it is given
		open = append(open, w.openWrites(fn, i)...)
	}
	return open
}

// write is one place of a function that comes to a write.
type write struct {
	node ast.Node
	call *ast.CallExpr // nil: a function named, not called
	to   []*types.Func // the functions of the package it may call; none: the store itself, or one not known
	what string
}

// writes are the places in fd that write.
func (w *writers) writes(fd *ast.FuncDecl) []write {
	var out []write
	called := map[*ast.Ident]bool{}
	ast.Inspect(fd.Body, func(n ast.Node) bool {
		switch x := n.(type) {
		case *ast.CallExpr:
			id := calleeIdent(x.Fun)
			var fn *types.Func
			if id != nil {
				fn, _ = w.info.Uses[id].(*types.Func)
			}
			if fn != nil {
				called[id] = true
				if wr, ok := w.writeOf(fn, x); ok {
					out = append(out, wr)
				}
				return true
			}
			// A function in a variable or a field: it may write when it is given a Tx.
			if sig, ok := w.typeOf(x.Fun).(*types.Signature); ok && w.takesTx(sig) {
				out = append(out, write{node: x, call: x, what: "hands the transaction to a function not known here"})
			}
		case *ast.Ident:
			fn, ok := w.info.Uses[x].(*types.Func)
			if !ok || called[x] {
				return true
			}
			// The function named without a call: it is called later, wherever it was put.
			if wr, ok := w.writeOf(fn, nil); ok {
				wr.node = x
				out = append(out, wr)
			}
		}
		return true
	})
	return out
}

func (w *writers) writeOf(fn *types.Func, call *ast.CallExpr) (write, bool) {
	fn = fn.Origin()
	wr := write{call: call, what: "calls " + fn.Name()}
	if call != nil {
		wr.node = call
	}
	if w.decls[fn] != nil {
		wr.to = []*types.Func{fn}
		return wr, w.writing[fn]
	}
	if !interfaceMethod(fn) {
		// Another package's: it writes when it is given a Tx.
		return wr, w.takesTx(fn.Type().(*types.Signature))
	}
	iface := fn.Type().(*types.Signature).Recv().Type().Underlying().(*types.Interface)
	if w.txOnly[fn.Name()] && types.Implements(w.tx, iface) {
		return wr, true
	}
	writes := false
	for _, n := range w.named {
		if n.TypeParams().Len() > 0 || !types.Implements(types.NewPointer(n), iface) {
			continue
		}
		obj, _, _ := types.LookupFieldOrMethod(types.NewPointer(n), true, fn.Pkg(), fn.Name())
		if m, ok := obj.(*types.Func); ok && w.writing[m.Origin()] {
			wr.to, writes = append(wr.to, m.Origin()), true
		}
	}
	return wr, writes || (len(wr.to) == 0 && w.takesTx(fn.Type().(*types.Signature)) && !w.behind(iface))
}

// behind reports whether a type of the package is behind iface.
func (w *writers) behind(iface *types.Interface) bool {
	return slices.ContainsFunc(w.named, func(n *types.Named) bool {
		return n.TypeParams().Len() == 0 && types.Implements(types.NewPointer(n), iface)
	})
}

func (w *writers) typeOf(e ast.Expr) types.Type {
	if tv, ok := w.info.Types[e]; ok && !tv.IsType() && tv.Type != nil {
		return tv.Type.Underlying()
	}
	return nil
}

// takesTx reports whether sig has a parameter of type Tx.
func (w *writers) takesTx(sig *types.Signature) bool {
	for v := range sig.Params().Variables() {
		if types.Identical(v.Type(), w.tx) {
			return true
		}
	}
	return false
}

// openWrites are the writes of fn that its parameter i, a writer, is not checked before.
func (w *writers) openWrites(fn *types.Func, i int) []string {
	key := fmt.Sprintf("%d:%d", fn.Pos(), i)
	if got, ok := w.open[key]; ok {
		return got // nil while it is being looked at: a function that calls itself adds nothing
	}
	w.open[key] = nil
	fd := w.decls[fn]
	by := fn.Signature().Params().At(i)
	guards := w.guards(fd, by)
	var open []string
	for _, wr := range w.writes(fd) {
		if guarded := slices.ContainsFunc(guards, func(g guard) bool { return g.before(wr.node) }); guarded {
			continue
		}
		at := fmt.Sprintf("%s %s", w.place(wr.node), wr.what)
		if len(wr.to) == 0 || wr.call == nil {
			open = append(open, at)
			continue
		}
		for _, to := range wr.to {
			if !w.checksItself(to, wr.call, by) {
				open = append(open, at)
				break
			}
		}
	}
	w.open[key] = open
	return open
}

// checksItself reports whether call hands by to a parameter of to that to checks before
// each of its writes.
func (w *writers) checksItself(to *types.Func, call *ast.CallExpr, by *types.Var) bool {
	for _, i := range actorParams(to) {
		if i < len(call.Args) && w.is(call.Args[i], by) && len(w.openWrites(to, i)) == 0 {
			return true
		}
	}
	return false
}

func (w *writers) is(e ast.Expr, v *types.Var) bool {
	id, ok := ast.Unparen(e).(*ast.Ident)
	return ok && w.info.Uses[id] == v
}

func (w *writers) place(n ast.Node) string {
	pos := w.fset.Position(n.Pos())
	return fmt.Sprintf("%s:%d", filepath.Base(pos.Filename), pos.Line)
}

// guard is a statement that returns unless the writer passes: what comes after it in its
// block is checked.
type guard struct{ after, end token.Pos }

func (g guard) before(n ast.Node) bool { return n.Pos() >= g.after && n.End() <= g.end }

// guards are the checks of by in fd. There are none when by is written to: it is not the
// writer given any more.
func (w *writers) guards(fd *ast.FuncDecl, by *types.Var) []guard {
	var out []guard
	written := false
	list := func(stmts []ast.Stmt, end token.Pos) {
		for i, s := range stmts {
			switch x := s.(type) {
			case *ast.IfStmt: // if err := actor.Check(by, op); err != nil { return … }
				if as, ok := x.Init.(*ast.AssignStmt); ok && w.refuses(as, x, by) {
					out = append(out, guard{x.End(), end})
				}
			case *ast.AssignStmt: // err := actor.Check(by, op), then the if
				if i+1 < len(stmts) {
					if next, ok := stmts[i+1].(*ast.IfStmt); ok && next.Init == nil && w.refuses(x, next, by) {
						out = append(out, guard{next.End(), end})
					}
				}
			}
		}
	}
	ast.Inspect(fd.Body, func(n ast.Node) bool {
		switch x := n.(type) {
		case *ast.BlockStmt:
			list(x.List, x.End())
		case *ast.CaseClause:
			list(x.Body, x.End())
		case *ast.CommClause:
			list(x.Body, x.End())
		case *ast.AssignStmt:
			written = written || slices.ContainsFunc(x.Lhs, func(e ast.Expr) bool { return w.is(e, by) })
		case *ast.UnaryExpr:
			written = written || x.Op == token.AND && w.is(x.X, by)
		}
		return true
	})
	if written {
		return nil
	}
	return out
}

// refuses reports whether as is a check of by whose error then returns from the function.
func (w *writers) refuses(as *ast.AssignStmt, then *ast.IfStmt, by *types.Var) bool {
	if len(as.Rhs) != 1 || !w.checks(as.Rhs[0], by) || len(then.Body.List) == 0 {
		return false
	}
	if _, ok := then.Body.List[len(then.Body.List)-1].(*ast.ReturnStmt); !ok {
		return false
	}
	err, ok := as.Lhs[len(as.Lhs)-1].(*ast.Ident)
	if !ok || err.Name == "_" {
		return false
	}
	cond, ok := then.Cond.(*ast.BinaryExpr)
	if !ok || cond.Op != token.NEQ {
		return false
	}
	x, ok := cond.X.(*ast.Ident)
	y, isNil := cond.Y.(*ast.Ident)
	return ok && isNil && y.Name == "nil" && w.objOf(x) == w.objOf(err)
}

func (w *writers) objOf(id *ast.Ident) types.Object {
	if o := w.info.Defs[id]; o != nil {
		return o
	}
	return w.info.Uses[id]
}

// checks reports whether e is actor.Check of by, or a call that hands by to a function of
// the package whose first statement is such a check or that only returns one.
func (w *writers) checks(e ast.Expr, by *types.Var) bool {
	call, ok := ast.Unparen(e).(*ast.CallExpr)
	if !ok {
		return false
	}
	id := calleeIdent(call.Fun)
	if id == nil {
		return false
	}
	fn, ok := w.info.Uses[id].(*types.Func)
	if !ok {
		return false
	}
	if fn.Name() == "Check" && fn.Pkg() != nil && fn.Pkg().Path() == actorPkgPath {
		return len(call.Args) == 2 && w.is(call.Args[0], by)
	}
	fd := w.decls[fn.Origin()]
	if fd == nil {
		return false
	}
	for _, i := range actorParams(fn) {
		if i >= len(call.Args) || !w.is(call.Args[i], by) {
			continue
		}
		if loopCheckers[funcName(fn)] != "" { // checksInLoop is its check
			return true
		}
		if len(fd.Body.List) == 0 {
			continue
		}
		param := fn.Origin().Signature().Params().At(i)
		switch s := fd.Body.List[0].(type) {
		case *ast.ReturnStmt:
			if len(s.Results) == 1 && w.checks(s.Results[0], param) {
				return true
			}
		case *ast.IfStmt:
			if as, ok := s.Init.(*ast.AssignStmt); ok && w.refuses(as, s, param) {
				return true
			}
		}
	}
	return false
}

// checksInLoop reports whether the package's function name checks its writer at the end of
// a loop at its top, with no way round the check in the loop (a continue or a break).
func (w *writers) checksInLoop(name string) bool {
	for fn, fd := range w.decls {
		if funcName(fn) != name {
			continue
		}
		for _, s := range fd.Body.List {
			loop, ok := s.(*ast.RangeStmt)
			if !ok || len(loop.Body.List) == 0 {
				continue
			}
			jumps := false
			ast.Inspect(loop.Body, func(n ast.Node) bool {
				_, jump := n.(*ast.BranchStmt)
				jumps = jumps || jump
				return true
			})
			last, ok := loop.Body.List[len(loop.Body.List)-1].(*ast.IfStmt)
			if !ok || jumps {
				continue
			}
			as, ok := last.Init.(*ast.AssignStmt)
			for _, i := range actorParams(fn) {
				if ok && w.refuses(as, last, fn.Signature().Params().At(i)) {
					return true
				}
			}
		}
	}
	return false
}

const actorPkgPath = modulePath + "/internal/domain/actor"

func isActor(t types.Type) bool {
	n, ok := types.Unalias(t).(*types.Named)
	return ok && n.Obj().Pkg() != nil && n.Obj().Pkg().Path() == actorPkgPath && n.Obj().Name() == "Actor"
}

// actorParams are the places of fn's parameters that are writers.
func actorParams(fn *types.Func) []int {
	var out []int
	ps := fn.Signature().Params()
	for i := range ps.Len() {
		if isActor(ps.At(i).Type()) {
			out = append(out, i)
		}
	}
	return out
}

// takesActor reports whether fn is given a writer: as a parameter, or in a field of one.
func takesActor(fn *types.Func) bool {
	found := false
	seen := map[types.Type]bool{}
	var look func(t types.Type)
	look = func(t types.Type) {
		eachNamed(t, map[types.Type]bool{}, func(n *types.Named) {
			found = found || isActor(n)
			if s, ok := n.Underlying().(*types.Struct); ok && inApp(n) && !seen[n] {
				seen[n] = true
				for f := range s.Fields() {
					look(f.Type())
				}
			}
		})
	}
	for v := range fn.Signature().Params().Variables() {
		look(v.Type())
	}
	return found
}

func calleeIdent(e ast.Expr) *ast.Ident {
	switch x := ast.Unparen(e).(type) {
	case *ast.Ident:
		return x
	case *ast.SelectorExpr:
		return x.Sel
	case *ast.IndexExpr:
		return calleeIdent(x.X)
	case *ast.IndexListExpr:
		return calleeIdent(x.X)
	}
	return nil
}

// funcName is "Type.Method", or the function's name.
func funcName(fn *types.Func) string {
	if r := fn.Signature().Recv(); r != nil {
		t := types.Unalias(r.Type())
		if p, ok := t.(*types.Pointer); ok {
			t = types.Unalias(p.Elem())
		}
		if n, ok := t.(*types.Named); ok {
			return n.Obj().Name() + "." + fn.Name()
		}
	}
	return fn.Name()
}

// The check finds what it should, on made-up use cases.
func TestWritersFinds(t *testing.T) {
	l := loadSources(t, []string{"internal/app"})
	const head = `package app

import (
	"context"

	"github.com/amasok/yugao/internal/domain/actor"
)

type ReadTx interface{ Read() error }

type Tx interface {
	ReadTx
	Put() error
}

type store interface{ Update(ctx context.Context, fn func(Tx) error) error }

type U struct {
	store store
	hook  func(Tx) error
	plan  plan
}

type plan interface{ settle(tx Tx) error }

type putPlan struct{}

func (putPlan) settle(tx Tx) error { return tx.Put() }

func (u U) write(ctx context.Context) error {
	return u.store.Update(ctx, func(tx Tx) error { return tx.Put() })
}

func (u U) checked(ctx context.Context, by actor.Actor) error {
	if err := actor.Check(by, actor.OpClose); err != nil {
		return err
	}
	return u.write(ctx)
}

func may(by actor.Actor) error { return actor.Check(by, actor.OpClose) }

var (
	_ = U.checked
	_ = may
)

`
	for _, c := range []struct {
		name, src string
		entry     bool // it comes to a write
		found     bool
	}{
		{"checked first", `func (u U) Do(ctx context.Context, by actor.Actor) error {
	if err := actor.Check(by, actor.OpClose); err != nil {
		return err
	}
	return u.write(ctx)
}`, true, false},
		{"checked in two statements", `func (u U) Do(ctx context.Context, by actor.Actor) error {
	err := actor.Check(by, actor.OpClose)
	if err != nil {
		return err
	}
	return u.write(ctx)
}`, true, false},
		{"checked in the transaction", `func (u U) Do(ctx context.Context, by actor.Actor) error {
	return u.store.Update(ctx, func(tx Tx) error {
		if err := actor.Check(by, actor.OpClose); err != nil {
			return err
		}
		return tx.Put()
	})
}`, true, false},
		{"checked by a function that only checks", `func (u U) Do(ctx context.Context, by actor.Actor) error {
	if err := may(by); err != nil {
		return err
	}
	return u.write(ctx)
}`, true, false},
		{"handed to one that checks", `func (u U) Do(ctx context.Context, by actor.Actor) error { return u.checked(ctx, by) }`, true, false},
		{"it only reads", `func (u U) Do(ctx context.Context, by actor.Actor) error {
	return u.store.Update(ctx, func(tx Tx) error { return tx.Read() })
}`, false, false},
		{"it is given no writer", `func (u U) Do(ctx context.Context) error { return u.write(ctx) }`, false, false},
		{"forgotten", `func (u U) Do(ctx context.Context, by actor.Actor) error { return u.write(ctx) }`, true, true},
		{"forgotten, a function", `func Do(ctx context.Context, u U, by actor.Actor) error { return u.write(ctx) }`, true, true},
		{"forgotten in the transaction", `func (u U) Do(ctx context.Context, by actor.Actor) error {
	return u.store.Update(ctx, func(tx Tx) error { return tx.Put() })
}`, true, true},
		{"checked after the write", `func (u U) Do(ctx context.Context, by actor.Actor) error {
	if err := u.write(ctx); err != nil {
		return err
	}
	if err := actor.Check(by, actor.OpClose); err != nil {
		return err
	}
	return nil
}`, true, true},
		{"checked in one branch only", `func (u U) Do(ctx context.Context, by actor.Actor, x bool) error {
	if x {
		if err := actor.Check(by, actor.OpClose); err != nil {
			return err
		}
	}
	return u.write(ctx)
}`, true, true},
		{"the refusal is dropped", `func (u U) Do(ctx context.Context, by actor.Actor) error {
	_ = actor.Check(by, actor.OpClose)
	return u.write(ctx)
}`, true, true},
		{"the refusal does not return", `func (u U) Do(ctx context.Context, by actor.Actor) error {
	if err := actor.Check(by, actor.OpClose); err != nil {
		println(err)
	}
	return u.write(ctx)
}`, true, true},
		{"another writer is checked", `func (u U) Do(ctx context.Context, by actor.Actor) error {
	if err := actor.Check(actor.UserTUI, actor.OpClose); err != nil {
		return err
	}
	return u.write(ctx)
}`, true, true},
		{"one of two writers is checked", `func (u U) Do(ctx context.Context, by, of actor.Actor) error {
	if err := actor.Check(by, actor.OpClose); err != nil {
		return err
	}
	return u.write(ctx)
}`, true, true},
		{"another writer is handed on", `func (u U) Do(ctx context.Context, by actor.Actor) error { return u.checked(ctx, actor.UserTUI) }`, true, true},
		{"the writer is replaced", `func (u U) Do(ctx context.Context, by actor.Actor) error {
	by = actor.UserTUI
	if err := actor.Check(by, actor.OpClose); err != nil {
		return err
	}
	return u.write(ctx)
}`, true, true},
		{"through a callback", `func (u U) Do(ctx context.Context, by actor.Actor) error { return u.store.Update(ctx, u.hook) }

func (u U) Other(ctx context.Context, by actor.Actor) error {
	return u.store.Update(ctx, func(tx Tx) error { return u.hook(tx) })
}`, true, true},
		{"through an interface of the package", `func (u U) Do(ctx context.Context, by actor.Actor) error {
	return u.store.Update(ctx, func(tx Tx) error { return u.plan.settle(tx) })
}`, true, true},
		{"through a narrower interface", `func (u U) Do(ctx context.Context, by actor.Actor) error {
	return u.store.Update(ctx, func(tx Tx) error {
		var p interface{ Put() error } = tx
		return p.Put()
	})
}`, true, true},
		{"a method as a value", `func (u U) Do(ctx context.Context, by actor.Actor) error {
	f := u.write
	return f(ctx)
}`, true, true},
		{"the writer in a struct", `type In struct{ By actor.Actor }

func (u U) Do(ctx context.Context, in In) error { return u.write(ctx) }`, true, true},
	} {
		t.Run(c.name, func(t *testing.T) {
			f, err := parser.ParseFile(l.fset, "x.go", head+c.src, parser.SkipObjectResolution)
			if err != nil {
				t.Fatal(err)
			}
			info := newInfo()
			if _, err := (&types.Config{Importer: l.imp}).Check(appPkgPath, l.fset, []*ast.File{f}, info); err != nil {
				t.Fatal(err)
			}
			entries, bad := newWriters(l.fset, []*ast.File{f}, info).problems()
			t.Logf("entries %v, found %v", entries, bad)
			if (len(entries) > 0) != c.entry || (len(bad) > 0) != c.found {
				t.Errorf("entries %v (want some = %v), found %v (want found = %v)", entries, c.entry, bad, c.found)
			}
		})
	}
}
