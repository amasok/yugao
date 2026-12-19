package mcpserver

import (
	"context"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/env"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/wire"
	"github.com/amasok/yugao/internal/workspace"
	"github.com/amasok/yugao/internal/xdg"
)

// #224 の 5: open_in_tui の足りなかったテスト。

// approvals と repo を一緒に渡すと、approvals・repo のエラーで断り、TUI には何も渡さない
// ([mcp] repos で許したリポジトリでも、サーバーのリポジトリでも)。
func TestOpenInTUIApprovalsWithRepoRefused(t *testing.T) {
	t.Parallel()
	f := newReposFix(t, `"acme/web"`)
	spy := &tuiSpy{out: readmodel.TUIOpened{V: 1, Delivered: true, State: "held", PID: 4}}
	cs := connect(t, &Server{Version: "test", Repos: f.book(t, nil), OpenInTUI: spy.open}, "c")
	for _, args := range []map[string]any{
		{"approvals": true, "repo": "acme/web"},
		{"approvals": true, "repo": "acme/web", "approvals_lane": "prj"},
		{"approvals": true, "repo": "acme/web", "lane": "tui-1"},
	} {
		res := call(t, cs, "open_in_tui", args, nil)
		if !res.IsError || !strings.Contains(text(res), i18n.Message(i18n.Ja, i18n.Errorf(tOpenApprovalsWith))) {
			t.Errorf("%v: %s", args, text(res))
		}
	}
	if got := spy.got(); len(got) != 0 {
		t.Errorf("given %+v", got)
	}
	// approvals alone (no repo) reaches the TUI.
	if res := call(t, cs, "open_in_tui", map[string]any{"approvals": true}, nil); res.IsError {
		t.Fatalf("approvals alone: %s", text(res))
	}
	if got := spy.got(); len(got) != 1 || !got[0].Approvals {
		t.Errorf("given %+v", got)
	}
}

// scope (the answer's) is the server's repository but tui.scope is outside it: the answer
// still leaves out scope, tui and the folder (both are looked at, not only scope).
func TestOpenInTUIHidesWhenOnlyTUIScopeIsOutside(t *testing.T) {
	t.Parallel()
	f := newFixture(t, "claude-code", "1\n2\n")
	reg := workspace.NewRegistry(xdg.ConfigDir(f.env), env.Get(f.env, "HOME"))
	if err := reg.Add(workspace.Entry{GitHub: "acme/api", Path: f.repo.Dir}, false); err != nil {
		t.Fatal(err)
	}
	s, err := wire.OpenMCP(context.Background(), f.repo.Dir, wire.WithEnv(f.env))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	f.srv.ApprovalList = s.ApprovalList
	spy := &tuiSpy{}
	f.srv.OpenInTUI = spy.open
	cs := connect(t, f.srv, "claude-code")

	for _, c := range []struct {
		name  string
		given readmodel.TUIOpened
	}{
		{"scope in, tui.scope out", func() readmodel.TUIOpened {
			o := tuiIn("acme/api", "/srv/tui-folder", true)
			o.TUI.Scope = "secret-co/hidden-repo"
			return o
		}()},
		{"no scope, tui.scope out", func() readmodel.TUIOpened {
			o := tuiIn("acme/api", "/srv/tui-folder", true)
			o.Scope = nil
			o.TUI.Scope = "secret-co/hidden-repo"
			return o
		}()},
	} {
		spy.mu.Lock()
		spy.out = c.given
		spy.mu.Unlock()
		raw, out := openTUIAnswer(t, cs, map[string]any{"approvals": true})
		for _, leak := range []string{"secret-co", "hidden-repo", "tui-folder", `"tui"`, `"scope"`, "acme/api", "chosen_by"} {
			if strings.Contains(raw, leak) {
				t.Errorf("%s: %q in %s", c.name, leak, raw)
			}
		}
		if out.Scope != nil || out.TUI != nil || !out.Delivered || out.State != "held" || out.PID != 9 {
			t.Errorf("%s: %s", c.name, raw)
		}
	}
}
