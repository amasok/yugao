package archtest

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// sleepsAllowed are the places of the tests that wait a fixed time, "file function", with
// why (docs/design/adr/0123-no-sleep-in-tests.md): only a look again at what tells nobody,
// in the shared tool, and what only the machine's clock can show.
var sleepsAllowed = map[string]string{
	"internal/testsupport/await/await.go pollFor": "between two looks at what tells nobody (Until, Poll)",
	"internal/localsock/sock_attack_test.go TestReadLineAttackTrickle": "a byte every 40 ms is the attack: the reader's own deadline " +
		"(on the machine's clock, on a socket) must end it",
}

// sleepsLeft are the waits not gone yet, by folder: a folder may have fewer (lower the
// number then), not more. internal/tui is the second stage of #127.
var sleepsLeft = map[string]int{"internal/tui": 60}

// TestTestsDoNotSleep checks that no test and no package of testsupport waits a fixed time:
// a test waits for what happens (internal/testsupport/await), or passes the time on a clock
// of its own (testing/synctest).
func TestTestsDoNotSleep(t *testing.T) {
	root, err := filepath.Abs(filepath.Join("..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	var bad []string
	used, left := map[string]bool{}, map[string][]string{}
	fset := token.NewFileSet()
	err = filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			if n := d.Name(); path != root && (strings.HasPrefix(n, ".") || n == "node_modules" || n == "testdata") {
				return filepath.SkipDir
			}
			return nil
		}
		rel, _ := filepath.Rel(root, path)
		rel = filepath.ToSlash(rel)
		if !strings.HasSuffix(rel, "_test.go") &&
			!(strings.HasPrefix(rel, "internal/testsupport/") && strings.HasSuffix(rel, ".go")) {
			return nil
		}
		f, err := parser.ParseFile(fset, path, nil, parser.SkipObjectResolution)
		if err != nil {
			return err
		}
		dir := filepath.ToSlash(filepath.Dir(rel))
		for _, w := range fixedWaits(fset, f) {
			place := rel + " " + w.fn
			switch {
			case sleepsAllowed[place] != "":
				used[place] = true
			case sleepsLeft[dir] > 0:
				left[dir] = append(left[dir], w.at(rel))
			default:
				bad = append(bad, w.at(rel))
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	report(t, bad, "tests that wait a fixed time (ADR 0123: wait for what happens with internal/testsupport/await, or pass the time with testing/synctest)")
	for place := range sleepsAllowed {
		if !used[place] {
			t.Errorf("%s waits no fixed time: take it out of sleepsAllowed", place)
		}
	}
	for dir, n := range sleepsLeft {
		if got := left[dir]; len(got) > n {
			t.Errorf("%s waits a fixed time in %d places, %d before (ADR 0123):\n  %s", dir, len(got), n, strings.Join(got, "\n  "))
		} else if len(got) < n {
			t.Errorf("%s waits a fixed time in %d places: lower its number (%d) in sleepsLeft", dir, len(got), n)
		}
	}
}

type fixedWait struct {
	line     int
	fn, what string // the function (declaration) it is in, "" outside; time.Sleep, …
}

func (w fixedWait) at(rel string) string {
	return fmt.Sprintf("%s:%d (%s) %s", rel, w.line, w.fn, w.what)
}

// fixedWaits are the places of f that wait a fixed time:
//   - time.Sleep, called or taken as a value (under any name of the import);
//   - a receive from time.After, time.Tick or time.NewTimer that is not a case of a select
//     with others: it is a sleep;
//   - time.After (as a case too), time.AfterFunc and time.NewTimer of a time written in
//     milliseconds or less, under a second: no bound of a wait is that short, so it is a
//     wait for nothing to happen, or for something to have happened.
//
// A case of a select with a longer time is the bound of a wait, and is right. Not found,
// for the review: a longer one used to see that nothing happens, a time in a variable or a
// constant, and a timer kept in a variable.
func fixedWaits(fset *token.FileSet, f *ast.File) []fixedWait {
	names, dot := map[string]bool{}, false
	for _, imp := range f.Imports {
		if p, _ := strconv.Unquote(imp.Path.Value); p != "time" {
			continue
		}
		switch {
		case imp.Name == nil:
			names["time"] = true
		case imp.Name.Name == ".":
			dot = true
		default:
			names[imp.Name.Name] = true
		}
	}
	// of is the name of package time n is, "" of another.
	of := func(n ast.Expr) string {
		switch n := ast.Unparen(n).(type) {
		case *ast.SelectorExpr:
			if x, ok := n.X.(*ast.Ident); ok && names[x.Name] {
				return n.Sel.Name
			}
		case *ast.Ident:
			if dot {
				return n.Name
			}
		}
		return ""
	}
	// timer is the function of package time that makes the channel ch, "" of another.
	timer := func(ch ast.Expr) string {
		ch = ast.Unparen(ch)
		if s, ok := ch.(*ast.SelectorExpr); ok && s.Sel.Name == "C" {
			ch = ast.Unparen(s.X)
		}
		if c, ok := ch.(*ast.CallExpr); ok {
			switch n := of(c.Fun); n {
			case "After", "Tick", "NewTimer", "NewTicker":
				return n
			}
		}
		return ""
	}

	var out []fixedWait
	fn := ""
	add := func(n ast.Node, what string) {
		out = append(out, fixedWait{fset.Position(n.Pos()).Line, fn, what})
	}
	bounds := map[ast.Node]bool{} // the receives that are a case of a select with others
	var see func(n ast.Node) bool
	see = func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.SelectStmt:
			if len(n.Body.List) < 2 {
				break
			}
			for _, c := range n.Body.List {
				ast.Inspect(commOf(c), func(m ast.Node) bool {
					if u, ok := m.(*ast.UnaryExpr); ok && u.Op == token.ARROW {
						bounds[u] = true
						return false
					}
					return true
				})
			}
		case *ast.UnaryExpr:
			if n.Op == token.ARROW && !bounds[n] {
				if what := timer(n.X); what != "" {
					add(n, "<-time."+what)
					return false
				}
			}
		case *ast.CallExpr:
			switch what := of(n.Fun); what {
			case "After", "AfterFunc", "NewTimer":
				if len(n.Args) > 0 && underASecond(n.Args[0], of) {
					add(n, "time."+what+" of under a second")
				}
			}
		case *ast.SelectorExpr:
			if of(n) == "Sleep" {
				add(n, "time.Sleep")
			}
			ast.Inspect(n.X, see)
			return false // n.Sel is no name of its own
		case *ast.Ident:
			if of(n) == "Sleep" {
				add(n, "time.Sleep")
			}
		}
		return true
	}
	for _, d := range f.Decls {
		fn = ""
		var in ast.Node = d
		if fd, ok := d.(*ast.FuncDecl); ok {
			fn = fd.Name.Name
			if fd.Body == nil {
				continue
			}
			in = fd.Body
		}
		ast.Inspect(in, see)
	}
	return out
}

// commOf is what the case c of a select waits for (an empty statement for default).
func commOf(c ast.Stmt) ast.Stmt {
	if cc, ok := c.(*ast.CommClause); ok && cc.Comm != nil {
		return cc.Comm
	}
	return &ast.EmptyStmt{}
}

// underASecond reports whether d is a literal number of milliseconds (or less) under a
// second: 300*time.Millisecond. of names what is of package time.
func underASecond(d ast.Expr, of func(ast.Expr) string) bool {
	unit := map[string]int{"Millisecond": 1e3, "Microsecond": 1e6, "Nanosecond": 1e9}
	d = ast.Unparen(d)
	if unit[of(d)] > 0 {
		return true
	}
	b, ok := d.(*ast.BinaryExpr)
	if !ok || b.Op != token.MUL {
		return false
	}
	for _, p := range [][2]ast.Expr{{b.X, b.Y}, {b.Y, b.X}} {
		lit, ok := ast.Unparen(p[0]).(*ast.BasicLit)
		if !ok || unit[of(p[1])] == 0 {
			continue
		}
		n, err := strconv.Atoi(strings.ReplaceAll(lit.Value, "_", ""))
		return err == nil && n < unit[of(p[1])]
	}
	return false
}

// The check finds the waits it should, on made-up files.
func TestFixedWaitsFindsThem(t *testing.T) {
	for _, tc := range []struct {
		name, imp, body string
		want            int
	}{
		{"sleep", `"time"`, `time.Sleep(time.Second)`, 1},
		{"in a goroutine", `"time"`, `go func() { time.Sleep(1); f() }()`, 1},
		{"in the post of a for", `"time"`, `for ; x; time.Sleep(1) { }`, 1},
		{"deferred", `"time"`, `defer time.Sleep(1)`, 1},
		{"as a value", `"time"`, `nap := time.Sleep; nap(1); g(time.Sleep)`, 2},
		{"in parentheses", `"time"`, `(time.Sleep)(1)`, 1},
		{"renamed", `clock "time"`, `clock.Sleep(1)`, 1},
		{"dot", `. "time"`, `Sleep(1); <-After(Second)`, 2},
		{"receive", `"time"`, `<-time.After(time.Second); _ = <-time.Tick(1)`, 2},
		{"timer's channel", `"time"`, `<-time.NewTimer(time.Second).C`, 1},
		{"select of one", `"time"`, `select { case <-time.After(time.Second): }`, 1},
		{"in a case's body", `"time"`, `select { case <-ch: <-time.After(time.Second); default: time.Sleep(1) }`, 2},
		{"short bound", `"time"`, `select { case <-ch: case <-time.After(300 * time.Millisecond): }`, 1},
		{"short, the unit first", `"time"`, `select { case <-ch: case <-time.After(time.Microsecond * 5_000): }`, 1},
		{"short, no number", `"time"`, `select { case <-ch: case <-time.After(time.Millisecond): }`, 1},
		{"short timers", `"time"`, `time.AfterFunc(200*time.Millisecond, f); tm := time.NewTimer(50 * time.Millisecond)`, 2},
		{"long timer", `"time"`, `time.AfterFunc(3*time.Minute, kill)`, 0},
		{"sleep in a short timer", `"time"`, `time.AfterFunc(time.Millisecond, func() { time.Sleep(1) })`, 2},
		{"bound", `"time"`, `select { case <-ch: case <-time.After(10 * time.Second): }`, 0},
		{"bound in milliseconds", `"time"`, `select { case v := <-ch: use(v); case <-time.After(1500 * time.Millisecond): }`, 0},
		{"synctest", `"testing/synctest"`, `synctest.Sleep(1)`, 0},
		{"another's Sleep", `"time"`, `x.Sleep(1); x.time.Sleep(1); time.Now()`, 0},
		{"of another package", `"example.com/time2"`, `time2.Sleep(1)`, 0},
	} {
		src := "package x\nimport " + tc.imp + "\nfunc TestX() { " + tc.body + " }"
		fset := token.NewFileSet()
		f, err := parser.ParseFile(fset, "x_test.go", src, parser.SkipObjectResolution)
		if err != nil {
			t.Fatalf("%s: %v", tc.name, err)
		}
		got := fixedWaits(fset, f)
		if len(got) != tc.want {
			t.Errorf("%s: %+v, want %d", tc.name, got, tc.want)
		}
		for _, w := range got {
			if w.fn != "TestX" || w.line != 3 {
				t.Errorf("%s: at %+v", tc.name, w)
			}
		}
	}
	// Outside of the functions.
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, "x_test.go", "package x\nimport \"time\"\nvar nap = time.Sleep", parser.SkipObjectResolution)
	if err != nil {
		t.Fatal(err)
	}
	if got := fixedWaits(fset, f); len(got) != 1 || got[0].fn != "" {
		t.Errorf("a variable: %+v", got)
	}
}
