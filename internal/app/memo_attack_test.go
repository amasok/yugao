package app

import (
	"context"
	"testing"
)

// What an agent can do with the user's local memo of one's own pull request (openspec/
// changes/tui-redesign design-send.md 1.2, tasks 6.1): read it, at most; never write, pick or
// send it.
func TestMemoAgentCannotTouch(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := handedOff(t, true)
	th, _, err := f.review.DraftReplyAt(ctx, pubUser, DraftAtInput{Change: f.change, Path: "a.go", Line: 2, Body: "あとで"})
	if err != nil {
		t.Fatal(err)
	}
	id := string(th.ID)
	for _, on := range []bool{true, false} {
		if _, err := f.review.PickReply(ctx, respMCP, id, on); err == nil {
			t.Errorf("an agent picked the memo (%v)", on)
		}
	}
	if _, err := f.review.DraftReply(ctx, respMCP, id, "書き換え"); err == nil {
		t.Error("an agent rewrote the memo")
	}
	if _, _, err := f.review.DraftReplyAt(ctx, respMCP, DraftAtInput{Change: f.change, Path: "a.go", Line: 2, Body: "別"}); err == nil {
		t.Error("an agent wrote on the memo's line")
	}
	for _, by := range []bool{true, false} {
		who := respMCP
		if by {
			who = pubUser
		}
		got, err := f.query.Thread(ctx, who, id)
		if err == nil && got.ReplyDraft != nil && (got.ReplyDraft.Picked || !got.ReplyDraft.Memo || got.ReplyDraft.Body != "あとで") {
			t.Errorf("memo as seen (user %v): %+v", by, got.ReplyDraft)
		}
	}
	// It never goes: not in what to send, and sending sends nothing of it.
	if _, _, err := f.review.RequestReview(ctx, respMCP, "", f.change, "見ました"); err != nil {
		t.Fatal(err)
	}
	pv := f.prepareRespond(t)
	if _, err := f.publish.ApproveRespond(ctx, pubUser, pv); err == nil {
		// Nothing to send is a refusal or an empty approval; either way no op carries it.
		ops, _ := f.publish.ApproveRespond(ctx, pubUser, pv)
		for _, o := range ops {
			for _, d := range o.Drafts() {
				if d != "" {
					t.Errorf("an op carries draft %s of the memo's change", d)
				}
			}
		}
	}
	got, _ := f.query.Thread(ctx, pubUser, id)
	if got.ReplyDraft == nil || !got.ReplyDraft.Memo || got.ReplyDraft.Picked {
		t.Errorf("memo after the approval: %+v", got.ReplyDraft)
	}
}

// What the agent writes with controls and turning characters is not on the screen to send:
// the labels, the paths and the bodies of its rows come through the store's termsafe.
func TestMemoSendPreviewIsTermSafe(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	w, id := bigTheirs(t, 3)
	body := "a\x1b]0;pwn\x07b‮c⁦d\U000E0041e\x00f\rg"
	if _, _, err := w.review.DraftReplyAt(ctx, pubAgent, DraftAtInput{Change: id, Path: "b.go", Line: 1, Body: body}); err != nil {
		t.Fatal(err)
	}
	if _, _, err := w.review.RequestReview(ctx, pubAgent, "", id, "読みました\x1b[2J‮"); err != nil {
		t.Fatal(err)
	}
	pv := w.prepareReview(t, id)
	if len(pv.Lines) == 0 {
		t.Fatal("no rows")
	}
	for _, it := range pv.Lines {
		for _, s := range append([]string{it.Body.String(), it.Label.String(), it.Path}, strs(it.Hidden)...) {
			for _, r := range s {
				if (r < 0x20 && r != '\n' && r != '\t') || (r >= 0x7f && r <= 0x9f) || (r >= 0x202a && r <= 0x202e) ||
					(r >= 0x2066 && r <= 0x2069) || (r >= 0xe0000 && r <= 0xe007f) {
					t.Errorf("U+%04X in %q", r, s)
				}
			}
		}
	}
}

// An agent cannot rewrite a draft of the user's on another person's pull request, a memo
// included: it stays a memo with the user's text.
func TestMemoOfUserIsNotRewrittenByAgent(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	w, id := bigTheirs(t, 3)
	th, _, err := w.review.DraftReplyAt(ctx, pubUser, DraftAtInput{Change: id, Path: "b.go", Line: 1, Body: "mine"})
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := w.review.DraftReplyAt(ctx, pubUser, DraftAtInput{Change: id, Path: "b.go", Line: 2, Body: "kept"}); err != nil {
		t.Fatal(err)
	}
	if _, _, err := w.review.RequestReview(ctx, pubAgent, "", id, "読みました"); err != nil {
		t.Fatal(err)
	}
	pv := w.prepareReview(t, id)
	lineItem(pv, string(th.ID)).Selected = false
	w.approve(t, pv)
	if d := w.draftOf(t, string(th.ID)); d == nil || !d.Memo || d.Picked {
		t.Fatalf("memo: %+v", d)
	}
	if _, err := w.review.DraftReply(ctx, pubAgent, string(th.ID), "agent's text"); err == nil {
		t.Error("an agent rewrote the user's memo")
	}
	if d := w.draftOf(t, string(th.ID)); d == nil || !d.Memo || d.Picked || d.Body != "mine" {
		t.Errorf("after the agent's try: %+v", d)
	}
}
