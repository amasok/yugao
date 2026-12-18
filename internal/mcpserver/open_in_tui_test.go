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

	// name and to_pid together, a wrong form: errors, nothing given.
	for _, args := range []map[string]any{
		{"target": "acme/api#1", "name": "a", "to_pid": 3},
		{"target": "acme/api#1", "name": "a b"},
		{"target": "acme/api#1", "to_pid": -1},
		{"target": "acme/api"},
		{"target": "acme/api:" + strings.Repeat("a", 400)},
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

	res = call(t, cs, "open_in_tui", map[string]any{"target": "ACME/api:add-limiter", "approval": true, "name": "prj"}, nil)
	if res.IsError || json.Unmarshal([]byte(text(res)), &out) != nil || !out.Delivered || out.State != "held" {
		t.Fatalf("given: %s", text(res))
	}
	got := spy.got()
	if len(got) != 1 || got[0] != (TUIOpenRequest{Target: "ACME/api:add-limiter", Approval: true, Name: "prj", From: "mcp:claude-code"}) {
		t.Errorf("given %+v", got)
	}

	// No TUI running: an answer.
	f.srv.OpenInTUI = func(context.Context, TUIOpenRequest) (readmodel.TUIOpened, error) {
		return readmodel.TUIOpened{V: 1, Reason: "not_running", Name: "prj"}, nil
	}
	res = call(t, cs, "open_in_tui", map[string]any{"target": "acme/api#2", "name": "prj"}, nil)
	if res.IsError || !strings.Contains(text(res), `"reason":"not_running"`) || !strings.Contains(text(res), `"delivered":false`) {
		t.Errorf("not running: %s", text(res))
	}
}
