package archtest

import (
	"bytes"
	"encoding/json"
	"fmt"
	"go/ast"
	"go/importer"
	"go/parser"
	"go/token"
	"go/types"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// The process's environment is read in one place, internal/env, and given down as an
// env.Env from the entry points (openspec/changes/archive/2026-12-14-test-env design.md 2 章, 6 章 1〜3).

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
		"or makes env.OS() outside main, wire's newOptions and xdg (openspec/changes/archive/2026-12-14-test-env design.md 6 章)")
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
	// gitrepo has no exception left (openspec/changes/archive/2026-12-14-test-env tasks.md 2.4).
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

// git's environment has one rule, gitrepo.Environ (openspec/changes/archive/2026-12-14-test-env design.md 6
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
	report(t, bad, "git's environment made outside gitrepo.Environ (openspec/changes/archive/2026-12-14-test-env design.md 6 章 5)")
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

// The tests run in parallel, package by package (openspec/changes/archive/2026-12-14-test-env design.md 6 章
// 4, design-tests.md 1・4 章).

// parallelPackages are the packages whose tests run in parallel: their tests do not change
// the process's environment or folder, and each top test calls t.Parallel() first, unless
// it is in serialTests.
var parallelPackages = []string{
	"internal/webui", // 段 3
	"internal/wire",  // 段 4
	"internal/tui",   // 段 5, and cross*_test.go 段 6
	// 段 7: 38.6 s (-race 43 s) serial.
	"internal/workspace",
	// #149: 572 s with -race, all serial (TestAttackShapesDrawQuickly alone 150 s). 段 g: the
	// draws' budgets in CPU time, so those tests run in parallel too.
	"internal/mdrender",
	// #149 段 d: with -race, serial but for app's: gitrepo 479 s, mcpserver 337 s,
	// store 274 s, app 105 s.
	"internal/gitrepo",
	"internal/mcpserver",
	"internal/store",
	"internal/app",
}

// serialFiles are the test files of parallelPackages, by package, whose tests stay serial
// as a whole (a pattern of filepath.Match on the file's name, with why): the rules are not
// checked in them. Their helpers that the other tests call are still followed.
var serialFiles = map[string][]struct{ pattern, why string }{
	"internal/mdrender": {{"environ_test.go", "t.Setenv: drawing does not read GLAMOUR_STYLE, NO_COLOR, COLORTERM"}},
	"internal/gitrepo": {
		// git reads the process's environment (osEnv): these set it for git to see.
		{"processenv_test.go", "t.Setenv of GIT_*: none reaches git"},
		{"fastforward_tmp_attack_test.go", "t.Setenv of TMPDIR: the temporary folders left"},
		{"environ_test.go", "t.Setenv and RedirectForTests: what Environ keeps of the process's"},
		{"file_test.go", "t.Setenv of GIT_NO_LAZY_FETCH, GIT_ALLOW_PROTOCOL"},
		{"gitenv_test.go", "t.Setenv of GIT_CONFIG_GLOBAL and PATH, t.Chdir"},
		{"gitrepo_test.go", "t.Setenv of GIT_CEILING_DIRECTORIES"},
		{"lazyfetch_test.go", "t.Setenv of PATH and GIT_*: a partial clone's fetches"},
		{"lazyfetch_attack_test.go", "t.Setenv and os.Unsetenv of PATH and GIT_*"},
		{"locate_test.go", "t.Setenv of LANG, LC_ALL and PATH"},
		{"log_test.go", "t.Setenv of PATH (countGit)"},
		{"pullfetch_test.go", "t.Setenv of TMPDIR (newPR): the temporary folders left"},
		{"pullfetch_attack_test.go", "t.Setenv of TMPDIR (newPR): the temporary folders left"},
		{"push_test.go", "t.Setenv of GIT_DIR, GIT_WORK_TREE and more"},
		{"push_attack_test.go", "t.Setenv of GIT_CONFIG_* and GIT_TRACE"},
		{"repo_test.go", "t.Setenv of GIT_DIR, GIT_WORK_TREE, GIT_EXTERNAL_DIFF"},
		{"worktreesetting_attack_test.go", "t.Setenv of GIT_DIR and GIT_CONFIG_*"},
	},
	"internal/mcpserver": {
		// get_status {reviews: true} of a registered repository: the registration, the
		// gate and the counts in the process's XDG folders (t.Setenv), with wire opened
		// without WithEnv.
		{"registered_attack_test.go", "t.Setenv of XDG: the registration read by get_status"},
		{"status_mine_attack_test.go", "t.Setenv of XDG: the registration read by get_status"},
		{"status_reviews_attack_test.go", "t.Setenv of XDG: the registration and gate of get_status"},
		{"status_reviews_attack2_test.go", "t.Setenv of XDG: the counts of the agent's readings"},
		{"status_reviews_team_attack_test.go", "t.Setenv of XDG: the registration read by get_status"},
	},
}

