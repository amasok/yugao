package archtest

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/testguard"
)

func TestMain(m *testing.M) { testguard.Main(m) }

const testguardPath = modulePath + "/internal/testguard"

// TestEveryPackageRunsItsTestsGuarded checks that every folder of the module with tests
// has a TestMain that runs them through testguard (testguard.Main or testguard.Run), so
// that no test reaches the user's own store or settings.
func TestEveryPackageRunsItsTestsGuarded(t *testing.T) {
	root, err := filepath.Abs(filepath.Join("..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	bad, err := unguardedDirs(root)
	if err != nil {
		t.Fatal(err)
	}
	report(t, bad, "folders whose tests do not run through testguard (add `func TestMain(m *testing.M) { testguard.Main(m) }`)")
}

// unguardedDirs are the folders under root (relative) with test files but no guarded
// TestMain.
func unguardedDirs(root string) ([]string, error) {
	files := map[string][]*ast.File{}
	fset := token.NewFileSet()
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			name := d.Name()
			if path != root && (strings.HasPrefix(name, ".") || name == "node_modules" || name == "testdata") {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(path, "_test.go") {
			return nil
		}
		src, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		f, err := parser.ParseFile(fset, path, src, parser.SkipObjectResolution)
		if err != nil {
			return err
		}
		dir := filepath.Dir(path)
		files[dir] = append(files[dir], f)
		return nil
	})
	if err != nil {
		return nil, err
	}
	var out []string
	for dir, fs := range files {
		rel, _ := filepath.Rel(root, dir)
		rel = filepath.ToSlash(rel)
		if !guarded(fs, rel == "internal/testguard") {
			out = append(out, rel)
		}
	}
	sort.Strings(out)
	return out, nil
}

// guarded reports whether one of files has a TestMain whose body is a single call of
// testguard.Main(m), or calls testguard.Run(m). self is testguard's own folder, where the
// calls are Main and Run.
func guarded(files []*ast.File, self bool) bool {
	for _, f := range files {
		alias := ""
		for _, imp := range f.Imports {
			if p, _ := strconv.Unquote(imp.Path.Value); p == testguardPath {
				alias = "testguard"
				if imp.Name != nil {
					alias = imp.Name.Name
				}
			}
		}
		if alias == "" && !self {
			continue
		}
		for _, decl := range f.Decls {
			fn, ok := decl.(*ast.FuncDecl)
			if !ok || fn.Name.Name != "TestMain" || fn.Recv != nil || fn.Body == nil {
				continue
			}
			if callsGuard(fn.Body, alias, self) {
				return true
			}
		}
	}
	return false
}

// callsGuard: the body's first statement calls Main or Run of testguard (only the first,
// so that tests cannot run before the guard).
func callsGuard(body *ast.BlockStmt, alias string, self bool) bool {
	if len(body.List) == 0 {
		return false
	}
	var call *ast.CallExpr
	switch s := body.List[0].(type) {
	case *ast.ExprStmt:
		call, _ = s.X.(*ast.CallExpr)
	case *ast.AssignStmt:
		if len(s.Rhs) == 1 {
			call, _ = s.Rhs[0].(*ast.CallExpr)
		}
	}
	if call == nil {
		return false
	}
	switch fn := call.Fun.(type) {
	case *ast.SelectorExpr:
		x, ok := fn.X.(*ast.Ident)
		return ok && alias != "" && x.Name == alias && (fn.Sel.Name == "Main" || fn.Sel.Name == "Run")
	case *ast.Ident:
		return self && (fn.Name == "Main" || fn.Name == "Run")
	}
	return false
}

func TestGuardedTestMain(t *testing.T) {
	for _, tc := range []struct {
		src  string
		self bool
		want bool
	}{
		{`package p; import ("testing"; "` + testguardPath + `"); func TestMain(m *testing.M) { testguard.Main(m) }`, false, true},
		{`package p; import ("os"; "testing"; tg "` + testguardPath + `"); func TestMain(m *testing.M) { code := tg.Run(m); os.Exit(code) }`, false, true},
		{`package testguard; import "testing"; func TestMain(m *testing.M) { Main(m) }`, true, true},
		{`package p; import ("os"; "testing"); func TestMain(m *testing.M) { os.Exit(m.Run()) }`, false, false},
		{`package p; import ("os"; "testing"; "` + testguardPath + `"); func TestMain(m *testing.M) { if fast { os.Exit(m.Run()) }; testguard.Main(m) }`, false, false},
		{`package p; import "testing"; func TestX(t *testing.T) {}`, false, false},
		{`package p; import ("testing"; "` + testguardPath + `"); type T struct{}; func (T) TestMain(m *testing.M) { testguard.Main(m) }`, false, false},
		{`package p; import "testing"; func TestMain(m *testing.M) { Main(m) }`, false, false},
	} {
		f, err := parser.ParseFile(token.NewFileSet(), "x_test.go", tc.src, 0)
		if err != nil {
			t.Fatal(err)
		}
		if got := guarded([]*ast.File{f}, tc.self); got != tc.want {
			t.Errorf("guarded(%s) = %v, want %v", tc.src, got, tc.want)
		}
	}
}
