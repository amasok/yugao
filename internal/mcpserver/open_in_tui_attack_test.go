package mcpserver

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/amasok/yugao/internal/env"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/wire"
	"github.com/amasok/yugao/internal/workspace"
	"github.com/amasok/yugao/internal/xdg"
)

// Attacks on open_in_tui: it is not a write (no hourly count), and without a way to know
// the server's repository nothing is given.

func TestOpenInTUIAttackNotCountedAsWrite(t *testing.T) {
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
	spy := &tuiSpy{out: readmodel.TUIOpened{V: 1, Delivered: true, State: "held"}}
	f.srv.OpenInTUI = spy.open
	cs := connect(t, f.srv, "claude-code")
	// More than the 600 writes an hour: every call still goes through.
	for i := range 650 {
		res := call(t, cs, "open_in_tui", map[string]any{"target": "acme/api#1"}, nil)
		var out readmodel.TUIOpened
		if res.IsError || json.Unmarshal([]byte(text(res)), &out) != nil || !out.Delivered {
			t.Fatalf("call %d: %s", i, text(res))
		}
	}
	if n := len(spy.got()); n != 650 {
		t.Errorf("given %d", n)
	}
}

// With no ApprovalList to name the server's repository, a place is refused, not given.
func TestOpenInTUIAttackNoScopeRefuses(t *testing.T) {
	t.Parallel()
	f := newFixture(t, "claude-code", "1\n2\n")
	spy := &tuiSpy{out: readmodel.TUIOpened{V: 1, Delivered: true, State: "held"}}
	f.srv.OpenInTUI = spy.open
	f.srv.ApprovalList = nil
	cs := connect(t, f.srv, "claude-code")
	res := call(t, cs, "open_in_tui", map[string]any{"target": "acme/api#1"}, nil)
	var out readmodel.TUIOpened
	if res.IsError || json.Unmarshal([]byte(text(res)), &out) != nil || out.Delivered || out.Detail != "not_allowed" {
		t.Errorf("%s", text(res))
	}
	if len(spy.got()) != 0 {
		t.Errorf("given %+v", spy.got())
	}
}