// serialTests are the tests of parallelPackages that stay serial, by package, with why
// (they change what the process shares: serialCalls, t.Chdir). go test runs no parallel
// test until the serial ones are done.
var serialTests = map[string]map[string]string{
	"internal/workspace": {
		"TestTextsInEnglish":                    langDefault,
		"TestAttackRefusedAndRepoErrorLanguage": "i18n.SetDefault: RepoError.Error is in i18n.Default()",
		// Time: it measures how long looking up 1000 entries takes.
		"TestBookLookupEachOfFullRegistry": "a time measured",
	},
	"internal/wire": {
		// Time: the store's busy_timeout and how long the lock is held (design-tests.md 2 章).
		// (A process of its own would not help: the parallel tests still take the CPU.)
		"TestAttackMigrateBusy": "busy_timeout and the lock's time",
		// Time: it measures how long 1000 entries take (it failed beside parallel tests).
		"TestGlobalRegistry1000EntriesPerformance": "a time measured",
		// The folder of the process (under a second: a process of its own costs as much).
		"TestOwnTreeRelativeDir": "t.Chdir",
		// The tests that change the default language (app writes its texts in
		// i18n.Default()) run in a process of their own instead (inOwnProcess, #149).
	},
	"internal/tui": {
		// The default language, changed to see that a model does not follow it (its
		// language is Options.Lang): without the change there is nothing to see.
		"TestModelLanguage": "i18n.SetDefaultForTests: a model does not follow the default",
		// The cross-repo view in English (i18n.SetDefaultForTests: app's texts).
		"TestCrossRegistryEnglish":                          "i18n.SetDefaultForTests: the cross-repo view in English",
		"TestCrossRegistryAttackMissingAndBareEnterNoStore": "i18n.SetDefaultForTests: the cross-repo view in both languages",
		"TestModelKeepsItsLang":                             "i18n.SetDefaultForTests: a model does not follow the default",
		"TestEnglishReadingScreens":                         "i18n.SetDefaultForTests: the reading screens in English",
		"TestEnglishCrossScreens":                           "i18n.SetDefaultForTests: the cross-repo view in English",
		"TestEnglishWritingScreens":                         "i18n.SetDefaultForTests: the writing screens in English",
		"TestEnglishPublishFits":                            "i18n.SetDefaultForTests: the publish screen in English",
		"TestEnglishOverviewLinesOfWriting":                 "i18n.SetDefaultForTests: the overview's lines in English",
		"TestEnglishRewriteScreens":                         "i18n.SetDefaultForTests: the rewrite screens in English",
		"TestRewriteMarkersCount":                           "i18n.SetDefaultForTests: the marker count in English",
		"TestEnglishLinkScreens":                            "i18n.SetDefaultForTests: the link screens in English",
		"TestEnglishOthersAndAsks":                          "i18n.SetDefaultForTests: others' pull requests in English",
		"TestEnglishWebKeysStates":                          "i18n.SetDefaultForTests: the keys screen in English",
		"TestEnglishReviewerInputs":                         "i18n.SetDefaultForTests: the + line in English",
		"TestWritingCountsSingularAndPlural":                "i18n.SetDefaultForTests: the counts' English forms",
		"TestHandOffStatusGoesByValue":                      "i18n.SetDefaultForTests: the hand-off in English",
		// The glyphs in use are the process's (one terminal, #208).
		"TestASCIIGlyphsMainScreens":          "useASCIIGlyphs: the process's set of glyphs",
		"TestLocalColumnsAlign":               "useASCIIGlyphs: the process's set of glyphs",
		"TestAttackLocalHostileWidths":        "useASCIIGlyphs: the process's set of glyphs",
		"TestCardAttackNarrowWidths":          "useASCIIGlyphs: the process's set of glyphs",
		"TestBodyScreenFits":                  "useASCIIGlyphs: the process's set of glyphs",
		"TestRewriteFits":                     "useASCIIGlyphs: the process's set of glyphs",
		"TestAttackRewriteEveryWidth":         "useASCIIGlyphs: the process's set of glyphs",
		"TestAttackBodyScreenHostile":         "useASCIIGlyphs: the process's set of glyphs",
		"TestASCIIGlyphsCut":                  "useASCIIGlyphs: the process's set of glyphs",
		"TestASCIIGlyphsParts":                "useASCIIGlyphs: the process's set of glyphs",
		"TestGlyphProbe":                      "useASCIIGlyphs: the process's set of glyphs",
		"TestAttackConvMarksASCIIAndNarrow":   "useASCIIGlyphs: the process's set of glyphs",
		"TestASCIIGlyphsMoreScreens":          "useASCIIGlyphs: the process's set of glyphs",
		"TestASCIIGlyphsFrameEdgesAlign":      "useASCIIGlyphs: the process's set of glyphs",
		"TestASCIIGlyphsEveryGlyphEveryWidth": "useASCIIGlyphs: the process's set of glyphs",
		"TestASCIIGlyphsFitStyledKeeps":       "useASCIIGlyphs: the process's set of glyphs",
		"TestASCIIGlyphsDefaultIsCurrent":     "useASCIIGlyphs: the process's set of glyphs",
		"TestGlyphsKeepTheContent":            "useASCIIGlyphs: the process's set of glyphs",
		"TestGlyphWidths":                     "useASCIIGlyphs: the process's set of glyphs",
		"TestBigDiffDrawsFastASCII":           "useASCIIGlyphs and runtime.MemStats: the bytes a frame allocates",
		"TestGlyphsPreviewWrapsNotCuts":       "useASCIIGlyphs: the process's set of glyphs",
		"TestGlyphsMarkdownMarks":             "useASCIIGlyphs: the process's set of glyphs",
		"TestGlyphProbeAttack":                "useASCIIGlyphs: the process's set of glyphs",
		"TestPanelLinesAlign":                 "useASCIIGlyphs: the process's set of glyphs (#209)",
		"TestDashPanelsAlign":                 "useASCIIGlyphs: the process's set of glyphs (#209)",
		"TestScreensPanelsAlign":              "useASCIIGlyphs: the process's set of glyphs (#209)",
		// panel_attack_test.go (#209): the glyphs (useASCIIGlyphs) and the colours (useColors) in use are the process's.
		"TestPanelAttackAnyWidth":              "useASCIIGlyphs: the process's set of glyphs (#209)",
		"TestPanelAttackBesides":               "useASCIIGlyphs: the process's set of glyphs (#209)",
		"TestDashAttackPanelsAlignEverywhere":  "useASCIIGlyphs: the process's set of glyphs (#209)",
		"TestDashAttackCursorRowStaysOnScreen": "useASCIIGlyphs: the process's set of glyphs (#209)",
		"TestDashAttackPanelsBottomOnScreen":   "useASCIIGlyphs: the process's set of glyphs (#209)",
		"TestTabsAttackBarWidths":              "useASCIIGlyphs: the process's set of glyphs (#209)",
		"TestKeysAttackLineFits":               "useColors and useASCIIGlyphs: the process's theme and glyphs (#209)",
		"TestKeysAttackWrappedPieceKeepsStyle": "useColors: the process's theme (#209)",
		"TestKeysAttackDashKeysFit":            "useASCIIGlyphs: the process's set of glyphs (#209)",
		// overview_head_test.go (#313): the colours in use are the process's.
		"TestOverviewHeadColors": "useColors: the process's theme (#313)",
		"TestHeadingColors":      "useColors: the process's theme (#313)",
		// panel_screens_attack_test.go (#209 段 2): the glyphs and the colours in use are the process's.
		"TestScreensAttackEverySize":           "useASCIIGlyphs and useColors: the process's glyphs and theme (#209)",
		"TestDiffAttackFallsBackBesideTheTree": "useASCIIGlyphs: the process's set of glyphs (#209)",
		"TestPagingAttackListDiffPickers":      "useASCIIGlyphs: the process's set of glyphs (#209)",
		"TestPagingAttackDiffRoom":             "useASCIIGlyphs: the process's set of glyphs (#209)",
		"TestPagingAttackCrossPickers":         "useASCIIGlyphs: the process's set of glyphs (#209)",
		"TestPagingAttackOneByOnePickers":      "useASCIIGlyphs: the process's set of glyphs (#209)",
		// glyph_content_attack_test.go: the same.
		"TestGlyphContentWidthTable":                          "useASCIIGlyphs: the process's set of glyphs",
		"TestGlyphContentCurrentSetIsAnsi":                    "useASCIIGlyphs: the process's set of glyphs",
		"TestGlyphContentASCIISetMatchesAnsiWithoutAmbiguous": "useASCIIGlyphs: the process's set of glyphs",
		"TestGlyphContentTruncBounds":                         "useASCIIGlyphs: the process's set of glyphs",
		"TestGlyphContentTruncKeepsCloses":                    "useASCIIGlyphs: the process's set of glyphs",
		"TestGlyphContentWrapBounds":                          "useASCIIGlyphs: the process's set of glyphs",
		"TestGlyphContentWrapTinyWidths":                      "useASCIIGlyphs: the process's set of glyphs",
		"TestGlyphContentInvalidInput":                        "useASCIIGlyphs: the process's set of glyphs",
		"TestGlyphContentFitLines":                            "useASCIIGlyphs: the process's set of glyphs",
		"TestGlyphContentPadAndFit":                           "useASCIIGlyphs: the process's set of glyphs",
		"TestGlyphContentPlaceCaretColumn":                    "useASCIIGlyphs: the process's set of glyphs",
		"TestGlyphContentCommentInputCaret":                   "useASCIIGlyphs: the process's set of glyphs",
		"TestGlyphContentCommentInputLongLine":                "useASCIIGlyphs: the process's set of glyphs",
		"TestGlyphContentFilterDoesNotOutlive":                "useASCIIGlyphs: the process's set of glyphs",
		"TestGlyphContentFilterSentenceSideOnly":              "useASCIIGlyphs: the process's set of glyphs",
		"TestGlyphContentWaitingNameOnlyInSentences":          "useASCIIGlyphs: the process's set of glyphs",
		"TestGlyphContentDashboardTitles":                     "useASCIIGlyphs: the process's set of glyphs",
		"TestGlyphContentOverviewDescription":                 "useASCIIGlyphs: the process's set of glyphs",
		"TestGlyphContentMarkdownWrapsNotCuts":                "useASCIIGlyphs: the process's set of glyphs",
		"TestGlyphContentSendScreens":                         "useASCIIGlyphs: the process's set of glyphs",
		"TestGlyphContentFrameEdgesWithLongBodies":            "useASCIIGlyphs: the process's set of glyphs",
		// What the process shares: the bytes allocated (runtime.MemStats) and the goroutines.
		"TestBigDiffDrawsFast":         "runtime.MemStats: the bytes a frame allocates",
		"TestPreviewNoGoroutineGrowth": "runtime.NumGoroutine",
		// Time: a bound on how long or how often, which fails beside parallel tests (-cpu 2).
		"TestContinuousWrites":                     "a time measured: reads of data_version in a time",
		"TestPreviewMakesSourcesNearTheScreenOnly": "a time measured: 3 seconds",
		"TestPreviewStaysResponsive":               "a time measured: 2 seconds",
	},
	"internal/mdrender": {
		// The default language (i18n.SetDefault: the image mark is in i18n.Default()).
		"TestRenderImageInEnglish":      "i18n.SetDefault: the image mark",
		"TestAttackImageMarkByLanguage": "i18n.SetDefault: the image mark",
		// os.Stdout, swapped for a pipe to see that glamour writes nothing to it.
		"TestRenderWritesNothingToStdout":    "os.Stdout swapped",
		"TestAttackUnknownNodesWriteNothing": "os.Stdout swapped",
		// The goroutines of the process (runtime.NumGoroutine).
		"TestAttackRendererStorm":   "runtime.NumGoroutine",
		"TestAttackResizeAndCancel": "runtime.NumGoroutine",
		"TestRenderQueueBounded":    "runtime.NumGoroutine",
		// Time: Render's 30 ms wait on the clock. (The budgets of the draws are in the CPU
		// time of the drawing thread, which other tests do not add to: those tests are
		// parallel, cpuTime, #149.)
		"TestRenderSlowBodyOneGoroutine": "a time measured: Render's 30 ms wait; runtime.NumGoroutine",
		// Time: the growth of NewDoc's and Source's time with their input, a ratio of two
		// times (assertLinear, #149). It does not fail beside other processes, but the
		// tests of its own process would make its two times unlike.
		"TestBlocksAttackDeepAndSlowInput":            "a time measured: growth with the input",
		"TestDocSourceAttackManyDefinitionsLongBlock": "a time measured: growth with the input",
		"TestAttackManyDefinitions":                   "a time measured: growth with the input",
		"TestAttackNewDocBoundaries":                  "a time measured: growth with the input",
		"TestNewDocDefinitionsGrowth":                 "a time measured: growth with the input",
	},
	"internal/store": {
		// The default language (i18n.SetDefaultForTests: the reasons and errors in it).
		"TestErrorsInEnglish":                               langDefault,
		"TestPlaceErrByValue":                               langDefault,
		"TestSymlinkFolderRefusedInEnglish":                 langDefault,
		"TestAttackPlaceReasonsSameInBothLanguages":         langDefault,
		"TestAttackCommonDirReasonsInEnglish":               langDefault,
		"TestAttackPlaceErrorLocalizeBothWays":              langDefault,
		"TestAttackCrossSummaryTimeout":                     "a time measured: a deadline of 20 ms ends within 900 ms",
		"TestSlowForTests":                                  "store.SlowForTests: the process's stores' waits",
		"TestMigration18AcceptsPickedAgentDraftsAttack":     storeMigrations,
		"TestMigration21AddsEvents":                         storeMigrations,
		"TestMigration22AddsChangeRefsAndKeepsTheChanges":   storeMigrations,
		"TestMigration23AddsGroups":                         storeMigrations,
		"TestMigration24AddsTheLanes":                       storeMigrations,
		"TestMigration26KeepsRows":                          storeMigrations,
		"TestMigration29KeepsOutboxAndEvents":               storeMigrations,
		"TestMigration30HeadOfADraft":                       storeMigrations,
		"TestMigration31ProposedAt":                         storeMigrations,
		"TestMigration32BodyThreads":                        storeMigrations,
		"TestMigration33Question":                           storeMigrations,
		"TestMigrate34":                                     storeMigrations,
		"TestMigrate35":                                     storeMigrations,
		"TestWithdrawnAttackMigration34FailsWhole":          storeMigrations,
		"TestMigration32FailsWhole":                         storeMigrations,
		"TestMigration26EmptyEventsKeepNextSeq":             storeMigrations,
		"TestMigration26NoEventsEver":                       storeMigrations,
		"TestMigration27KeepsTheRows":                       storeMigrations,
		"TestMigration28KeepsEvents":                        storeMigrations,
		"TestAttackMigration28NeverHadEvents":               storeMigrations,
		"TestAttackMigration28FailsKeepsStore":              storeMigrations,
		"TestAttackMigration28CursorReadsOn":                storeMigrations,
		"TestMigration26CopiesTheEdges":                     storeMigrations,
		"TestMigration26ReadsAreTheLastMessage":             storeMigrations,
		"TestMigration26SkipsBadMessageTimes":               storeMigrations,
		"TestApprovalCandidatesRefusesTheStoreBeforeGroups": storeMigrations,
		// Opens at once, each waiting for the others' migration within busyTimeout (5 s):
		// with the package's other tests at once, they fail as busy (-race -count=2).
		"TestAttackBackupConcurrentOpens":                          "opens at once within busyTimeout",
		"TestAttackConcurrentFirstOpen":                            "opens at once within busyTimeout",
		"TestOpenNewAttackRace":                                    "opens at once within busyTimeout",
		"TestOpenNewExistingAttackRace":                            "opens at once within busyTimeout",
		"TestAttackLooseUmask":                                     "syscall.Umask: the process's",
		"TestAttackBlobIsTerminalSafe":                             storeMigrations,
		"TestAttackBlobEdges":                                      storeMigrations,
		"TestMigration3KeepsTheFirstStage":                         storeMigrations,
		"TestMigration4KeepsTheRows":                               storeMigrations,
		"TestMigration5KeepsTheFirstStageApprovals":                storeMigrations,
		"TestAttackMigration6KeepsOutbox":                          storeMigrations,
		"TestMigration7KeepsOutboxAndReplies":                      storeMigrations,
		"TestMigration8KeepsTheRowsAndTheForeignKeys":              storeMigrations,
		"TestAttackMigration8KeepsIndexesAndTargets":               storeMigrations,
		"TestAttackMigration8FailureRollsBack":                     storeMigrations,
		"TestForeignKeysOffMigrationChecksTheKeys":                 storeMigrations,
		"TestMigration9KeepsOutbox":                                storeMigrations,
		"TestMigration10RecordsTheFirstCommentAndKeepsIt":          storeMigrations,
		"TestMigration11KeepsEveryKindAndState":                    storeMigrations,
		"TestMigration11TakesUserWebAndKeepsTheOutbox":             storeMigrations,
		"TestMigration12AddsHeadRepoAndKeepsTheChanges":            storeMigrations,
		"TestMigration12StoreRefusedByAnOlderBuild":                storeMigrations,
		"TestMigration12FailureLeavesVersion11":                    storeMigrations,
		"TestMigration13KeepsTheOutboxAndSnapshots":                storeMigrations,
		"TestMigration13KeepsEveryKindAndStateAttack":              storeMigrations,
		"TestMigration14KeepsTheWebApprovals":                      storeMigrations,
		"TestMigration15AddsReviewProposals":                       storeMigrations,
		"TestMigrationFrom12AddsReviewProposals":                   storeMigrations,
		"TestMigration15KeepsEveryRowAttack":                       storeMigrations,
		"TestMigration16MarksAndKeepsTheRows":                      storeMigrations,
		"TestAttackMigration16SeenAtRules":                         storeMigrations,
		"TestMigration17Memo":                                      storeMigrations,
		"TestOpenCreatesAndMigrates":                               storeMigrations,
		"TestOpenAppliesOnlyNewMigrations":                         storeMigrations,
		"TestOpenNewerSchemaFails":                                 storeMigrations,
		"TestFailedMigrationRollsBack":                             storeMigrations,
		"TestConcurrentOpenMigratesOnce":                           storeMigrations,
		"TestReadsAreTerminalSafeAndTx":                            storeMigrations,
		"TestOpenNewFromTemplate":                                  storeMigrations,
		"TestBusyWait":                                             storeMigrations,
		"TestAttackMigrateFromFailureAfterFKOffRestoresEverything": storeMigrations,
		"TestAttackMigrateFromFKViolationRollsBack":                storeMigrations,
		"TestAttackMigrateFromFailureAtEveryStep":                  storeMigrations,
		"TestOpenMigrateFromReportsAFailedStep":                    storeMigrations,
		// gitDirAt: a store of an old version, made with migrations cut short.
		"TestAttackMigrateConcurrently":                          storeMigrations,
		"TestAttackMigrateFromBackupFailureChangesNothing":       storeMigrations,
		"TestAttackMigrateFromCancelPutsTheStoreBack":            storeMigrations,
		"TestAttackMigrateFromConcurrentOpensSeeNoMiddleVersion": storeMigrations,
		"TestAttackMigrateFromRefusesTriggerAddedBeforeTheLock":  storeMigrations,
		"TestAttackMigrateFromTwiceAtOnce":                       storeMigrations,
		"TestAttackWriteLockHeld":                                storeMigrations,
		"TestOpenedFileIsTheCheckedOne":                          storeMigrations,
		"TestOpenInRepoRefusesFileSwappedWhileOpening":           storeMigrations,
		"TestOpenMigrateFrom":                                    storeMigrations,
		"TestOpenMigrateFromIsOneTransaction":                    storeMigrations,
		"TestOpenMigrateFromRefuses":                             storeMigrations,
		"TestReadOnlyOtherVersionsAreNotMigrated":                storeMigrations,
		"TestReadOnlyViewOtherVersion":                           storeMigrations,
		"TestStoreWithoutOpeningDoesNotPanic":                    storeMigrations,
		"TestOpenedGitFolderIsTheCheckedOne":                     storeMigrations,
	},
	"internal/gitrepo": {
		"TestTaskFileWhyInEnglish":   langDefault,
		"TestHookValueSameInEnglish": langDefault,
		// RedirectForTests redirects a URL for every repository of the process.
		"TestRedirectingAttackAnyRepository": "RedirectForTests: every repository's",
		"TestRedirectForTests":               "RedirectForTests: every repository's",
		"TestRedirectingAttackRelativePath":  "the process's folder (Chdir)",
		"TestNetGitOutsideRepo":              "the process's folder (Chdir)",
		// newPR sets TMPDIR (FetchPR's temporary folders are the process's) and RedirectForTests.
		"TestPRRefOIDs":                  "newPR: TMPDIR and RedirectForTests",
		"TestPRRefOIDsRefusesBadNumbers": "newPR: TMPDIR and RedirectForTests",
		// It lowers the package's limits of the object check (checkObjects, checkBytes).
		"TestCheckLimitsRefuse":             "the object check's limits lowered",
		"TestAttackCheckLimitsBoundary":     "the object check's limits lowered",
		"TestAttackListingPastLimitRefused": "the object check's limits lowered",
	},
	"internal/mcpserver": {
		// The default language (i18n.SetDefaultForTests: a server's zero Lang follows it).
		"TestServerZeroLangIsJapanese": langDefault,
		"TestToolErrorsInServerLang":   langDefault,
		// retiredTools: a package map ParseToolSet and the servers' middleware read
		// (open_approval_page is in it, and these tests put old_tool in it too).
		"TestParseToolSetRetired": "retiredTools changed for the test",
		"TestRetiredRefused":      "retiredTools changed for the test",
		// Time: wait_for_review against a bound (its timeout, a hand-off, a cancel).
		"TestWaitTimeout":                             "a time measured: a 1 s timeout ends within 1 to 3 s",
		"TestWaitSeesHandOff":                         "a time measured: 2 seconds",
		"TestWaitsAtOnce":                             "a time measured: the waits counted within 5 s",
		"TestListMessagesWaitSharesWaits":             "a time measured: the waits counted within 5 s",
		"TestListMessagesWaitAttackCancelFreesPlaces": "a time measured: the waits counted within 10 s",
		"TestPrefixedWaitsAtOnce":                     "a time measured: the waits counted within 5 s",
		"TestWaitStopsWhenTheClientGoesAway":          "a time measured: 3 seconds",
		"TestAttackWaitAlreadyYourTurn":               "a time measured: 900 ms",
		"TestAttackWaitBadTimeouts":                   "a time measured: 2 seconds",
		"TestAttackWaitClosed":                        "a time measured: 900 ms",
		"TestAttackWaitCancel":                        "runtime.NumGoroutine",
		"TestEventsAttackWaitWithoutSince":            "await.Blocked: another test's call may wait in the same function",
	},
	"internal/app": {
		// The default language (i18n.SetDefaultForTests: the texts made in it).
		"TestErrorsInEnglish":                                   langDefault,
		"TestReadWordsInEnglish":                                langDefault,
		"TestWrappedErrorsKeepTheirLanguage":                    langDefault,
		"TestMergeBlockedReasonsFollowTheMaker":                 langDefault,
		"TestRecordRespondUsesApprovalLang":                     langDefault,
		"TestEnglishLookupReviewerUnknownNameIsARowWithAReason": langDefault,
		"TestAttackTaskLinkHeadingBoundaries":                   langDefault,
		"TestAttackSendConcurrentRace":                          langDefault,
		// Time: a reading that must not wait for a hung store, bounded by a time.
		"TestStatusDoesNotWaitForAHungStore":    "a time measured: 5 seconds",
		"TestStatusBoundsTheWhole":              "a time measured: 5 seconds",
		"TestCrossRowsDoNotWaitForAHungStore":   "a time measured: 5 seconds",
		"TestCrossSyncDoesNotWaitForAHungStore": "a time measured: 5 seconds",
		"TestReadPlannedAttackHungWorktrees":    "a time measured: 2 seconds",
		"TestStatusAttackHungPlannedReader":     "a time measured: 3 seconds",
	},
}

