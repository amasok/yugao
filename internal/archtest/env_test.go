package archtest

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// The process's environment is read in one place, internal/env, and given down as an
// env.Env from the entry points (openspec/changes/test-env design.md 2 章, 6 章 1〜3).

// envReaders are the functions that read (or change) the process's environment or find a
// program in its PATH: only internal/env calls them (6 章 1).
var envReaders = map[string]map[string]bool{
	"os":      {"Getenv": true, "LookupEnv": true, "Environ": true, "ExpandEnv": true, "UserHomeDir": true, "Setenv": true, "Unsetenv": true},
	"os/exec": {"LookPath": true},
	"syscall": {"Getenv": true, "Environ": true, "Setenv": true, "Unsetenv": true},
}

// commandMakers make a command: only internal/env (env.Command, which finds the program in
// the given Env's PATH and gives the command the Env's variables) (6 章 2). An exec.Cmd
// made as a literal is caught on its own (envUses).
var commandMakers = map[string]map[string]bool{
	"os/exec": {"Command": true, "CommandContext": true},
	"os":      {"StartProcess": true},
	"syscall": {"Exec": true, "ForkExec": true, "StartProcess": true},
}

// envNotYetMoved are the packages that still read the process's environment or make
// commands themselves, and the stage that moves them.
var envNotYetMoved = map[string]string{
	"internal/gitrepo": "段 2 で消す", // os.Environ and exec.CommandContext for git
}

// envOSCallers are where env.OS() (the process's environment) may be made: the package
// and the function ("" for any function of the package) (6 章 3).
var envOSCallers = []struct{ pkg, fn, why string }{
	{"cmd/yugao", "main", "the entry point"},
	{"internal/wire", "newOptions", "the default when no WithEnv is given"},
	{"internal/xdg", "userDirs", "the guard against the user's own folders in tests"},
}

const envPkgPath = modulePath + "/internal/env"

func TestEnvIsReadInOnePlace(t *testing.T) {
	root, err := filepath.Abs(filepath.Join("..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	var bad []string
	fset := token.NewFileSet()
	err = filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(root, path)
		rel = filepath.ToSlash(rel)
		if d.IsDir() {
			name := d.Name()
			if path != root && (strings.HasPrefix(name, ".") || name == "node_modules" || name == "testdata") ||
				rel == "internal/testsupport" || rel == "internal/testguard" ||
				rel == "scripts" { // the developers' tools (demodata), not yugao
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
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
		bad = append(bad, envUses(fset, f, filepath.ToSlash(filepath.Dir(rel)), rel)...)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	report(t, bad, "production code that reads the process's environment or makes a command outside internal/env, "+
		"or makes env.OS() outside main, wire's newOptions and xdg (openspec/changes/test-env design.md 6 章)")
}

// envUses are the breaks of the rules in the file f of the package pkg (both relative to
// the module).
func envUses(fset *token.FileSet, f *ast.File, pkg, rel string) []string {
	inEnv := pkg == "internal/env"
	_, notYet := envNotYetMoved[pkg]
	names := map[string]string{} // local name -> import path
	var bad []string
	for _, imp := range f.Imports {
		p, _ := strconv.Unquote(imp.Path.Value)
		if p != "os" && p != "os/exec" && p != "syscall" && p != envPkgPath {
			continue
		}
		name := filepath.Base(p)
		if p == "os/exec" {
			name = "exec"
		}
		if imp.Name != nil {
			name = imp.Name.Name
		}
		if name == "." && !inEnv {
			bad = append(bad, rel+": a dot import of "+p)
			continue
		}
		names[name] = p
	}
	if len(names) == 0 {
		return bad
	}
	check := func(fn string, n ast.Node) {
		ast.Inspect(n, func(n ast.Node) bool {
			// A literal exec.Cmd{…} makes a command past LookPath and the Env.
			if lit, ok := n.(*ast.CompositeLit); ok && !inEnv && !notYet {
				if sel, ok := lit.Type.(*ast.SelectorExpr); ok {
					if x, ok := sel.X.(*ast.Ident); ok && names[x.Name] == "os/exec" && sel.Sel.Name == "Cmd" {
						bad = append(bad, rel+":"+strconv.Itoa(fset.Position(lit.Pos()).Line)+" exec.Cmd{}")
					}
				}
			}
			sel, ok := n.(*ast.SelectorExpr)
			if !ok {
				return true
			}
			x, ok := sel.X.(*ast.Ident)
			if !ok {
				return true
			}
			p, ok := names[x.Name]
			if !ok {
				return true
			}
			at := rel + ":" + strconv.Itoa(fset.Position(sel.Pos()).Line) + " " + x.Name + "." + sel.Sel.Name
			switch {
			case envReaders[p][sel.Sel.Name] || commandMakers[p][sel.Sel.Name]:
				if !inEnv && !notYet {
					bad = append(bad, at)
				}
			case p == envPkgPath && sel.Sel.Name == "OS":
				if !envOSAllowed(pkg, fn) {
					bad = append(bad, at+" (in "+fn+")")
				}
			}
			return true
		})
	}
	for _, decl := range f.Decls {
		fn := ""
		if d, ok := decl.(*ast.FuncDecl); ok {
			fn = d.Name.Name
		}
		check(fn, decl)
	}
	return bad
}

func envOSAllowed(pkg, fn string) bool {
	if pkg == "internal/env" {
		return true
	}
	for _, c := range envOSCallers {
		if c.pkg == pkg && (c.fn == "" || c.fn == fn) {
			return true
		}
	}
	return false
}

// The rules see what they should: a reader, a command and env.OS() in a function that is
// not in the table are each reported, through a renamed import too.
func TestEnvUsesFindsBreaks(t *testing.T) {
	src := `package p
import (
	o "os"
	"os/exec"
	"syscall"
	"github.com/amasok/yugao/internal/env"
)
var home, _ = o.UserHomeDir()
func f() {
	_ = o.Getenv("X")
	_ = exec.Command("x")
	_, _ = exec.LookPath("x")
	_ = env.OS()
	_ = o.Getwd
	_ = &exec.Cmd{Path: "x"}
	_ = syscall.Getenv
	_, _ = o.StartProcess("x", nil, nil)
}
`
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, "p.go", src, parser.SkipObjectResolution)
	if err != nil {
		t.Fatal(err)
	}
	got := envUses(fset, f, "internal/p", "internal/p/p.go")
	if len(got) != 8 {
		t.Fatalf("found %d, want 8: %q", len(got), got)
	}
	if got := envUses(fset, f, "internal/env", "internal/env/p.go"); len(got) != 0 {
		t.Errorf("internal/env: %q", got)
	}
	if got := envUses(fset, f, "internal/gitrepo", "internal/gitrepo/p.go"); len(got) != 1 {
		t.Errorf("gitrepo (not yet moved) has only env.OS(): %q", got)
	}
	// env.OS() in main of cmd/yugao is the one allowed there.
	main := strings.Replace(src, "func f()", "func main()", 1)
	f, err = parser.ParseFile(fset, "m.go", main, parser.SkipObjectResolution)
	if err != nil {
		t.Fatal(err)
	}
	for _, b := range envUses(fset, f, "cmd/yugao", "cmd/yugao/m.go") {
		if strings.Contains(b, "env.OS") {
			t.Errorf("env.OS() in main: %q", b)
		}
	}
}
