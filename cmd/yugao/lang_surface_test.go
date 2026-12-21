package main

import (
	"bytes"
	"context"
	"go/ast"
	"go/parser"
	"go/token"
	"go/types"
	"os"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/cli"
	"github.com/amasok/yugao/internal/env"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/mcpserver"
	"github.com/amasok/yugao/internal/testsupport/gitfixture"
)

// The texts internal/app makes are written in i18n.Default() (#237 1). They cannot
// disagree with the surface that calls app: in one process, the root decides the
// language once (decideLang), sets i18n's default to it and puts the same one on the
// root (cli.SetLang), which every surface takes (TestSurfacesTakeRootLang). Here: the
// default starts as the other language, and after the root is made, the root's
// language and the MCP server `yugao mcp` would run have the language of i18n.Default().
func TestSurfaceLangIsDefault(t *testing.T) {
	r := gitfixture.New(t)
	r.Write("a.go", "1\n")
	r.Commit("base")
	for _, c := range []struct{ want, other i18n.Lang }{{i18n.Ja, i18n.En}, {i18n.En, i18n.Ja}} {
		t.Run(c.want.String(), func(t *testing.T) {
			langEnv(t, "")
			t.Setenv("YUGAO_LANG", c.want.String())
			i18n.SetDefaultForTests(t, c.other)
			var out, errOut bytes.Buffer
			root := newRoot(&out, &errOut)
			if d := i18n.Default(); d != c.want {
				t.Fatalf("i18n.Default() = %v, want %v", d, c.want)
			}
			if got := cli.Lang(root); got != c.want {
				t.Errorf("the root's language %v, i18n.Default() %v", got, c.want)
			}
			mcpCmd, _, err := root.Find([]string{"mcp"})
			if err != nil || mcpCmd == root {
				t.Fatalf("no mcp command: %v", err)
			}
			mcpCmd.SetContext(context.Background())
			srv, closeAll, err := prepareMCP(mcpCmd, env.OS(), r.Dir, mcpserver.ToolPrefix{}, nil)
			if err != nil {
				t.Fatal(err)
			}
			defer closeAll()
			if srv.Lang != c.want {
				t.Errorf("the MCP server's language %v, i18n.Default() %v", srv.Lang, c.want)
			}
		})
	}
}

// surfaceLits are the options of the surfaces that carry a language (#237 1).
var surfaceLits = map[string]bool{
	"mcpserver.Server": true, "webui.Options": true, "webui.Registrar": true,
	"tui.Options": true, "tui.CrossOptions": true,
}

// rootLangExprs are the ways cmd/yugao hands a surface the root's language: cli.Lang
// of the command, or tui.go's lang (cli.Lang(cmd)) and theme.lang (that lang).
var rootLangExprs = map[string]bool{"cli.Lang(cmd)": true, "lang": true, "theme.lang": true}

// Every surface cmd/yugao makes takes the root's language (#237 1): each non-empty
// literal of a surface's options in cmd/yugao's code has Lang, from the root. (An empty
// literal is a zero value returned with an error, never run.) A missing Lang would be
// Japanese whatever i18n.Default() is.
func TestSurfacesTakeRootLang(t *testing.T) {
	fset := token.NewFileSet()
	pkgs, err := parser.ParseDir(fset, ".", func(fi os.FileInfo) bool {
		return !strings.HasSuffix(fi.Name(), "_test.go")
	}, 0)
	if err != nil {
		t.Fatal(err)
	}
	seen := map[string]int{}
	for _, p := range pkgs {
		for _, f := range p.Files {
			ast.Inspect(f, func(n ast.Node) bool {
				lit, ok := n.(*ast.CompositeLit)
				if !ok || lit.Type == nil {
					return true
				}
				name := types.ExprString(lit.Type)
				if !surfaceLits[name] || len(lit.Elts) == 0 {
					return true
				}
				seen[name]++
				at := fset.Position(lit.Pos())
				lang := ""
				for _, e := range lit.Elts {
					if kv, ok := e.(*ast.KeyValueExpr); ok && types.ExprString(kv.Key) == "Lang" {
						lang = types.ExprString(kv.Value)
					}
				}
				switch {
				case lang == "":
					t.Errorf("%s: %s without Lang", at, name)
				case !rootLangExprs[lang]:
					t.Errorf("%s: %s{Lang: %s}, not the root's language", at, name, lang)
				}
				return true
			})
		}
	}
	for name := range surfaceLits {
		if seen[name] == 0 {
			t.Errorf("no %s made in cmd/yugao: the test reads nothing", name)
		}
	}
}