// storeMigrations is why a test of internal/store is serial: it changes the package's
// list of migrations (withMigrations, gitDirAt, migrations = …), which every Open reads.
const storeMigrations = "the package's migrations changed"

// langDefault is why a test that changes the default language is serial.
const langDefault = "i18n.SetDefaultForTests: texts made in i18n.Default()"

// serialCalls change what the process shares (the default language, git's URL
// redirection): a test that makes one, in its body, its closures or the package's test
// helpers it calls, is serial. So is one that calls t.Chdir.
var serialCalls = []struct{ path, name string }{
	{i18nPath, "SetDefaultForTests"},
	{i18nPath, "SetDefault"},
	{i18nPath, "SetGlyphFilter"}, // the TUI's glyphs (#208), through useASCIIGlyphs in its tests
	{modulePath + "/internal/gitrepo", "RedirectForTests"},
	{modulePath + "/internal/store", "SlowForTests"}, // the stores' waits (#127), set in TestMain
}

const wirePath = modulePath + "/internal/wire"

func TestParallelPackages(t *testing.T) {
	root, err := filepath.Abs(filepath.Join("..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	var bad []string
	for _, pkg := range parallelPackages {
		fset := token.NewFileSet()
		files := parseTestFiles(t, fset, filepath.Join(root, filepath.FromSlash(pkg)))
		if len(files) == 0 {
			bad = append(bad, pkg+": no tests (parallelPackages)")
			continue
		}
		var patterns []string
		for _, s := range serialFiles[pkg] {
			if !slices.ContainsFunc(files, func(f *ast.File) bool { return matchFile(fset, f, s.pattern) }) {
				bad = append(bad, pkg+": "+s.pattern+": in serialFiles, no such file")
			}
			patterns = append(patterns, s.pattern)
		}
		bad = append(bad, parallelBreaks(fset, files, serialTests[pkg], patterns...)...)
	}
	for pkg := range serialTests {
		if !slices.Contains(parallelPackages, pkg) {
			bad = append(bad, pkg+": in serialTests, not in parallelPackages")
		}
	}
	for pkg := range serialFiles {
		if !slices.Contains(parallelPackages, pkg) {
			bad = append(bad, pkg+": in serialFiles, not in parallelPackages")
		}
	}
	report(t, bad, "tests of a package that runs in parallel (openspec/changes/archive/2026-12-14-test-env design.md 6 章 4): "+
		"call t.Parallel() first, or put the test in serialTests with why")
}

// parseTestFiles parses the test files in dir.
func parseTestFiles(t *testing.T, fset *token.FileSet, dir string) []*ast.File {
	t.Helper()
	names, err := filepath.Glob(filepath.Join(dir, "*_test.go"))
	if err != nil {
		t.Fatal(err)
	}
	var out []*ast.File
	for _, path := range names {
		f, err := parser.ParseFile(fset, path, nil, parser.SkipObjectResolution)
		if err != nil {
			t.Fatal(err)
		}
		out = append(out, f)
	}
	return out
}

// importNames maps the names f gives its imports to their paths.
func importNames(f *ast.File) map[string]string {
	out := map[string]string{}
	for _, imp := range f.Imports {
		p, _ := strconv.Unquote(imp.Path.Value)
		name := p[strings.LastIndex(p, "/")+1:]
		if imp.Name != nil {
			name = imp.Name.Name
		}
		out[name] = p
	}
	return out
}

// matchFile: the name of f's file matches pattern (filepath.Match).
func matchFile(fset *token.FileSet, f *ast.File, pattern string) bool {
	ok, err := filepath.Match(pattern, filepath.Base(fset.Position(f.Pos()).Filename))
	return err == nil && ok
}

// parallelBreaks are the breaks of the rules of a parallel package, whose test files are
// files; serial are its serialTests, serialFiles the patterns of its serialFiles (files
// whose rules are not checked; their helpers are still followed).
func parallelBreaks(fset *token.FileSet, files []*ast.File, serial map[string]string, serialFiles ...string) []string {
	at := func(n ast.Node) string { return where(fset, n.Pos()) }
	var bad []string

	// The package's test helpers, by name (".name" for a method, whatever its receiver): the
	// functions, and the package variables that hold a function literal.
	type helper struct {
		f    *ast.File
		body ast.Node
	}
	funcs := map[string][]helper{}
	for _, f := range files {
		for _, d := range f.Decls {
			switch d := d.(type) {
			case *ast.FuncDecl:
				if d.Body == nil {
					continue
				}
				k := d.Name.Name
				if d.Recv != nil {
					k = "." + k
				}
				funcs[k] = append(funcs[k], helper{f, d.Body})
			case *ast.GenDecl:
				for _, s := range d.Specs {
					vs, ok := s.(*ast.ValueSpec)
					if !ok {
						continue
					}
					// (a function literal, or a table that holds some: the whole value)
					for i, v := range vs.Values {
						if i < len(vs.Names) && hasFuncLit(v) {
							funcs[vs.Names[i].Name] = append(funcs[vs.Names[i].Name], helper{f, v})
						}
					}
				}
			}
		}
	}

	// scan finds in n (of the file f) the serial calls, and the helpers it uses: called, or
	// handed over as a value (t.Run("x", helper), a method value).
	scan := func(f *ast.File, n ast.Node) (marks, calls []string) {
		names := importNames(f)
		dots := map[string]bool{} // the paths f imports with a dot
		for _, imp := range f.Imports {
			if imp.Name != nil && imp.Name.Name == "." {
				p, _ := strconv.Unquote(imp.Path.Value)
				dots[p] = true
			}
		}
		// In a file of serialFiles, whose rules are not checked anywhere in it, a change of
		// the process's environment or folder and wire opened without WithEnv are marks too:
		// a parallel test that reaches them through a helper breaks the rules.
		serialFile := slices.ContainsFunc(serialFiles, func(p string) bool { return matchFile(fset, f, p) })
		ast.Inspect(n, func(n ast.Node) bool {
			switch n := n.(type) {
			case *ast.CallExpr:
				if serialFile {
					marks = append(marks, envBreaks(n, names, f.Name.Name == "wire")...)
				}
			case *ast.Ident:
				if funcs[n.Name] != nil {
					calls = append(calls, n.Name)
				}
				for _, c := range serialCalls {
					// (imported with a dot, or called by its name in its own package's tests:
					// gitrepo's RedirectForTests)
					own := strings.HasSuffix(c.path, "/"+f.Name.Name)
					if (dots[c.path] || own) && n.Name == c.name {
						marks = append(marks, c.name)
					}
				}
			case *ast.SelectorExpr:
				if x, ok := n.X.(*ast.Ident); ok {
					if p, ok := names[x.Name]; ok && p != "." {
						for _, c := range serialCalls {
							if p == c.path && n.Sel.Name == c.name {
								marks = append(marks, x.Name+"."+c.name)
							}
						}
						return false
					}
				}
				if n.Sel.Name == "Chdir" {
					marks = append(marks, "Chdir")
				}
				if funcs["."+n.Sel.Name] != nil {
					calls = append(calls, "."+n.Sel.Name)
				}
			}
			return true
		})
		return marks, calls
	}
	// marksOf are the serial calls of the helper key and of the helpers it uses; seen are the
	// helpers already followed for this test (no memo across tests: a helper's marks found
	// while another was being followed could be missing some).
	var marksOf func(key string, seen map[string]bool) []string
	marksOf = func(key string, seen map[string]bool) []string {
		if seen[key] {
			return nil
		}
		seen[key] = true
		var out []string
		for _, h := range funcs[key] {
			marks, calls := scan(h.f, h.body)
			out = append(out, marks...)
			for _, c := range calls {
				out = append(out, marksOf(c, seen)...)
			}
		}
		return out
	}

	// ownProcessParallel: the package's ownProcess helper is in a file of ownProcessFiles
	// (one that was reviewed: it runs the test alone in a new process) and calls Parallel()
	// on its *testing.T in its body. A helper of that name anywhere else is a break.
	ownProcessParallel := false
	for _, f := range files {
		for _, d := range f.Decls {
			fd, ok := d.(*ast.FuncDecl)
			if !ok || fd.Recv != nil || fd.Body == nil || fd.Name.Name != ownProcess {
				continue
			}
			file := filepath.ToSlash(fset.Position(f.Pos()).Filename)
			if !slices.ContainsFunc(ownProcessFiles, func(p string) bool { return strings.HasSuffix(file, "/"+p) }) {
				bad = append(bad, at(fd)+": "+ownProcess+" outside ownProcessFiles")
				continue
			}
			param, _ := testParam(fd)
			ownProcessParallel = param != "" && param != "_" && slices.ContainsFunc(fd.Body.List, func(s ast.Stmt) bool { return isParallelCall(s, param) })
		}
	}

	found := map[string]bool{}
	for _, f := range files {
		if slices.ContainsFunc(serialFiles, func(p string) bool { return matchFile(fset, f, p) }) {
			continue
		}
		names := importNames(f)
		// Anywhere in the files: no change of the process's environment or folder, and
		// wire opened with an environment of the test's own.
		ast.Inspect(f, func(n ast.Node) bool {
			if call, ok := n.(*ast.CallExpr); ok {
				for _, b := range envBreaks(call, names, f.Name.Name == "wire") {
					bad = append(bad, at(call)+": "+b)
				}
			}
			return true
		})
		for _, d := range f.Decls {
			fd, ok := d.(*ast.FuncDecl)
			if !ok || fd.Recv != nil || fd.Body == nil || !strings.HasPrefix(fd.Name.Name, "Test") || fd.Name.Name == "TestMain" {
				continue
			}
			param, isTest := testParam(fd)
			if !isTest {
				continue
			}
			name := fd.Name.Name
			found[name] = true
			if _, ok := serial[name]; !ok && (param == "" || param == "_") {
				bad = append(bad, at(fd)+": "+name+" has no name for its *testing.T, so it cannot call Parallel()")
				continue
			}
			marks, calls := scan(f, fd.Body)
			seen := map[string]bool{}
			for _, c := range calls {
				marks = append(marks, marksOf(c, seen)...)
			}
			slices.Sort(marks)
			marks = slices.Compact(marks)
			if _, ok := serial[name]; ok {
				for _, s := range fd.Body.List {
					if isParallelCall(s, param) {
						bad = append(bad, at(fd)+": "+name+" is in serialTests but calls "+param+".Parallel()")
					}
					if isOwnProcessCall(s, param) {
						bad = append(bad, at(fd)+": "+name+" is in serialTests but runs in "+ownProcess)
					}
				}
				continue
			}
			// A test that runs again alone in a process of its own (the helper is parallel in
			// the test binary's process) may change what that process shares.
			if len(fd.Body.List) > 0 && isOwnProcessCall(fd.Body.List[0], param) {
				if !ownProcessParallel {
					bad = append(bad, at(fd)+": "+name+" calls "+ownProcess+", which does not call t.Parallel() first")
				}
				continue
			}
			if len(fd.Body.List) == 0 || !isParallelCall(fd.Body.List[0], param) {
				bad = append(bad, at(fd)+": "+name+" does not call "+param+".Parallel() first")
			}
			if len(marks) > 0 {
				bad = append(bad, at(fd)+": "+name+" calls "+strings.Join(marks, ", ")+" (serial: put it in serialTests)")
			}
		}
	}
	for name := range serial {
		if !found[name] {
			bad = append(bad, name+": in serialTests, no such test")
		}
	}
	return bad
}

// envBreaks: call changes the process's environment or folder, or opens wire without
// an environment of the test's own (names are the file's imports; inWire, wire's own
// tests, which call its ways in by their names).
func envBreaks(call *ast.CallExpr, names map[string]string, inWire bool) []string {
	if id, ok := call.Fun.(*ast.Ident); ok && inWire && wireOpens(id.Name) && !withEnvArg(call, names, true) {
		return []string{id.Name + " without WithEnv"}
	}
	sel, ok := call.Fun.(*ast.SelectorExpr)
	if !ok {
		return nil
	}
	x, _ := sel.X.(*ast.Ident)
	isPkg := func(path string) bool { return x != nil && names[x.Name] == path }
	switch {
	case sel.Sel.Name == "Setenv" || sel.Sel.Name == "Unsetenv" || (isPkg("os") && sel.Sel.Name == "Chdir"):
		return []string{sel.Sel.Name + " (the environment and folder are the process's)"}
	case isPkg(wirePath) && wireOpens(sel.Sel.Name) && !withEnvArg(call, names, false):
		return []string{x.Name + "." + sel.Sel.Name + " without wire.WithEnv"}
	}
	return nil
}

func hasFuncLit(n ast.Node) bool {
	found := false
	ast.Inspect(n, func(n ast.Node) bool {
		if _, ok := n.(*ast.FuncLit); ok {
			found = true
		}
		return !found
	})
	return found
}

// The test-only packages (internal/testsupport) make none of serialCalls: parallelBreaks
// follows the helpers of a package's own tests, not those of another package.
func TestTestSupportMakesNoSerialCall(t *testing.T) {
	root, err := filepath.Abs(filepath.Join("..", "..", "internal", "testsupport"))
	if err != nil {
		t.Fatal(err)
	}
	fset := token.NewFileSet()
	var bad []string
	err = filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return err
		}
		f, err := parser.ParseFile(fset, path, nil, parser.SkipObjectResolution)
		if err != nil {
			return err
		}
		bad = append(bad, serialCallsIn(fset, f)...)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	report(t, bad, "internal/testsupport changes what the process shares (serialCalls):")
}

// serialCallsIn are the uses of serialCalls in f (through the package's name or a dot import).
func serialCallsIn(fset *token.FileSet, f *ast.File) []string {
	names := importNames(f)
	var out []string
	ast.Inspect(f, func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.SelectorExpr:
			if x, ok := n.X.(*ast.Ident); ok {
				for _, c := range serialCalls {
					if names[x.Name] == c.path && n.Sel.Name == c.name {
						out = append(out, where(fset, n.Pos())+": "+x.Name+"."+c.name)
					}
				}
			}
		case *ast.Ident:
			for _, c := range serialCalls {
				if names["."] == c.path && n.Name == c.name {
					out = append(out, where(fset, n.Pos())+": "+c.name)
				}
			}
		}
		return true
	})
	return out
}

