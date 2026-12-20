package main

import (
	"bytes"
	"context"
	"testing"

	"github.com/amasok/yugao/internal/cli"
	"github.com/amasok/yugao/internal/env"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/mcpserver"
	"github.com/amasok/yugao/internal/testsupport/gitfixture"
)

// The texts internal/app makes are written in i18n.Default() (#237 1). They cannot
// disagree with the surface that calls app: in one process, the root decides the
// language once (decideLang), sets i18n's default to it, and every surface takes the
// same one from the root (cli.Lang: the MCP server's Lang, webui.Options' and
// webui.Registrar's Lang, the TUI's). Here: the default starts as the other language,
// and after the root is made, the MCP server `yugao mcp` would run and the commands of
// the Web, the TUI and the CLI have the language of i18n.Default().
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
			for _, name := range []string{"mcp", "web", "tui", "status", "review"} {
				sub, _, err := root.Find([]string{name})
				if err != nil || sub == root {
					t.Fatalf("no %s command: %v", name, err)
				}
				if got := cli.Lang(sub); got != c.want {
					t.Errorf("%s: language %v, i18n.Default() %v", name, got, c.want)
				}
			}
			mcpCmd, _, _ := root.Find([]string{"mcp"})
			mcpCmd.SetContext(context.Background())
			srv, closeAll, err := prepareMCP(mcpCmd, env.OS(), r.Dir, mcpserver.ToolPrefix{})
			if err != nil {
				t.Fatal(err)
			}
			defer closeAll()
			if srv.Lang != i18n.Default() {
				t.Errorf("the MCP server's language %v, i18n.Default() %v", srv.Lang, i18n.Default())
			}
		})
	}
}
