package mcpserver

import (
	"context"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/wire"
)

// Attacks on the lane over MCP (#221, openspec/changes/archive/2026-12-19-approval-lane design.md 3.2, 5.1,
// 5.2, 9 章 の 1・2・7).

// Every tool that takes a lane refuses one not of its form as the argument "lane", before
// the other arguments are looked at for their effect: nothing is written (the change's turn
// and lane, the groups).
func TestAttackBadLaneInEveryTool(t *testing.T) {
	t.Parallel()
	f := newFixture(t, "claude-code", "1\n2\n三\n4\n5\n")
	id := f.start(t)
	f.handOff(t, "直して")
	s, err := wire.OpenMCP(context.Background(), f.repo.Dir, wire.WithEnv(f.env))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	f.srv.ApprovalList = s.ApprovalList

	bads := []string{"a b", "-x", "_x", ".", "..", "a/b", " prj", "prj ", "prj\n", "\x1b[31m", "ｐｒｊ", "é",
		strings.Repeat("a", 65), strings.Repeat("あ", 30)}
	for _, bad := range bads {
		for tool, args := range map[string]map[string]any{
			"request_review":     {"change": id},
			"update_description": {"change": id, "title": "x"},
			"propose_review":     {"change": id, "event": "COMMENT", "reason": "r"},
			"group_approvals": {"reason": "r",
				"items": []any{map[string]any{"change": id, "kind": "publish_pr"}}},
			"start_review":   {"head": "feat/x", "title": "t"},
			"list_approvals": {},
		} {
			args["lane"] = bad
			res := call(t, f.cs, tool, args, nil)
			if !res.IsError || !strings.Contains(text(res), "lane") {
				t.Errorf("%s with %q: error %v: %s", tool, bad, res.IsError, text(res))
			}
			if strings.ContainsAny(text(res), "\x1b") {
				t.Errorf("%s: a raw escape in the error: %q", tool, text(res))
			}
		}
	}
	var list readmodel.ApprovalList
	mustCall(t, f.cs, "list_approvals", map[string]any{}, &list)
	if len(list.Groups) != 0 {
		t.Errorf("a group was written: %+v", list.Groups)
	}
	for _, it := range list.Approvals {
		if it.Lane != "" {
			t.Errorf("a lane was written: %+v", it)
		}
	}
	// The turn is still the agent's: a good request goes through.
	var req readmodel.RequestResult
	mustCall(t, f.cs, "request_review", map[string]any{"change": id}, &req)
	if req.Change.Lane != "" {
		t.Errorf("lane %q", req.Change.Lane)
	}
}

// The lane of a group is its items' lane in the list while they wait in it; the change's
// lane is the other screens'. The narrowing partitions the items, the repos' counts stay
// before it, and the groups are the narrowed lane's only (design.md 9 章 の 7).
func TestAttackGroupLaneAndChangeLaneInTheList(t *testing.T) {
	t.Parallel()
	f := newFixture(t, "claude-code", "1\n2\n三\n4\n5\n")
	id := f.start(t)
	f.handOff(t, "直して")
	var req readmodel.RequestResult
	mustCall(t, f.cs, "request_review", map[string]any{"change": id, "lane": "prj-b"}, &req)
	s, err := wire.OpenMCP(context.Background(), f.repo.Dir, wire.WithEnv(f.env))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	f.srv.ApprovalList = s.ApprovalList

	var all readmodel.ApprovalList
	mustCall(t, f.cs, "list_approvals", map[string]any{}, &all)
	if len(all.Approvals) == 0 {
		t.Fatal("nothing waits")
	}
	for _, it := range all.Approvals {
		if it.Lane != "prj-b" {
			t.Fatalf("before the group: %+v", it)
		}
	}
	kind := all.Approvals[0].Kind
	var g readmodel.GroupCreated
	mustCall(t, f.cs, "group_approvals", map[string]any{"reason": "r", "lane": "prj-a",
		"items": []any{map[string]any{"change": id, "kind": kind}}}, &g)
	if g.Lane != "prj-a" {
		t.Errorf("the group's lane: %q", g.Lane)
	}

	mustCall(t, f.cs, "list_approvals", map[string]any{}, &all)
	var a, b, none readmodel.ApprovalList
	mustCall(t, f.cs, "list_approvals", map[string]any{"lane": "prj-a"}, &a)
	mustCall(t, f.cs, "list_approvals", map[string]any{"lane": "prj-b"}, &b)
	mustCall(t, f.cs, "list_approvals", map[string]any{"lane": "prj-c"}, &none)
	if len(a.Approvals) != 1 || a.Approvals[0].Kind != kind || a.Approvals[0].Lane != "prj-a" {
		t.Errorf("prj-a: %+v", a.Approvals)
	}
	if len(a.Approvals)+len(b.Approvals) != len(all.Approvals) || len(none.Approvals) != 0 {
		t.Errorf("not a partition: %d + %d vs %d, none %d", len(a.Approvals), len(b.Approvals), len(all.Approvals), len(none.Approvals))
	}
	for _, it := range b.Approvals {
		if it.Kind == kind || it.Lane != "prj-b" {
			t.Errorf("prj-b has %+v", it)
		}
	}
	if len(a.Groups) != 1 || a.Groups[0].Lane != "prj-a" || len(b.Groups) != 0 || len(none.Groups) != 0 {
		t.Errorf("groups: a %+v b %+v none %+v", a.Groups, b.Groups, none.Groups)
	}
	count := func(l readmodel.ApprovalList) int {
		n := 0
		for _, r := range l.Repos {
			n += r.Approvals
		}
		return n
	}
	if count(a) != count(all) || count(b) != count(all) || count(none) != count(all) {
		t.Errorf("repos[].approvals changed with the narrowing: %d %d %d vs %d", count(a), count(b), count(none), count(all))
	}
	// Case and neighbours do not match (an exact match).
	for _, l := range []string{"PRJ-A", "prj-", "prj-a.", "prj"} {
		var x readmodel.ApprovalList
		mustCall(t, f.cs, "list_approvals", map[string]any{"lane": l}, &x)
		if len(x.Approvals) != 0 || len(x.Groups) != 0 {
			t.Errorf("%q matched: %+v", l, x.Approvals)
		}
	}
	// A change's lane put again by a request does not move the group's item out of its group.
	f.handOff(t, "もう一度")
	mustCall(t, f.cs, "request_review", map[string]any{"change": id, "lane": "prj-c"}, &req)
	mustCall(t, f.cs, "list_approvals", map[string]any{"lane": "prj-a"}, &a)
	if len(a.Approvals) != 1 {
		t.Errorf("after the change's lane moved, prj-a: %+v", a.Approvals)
	}
}