// testParam is the name of a top test's *testing.T ("" when the parameter has no name);
// ok is false when fd is not a test.
func testParam(fd *ast.FuncDecl) (name string, ok bool) {
	ps := fd.Type.Params.List
	if len(ps) != 1 || len(ps[0].Names) > 1 {
		return "", false
	}
	star, ok := ps[0].Type.(*ast.StarExpr)
	if !ok {
		return "", false
	}
	if sel, ok := star.X.(*ast.SelectorExpr); !ok || sel.Sel.Name != "T" {
		return "", false
	}
	if len(ps[0].Names) == 0 {
		return "", true
	}
	return ps[0].Names[0].Name, true
}

// ownProcess is the test helper of a parallel package that runs the calling test again
// alone in a new process of the test binary, and is parallel itself in the binary's
// process (internal/wire's own_process_test.go, #149). A test whose first statement is
//
//	if !inOwnProcess(t) {
//		return
//	}
//
// goes on only in that process, so it may make serialCalls.
const ownProcess = "inOwnProcess"

// ownProcessFiles are the files (from the module's root) where ownProcess may be defined.
var ownProcessFiles = []string{"internal/wire/own_process_test.go"}

// isOwnProcessCall: s is `if !inOwnProcess(param) { return }`.
func isOwnProcessCall(s ast.Stmt, param string) bool {
	is, ok := s.(*ast.IfStmt)
	if !ok || is.Init != nil || is.Else != nil || len(is.Body.List) != 1 {
		return false
	}
	if r, ok := is.Body.List[0].(*ast.ReturnStmt); !ok || len(r.Results) != 0 {
		return false
	}
	not, ok := is.Cond.(*ast.UnaryExpr)
	if !ok || not.Op != token.NOT {
		return false
	}
	call, ok := not.X.(*ast.CallExpr)
	if !ok || len(call.Args) != 1 {
		return false
	}
	fn, ok := call.Fun.(*ast.Ident)
	arg, ok2 := call.Args[0].(*ast.Ident)
	return ok && ok2 && fn.Name == ownProcess && arg.Name == param
}

