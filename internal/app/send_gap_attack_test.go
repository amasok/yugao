package app

import (
	"context"
	"testing"

	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/readmodel"
)

// What GitHub says at the send decides, not what the approval saw (#132 3①b): each test
// changes GitHub after the approval and holds that the write the change would have made
// is not made. They stand on fakeHub's reads as ghsync's Look makes them (the thread's
// first comment's writer, the thread's resolved flag, the pull request's state).

// The thread's first comment is another person's by now (the viewer was its starter when
// the user approved): the viewer may not resolve it.
func TestAttackResolveStarterChangedOnGitHub(t *testing.T) {
	t.Parallel()
	f, _, _ := fixed(t)
	f.approveRespond(t, false)
	f.hub.edit(1, func(p *hubPR) { p.threads[0].comments[0].userID = "U_rev" })
	f.send(t)
	if n := f.hub.wrote("ResolveThread"); n != 0 {
		t.Errorf("resolved a thread another person started: %s", f.hub.opsOf())
	}
}

// The thread was resolved on GitHub after the approval: the resolve is not sent again,
// and it is not left held or failed.
func TestResolveAlreadyResolvedOnGitHubIsNotSent(t *testing.T) {
	t.Parallel()
	f, _, _ := fixed(t)
	f.approveRespond(t, false)
	f.hub.edit(1, func(p *hubPR) { p.threads[0].resolved = true })
	res := f.send(t)
	if n := f.hub.wrote("ResolveThread"); n != 0 {
		t.Errorf("resolve sent for a resolved thread: %s", f.hub.opsOf())
	}
	if res.Stopped != "" {
		t.Errorf("send = %+v (%s)", res, f.states(t))
	}
}

// The pull request was closed on GitHub after the approval of a comment on the
// conversation: nothing is written to it.
func TestAttackCommentOnPullRequestClosedAfterApproval(t *testing.T) {
	t.Parallel()
	f, _, _ := fixed(t)
	f.approveRespondIn(t, readmodel.SendSubmit)
	f.hub.edit(1, func(p *hubPR) { p.state = review.PRClosed })
	f.send(t)
	if n := f.hub.wrote("AddPRComment"); n != 0 {
		t.Errorf("commented on a closed pull request: %s", f.hub.opsOf())
	}
}

// The pull request was closed after the approval of a review of another person's: none
// of it is written.
func TestAttackReviewSendOnPullRequestClosedAfterApproval(t *testing.T) {
	t.Parallel()
	for _, mode := range []string{"", readmodel.SendPending} {
		w, id, _ := drafted(t)
		w.approveLine(t, id, mode)
		w.hub.edit(2, func(p *hubPR) { p.state = review.PRClosed })
		w.send(t)
		if n := len(w.hub.reviewWrites()); n != 0 {
			t.Errorf("mode %q: wrote to a closed pull request: %s", mode, w.hub.opsOf())
		}
	}
}

// An event GitHub has no review for is not approved.
func TestAttackReviewApproveInvalidEvent(t *testing.T) {
	t.Parallel()
	w, id, _ := drafted(t)
	pv := w.prepareReview(t, id)
	pv.Lines[0].Selected = true
	pv.Event = "MERGE"
	if _, err := w.publish.ApproveReview(context.Background(), pubUser, pv); err == nil {
		t.Fatalf("approved the event %q", pv.Event)
	}
	if got := w.hub.opsOf(); got != "" {
		t.Errorf("writes = %s", got)
	}
}

// A review approved and not sent is not approved over again by a screen made as a new one.
func TestAttackReviewScreenWhileApprovalUnfinished(t *testing.T) {
	t.Parallel()
	w, id, _ := drafted(t)
	w.approveLine(t, id, "")
	if _, err := w.publish.PrepareReview(context.Background(), pubUser, id, false); err == nil {
		t.Fatal("a second screen opened while the approval was waiting")
	}
}
