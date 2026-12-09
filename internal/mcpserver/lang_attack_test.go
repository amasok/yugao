package mcpserver

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/i18n"
)

// Every call of toolError in the package (tools and prompts alike, ask_review's included)
// gives the server's language, s.Lang: a call with i18n.Ja, a variable or the default
// would write the agent's errors in the wrong language. No pair-made error reaches a tool
// yet, so this is how the prompt's errors are checked until the stages move them.
func TestToolErrorCallsGiveServerLang(t *testing.T) {
	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	calls := 0
	for _, name := range files {
		if strings.HasSuffix(name, "_test.go") {
			continue
		}
		fset := token.NewFileSet()
		f, err := parser.ParseFile(fset, name, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		ast.Inspect(f, func(n ast.Node) bool {
			call, ok := n.(*ast.CallExpr)
			if !ok {
				return true
			}
			if id, ok := call.Fun.(*ast.Ident); !ok || id.Name != "toolError" {
				return true
			}
			calls++
			pos := fset.Position(call.Pos())
			sel, ok := call.Args[0].(*ast.SelectorExpr)
			if !ok || sel.Sel.Name != "Lang" {
				t.Errorf("%s:%d: toolError's language is not s.Lang", name, pos.Line)
				return true
			}
			if id, ok := sel.X.(*ast.Ident); !ok || id.Name != "s" {
				t.Errorf("%s:%d: toolError's language is not the server's (s.Lang)", name, pos.Line)
			}
			return true
		})
	}
	if calls < 3 {
		t.Errorf("found %d calls of toolError, want at least 3 (the tools and the prompt's two)", calls)
	}
}

// Wrapped input errors, nested: the pair inside is written in the server's language, and
// a typed nil or a panicking Error does not take the server down.
func TestToolErrorWrapsAndSurvives(t *testing.T) {
	inner := i18n.Errorf(tLangTestFailed, "a")
	for _, c := range []struct {
		l    i18n.Lang
		err  error
		want string
	}{
		{i18n.En, &app.InputError{Field: "f", Err: inner}, "f: it failed: a"},
		{i18n.Ja, &app.InputError{Field: "f", Err: inner}, "f: 失敗しました: a"},
		{i18n.En, i18n.Errorf(tLangTestFailed, "\x1b]52;c;x\x07"), "it failed: ]52;c;x"},
		{i18n.En, &app.InputError{Field: "bad\x1b[2Jfield", Err: errPlain("x")}, "bad[2Jfield: x"},
	} {
		got := toolError(c.l, c.err).Error()
		if got != c.want {
			t.Errorf("toolError(%v) = %q, want %q", c.l, got, c.want)
		}
	}
}

// A Server whose Lang is not given is Japanese, whatever i18n's default is.
func TestServerZeroLangIsJapanese(t *testing.T) {
	t.Cleanup(func() { i18n.SetDefault(i18n.Ja) })
	i18n.SetDefault(i18n.En)
	var s Server
	if s.Lang != i18n.Ja {
		t.Errorf("zero Server.Lang = %v, want ja", s.Lang)
	}
	got := toolError(s.Lang, i18n.Errorf(tLangTestFailed, "a")).Error()
	if got != "失敗しました: a" {
		t.Errorf("= %q", got)
	}
}

// withLang puts the default back to Japanese for the tests after it.
func TestWithLangRestores(t *testing.T) {
	t.Run("en", func(t *testing.T) {
		withLang(t, i18n.En)
		if i18n.Default() != i18n.En || os.Getenv("YUGAO_LANG") != "en" {
			t.Fatal("withLang did not set")
		}
	})
	if i18n.Default() != i18n.Ja {
		t.Errorf("the default stayed %v after withLang", i18n.Default())
	}
	if os.Getenv("YUGAO_LANG") != "ja" {
		t.Errorf("YUGAO_LANG = %q after withLang, want ja (testguard's)", os.Getenv("YUGAO_LANG"))
	}
}