func isParallelCall(s ast.Stmt, param string) bool {
	es, ok := s.(*ast.ExprStmt)
	if !ok {
		return false
	}
	call, ok := es.X.(*ast.CallExpr)
	if !ok {
		return false
	}
	sel, ok := call.Fun.(*ast.SelectorExpr)
	if !ok {
		return false
	}
	x, ok := sel.X.(*ast.Ident)
	return ok && x.Name == param && sel.Sel.Name == "Parallel"
}

// wireOpens are wire's ways in that read the environment of their options: without
// WithEnv they read the process's (and share its XDG folders with every test).
func wireOpens(name string) bool {
	return strings.HasPrefix(name, "Open") || name == "Locate" || name == "Asker"
}

// withEnvArg: one of call's arguments is, or holds, wire.WithEnv(…) (WithEnv(…) in wire's
// own tests, inWire), as in Open(ctx, dir, WithEnv(e)) or
// Open(ctx, dir, append([]Option{WithEnv(e)}, opts...)...).
func withEnvArg(call *ast.CallExpr, names map[string]string, inWire bool) bool {
	found := false
	for _, a := range call.Args {
		ast.Inspect(a, func(n ast.Node) bool {
			c, ok := n.(*ast.CallExpr)
			if !ok || found {
				return !found
			}
			switch fn := c.Fun.(type) {
			case *ast.SelectorExpr:
				if x, ok := fn.X.(*ast.Ident); ok && names[x.Name] == wirePath && fn.Sel.Name == "WithEnv" {
					found = true
				}
			case *ast.Ident:
				found = inWire && fn.Name == "WithEnv"
			}
			return !found
		})
	}
	return found
}

