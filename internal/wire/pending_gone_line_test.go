package wire

import (
	"testing"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/readmodel"
)

// #43 の 7: a line comment stacked on the pending review, which was then deleted in the
// browser, can be written again: the sync that marks it gone opens its thread again, and a
// new draft is taken and can be approved.
func TestPendingGoneLineCanBeWrittenAgain(t *testing.T) {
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
