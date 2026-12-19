package app

import (
	"context"
	"testing"

	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/outbox"
	"github.com/amasok/yugao/internal/readmodel"
)

// The drafts made one and the local memos (openspec/changes/archive/2026-12-17-tui-redesign design-send.md 1.2,
// 2.1, tasks 6.1・6.2).

func (w *theirsFix) draftOf(t *testing.T, thread string) *readmodel.ReplyDraft {
	t.Helper()
	th, err := w.query.Thread(context.Background(), pubUser, thread)
	if err != nil {
		t.Fatal(err)
	}
	return th.ReplyDraft
}

func lineItem(pv readmodel.ReviewPreview, thread string) *readmodel.ReviewItem {
	for i := range pv.Lines {
		if pv.Lines[i].ThreadID == thread {
			return &pv.Lines[i]
		}
	}
	return nil
}

// The user's drafts are in what to send at first, an agent's are not; approving without
// one of the user's makes it a memo, an agent's taken out stays a proposal and one put in is
// taken; a memo put in again is a draft to send again.
func TestDraftsSettleOnReview(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	w, id := bigTheirs(t, 5)
	ths := map[string]string{}
	for i, d := range []struct {
		name string
		by   actor.Actor
	}{{"u1", pubUser}, {"u2", pubUser}, {"a3", pubAgent}, {"a4", pubAgent}} {
		th, _, err := w.review.DraftReplyAt(ctx, d.by, DraftAtInput{Change: id, Path: "b.go", Line: i + 1, Body: d.name})
		if err != nil {
			t.Fatalf("%s: %v", d.name, err)
		}
		ths[d.name] = string(th.ID)
	}
	if _, _, err := w.review.RequestReview(ctx, pubAgent, "", id, "読みました"); err != nil {
		t.Fatal(err)
	}
	for name, want := range map[string]bool{"u1": true, "u2": true, "a3": false, "a4": false} {
		if d := w.draftOf(t, ths[name]); d == nil || d.Picked != want || d.Memo {
			t.Errorf("%s: draft %+v, want picked %v", name, d, want)
		}
	}
	pv := w.prepareReview(t, id)
	for name, want := range map[string]bool{"u1": true, "u2": true, "a3": false, "a4": false} {
		it := lineItem(pv, ths[name])
		if it == nil || it.Selected != want || it.Proposal == want || it.Memo {
			t.Fatalf("%s on the screen: %+v", name, it)
		}
	}
	lineItem(pv, ths["u2"]).Selected = false
	lineItem(pv, ths["a3"]).Selected = true
	w.approve(t, pv)
	for name, want := range map[string][2]bool{"u1": {true, false}, "u2": {false, true}, "a3": {true, false}, "a4": {false, false}} {
		if d := w.draftOf(t, ths[name]); d == nil || d.Picked != want[0] || d.Memo != want[1] {
			t.Errorf("%s after the approval: %+v, want picked %v memo %v", name, d, want[0], want[1])
		}
	}
	w.send(t)
	pv = w.prepareReview(t, id)
	it := lineItem(pv, ths["u2"])
	if it == nil || it.Selected || !it.Memo || len(pv.Lines) != 2 {
		t.Fatalf("the memo on the next screen: %+v (%d lines)", it, len(pv.Lines))
	}
	it.Selected = true
	lineItem(pv, ths["a4"]).Selected = false
	w.approve(t, pv)
	if d := w.draftOf(t, ths["u2"]); d == nil || !d.Picked || d.Memo {
		t.Errorf("the memo put in again: %+v", d)
	}
	if d := w.draftOf(t, ths["a4"]); d == nil || d.Picked || d.Memo {
		t.Errorf("the proposal left out again: %+v", d)
	}
}

// A line left out to begin with only because a review takes 50 lines at most is not the
// user's leaving out: approving without touching it keeps it picked, not a memo.
func TestDraftsOverTheLimitStayPicked(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	n := outbox.MaxReviewLines + 1
	w, id := bigTheirs(t, n)
	var last string
	for i := range n {
		th, _, err := w.review.DraftReplyAt(ctx, pubUser, DraftAtInput{Change: id, Path: "b.go", Line: i + 1, Body: "x"})
		if err != nil {
			t.Fatalf("%d: %v", i, err)
		}
		last = string(th.ID)
	}
	if _, _, err := w.review.RequestReview(ctx, pubAgent, "", id, "読みました"); err != nil {
		t.Fatal(err)
	}
	pv := w.prepareReview(t, id)
	it := lineItem(pv, last)
	if it == nil || it.Selected || !it.Capped {
		t.Fatalf("the line over the limit: %+v", it)
	}
	w.approve(t, pv)
	if d := w.draftOf(t, last); d == nil || !d.Picked || d.Memo {
		t.Errorf("the line over the limit after the approval: %+v", d)
	}
}