// The rules of a parallel package see what they should.
func TestParallelBreaksFindsBreaks(t *testing.T) {
	src := `package p

import (
	"os"
	"testing"

	lang "github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/gitrepo"
	"github.com/amasok/yugao/internal/wire"
)

type fx struct{}

func (fx) english(t *testing.T) { lang.SetDefaultForTests(t, lang.En) }
func helper(t *testing.T)       { fx{}.english(t) }
func loop(t *testing.T)         { loop(t) }

func TestGood(t *testing.T) {
	t.Parallel()
	loop(t)
	wire.Open(nil, "", wire.WithEnv(nil))
}
func TestNotFirst(t *testing.T) { _ = 1; t.Parallel() }
func TestHelper(t *testing.T) {
	t.Parallel()
	t.Run("x", func(t *testing.T) { helper(t) })
}
func TestRedirect(t *testing.T) { t.Parallel(); gitrepo.RedirectForTests(t, "", "") }
func TestChdir(tt *testing.T)    { tt.Parallel(); tt.Chdir("/") }
func TestSerial(t *testing.T)    { lang.SetDefaultForTests(t, lang.En) }
func TestSerialPar(t *testing.T) { t.Parallel() }
func TestEnv(t *testing.T)       { t.Parallel(); t.Setenv("A", "b"); os.Chdir("/") }
func TestNoEnv(t *testing.T)     { t.Parallel(); wire.Open(nil, "") }
func TestMain(m *testing.M)      {}
func BenchmarkX(b *testing.B)    {}
`
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, "/m/internal/p/p_test.go", src, parser.SkipObjectResolution)
	if err != nil {
		t.Fatal(err)
	}
	serial := map[string]string{"TestSerial": "x", "TestSerialPar": "x", "TestGone": "x"}
	got := parallelBreaks(fset, []*ast.File{f}, serial)
	want := []string{
		"TestNotFirst does not call t.Parallel() first",
		"TestHelper calls lang.SetDefaultForTests",
		"TestRedirect calls gitrepo.RedirectForTests",
		"TestChdir calls Chdir",
		"TestSerialPar is in serialTests but calls t.Parallel()",
		"Setenv (the environment",
		"Chdir (the environment",
		"wire.Open without wire.WithEnv",
		"TestGone: in serialTests, no such test",
	}
	if len(got) != len(want) {
		t.Errorf("found %d, want %d: %q", len(got), len(want), got)
	}
	for _, w := range want {
		if !slices.ContainsFunc(got, func(g string) bool { return strings.Contains(g, w) }) {
			t.Errorf("not found: %q in %q", w, got)
		}
	}
}

// wire's own tests open wire by its names, each with an environment of the test's own.
func TestParallelBreaksFindsWireOpensWithoutEnv(t *testing.T) {
	src := `package wire

import "testing"

func open(t *testing.T, opts ...Option) {
	Open(nil, "", append([]Option{WithEnv(nil)}, opts...)...)
}

func TestGood(t *testing.T) {
	t.Parallel()
	OpenCross(nil, "", WithEnv(nil))
	Locate(nil, "", WithGitHubClient(nil), WithEnv(nil))
	Asker(cfg, WithEnv(nil))
	x.Open(nil, "")
}
func TestOpen(t *testing.T)   { t.Parallel(); OpenStatus(nil, "", WithStatusReviews()) }
func TestLocate(t *testing.T) { t.Parallel(); Locate(nil, "") }
func TestAsker(t *testing.T)  { t.Parallel(); Asker(cfg) }
func TestOpts(t *testing.T)   { t.Parallel(); OpenMCP(nil, "", opts...) }
`
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, "/m/internal/wire/w_test.go", src, parser.SkipObjectResolution)
	if err != nil {
		t.Fatal(err)
	}
	got := parallelBreaks(fset, []*ast.File{f}, nil)
	want := []string{"OpenStatus without WithEnv", "Locate without WithEnv", "Asker without WithEnv", "OpenMCP without WithEnv"}
	if len(got) != len(want) {
		t.Errorf("found %d, want %d: %q", len(got), len(want), got)
	}
	for _, w := range want {
		if !slices.ContainsFunc(got, func(g string) bool { return strings.Contains(g, w) }) {
			t.Errorf("not found: %q in %q", w, got)
		}
	}
}

// The files of serialFiles are not checked, but their helpers are followed from the others.
func TestParallelBreaksSkipsSerialFiles(t *testing.T) {
	serialSrc := `package p

import (
	"testing"

	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/wire"
)

func english(t *testing.T) { i18n.SetDefaultForTests(t, i18n.En) }

func TestCross(t *testing.T) { t.Setenv("A", "b"); english(t); wire.Open(nil, "") }
`
	otherSrc := `package p

import "testing"

func TestUsesHelper(t *testing.T) { t.Parallel(); english(t) }
func TestNotParallel(t *testing.T) {}
`
	fset := token.NewFileSet()
	var files []*ast.File
	for name, src := range map[string]string{"cross_x_test.go": serialSrc, "other_test.go": otherSrc} {
		f, err := parser.ParseFile(fset, "/m/internal/p/"+name, src, parser.SkipObjectResolution)
		if err != nil {
			t.Fatal(err)
		}
		files = append(files, f)
	}
	got := parallelBreaks(fset, files, nil, "cross*_test.go")
	want := []string{"TestUsesHelper calls i18n.SetDefaultForTests", "TestNotParallel does not call t.Parallel() first"}
	if len(got) != len(want) {
		t.Errorf("found %d, want %d: %q", len(got), len(want), got)
	}
	for _, w := range want {
		if !slices.ContainsFunc(got, func(g string) bool { return strings.Contains(g, w) }) {
			t.Errorf("not found: %q in %q", w, got)
		}
	}
	// Without the pattern, the serial file breaks the rules.
	if got := parallelBreaks(fset, files, nil); len(got) <= len(want) {
		t.Errorf("without serialFiles: %q", got)
	}
}

