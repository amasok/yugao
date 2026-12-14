package wire

import (
	"testing"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/readmodel"
)

// A line comment stacked while a sync was reading (after its reading began, before its
// write) is not on what the sync read: it stays stacked, its thread resolved.
func TestPendingStackedDuringSyncStays(t *testing.T) {
	t.Parallel()
	w, _ := drafted(t)
	id := w.reviewID(t)
	pv := w.prepareReview(t, id)
	pv.SendMode = readmodel.SendPending
	pv.Lines[0].Selected = true
	if _, err := w.s.Publish.ApproveReview(ctx, user, pv); err != nil {
		t.Fatal(err)
	}
	if res := w.send(t); len(res.Reviewed) != 1 {
		t.Fatalf("send = %+v", res)
	}
	th2, _, err := w.s.Review.DraftReplyAt(ctx, user, app.DraftAtInput{Change: id, Path: "b.go", Line: 1, Body: "もう 1 つ"})
	if err != nil {
		t.Fatalf("draft at: %v", err)
	}
	pv = w.prepareReview(t, id)
	pv.SendMode = readmodel.SendPending
	for i := range pv.Lines {
		pv.Lines[i].Selected = pv.Lines[i].ThreadID == string(th2.ID)
	}
	if _, err := w.s.Publish.ApproveReview(ctx, user, pv); err != nil {
		t.Fatal(err)
	}
	sent := false
	w.opts = append(w.opts, withBeforeApply(func() {
		if !sent {
			sent = true
			w.send(t)
		}
	}))
	w.s = w.open(t)
	if _, err := w.s.Sync.SyncPR(ctx, user, id, app.SyncOptions{}); err != nil {
		t.Fatal(err)
	}
	if !sent {
		t.Fatal("the hook did not run")
	}
	if got := w.onPending(t, string(th2.ID)); got != 1 {
		t.Errorf("on_pending = %d, want stacked (1)", got)
	}
}

// #43 の 7: a line comment stacked on the pending review, which was then deleted in the
// browser, can be written again: the sync that marks it gone opens its thread again, and a
// new draft is taken and can be approved.
func TestPendingGoneLineCanBeWrittenAgain(t *testing.T) {
	t.Parallel()
	w, thID := drafted(t)
	id := w.reviewID(t)
	pv := w.prepareReview(t, id)
	pv.SendMode = readmodel.SendPending
	pv.Lines[0].Selected = true
	if _, err := w.s.Publish.ApproveReview(ctx, user, pv); err != nil {
		t.Fatal(err)
	}
	if res := w.send(t); len(res.Reviewed) != 1 || !res.Stacked {
		t.Fatalf("send = %+v", res)
	}
	w.pulls.DeletePending(2)
	w.s = w.open(t)
	if _, err := w.s.Sync.SyncPR(ctx, user, id, app.SyncOptions{}); err != nil {
		t.Fatal(err)
	}
	if _, err := w.s.Review.DraftReply(ctx, user, thID, "もう一度"); err != nil {
		t.Fatalf("draft again: %v", err)
	}
	pv = w.prepareReview(t, id)
	found := false
	for _, l := range pv.Lines {
		if l.ThreadID == thID && l.Body == "もう一度" && l.CanSend {
			found = true
		}
	}
	if !found {
		t.Errorf("the line written again is not on the screen: %+v", pv.Lines)
	}
}
