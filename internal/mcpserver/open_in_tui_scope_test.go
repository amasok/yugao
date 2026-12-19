package mcpserver

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/amasok/yugao/internal/env"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/wire"
	"github.com/amasok/yugao/internal/workspace"
	"github.com/amasok/yugao/internal/xdg"
)

// open_in_tui (#221 approval-lane design-ui.md 2.2: an agent reads no more than before):
// the TUI chosen by approvals (which names no repository) or by to_pid may run in a
// repository outside the server's. Its scope and folder are left out of the answer then.

func tuiIn(scope, folder string, delivered bool) readmodel.TUIOpened {
	s := scope
	out := readmodel.TUIOpened{V: 1, Delivered: delivered, PID: 9, Lane: "", Scope: &s, ChosenBy: "recent", Candidates: 2}
	if delivered {
		out.State = "held"
		out.TUI = &readmodel.TUIInfo{PID: 9, PPID: 8, Scope: scope, StartedAt: "2026-12-19T00:00:00Z",
			Folder: folder, LastInputAt: "2026-12-19T00:01:00Z"}
	} else {
		out.Reason, out.Detail = "refused", "other_repo"
	}
	return out
}

func openTUIAnswer(t *testing.T, cs *mcp.ClientSession, args map[string]any) (string, readmodel.TUIOpened) {
	t.Helper()
	res := call(t, cs, "open_in_tui", args, nil)
	var out readmodel.TUIOpened
	if res.IsError || json.Unmarshal([]byte(text(res)), &out) != nil {
		t.Fatalf("%v: %s", args, text(res))
	}
	return text(res), out
}

func TestOpenInTUIHidesOtherRepo(t *testing.T) {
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

	hidden := func(name string, args map[string]any, given readmodel.TUIOpened) {
		t.Helper()
		spy.mu.Lock()
		spy.out = given
		spy.mu.Unlock()
		raw, out := openTUIAnswer(t, cs, args)
		for _, leak := range []string{"secret-co", "hidden-repo", "tui-folder", `"tui"`, `"scope"`, "started_at", "last_input_at", "chosen_by"} {
			if strings.Contains(raw, leak) {
				t.Errorf("%s: %q in %s", name, leak, raw)
			}
		}
		if out.Delivered != given.Delivered || out.State != given.State || out.PID != 9 || out.Reason != given.Reason ||
			out.Detail != given.Detail || out.Candidates != 0 {
			t.Errorf("%s: %s", name, raw)
		}
	}
	// Section 4 given to a TUI started in another repository, chosen or by to_pid.
	hidden("approvals", map[string]any{"approvals": true}, tuiIn("secret-co/hidden-repo", "/srv/tui-folder", true))
	hidden("approvals to_pid", map[string]any{"approvals": true, "to_pid": 9}, tuiIn("Secret-Co/hidden-repo", "/srv/tui-folder", true))
	// A TUI outside every repository: its folder is not the server's either.
	hidden("approvals no repo", map[string]any{"approvals": true}, tuiIn("", "/srv/tui-folder", true))
	// A target given by to_pid to a TUI of another repository, which refuses it.
	hidden("target to_pid", map[string]any{"target": "acme/api#1", "to_pid": 9}, tuiIn("secret-co/hidden-repo", "", false))

	// The server's own repository's TUI: told as before.
	spy.mu.Lock()
	spy.out = tuiIn("ACME/api", "/srv/tui-folder", true)
	spy.mu.Unlock()
	raw, out := openTUIAnswer(t, cs, map[string]any{"approvals": true})
	if out.Scope == nil || *out.Scope != "ACME/api" || out.TUI == nil || out.TUI.Folder != "/srv/tui-folder" ||
		out.ChosenBy != "recent" || out.Candidates != 2 {
		t.Errorf("own repo: %s", raw)
	}
}

// With [mcp] repos, a TUI in an allowed repository is the server's to tell; one in a
// repository not allowed is not.
func TestOpenInTUIHidesRepoNotAllowed(t *testing.T) {
	t.Parallel()
	f := newReposFix(t, `"acme/web"`)
	spy := &tuiSpy{out: tuiIn("acme/web", "/srv/tui-folder", true)}
	cs := connect(t, &Server{Version: "test", Repos: f.book(t, nil), OpenInTUI: spy.open}, "c")
	raw, out := openTUIAnswer(t, cs, map[string]any{"approvals": true})
	if out.Scope == nil || *out.Scope != "acme/web" || out.TUI == nil || out.TUI.Folder != "/srv/tui-folder" {
		t.Errorf("allowed: %s", raw)
	}
	spy.mu.Lock()
	spy.out = tuiIn("acme/api", "/srv/tui-folder", true) // registered, not in [mcp] repos
	spy.mu.Unlock()
	raw, out = openTUIAnswer(t, cs, map[string]any{"approvals": true})
	if out.Scope != nil || out.TUI != nil || strings.Contains(raw, "tui-folder") || !out.Delivered || out.PID != 9 {
		t.Errorf("not allowed: %s", raw)
	}
}