// A test that starts with `if !inOwnProcess(t) { return }` may change the default
// language, when the helper is parallel; in any other place or form it may not (#149).
func TestParallelBreaksOwnProcess(t *testing.T) {
	const tests = `
func english(t *testing.T) { i18n.SetDefaultForTests(t, i18n.En) }

func TestOwn(t *testing.T) {
	if !inOwnProcess(t) {
		return
	}
	english(t)
}
func TestLater(t *testing.T) {
	t.Parallel()
	if !inOwnProcess(t) {
		return
	}
	english(t)
}
func TestNegated(t *testing.T) {
	if inOwnProcess(t) {
		return
	}
	english(t)
}
func TestOtherT(t *testing.T) {
	if !inOwnProcess(u) {
		return
	}
	english(t)
}
func TestListed(t *testing.T) {
	if !inOwnProcess(t) {
		return
	}
}
`
	const head = `package wire

import (
	"testing"

	"github.com/amasok/yugao/internal/i18n"
)
`
	parallelHelper := `package wire

import "testing"

func inOwnProcess(t *testing.T) bool {
	t.Helper()
	if run() {
		return true
	}
	t.Parallel()
	return false
}
`
	serialHelper := `package wire

import "testing"

func inOwnProcess(t *testing.T) bool { return run() }
`
	// parse parses tests into w_test.go and helper into the file named helperFile.
	parse := func(tests, helper, helperFile string) (*token.FileSet, []*ast.File) {
		fset := token.NewFileSet()
		var files []*ast.File
		for name, src := range map[string]string{"w_test.go": tests, helperFile: helper} {
			f, err := parser.ParseFile(fset, "/m/internal/wire/"+name, src, parser.SkipObjectResolution)
			if err != nil {
				t.Fatal(err)
			}
			files = append(files, f)
		}
		return fset, files
	}
	check := func(got, want []string) {
		t.Helper()
		if len(got) != len(want) {
			t.Errorf("found %d, want %d: %q", len(got), len(want), got)
		}
		for _, w := range want {
			if !slices.ContainsFunc(got, func(g string) bool { return strings.Contains(g, w) }) {
				t.Errorf("not found: %q in %q", w, got)
			}
		}
	}
	serial := map[string]string{"TestListed": "x"}

	fset, files := parse(head+tests, parallelHelper, "own_process_test.go")
	check(parallelBreaks(fset, files, serial), []string{
		"TestLater calls i18n.SetDefaultForTests",
		"TestNegated does not call t.Parallel() first", "TestNegated calls i18n.SetDefaultForTests",
		"TestOtherT does not call t.Parallel() first", "TestOtherT calls i18n.SetDefaultForTests",
		"TestListed is in serialTests but runs in inOwnProcess",
	})

	// A helper that is not parallel, and one outside ownProcessFiles (a parallel helper of
	// that name could make no process at all).
	for _, c := range []struct{ helper, file, want string }{
		{serialHelper, "own_process_test.go", "TestOwn calls inOwnProcess, which does not call t.Parallel() first"},
		{parallelHelper, "other_test.go", "inOwnProcess outside ownProcessFiles"},
		{parallelHelper, "other_test.go", "TestOwn calls inOwnProcess, which does not call t.Parallel() first"},
	} {
		fset, files = parse(head+tests, c.helper, c.file)
		got := parallelBreaks(fset, files, serial)
		if !slices.ContainsFunc(got, func(g string) bool { return strings.Contains(g, c.want) }) {
			t.Errorf("%s in %s: %q not in %q", c.helper, c.file, c.want, got)
		}
	}
}

// A serial call in a table of test cases, and one in helpers that call each other (the one
// followed second must still have it).
func TestParallelBreaksFollowsTablesAndCycles(t *testing.T) {
	src := `package p

import (
	"testing"

	"github.com/amasok/yugao/internal/i18n"
)

var cases = []struct{ fn func(*testing.T) }{{fn: func(t *testing.T) { i18n.SetDefaultForTests(t, i18n.En) }}}

func a(t *testing.T) { i18n.SetDefault(i18n.En); b(t) }
func b(t *testing.T) { a(t) }

func TestTable(t *testing.T) {
	t.Parallel()
	for _, c := range cases {
		c.fn(t)
	}
}
func TestA(t *testing.T) { t.Parallel(); a(t) }
func TestB(t *testing.T) { t.Parallel(); b(t) }
`
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, "/m/internal/p/p_test.go", src, parser.SkipObjectResolution)
	if err != nil {
		t.Fatal(err)
	}
	got := parallelBreaks(fset, []*ast.File{f}, nil)
	for _, w := range []string{"TestTable calls i18n.SetDefaultForTests", "TestA calls i18n.SetDefault", "TestB calls i18n.SetDefault"} {
		if !slices.ContainsFunc(got, func(g string) bool { return strings.Contains(g, w) }) {
			t.Errorf("not found: %q in %q", w, got)
		}
	}
	const support = `package s

import (
	. "github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/gitrepo"
)

func f() { SetDefault(En); gitrepo.RedirectForTests(nil, "", "") }
`
	sf, err := parser.ParseFile(fset, "/m/internal/testsupport/s/s.go", support, parser.SkipObjectResolution)
	if err != nil {
		t.Fatal(err)
	}
	if got := serialCallsIn(fset, sf); len(got) != 2 {
		t.Errorf("testsupport: found %q, want 2", got)
	}
}

// Only the tests set the default language for a test, and no package makes a withLang of
// its own again (design-tests.md 4 章).
func TestSetDefaultForTestsOnlyInTests(t *testing.T) {
	var bad []string
	productionFiles(t, func(fset *token.FileSet, f *ast.File, pkg, rel string) {
		bad = append(bad, i18nSelectors(fset, f, "SetDefaultForTests")...)
	})
	report(t, bad, "i18n.SetDefaultForTests outside a _test.go:")
}

