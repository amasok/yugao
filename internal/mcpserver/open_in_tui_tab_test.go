package mcpserver

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/env"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/wire"
	"github.com/amasok/yugao/internal/workspace"
	"github.com/amasok/yugao/internal/xdg"
)

// open_in_tui's tab (agent-watch design-status.md 12 章): agent with target only; another
// value, approval, approvals, web or no target are argument errors, nothing given.
func TestOpenInTUITab(t *testing.T) {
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
	pages := 0
	f.srv.OpenPage = func(context.Context, string) error { pages++; return nil }
	cs := connect(t, f.srv, "claude-code")

	for _, args := range []map[string]any{
		{"target": "acme/api:add", "tab": "spec"},
		{"target": "acme/api:add", "tab": "Agent"},
		{"target": "acme/api:add", "tab": "agent", "approval": true},
		{"approvals": true, "tab": "agent"},
		{"tab": "agent"},
		{"target": "acme/api:add", "tab": "agent", "web": true},
	} {
		if res := call(t, cs, "open_in_tui", args, nil); !res.IsError {
			t.Errorf("%v: %s", args, text(res))
		}
	}
	if len(spy.got()) != 0 || pages != 0 {
		t.Fatalf("given %+v, pages %d", spy.got(), pages)
	}

	res := call(t, cs, "open_in_tui", map[string]any{"target": "acme/api#3", "tab": "agent", "lane": "prj"}, nil)
	var out readmodel.TUIOpened
	if res.IsError || json.Unmarshal([]byte(text(res)), &out) != nil || !out.Delivered {
		t.Fatalf("given: %s", text(res))
	}
	got := spy.got()
	if len(got) != 1 || got[0] != (TUIOpenRequest{Target: "acme/api#3", Tab: "agent", Lane: "prj", From: "mcp:claude-code"}) {
		t.Errorf("given %+v", got)
	}

	// An old TUI's refusal comes back as it is: an answer, not an error.
	f.srv.OpenInTUI = func(context.Context, TUIOpenRequest) (readmodel.TUIOpened, error) {
		return readmodel.TUIOpened{V: 1, Reason: "refused", Detail: "old_tui", PID: 4}, nil
	}
	res = call(t, cs, "open_in_tui", map[string]any{"target": "acme/api:add", "tab": "agent"}, nil)
	if res.IsError || !strings.Contains(text(res), `"detail":"old_tui"`) {
		t.Errorf("old tui: %s", text(res))
	}
}
