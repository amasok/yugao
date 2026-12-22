package mcpserver

import (
	"context"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/readmodel"
)

// draft_reply's plan (openspec/changes/archive/2026-12-22-review-layout design-thread.md 4 章): a plan alone on a
// local thread, refused with a place and with neither body nor plan; list_drafts shows it as
// kind plan with its version; an accepted one is not rewritten.
func TestDraftReplyPlan(t *testing.T) {
	t.Parallel()
	f := newFixture(t, "claude", "1\n2\nthree\n4\n5\n")
	id := f.start(t)
	thread := f.handOff(t, "どう直す?")
	res := call(t, f.cs, "draft_reply", map[string]any{"change": id, "path": "a.go", "line": 3, "plan": "x"}, nil)
	if !res.IsError || !strings.Contains(text(res), "一緒に渡せません") {
		t.Errorf("a plan with a place: %s", text(res))
	}
	res = call(t, f.cs, "draft_reply", map[string]any{"thread": thread}, nil)
	if !res.IsError || !strings.Contains(text(res), "body か plan") {
		t.Errorf("neither body nor plan: %s", text(res))
	}
	var out readmodel.ThreadResult
	mustCall(t, f.cs, "draft_reply", map[string]any{"thread": thread, "plan": "三を 3 に戻す"}, &out)
	if out.Thread.Plan == nil || out.Thread.Plan.Body.String() != "三を 3 に戻す" || out.Thread.Plan.Version != 1 ||
		out.Thread.Plan.State != "waiting" || out.Thread.ReplyDraft != nil {
		t.Fatalf("draft_reply's answer: %+v %+v", out.Thread.Plan, out.Thread.ReplyDraft)
	}
	mustCall(t, f.cs, "draft_reply", map[string]any{"thread": thread, "plan": "三を 3 に戻し、テストを足す"}, &out)
	if out.Thread.Plan.Version != 2 {
		t.Errorf("the rewrite's version = %d", out.Thread.Plan.Version)
	}
	var ds readmodel.Drafts
	mustCall(t, f.cs, "list_drafts", map[string]any{"change": id}, &ds)
	if len(ds.Drafts) != 1 || ds.Drafts[0].Kind != "plan" || ds.Drafts[0].Version != 2 || ds.Drafts[0].Proposal != "waiting" {
		t.Fatalf("list_drafts = %+v", ds.Drafts)
	}
	if _, err := f.user.Review.AcceptPlan(context.Background(), actor.UserTUI, "", thread, "三を 3 に戻し、テストを足す", 2); err != nil {
		t.Fatal(err)
	}
	res = call(t, f.cs, "draft_reply", map[string]any{"thread": thread, "plan": "書き換え"}, nil)
	if !res.IsError || !strings.Contains(text(res), "受け入れた案") {
		t.Errorf("rewrite of an accepted plan: %s", text(res))
	}
	// The conversation's record of accepting carries the kind and the version.
	var ms readmodel.Messages
	mustCall(t, f.cs, "list_messages", map[string]any{"change": id, "thread": thread}, &ms)
	found := false
	for _, m := range ms.Messages {
		if m.Kind == "accepted" {
			found = true
			if m.ProposalKind != "plan" || m.ProposalVersion != 2 {
				t.Errorf("the record = %+v", m)
			}
		}
	}
	if !found {
		t.Errorf("no record of accepting: %+v", ms.Messages)
	}
}