func TestNoWithLang(t *testing.T) {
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
		if d.IsDir() {
			if n := d.Name(); path != root && (strings.HasPrefix(n, ".") || n == "node_modules" || n == "testdata") {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(path, "_test.go") {
			return nil
		}
		f, err := parser.ParseFile(fset, path, nil, parser.SkipObjectResolution)
		if err != nil {
			return err
		}
		bad = append(bad, withLangDecls(fset, f)...)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	report(t, bad, "a test helper named withLang (use i18n.SetDefaultForTests):")
}

func withLangDecls(fset *token.FileSet, f *ast.File) []string {
	var out []string
	for _, d := range f.Decls {
		if fd, ok := d.(*ast.FuncDecl); ok && fd.Recv == nil && fd.Name.Name == "withLang" {
			out = append(out, where(fset, fd.Pos())+": withLang")
		}
	}
	return out
}

// i18nSelectors are the uses of i18n.<name> in f (a call, or the function taken as a value).
func i18nSelectors(fset *token.FileSet, f *ast.File, name string) []string {
	if dot := i18nDotImport(fset, f); dot != nil {
		return dot
	}
	pkg := i18nName(f)
	if pkg == "" {
		return nil
	}
	var out []string
	ast.Inspect(f, func(n ast.Node) bool {
		if sel, ok := n.(*ast.SelectorExpr); ok {
			if id, ok := sel.X.(*ast.Ident); ok && id.Name == pkg && sel.Sel.Name == name {
				out = append(out, where(fset, sel.Pos())+": "+pkg+"."+name)
			}
		}
		return true
	})
	return out
}

func TestSetDefaultForTestsAndWithLangAreFound(t *testing.T) {
	const src = `package x

import l "github.com/amasok/yugao/internal/i18n"

func withLang() {}
func (x) withLang() {}
func f() {
	l.SetDefaultForTests(nil, l.En)
	set := l.SetDefaultForTests
	_ = set
}
`
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, "/m/internal/x/x_test.go", src, 0)
	if err != nil {
		t.Fatal(err)
	}
	if got := i18nSelectors(fset, f, "SetDefaultForTests"); len(got) != 2 {
		t.Errorf("SetDefaultForTests: found %q, want 2", got)
	}
	if got := withLangDecls(fset, f); len(got) != 1 {
		t.Errorf("withLang: found %q, want 1 (not the method)", got)
	}
}

// The package variables of the production code that hold a function or a time.Duration
// (design.md 6 章 6, design-tests.md 3 章).

// packageVars are the ones that are left, and why: the tests change them, so a test that
// does is serial. Each leaves the table at the stage written, when it becomes a field of
// its owner or an argument. No new one is made: a value the tests change is given to what
// uses it.
var packageVars = map[string]string{
	"cmd/yugao.openLoopback":  "残す: web_attack_test が差し替える (やめると本物の open が動く)。cmd/yugao のテストは並列にしない",
	"cmd/yugao.webStarted":    "残す: cmd/yugao のテストは並列にしない",
	"cmd/yugao.readBuildInfo": "残す: cmd/yugao のテストは並列にしない",
}

// goneVars left packageVars (段 7): each is now a field of its owner or an argument
// (app.Query.waitPoll, app.PlannedReads.wait, approvalkey.Key.uid and write,
// workspace.probe, store.opening, privfile.Dir.betweenLookAndOpen, filelock's lockOr),
// and is not made again.
var goneVars = []string{
	"internal/app.waitPoll",
	"internal/app.plannedRepoWait",
	"internal/approvalkey.writeKey",
	"internal/approvalkey.currentUID",
	"internal/workspace.currentUID",
	"internal/gitrepo.currentUID",
	"internal/store.currentUID",
	"internal/ghq.currentUID",
	"internal/workspace.statPath",
	"internal/workspace.lstatPath",
	"internal/workspace.openHook",
	"internal/workspace.worktreesBudget",
	"internal/workspace.resolveHook",
	"internal/store.openHook",
	"internal/store.stillHook",
	"internal/store.placeHook",
	"internal/store.migrateStepHook",
	"internal/store.backupHook",
	"internal/privfile.betweenLookAndOpen",
	"internal/filelock.flock",
	"internal/cli.oneLine",
	"internal/tui.oneLine",
}

func TestNoNewPackageVars(t *testing.T) {
	found, unknown := funcAndDurationVars(t)
	bad := packageVarBreaks(found)
	for _, v := range unknown {
		bad = append(bad, v+": a package variable of one system's files whose type cannot be told on another system, so not whether it is a function or a time.Duration (write its type, as in `var x int = …`, or make it a constant or a value inside a function)")
	}
	report(t, bad,
		"package variables (openspec/changes/archive/2026-12-14-test-env design.md 6 章 6, design-tests.md 3 章)")
}

// packageVarBreaks are the variables found (funcAndDurationVars) that are not in
// packageVars, and those of packageVars not found.
func packageVarBreaks(found []string) []string {
	var bad []string
	for _, v := range found {
		if _, ok := packageVars[v]; !ok {
			bad = append(bad, v+": a new package variable of a function or a time.Duration (make it a field or an argument)")
		}
	}
	for v := range packageVars {
		if !slices.Contains(found, v) {
			bad = append(bad, v+": in packageVars, no such variable (take it out of the table)")
		}
	}
	return bad
}

// A variable that left the table, made again, is refused (段 7).
func TestGoneVarsMadeAgainAreRefused(t *testing.T) {
	var left []string
	for v := range packageVars {
		left = append(left, v)
	}
	if bad := packageVarBreaks(left); len(bad) != 0 {
		t.Fatalf("the table alone: %q", bad)
	}
	for _, v := range goneVars {
		if _, ok := packageVars[v]; ok {
			t.Errorf("%s: gone, but in packageVars", v)
		}
		bad := packageVarBreaks(append(slices.Clone(left), v))
		if len(bad) != 1 || !strings.HasPrefix(bad[0], v+": a new package variable") {
			t.Errorf("%s made again: %q", v, bad)
		}
	}
}

// funcAndDurationVars are "package.name" for each package variable of the production code
// (for linux, darwin and windows) whose type is a function or a time.Duration. The packages
// are type checked from their source, with their imports read from the go command's export
// data. Unknown are the ones of another system's files whose type cannot be told here
// (varsOnAnotherSystem).
func funcAndDurationVars(t *testing.T) (vars, unknown []string) {
	t.Helper()
	gocmd, err := exec.LookPath("go")
	if err != nil {
		t.Skip("no go command")
	}
	root, err := filepath.Abs(filepath.Join("..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(gocmd, "list", "-deps", "-export", "-json=ImportPath,Dir,GoFiles,Export,Standard", "./...")
	cmd.Dir = root
	cmd.Env = append(os.Environ(), "GOWORK=off", "CGO_ENABLED=0")
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("go list: %v: %s", err, stderr.String())
	}
	type listedVars struct {
		ImportPath, Dir, Export string
		GoFiles                 []string
		Standard                bool
	}
	exports := map[string]string{}
	var own []listedVars
	dec := json.NewDecoder(bytes.NewReader(out))
	for {
		var p listedVars
		if err := dec.Decode(&p); err == io.EOF {
			break
		} else if err != nil {
			t.Fatal(err)
		}
		exports[p.ImportPath] = p.Export
		if _, ok := varsChecked(p.ImportPath); ok && !p.Standard {
			own = append(own, p)
		}
	}
	fset := token.NewFileSet()
	imp := importer.ForCompiler(fset, "gc", func(path string) (io.ReadCloser, error) {
		e := exports[path]
		if e == "" {
			return nil, fmt.Errorf("no export data for %s", path)
		}
		return os.Open(e)
	})
	for _, p := range own {
		var files []*ast.File
		for _, name := range p.GoFiles {
			f, err := parser.ParseFile(fset, filepath.Join(p.Dir, name), nil, parser.SkipObjectResolution)
			if err != nil {
				t.Fatal(err)
			}
			files = append(files, f)
		}
		if len(files) == 0 {
			continue
		}
		conf := types.Config{Importer: imp}
		pkg, err := conf.Check(p.ImportPath, fset, files, nil)
		if err != nil {
			t.Fatalf("%s: %v", p.ImportPath, err)
		}
		rel, _ := moduleRel(p.ImportPath)
		vars = append(vars, varsOf(pkg, rel)...)
	}
	// The packages with other files on the other systems (#128, #326). There is no export data
	// of those systems, so what they alone have (a package, a name of syscall) is not known.
	for _, goos := range threeSystems {
		if goos == runtime.GOOS {
			continue
		}
		listed, err := goList(gocmd, root, goos)
		if err != nil {
			t.Fatalf("GOOS=%s: %v", goos, err)
		}
		for _, p := range listed {
			rel, ok := varsChecked(p.ImportPath)
			if !ok || slices.ContainsFunc(own, func(o listedVars) bool {
				return o.ImportPath == p.ImportPath && slices.Equal(o.GoFiles, p.GoFiles)
			}) {
				continue
			}
			var files []*ast.File
			for _, name := range p.GoFiles {
				f, err := parser.ParseFile(fset, filepath.Join(p.Dir, name), nil, parser.SkipObjectResolution)
				if err != nil {
					t.Fatal(err)
				}
				files = append(files, f)
			}
			v, u := varsOnAnotherSystem(p.ImportPath, rel, fset, files, imp)
			vars, unknown = append(vars, v...), append(unknown, u...)
		}
	}
	slices.Sort(vars)
	slices.Sort(unknown)
	return slices.Compact(vars), slices.Compact(unknown)
}

// varsChecked is the module-relative path of a package of the production code.
func varsChecked(importPath string) (string, bool) {
	rel, ok := moduleRel(importPath)
	return rel, ok && !strings.HasPrefix(rel, "internal/testsupport") && rel != "internal/testguard" && !strings.HasPrefix(rel, "scripts")
}

// varsOnAnotherSystem is varsOf for files of a system other than the host's, whose own
// names imp does not know. Unknown are the variables whose type is left unknown by that.
func varsOnAnotherSystem(path, rel string, fset *token.FileSet, files []*ast.File, imp types.Importer) (vars, unknown []string) {
	conf := types.Config{Importer: imp, IgnoreFuncBodies: true, Error: func(error) {}}
	pkg, _ := conf.Check(path, fset, files, nil) // the errors are the names not known
	for _, name := range pkg.Scope().Names() {
		if v, ok := pkg.Scope().Lookup(name).(*types.Var); ok && v.Type() == types.Typ[types.Invalid] {
			unknown = append(unknown, rel+"."+name)
		}
	}
	return varsOf(pkg, rel), unknown
}

// A variable of another system's files is found by its type when that can be told: also when
// it is written and the value is that system's own. One whose type cannot be told is apart.
func TestVarsOnAnotherSystemFindsThem(t *testing.T) {
	const src = `package p

import (
	"golang.org/x/sys/other"
	"time"
)

var (
	poll  = time.Second
	flock = other.Lock
	hook  = func() { other.Lock() }
	name  = "x"

	unlock func(other.Handle) error = other.Unlock
	busy   error                    = other.Busy
	flags  int                      = other.A | other.B
)

const access = other.Read

func f() { other.Lock() }
`
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, "p_other.go", src, 0)
	if err != nil {
		t.Fatal(err)
	}
	got, unknown := varsOnAnotherSystem("p", "p", fset, []*ast.File{f}, importer.Default())
	if want := []string{"p.hook", "p.poll", "p.unlock"}; !slices.Equal(got, want) {
		t.Errorf("found %q, want %q", got, want)
	}
	if want := []string{"p.flock"}; !slices.Equal(unknown, want) {
		t.Errorf("unknown %q, want %q", unknown, want)
	}
}

// varsOf are "rel.name" for the package variables of pkg whose type is a function or a
// time.Duration.
func varsOf(pkg *types.Package, rel string) []string {
	var out []string
	scope := pkg.Scope()
	for _, name := range scope.Names() {
		v, ok := scope.Lookup(name).(*types.Var)
		if !ok {
			continue
		}
		if _, fn := v.Type().Underlying().(*types.Signature); fn || isDuration(v.Type()) {
			out = append(out, rel+"."+name)
		}
	}
	return out
}

func isDuration(t types.Type) bool {
	n, ok := types.Unalias(t).(*types.Named)
	return ok && n.Obj().Pkg() != nil && n.Obj().Pkg().Path() == "time" && n.Obj().Name() == "Duration"
}

// varsOf finds the variables of a function and of a time.Duration, and not the constants,
// the functions or the other variables.
func TestVarsOfFindsThem(t *testing.T) {
	const src = `package p

import (
	"os"
	"time"
)

type hook func()

const wait = time.Second

var (
	poll       = time.Second
	every      time.Duration
	start      = func() {}
	uid        = os.Getuid
	h          hook
	name       = "x"
	n          = 3
	errMissing = os.ErrNotExist
)

func f() {}
`
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, "p.go", src, 0)
	if err != nil {
		t.Fatal(err)
	}
	pkg, err := (&types.Config{Importer: importer.Default()}).Check("p", fset, []*ast.File{f}, nil)
	if err != nil {
		t.Skip("no export data for the standard library:", err)
	}
	got := varsOf(pkg, "p")
	want := []string{"p.every", "p.h", "p.poll", "p.start", "p.uid"}
	if !slices.Equal(got, want) {
		t.Errorf("found %q, want %q", got, want)
	}
}
