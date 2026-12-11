package archtest

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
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

// envOSCallers are where env.OS() (the process's environment) may be made: the package
// and the function ("" for any function of the package) (6 章 3).
var envOSCallers = []struct{ pkg, fn, why string }{
	{"cmd/yugao", "main", "the entry point"},
	{"internal/wire", "newOptions", "the default when no WithEnv is given"},
	{"internal/xdg", "userDirs", "the guard against the user's own folders in tests"},
}

const envPkgPath = modulePath + "/internal/env"

func TestEnvIsReadInOnePlace(t *testing.T) {
	var bad []string
	productionFiles(t, func(fset *token.FileSet, f *ast.File, pkg, rel string) {
		bad = append(bad, envUses(fset, f, pkg, rel)...)
	})
	report(t, bad, "production code that reads the process's environment or makes a command outside internal/env, "+
		"or makes env.OS() outside main, wire's newOptions and xdg (openspec/changes/test-env design.md 6 章)")
}

// productionFiles gives each production file of the module (not a test's, nor
// internal/testsupport's, internal/testguard's or scripts') to fn, with its package and
// itself relative to the module.
func productionFiles(t *testing.T, fn func(fset *token.FileSet, f *ast.File, pkg, rel string)) {
	t.Helper()
	root, err := filepath.Abs(filepath.Join("..", ".."))
	if err != nil {
		t.Fatal(err)
	}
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
		fn(fset, f, filepath.ToSlash(filepath.Dir(rel)), rel)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

// envUses are the breaks of the rules in the file f of the package pkg (both relative to
// the module).
func envUses(fset *token.FileSet, f *ast.File, pkg, rel string) []string {
	inEnv := pkg == "internal/env"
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
			if lit, ok := n.(*ast.CompositeLit); ok && !inEnv {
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
				if !inEnv {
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
	// gitrepo has no exception left (openspec/changes/test-env tasks.md 2.4).
	if got := envUses(fset, f, "internal/gitrepo", "internal/gitrepo/p.go"); len(got) != 8 {
		t.Errorf("gitrepo: found %d, want 8: %q", len(got), got)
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

// git's environment has one rule, gitrepo.Environ (openspec/changes/test-env design.md 6
// 章 5, design-process.md 3.4).

// gitVarFiles are the production files that may write a string beginning with "GIT_": the
// rule, and the callers that add values of their own (runC, a fast-forward, netGit).
var gitVarFiles = []string{
	"internal/gitrepo/environ.go",
	"internal/gitrepo/gitrepo.go",
	"internal/gitrepo/fastforward.go",
	"internal/gitrepo/push.go",
}

// commandMakersOf are, for gitrepo and ghq, the one function that may call env.Command:
// it gives the command Environ's variables.
var commandMakersOf = map[string]string{
	"internal/gitrepo": "gitCmd",
	"internal/ghq":     "runIn",
}

func TestGitEnvironmentIsOneRule(t *testing.T) {
	var bad []string
	environs := map[string]bool{} // of the package's command maker: calls Environ
	productionFiles(t, func(fset *token.FileSet, f *ast.File, pkg, rel string) {
		b, calls := gitEnvUses(fset, f, pkg, rel)
		bad = append(bad, b...)
		if calls {
			environs[pkg] = true
		}
	})
	for pkg, fn := range commandMakersOf {
		if !environs[pkg] {
			bad = append(bad, pkg+": "+fn+" does not give the command Environ's variables")
		}
	}
	report(t, bad, "git's environment made outside gitrepo.Environ (openspec/changes/test-env design.md 6 章 5)")
}

// gitEnvUses are the breaks of git's rule in the file f of the package pkg: a "GIT_…"
// string outside gitVarFiles; in gitrepo and ghq, env.Command outside the command maker,
// an Env's Environ() outside gitrepo's Environ, and a command's Env set to anything but
// Environ(…). calls: the command maker of pkg is in f and calls Environ.
func gitEnvUses(fset *token.FileSet, f *ast.File, pkg, rel string) (bad []string, calls bool) {
	at := func(n ast.Node) string { return rel + ":" + strconv.Itoa(fset.Position(n.Pos()).Line) }
	if !slices.Contains(gitVarFiles, rel) {
		ast.Inspect(f, func(n ast.Node) bool {
			if lit, ok := n.(*ast.BasicLit); ok && lit.Kind == token.STRING {
				if s, err := strconv.Unquote(lit.Value); err == nil && strings.HasPrefix(s, "GIT_") {
					bad = append(bad, at(lit)+" "+lit.Value)
				}
			}
			return true
		})
	}
	maker, ok := commandMakersOf[pkg]
	if !ok {
		return bad, false
	}
	envName := ""
	for _, imp := range f.Imports {
		if p, _ := strconv.Unquote(imp.Path.Value); p == envPkgPath {
			envName = "env"
			if imp.Name != nil {
				envName = imp.Name.Name
			}
		}
	}
	isEnviron := func(e ast.Expr) bool {
		call, ok := e.(*ast.CallExpr)
		if !ok {
			return false
		}
		switch fn := call.Fun.(type) {
		case *ast.Ident:
			return pkg == "internal/gitrepo" && fn.Name == "Environ"
		case *ast.SelectorExpr:
			x, ok := fn.X.(*ast.Ident)
			return ok && pkg == "internal/ghq" && x.Name == "gitrepo" && fn.Sel.Name == "Environ"
		}
		return false
	}
	for _, decl := range f.Decls {
		name := ""
		if d, ok := decl.(*ast.FuncDecl); ok {
			name = d.Name.Name
		}
		ast.Inspect(decl, func(n ast.Node) bool {
			switch n := n.(type) {
			case *ast.SelectorExpr:
				if x, ok := n.X.(*ast.Ident); ok && envName != "" && x.Name == envName && n.Sel.Name == "Command" && name != maker {
					bad = append(bad, at(n)+" env.Command (in "+name+")")
				}
			case *ast.CallExpr:
				// e.Environ(): the Env's variables, all of them.
				if sel, ok := n.Fun.(*ast.SelectorExpr); ok && sel.Sel.Name == "Environ" && len(n.Args) == 0 &&
					!(rel == "internal/gitrepo/environ.go" && name == "Environ") {
					bad = append(bad, at(n)+" .Environ() (in "+name+")")
				}
				if name == maker && isEnviron(n) {
					calls = true
				}
			case *ast.AssignStmt:
				for i, l := range n.Lhs {
					if sel, ok := l.(*ast.SelectorExpr); ok && sel.Sel.Name == "Env" && (i >= len(n.Rhs) || !isEnviron(n.Rhs[i])) {
						bad = append(bad, at(n)+" .Env set to something but Environ (in "+name+")")
					}
				}
			case *ast.CompositeLit:
				for _, el := range n.Elts {
					if kv, ok := el.(*ast.KeyValueExpr); ok {
						if k, ok := kv.Key.(*ast.Ident); ok && k.Name == "Env" && !isEnviron(kv.Value) {
							bad = append(bad, at(n)+" Env: set to something but Environ (in "+name+")")
						}
					}
				}
			}
			return true
		})
	}
	return bad, calls
}

// The rules of git's environment see what they should.
func TestGitEnvUsesFindsBreaks(t *testing.T) {
	src := `package p
import "github.com/amasok/yugao/internal/env"
var v = "GIT_DIR"
func gitCmd(e env.Env) {
	c, _ := env.Command(nil, e, "git")
	c.Env = Environ(e, Read)
}
func runIn(e env.Env) {
	c, _ := env.Command(nil, e, "ghq")
	c.Env = gitrepo.Environ(e, gitrepo.Ghq)
}
func other(e env.Env) {
	c, _ := env.Command(nil, e, "git")
	c.Env = e.Environ()
	c.Env = append(Environ(e, Read), "X=1")
}
`
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, "p.go", src, parser.SkipObjectResolution)
	if err != nil {
		t.Fatal(err)
	}
	// gitrepo: the "GIT_DIR" (outside gitVarFiles), runIn's env.Command and its Env (not
	// gitrepo's own Environ), other's env.Command, e.Environ() and two Env set otherwise;
	// gitCmd calls Environ.
	got, calls := gitEnvUses(fset, f, "internal/gitrepo", "internal/gitrepo/p.go")
	if len(got) != 7 || !calls {
		t.Errorf("gitrepo: found %d (%v), want 7 (true): %q", len(got), calls, got)
	}
	// ghq: the same, gitCmd's in place of runIn's (its Environ is not gitrepo's).
	got, calls = gitEnvUses(fset, f, "internal/ghq", "internal/ghq/p.go")
	if len(got) != 7 || !calls {
		t.Errorf("ghq: found %d (%v), want 7 (true): %q", len(got), calls, got)
	}
	// In environ.go, the string may be written; elsewhere only the string is looked at.
	if got, _ := gitEnvUses(fset, f, "internal/gitrepo", "internal/gitrepo/environ.go"); len(got) != 6 {
		t.Errorf("environ.go: found %d, want 6: %q", len(got), got)
	}
	if got, _ := gitEnvUses(fset, f, "internal/cli", "internal/cli/p.go"); len(got) != 1 {
		t.Errorf("cli: found %d, want 1: %q", len(got), got)
	}
}
