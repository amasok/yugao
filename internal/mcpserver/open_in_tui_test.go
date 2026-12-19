package mcpserver

import (
	"context"
	"encoding/json"
	"strings"
	"sync"
	"testing"

	"github.com/amasok/yugao/internal/env"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/wire"
	"github.com/amasok/yugao/internal/workspace"
	"github.com/amasok/yugao/internal/xdg"
)

// open_in_tui (openspec/changes/archive/2026-12-18-tui-open design.md 6 章): a place of the server's
// repository given to the running TUI, from mcp:<client>; the TUI not reached is an
// answer, not an error; a place of another repository is refused (not_allowed).

type tuiSpy struct {
	mu   sync.Mutex
	reqs []TUIOpenRequest
	out  readmodel.TUIOpened
}

func (p *tuiSpy) open(_ context.Context, r TUIOpenRequest) (readmodel.TUIOpened, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.reqs = append(p.reqs, r)
	return p.out, nil
}

func (p *tuiSpy) got() []TUIOpenRequest {
	p.mu.Lock()
	defer p.mu.Unlock()
	return append([]TUIOpenRequest(nil), p.reqs...)
}

func TestOpenInTUI(t *testing.T) {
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

	// lane and to_pid together, a wrong form, target and approvals both or neither,
	// approvals_lane without approvals or of a wrong form, approvals with approval:
	// errors, nothing given. name is gone (#221).
	for _, args := range []map[string]any{
		{"target": "acme/api#1", "lane": "a", "to_pid": 3},
		{"target": "acme/api#1", "lane": "a b"},
		{"target": "acme/api#1", "lane": ".x"},
		{"target": "acme/api#1", "lane": "-x"},
		{"target": "acme/api#1", "lane": "_x"},
		{"target": "acme/api#1", "name": "prj"},
		{"target": "acme/api#1", "to_pid": -1},
		{"target": "acme/api"},
		{"target": "acme/api:" + strings.Repeat("a", 400)},
		{},
		{"target": "acme/api#1", "approvals": true},
		{"target": "acme/api#1", "approvals_lane": "prj"},
		{"approvals_lane": "prj"},
		{"approvals": true, "approval": true},
		{"approvals": true, "approvals_lane": "../x"},
		{"approvals": true, "approvals_lane": "a\x1b[31m"},
		{"approvals": true, "approvals_lane": strings.Repeat("l", 65)},
	} {
		if res := call(t, cs, "open_in_tui", args, nil); !res.IsError {
			t.Errorf("%v: %s", args, text(res))
		}
	}
	// Another repository's: refused (not_allowed), not an error, nothing given.
	res := call(t, cs, "open_in_tui", map[string]any{"target": "acme/web#1"}, nil)
	var out readmodel.TUIOpened
	if res.IsError || json.Unmarshal([]byte(text(res)), &out) != nil || out.Delivered || out.Reason != "refused" || out.Detail != "not_allowed" {
		t.Fatalf("other repo: %s", text(res))
	}
	if len(spy.got()) != 0 {
		t.Fatalf("given %+v", spy.got())
	}

	res = call(t, cs, "open_in_tui", map[string]any{"target": "ACME/api:add-limiter", "approval": true, "lane": "prj"}, nil)
	if res.IsError || json.Unmarshal([]byte(text(res)), &out) != nil || !out.Delivered || out.State != "held" {
		t.Fatalf("given: %s", text(res))
	}
	got := spy.got()
	if len(got) != 1 || got[0] != (TUIOpenRequest{Target: "ACME/api:add-limiter", Approval: true, Lane: "prj", From: "mcp:claude-code"}) {
		t.Errorf("given %+v", got)
	}

	// Section 4 (#221 design-ui.md 2.2): no repository check; approvals_lane, else the
	// server's lane, else none. The server's lane never chooses the TUI.
	res = call(t, cs, "open_in_tui", map[string]any{"approvals": true, "approvals_lane": "prj-a"}, nil)
	if res.IsError {
		t.Fatalf("approvals: %s", text(res))
	}
	res = call(t, cs, "open_in_tui", map[string]any{"approvals": true}, nil)
	if res.IsError {
		t.Fatalf("approvals, no lane: %s", text(res))
	}
	f.srv.Lane = "srv-lane"
	res = call(t, cs, "open_in_tui", map[string]any{"approvals": true, "to_pid": 7}, nil)
	if res.IsError {
		t.Fatalf("approvals, the server's lane: %s", text(res))
	}
	f.srv.Lane = ""
	got = spy.got()
	want := []TUIOpenRequest{
		{Approvals: true, ApprovalsLane: "prj-a", From: "mcp:claude-code"},
		{Approvals: true, From: "mcp:claude-code"},
		{Approvals: true, ApprovalsLane: "srv-lane", ToPID: 7, From: "mcp:claude-code"},
	}
	if len(got) != 4 || got[1] != want[0] || got[2] != want[1] || got[3] != want[2] {
		t.Errorf("approvals given %+v", got)
	}

	// No TUI running: an answer.
	f.srv.OpenInTUI = func(context.Context, TUIOpenRequest) (readmodel.TUIOpened, error) {
		return readmodel.TUIOpened{V: 1, Reason: "not_running", Lane: "prj"}, nil
	}
	res = call(t, cs, "open_in_tui", map[string]any{"target": "acme/api#2", "lane": "prj"}, nil)
	if res.IsError || !strings.Contains(text(res), `"reason":"not_running"`) || !strings.Contains(text(res), `"delivered":false`) {
		t.Errorf("not running: %s", text(res))
	}
}
