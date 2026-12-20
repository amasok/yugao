package main

import (
	"bytes"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/cli"
	"github.com/amasok/yugao/internal/env"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/testsupport/gitfixture"
)

// YUGAO_LANG with odd values, against the settings: only a language part of ja or en
// counts (case and surrounding space ignored); anything else is not a value and the setting
// decides (auto: the locale, none here, so English).
func TestRootLangWeirdEnv(t *testing.T) {
	for _, c := range []struct {
		name, env, config string
		want              i18n.Lang
	}{
		{"spaces", "  en  ", "", i18n.En},
		{"tab newline", "\ten\n", "", i18n.En},
		{"upper", "EN", "", i18n.En},
		{"mixed", "En", "[ui]\nlanguage = \"ja\"\n", i18n.En},
		{"en_US", "en_US.UTF-8", "[ui]\nlanguage = \"ja\"\n", i18n.En},
		{"ja@x beats en", "ja@euro", "[ui]\nlanguage = \"en\"\n", i18n.Ja},
		{"_en is no language: the setting", "_en", "[ui]\nlanguage = \"en\"\n", i18n.En},
		{"_en is no language: auto with no locale is en", "_en", "", i18n.En},
		{"ja_ is ja", "ja_", "[ui]\nlanguage = \"en\"\n", i18n.Ja},
		{"english is no language", "english", "[ui]\nlanguage = \"en\"\n", i18n.En},
		{"empty: the setting", "", "[ui]\nlanguage = \"en\"\n", i18n.En},
		{"control char after", "en\x1b[31m", "[ui]\nlanguage = \"ja\"\n", i18n.Ja},
		{"control char before", "\x1ben", "[ui]\nlanguage = \"ja\"\n", i18n.Ja},
		{"NUL", "en\x00", "[ui]\nlanguage = \"ja\"\n", i18n.Ja},
		{"two words", "en ja", "[ui]\nlanguage = \"en\"\n", i18n.En},
		{"auto in env", "auto", "[ui]\nlanguage = \"en\"\n", i18n.En},
		{"long", strings.Repeat("x", 1<<16) + "en", "[ui]\nlanguage = \"ja\"\n", i18n.Ja},
		{"long, auto", strings.Repeat("x", 1<<16) + "ja", "", i18n.En},
		{"unknown setting is dropped, env wins", "ja", "[ui]\nlanguage = \"fr\"\n", i18n.Ja},
		{"unknown setting is dropped, env odd: auto, no locale", "xx", "[ui]\nlanguage = \"fr\"\n", i18n.En},
	} {
		t.Run(c.name, func(t *testing.T) {
			langEnv(t, c.config)
			e := env.Map(map[string]string{"YUGAO_LANG": c.env, "XDG_CONFIG_HOME": os.Getenv("XDG_CONFIG_HOME")})
			if got := rootLang(t, e); got != c.want {
				t.Errorf("YUGAO_LANG=%q: %v, want %v", c.env, got, c.want)
			}
		})
	}
}

// Deciding the language twice is the last one deciding (nothing is kept between roots):
// an English root, then a Japanese one, leaves i18n's default Japanese.
func TestRootLangDoesNotStick(t *testing.T) {
	langEnv(t, "")
	var out, errOut bytes.Buffer
	cfg := os.Getenv("XDG_CONFIG_HOME")
	en := newRootEnv(&out, &errOut, env.Map(map[string]string{"YUGAO_LANG": "en", "XDG_CONFIG_HOME": cfg}))
	if i18n.Default() != i18n.En || cli.Lang(en) != i18n.En {
		t.Fatalf("en root: default %v, root %v", i18n.Default(), cli.Lang(en))
	}
	ja := newRootEnv(&out, &errOut, env.Map(map[string]string{"LANG": "ja_JP.UTF-8", "XDG_CONFIG_HOME": cfg}))
	if i18n.Default() != i18n.Ja || cli.Lang(ja) != i18n.Ja {
		t.Errorf("ja root: default %v, root %v", i18n.Default(), cli.Lang(ja))
	}
	if cli.Lang(en) != i18n.En {
		t.Errorf("the earlier root changed: %v", cli.Lang(en))
	}
}