// The screen's choices change nothing until the approval, and the fingerprint is made of
// what is approved only: a draft taken out on the screen is in no operation.
func TestDraftsFingerprintOfWhatGoes(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	w, id := bigTheirs(t, 5)
	var ths []string
	for i, body := range []string{"one", "two"} {
		th, _, err := w.review.DraftReplyAt(ctx, pubUser, DraftAtInput{Change: id, Path: "b.go", Line: i + 1, Body: body})
		if err != nil {
			t.Fatal(err)
		}
		ths = append(ths, string(th.ID))
	}
	if _, _, err := w.review.RequestReview(ctx, pubAgent, "", id, "読みました"); err != nil {
		t.Fatal(err)
	}
	pv := w.prepareReview(t, id)
	lineItem(pv, ths[1]).Selected = false
	a, err := w.publish.ApprovalDigests(ctx, actor.UserWeb, pv)
	if err != nil {
		t.Fatal(err)
	}
	if d := w.draftOf(t, ths[1]); !d.Picked || d.Memo {
		t.Errorf("the screen's choice reached the store: %+v", d)
	}
	ops, err := w.publish.ApproveReview(ctx, pubUser, pv)
	if err != nil {
		t.Fatal(err)
	}
	if got := readmodel.ApprovalFingerprint(ops); got != a.Fingerprint {
		t.Errorf("fingerprint %s, the screen's %s", got, a.Fingerprint)
	}
	for _, o := range ops {
		for _, d := range o.Drafts() {
			if d == lineItem(pv, ths[1]).ReplyID {
				t.Errorf("the draft taken out is in %s", o.Kind)
			}
		}
	}
}

// On one's own pull request a new line comment is the user's local memo (decision 7 A): not
// an agent's, not on the screen to send but counted, and it stays a memo when written again.
func TestDraftsOwnLineMemo(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := handedOff(t, true)
	in := DraftAtInput{Change: f.change, Path: "a.go", Line: 2, Body: "あとで直す"}
	if _, _, err := f.review.DraftReplyAt(ctx, respMCP, in); err == nil {
		t.Error("an agent wrote a line comment on one's own pull request")
	}
	th, r, err := f.review.DraftReplyAt(ctx, pubUser, in)
	if err != nil {
		t.Fatalf("memo: %v", err)
	}
	if !r.Memo || r.Picked {
		t.Errorf("made %+v", r)
	}
	if _, err := f.review.DraftReply(ctx, pubUser, string(th.ID), "あとで直す 2"); err != nil {
		t.Fatalf("written again: %v", err)
	}
	got, err := f.query.Thread(ctx, pubUser, string(th.ID))
	if err != nil || got.ReplyDraft == nil || !got.ReplyDraft.Memo || got.ReplyDraft.Picked {
		t.Fatalf("after writing again: %+v %v", got.ReplyDraft, err)
	}
	if _, err := f.review.PickReply(ctx, pubUser, string(th.ID), true); err == nil {
		t.Error("the memo was put in what to send")
	}
	if _, err := f.review.DraftReply(ctx, respMCP, string(th.ID), "x"); err == nil {
		t.Error("an agent wrote the memo")
	}
	if _, _, err := f.review.RequestReview(ctx, respMCP, "", f.change, "見ました"); err != nil {
		t.Fatal(err)
	}
	pv := f.prepareRespond(t)
	if pv.LineMemos != 1 {
		t.Errorf("line memos = %d", pv.LineMemos)
	}
	for _, it := range pv.Replies {
		if it.ThreadID == string(th.ID) {
			t.Errorf("the memo is on the screen to send: %+v", it)
		}
	}
}

// A reply of one's own pull request: the user's draft taken out becomes a memo and is shown
// out the next time; the agent's draft the user had put in is a draft taken.
func TestDraftsSettleOnRespond(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f, line, _ := fixed(t)
	pv := f.prepareRespond(t)
	if len(pv.Replies) != 1 || !pv.Replies[0].Selected || pv.Replies[0].Proposal {
		t.Fatalf("replies = %+v", pv.Replies)
	}
	pv.Replies[0].Selected = false
	if _, err := f.publish.ApproveRespond(ctx, pubUser, pv); err != nil {
		t.Fatalf("approve: %v", err)
	}
	got, _ := f.query.Thread(ctx, pubUser, line.ID)
	if d := got.ReplyDraft; d == nil || !d.Memo || d.Picked {
		t.Fatalf("taken out: %+v", d)
	}
	f.send(t)
	pv = f.prepareRespond(t)
	var it *readmodel.RespondItem
	for i := range pv.Replies {
		if pv.Replies[i].ThreadID == line.ID {
			it = &pv.Replies[i]
		}
	}
	if it == nil || it.Selected || !it.Memo {
		t.Fatalf("the memo on the next screen: %+v", pv.Replies)
	}
}
