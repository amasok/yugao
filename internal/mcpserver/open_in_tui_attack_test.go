package mcpserver

import (
	"context"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/env"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/wire"
	"github.com/amasok/yugao/internal/workspace"
	"github.com/amasok/yugao/internal/xdg"
)

// open_in_tui's approvals (#221, approval-lane design-ui.md 2.2): the forms an agent can
// send are errors and nothing reaches the TUI; a good one reaches it once.
func TestAttackOpenInTUIApprovalsForms(t *testing.T) {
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
	spy := &tuiSpy{out: readmodel.TUIOpened{V: 1, Delivered: true, State: "held", PID: 4, Candidates: 1}}
	f.srv.OpenInTUI = spy.open
	cs := connect(t, f.srv, "claude-code")

	for _, args := range []map[string]any{
		{"approvals": true, "repo": "acme/api"},
		{"approvals": true, "target": "acme/api#1", "approval": true},
		{"approvals": true, "approvals_lane": "-"},
		{"approvals": true, "approvals_lane": "a\n"},
		{"approvals": true, "approvals_lane": " a"},
		{"approvals": true, "approvals_lane": "a\x00"},
		{"approvals": true, "approvals_lane": "ａ"},
		{"approvals": true, "approvals_lane": "a/b"},
		{"approvals": true, "lane": "a b"},
		{"approvals": true, "lane": strings.Repeat("l", 65)},
		{"approvals": true, "lane": "a", "to_pid": 1},
		{"approvals": true, "to_pid": -3},
		{"approvals": "yes"},
		{"approvals": 1},
		{"approvals": false},
		{"approvals": false, "approvals_lane": "a"},
		{"approvals_lane": 5, "approvals": true},
	} {
		if res := call(t, cs, "open_in_tui", args, nil); !res.IsError {
			t.Errorf("%v: %s", args, text(res))
		}
	}
	if got := spy.got(); len(got) != 0 {
		t.Errorf("given %+v", got)
	}
	// 64 characters is a lane; --lane chooses the TUI and approvals_lane narrows: both pass.
	l64 := strings.Repeat("l", 64)
	res := call(t, cs, "open_in_tui", map[string]any{"approvals": true, "approvals_lane": l64, "lane": "tui-1"}, nil)
	if res.IsError {
		t.Fatalf("64: %s", text(res))
	}
	got := spy.got()
	if len(got) != 1 || got[0] != (TUIOpenRequest{Approvals: true, ApprovalsLane: l64, Lane: "tui-1", From: "mcp:claude-code"}) {
		t.Errorf("given %+v", got)
	}
}
