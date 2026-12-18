package mcpserver

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/wire"
)

// group_approvals (#213, openspec/changes/archive/2026-12-19-approval-groups design-store.md 3 章): a group of
// a screen that opens is made as the server's writer, its reason kept in its visible form;
// it is one of the hour's writes; refusals name the item and write nothing; the group is
// read back with list_approvals and get_approval.
func TestGroupApprovals(t *testing.T) {
	t.Parallel()
	f := newFixture(t, "claude", "1\n2\nthree\n4\n5\n")
	id := f.start(t)
	s, err := wire.OpenMCP(context.Background(), f.repo.Dir, wire.WithEnv(f.env))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	f.srv.Approval, f.srv.ApprovalList = s.Approval, s.ApprovalList
	cs := connect(t, f.srv, "claude")

	// Refused: the form (naming the field), a screen that does not open (naming the
	// item), the same change twice. Nothing is written.
	for name, tc := range map[string]struct {
		args map[string]any
		want string
	}{
		"bad kind":  {map[string]any{"items": []any{map[string]any{"change": id, "kind": "nope"}}}, "items[0].kind"},
		"bad label": {map[string]any{"items": []any{map[string]any{"change": id, "kind": "publish_pr", "group": "a b"}}}, "items[0].group"},
		"closed":    {map[string]any{"items": []any{map[string]any{"change": id, "kind": "merge_pr"}}}, "items[0].kind"},
		"twice": {map[string]any{"items": []any{map[string]any{"change": id, "kind": "publish_pr"},
			map[string]any{"change": "feat/x", "kind": "publish_pr"}}}, "items[1].change"},
		"not found": {map[string]any{"items": []any{map[string]any{"change": id, "kind": "publish_pr"},
			map[string]any{"change": "nope/branch", "kind": "publish_pr"}}}, "items[1].change"},
		"reason": {map[string]any{"items": []any{map[string]any{"change": id, "kind": "publish_pr"}}, "reason": "a\x1bb"}, "reason"},
		"none":   {map[string]any{"items": []any{}}, ""},
		"writer": {map[string]any{"items": []any{map[string]any{"change": id, "kind": "publish_pr"}}, "by": "user:tui"}, ""},
	} {
		res := call(t, cs, "group_approvals", tc.args, nil)
		if !res.IsError || !strings.Contains(text(res), tc.want) || strings.Contains(text(res), "\x1b") {
			t.Errorf("%s: %s", name, text(res))
		}
	}
	var list readmodel.ApprovalList
	mustCall(t, cs, "list_approvals", map[string]any{}, &list)
	if len(list.Groups) != 0 {
		t.Fatalf("a refused call wrote a group: %+v", list.Groups)
	}

	before := len(f.srv.writes.calls)
	var out readmodel.GroupCreated
	mustCall(t, cs, "group_approvals", map[string]any{"items": []any{map[string]any{"change": "feat/x", "kind": "publish_pr", "group": "req-7"}},
		"reason": "出してください‮\nテストは通りました"}, &out)
	if !review.ValidGroupID(out.GroupID) || len(out.Items) != 1 || out.Items[0].ChangeID != id || out.Items[0].Kind != "publish_pr" ||
		out.Items[0].Group != "req-7" || out.Items[0].N != 1 || !out.ReasonKept || !strings.Contains(string(out.NextAction), "get_approval") {
		t.Fatalf("created = %+v", out)
	}
	if out.Items[0].WebPath != "" {
		t.Errorf("an unregistered repository's item has web_path %q", out.Items[0].WebPath)
	}
	if got := len(f.srv.writes.calls); got != before+1 {
		t.Errorf("writes = %d, want %d", got, before+1)
	}

	// The same contents again: in the group, refused with its id, naming the item.
	res := call(t, cs, "group_approvals", map[string]any{"items": []any{map[string]any{"change": id, "kind": "publish_pr"}}}, nil)
	if !res.IsError || !strings.Contains(text(res), out.GroupID) || !strings.Contains(text(res), i18n.Message(i18n.Ja, review.ErrInGroup)) {
		t.Errorf("again = %s", text(res))
	}

	// list_approvals: the item carries the group, the group is counted, no reason's text.
	mustCall(t, cs, "list_approvals", map[string]any{}, &list)
	if len(list.Approvals) != 1 || list.Approvals[0].GroupID != out.GroupID || list.Approvals[0].Group != "req-7" ||
		!list.Approvals[0].HasRationale || len(list.Groups) != 1 || list.Groups[0].Waiting != 1 || list.Groups[0].CreatedBy != "agent:mcp:claude" {
		t.Errorf("list = %+v", list)
	}
	raw := text(call(t, cs, "list_approvals", map[string]any{}, nil))
	if strings.Contains(raw, "出してください") {
		t.Errorf("the list shows the reason: %s", raw)
	}
	// Version 1 adds the same fields and keeps its own.
	var v1 map[string]any
	mustCall(t, cs, "list_approvals", map[string]any{"schema_version": 1}, &v1)
	if v1["schema_version"] != float64(1) || v1["groups"] == nil {
		t.Errorf("version 1 = %v", v1)
	}

	// get_approval: the screen's group with the reason in its visible form.
	var a readmodel.Approval
	mustCall(t, cs, "get_approval", map[string]any{"change": id}, &a)
	if len(a.Screens) != 1 || a.Screens[0].ApprovalGroup == nil {
		t.Fatalf("approval = %+v", a)
	}
	g := a.Screens[0].ApprovalGroup
	// The fixture's screen does not open in approval show (no remote to push to): the
	// item is blocked there, judged on git, while the list judges the store only.
	if g.ID != out.GroupID || g.Label != "req-7" || g.State != map[bool]string{true: "waiting", false: "blocked"}[a.Screens[0].Opens] || g.Rationale != "出してください⟨U+202E⟩\nテストは通りました" ||
		g.CreatedBy != "agent:mcp:claude" {
		t.Errorf("approval_group = %+v", g)
	}
	var a1 map[string]any
	mustCall(t, cs, "get_approval", map[string]any{"change": id, "schema_version": 1}, &a1)
	b, _ := json.Marshal(a1)
	if !strings.Contains(string(b), `"approval_group"`) {
		t.Errorf("version 1 has no approval_group: %s", b)
	}

	// Only the user excludes, restores and discards: the agent has no tool for it, and
	// the user's discard lets the same contents be grouped again.
	if err := f.user.Groups.Discard(context.Background(), actor.UserTUI, out.GroupID, 0); err != nil {
		t.Fatal(err)
	}
	mustCall(t, cs, "group_approvals", map[string]any{"items": []any{map[string]any{"change": id, "kind": "publish_pr"}}}, &out)
	if out.ReasonKept {
		t.Errorf("no reason kept one: %+v", out)
	}
}

// With --tool-prefix, next_action names the tools with the prefix, and the tool is
// called by its prefixed name only.
func TestGroupApprovalsPrefixed(t *testing.T) {
	t.Parallel()
	f := newFixture(t, "claude", "1\n2\nthree\n4\n5\n")
	id := f.start(t)
	f.srv.ToolPrefix = mustPrefix(t, "yg_")
	cs := connect(t, f.srv, "claude")
	if res, err := cs.CallTool(context.Background(), &mcp.CallToolParams{Name: "group_approvals",
		Arguments: map[string]any{"items": []any{map[string]any{"change": id, "kind": "publish_pr"}}}}); err == nil && !res.IsError {
		t.Fatalf("the inner name was called: %s", text(res))
	}
	var out readmodel.GroupCreated
	mustCall(t, cs, "yg_group_approvals", map[string]any{"items": []any{map[string]any{"change": id, "kind": "publish_pr"}}}, &out)
	n := string(out.NextAction)
	if !strings.Contains(n, "yg_get_approval") || !strings.Contains(n, "yg_open_approval_page") || strings.Contains(strings.ReplaceAll(n, "yg_get_approval", ""), "get_approval") {
		t.Errorf("next_action = %q", n)
	}
}
