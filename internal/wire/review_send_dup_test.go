package wire

import (
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/testsupport/fakegithub"
)

// A pending review of the viewer's made in the browser after the approval: the submit is held
// with why, not sent and not failed.
func TestReviewHeldWhenAPendingAppears(t *testing.T) {
	t.Parallel()
	w, _ := drafted(t)
	id := w.reviewID(t)
	pv := w.prepareReview(t, id)
	pv.Lines[0].Selected = true
	if _, err := w.s.Publish.ApproveReview(ctx, user, pv); err != nil {
		t.Fatal(err)
	}
	w.pulls.SetPending(2, &fakegithub.Pending{Body: ""})
	w.send(t)
	if n := len(w.pulls.ReviewWrites()); n != 0 {
		t.Fatalf("sent: %s", reviewWrites(w.pulls.ReviewWrites()))
	}
	held := false
	for _, o := range w.reviewOps(t, id) {
		if o.State == "held" && strings.Contains(o.Message, "下書きのレビューがあります") {
			held = true
		}
	}
	if !held {
		t.Errorf("ops = %+v (want held: %s)", w.reviewOps(t, id), app.ErrPendingExists)
	}
}

// The same line comment twice in the selection is one comment on GitHub.
func TestAttackSameLineTwice(t *testing.T) {
	t.Parallel()
	w, _ := drafted(t)
	id := w.reviewID(t)
	pv := w.prepareReview(t, id)
	pv.Lines[0].Selected = true
	pv.Lines = append(pv.Lines, pv.Lines[0])
	_, err := w.s.Publish.ApproveReview(ctx, user, pv)
	w.send(t)
	for _, x := range w.pulls.ReviewWrites() {
		if len(x.Threads) > 1 {
			t.Errorf("one draft sent %d times in a review (approve err: %v)", len(x.Threads), err)
		}
	}
}