// [ui] language = "fr": every entry point of the agents and --help go on (their errors
// are not about the language), yugao web stops with exit code 2, naming the key.
func TestUnknownLanguageEntryPoints(t *testing.T) {
	r := gitfixture.New(t)
	r.Write("a.go", "1\n")
	r.Commit("base")
	t.Chdir(r.Dir)
	langEnv(t, "[ui]\nlanguage = \"fr\"\n[web_approval]\nenabled = true\n")

	const key = "ui.language"
	for _, args := range [][]string{
		{"status"}, {"status", "--json"}, {"review"}, {"review", "list"}, {"thread"}, {"thread", "list"},
		{"diff"}, {"approval"}, {"approval", "show"}, {"version"}, {"--help"}, {"web", "--help"}, {"mcp", "--help"},
		{"review", "--help"}, {"tui", "--help"},
	} {
		stdout, stderr, err := run(t, args...)
		if strings.Contains(stdout+stderr+errText(err), key) {
			t.Errorf("%v: stopped on the language setting: %v\n%s%s", args, err, stdout, stderr)
		}
	}
	// the ones that must work, work
	for _, args := range [][]string{{"status"}, {"version"}, {"--help"}, {"web", "--help"}} {
		if _, stderr, err := run(t, args...); err != nil {
			t.Errorf("%v: %v\n%s", args, err, stderr)
		}
	}
	// web stops (also with the print-url form), the same way each time
	for i := 0; i < 2; i++ {
		_, stderr, err := run(t, "web", "--print-url")
		if cli.ExitCode(err) != 2 || !strings.Contains(stderr+errText(err), key) {
			t.Errorf("web: exit %d, %v, %q", cli.ExitCode(err), err, stderr)
		}
	}
}

// yugao mcp starts with an unknown [ui] language and stops at the end of its input, not on
// the setting.
func TestMCPStartsWithUnknownLanguage(t *testing.T) {
	r := gitfixture.New(t)
	r.Write("a.go", "1\n")
	r.Commit("base")
	t.Chdir(r.Dir)
	langEnv(t, "[ui]\nlanguage = \"fr\"\n")

	pr, pw, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	pw.Close() // end of input at once
	old := os.Stdin
	os.Stdin = pr
	t.Cleanup(func() { os.Stdin = old; pr.Close() })

	done := make(chan error, 1)
	go func() {
		_, _, err := run(t, "mcp")
		done <- err
	}()
	select {
	case err := <-done:
		if strings.Contains(errText(err), "ui.language") {
			t.Errorf("mcp stopped on the setting: %v", err)
		}
	case <-time.After(20 * time.Second):
		t.Fatal("yugao mcp did not stop at the end of its input")
	}
}

// The MCP server gets the root's language: the Server literal of cmd/yugao/mcp.go sets Lang
// from cli.Lang(cmd) (no pair is raised by a tool yet, so the value cannot be seen from the
// outside until the stages move errors to pairs). The same for webui.Options in web.go.
func TestMCPServerGetsTheRootLang(t *testing.T) {
	requireLangFromRoot(t, "mcp.go", "Server")
}

func TestWebGetsTheRootLang(t *testing.T) {
	requireLangFromRoot(t, "web.go", "Options")
}

func requireLangFromRoot(t *testing.T, file, typ string) {
	t.Helper()
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, file, nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	ast.Inspect(f, func(n ast.Node) bool {
		lit, ok := n.(*ast.CompositeLit)
		if !ok {
			return true
		}
		sel, ok := lit.Type.(*ast.SelectorExpr)
		if !ok || sel.Sel.Name != typ {
			return true
		}
		for _, e := range lit.Elts {
			kv, ok := e.(*ast.KeyValueExpr)
			if !ok || kv.Key.(*ast.Ident).Name != "Lang" {
				continue
			}
			call, ok := kv.Value.(*ast.CallExpr)
			if !ok {
				continue
			}
			if s, ok := call.Fun.(*ast.SelectorExpr); ok && s.Sel.Name == "Lang" {
				if id, ok := s.X.(*ast.Ident); ok && id.Name == "cli" {
					if arg, ok := call.Args[0].(*ast.Ident); ok && arg.Name == "cmd" {
						found = true
					}
				}
			}
		}
		return true
	})
	if !found {
		t.Errorf("cmd/yugao/%s: %s is not given Lang: cli.Lang(cmd)", file, typ)
	}
}
