package mcpserver

import (
	"context"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/wire"
)

// The lane over MCP (#221, openspec/changes/archive/2026-12-19-approval-lane design.md 9 章 の 1・2): the
// argument, else the server's lane; one not of its form is the argument's error and
// nothing is written; list_approvals narrows by its lane, not by the server's.
func TestLaneOverMCP(t *testing.T) {
	t.Parallel()
	f := newFixture(t, "claude-code", "1\n2\n三\n4\n5\n")
	id := f.start(t)
	request := func(args map[string]any) readmodel.RequestResult {
		t.Helper()
		f.handOff(t, "直して")
		args["change"] = id
		var req readmodel.RequestResult
		mustCall(t, f.cs, "request_review", args, &req)
		return req
	}
	if req := request(map[string]any{"lane": "prj-a"}); req.Change.Lane != "prj-a" {
		t.Fatalf("the argument's lane: %q", req.Change.Lane)
	}
	f.srv.Lane = "srv-lane"
	if req := request(map[string]any{}); req.Change.Lane != "srv-lane" {
		t.Fatalf("the server's lane: %q", req.Change.Lane)
	}
	if req := request(map[string]any{"lane": "prj-b"}); req.Change.Lane != "prj-b" {
		t.Fatalf("the argument over the server's: %q", req.Change.Lane)
	}

	f.handOff(t, "もう一度")
	for _, bad := range []string{"a b", "-x", "\x1b[31m", "ｐｒｊ", strings.Repeat("a", 65)} {
		res := call(t, f.cs, "request_review", map[string]any{"change": id, "lane": bad}, nil)
		if !res.IsError || !strings.Contains(text(res), "lane") {
			t.Errorf("%q: %s", bad, text(res))
		}
	}
	// Refused: the turn is still the agent's, so a good request goes through.
	var req readmodel.RequestResult
	mustCall(t, f.cs, "request_review", map[string]any{"change": id}, &req)
	if req.Change.Lane != "srv-lane" {
		t.Errorf("after the refusals: %q", req.Change.Lane)
	}

	s, err := wire.OpenMCP(context.Background(), f.repo.Dir, wire.WithEnv(f.env))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	f.srv.ApprovalList = s.ApprovalList
	var all, in, other readmodel.ApprovalList
	mustCall(t, f.cs, "list_approvals", map[string]any{}, &all)
	mustCall(t, f.cs, "list_approvals", map[string]any{"lane": "srv-lane"}, &in)
	mustCall(t, f.cs, "list_approvals", map[string]any{"lane": "prj-a"}, &other)
	if len(all.Approvals) == 0 || len(in.Approvals) != len(all.Approvals) || len(other.Approvals) != 0 {
		t.Errorf("list: all %d, srv-lane %d, prj-a %d", len(all.Approvals), len(in.Approvals), len(other.Approvals))
	}
	for _, it := range in.Approvals {
		if it.Lane != "srv-lane" {
			t.Errorf("item %+v", it)
		}
	}
	if res := call(t, f.cs, "list_approvals", map[string]any{"lane": "-x"}, nil); !res.IsError {
		t.Errorf("list with a bad lane: %s", text(res))
	}
}
