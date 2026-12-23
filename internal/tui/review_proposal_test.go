package tui

import (
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/readmodel"
)

// An agent's proposal of pending put while the review's screen is open (#168 design.md 4・9
// 章): the screen made again keeps the way the user chose, and the lines and the body it
// had picked are not put out by the proposal.
func TestReviewProposalDoesNotUnpickTheUsersPicks(t *testing.T) {
	t.Parallel()
	pv := reviewPV()
	pv.PendingReview = &readmodel.RespondPending{NodeID: "PRR_old", CommitOID: strings.Repeat("9", 40), HasBody: true}
	pv.Body = &readmodel.ReviewItem{ThreadID: "t0", Label: "本文", Body: "b", CanSend: true, Selected: true}
	m := reviewModel(pv) // submit, the line and the body picked
	m.changeID = "c1"

	// The screen made again (e, a read again) as localReview makes it with a pending proposal.
	fresh := reviewPV()
	fresh.PendingReview = pv.PendingReview
	fresh.Body = &readmodel.ReviewItem{ThreadID: "t0", Label: "本文", Body: "b", CanSend: true, Selected: true}
	fresh.SendMode = readmodel.SendPending
	fresh.Proposal = &readmodel.ReviewProposalView{SendMode: readmodel.SendPending, By: "agent:cli", Current: true}
	fresh.UnpickBlocked()
	if fresh.Lines[0].Selected || fresh.Body.Selected {
		t.Fatalf("the first choice kept the blocked: %+v", fresh)
	}
	m.gotReviewPrep(reviewPrepMsg{id: "c1", pv: fresh})
	got := *reviewSendOf(m).rev
	if got.IsPending() || !got.Lines[0].Selected || !got.Body.Selected {
		t.Errorf("the user's picks changed: mode %q, line %v, body %v", got.SendMode, got.Lines[0].Selected, got.Body.Selected)
	}

	// The user's own pending keeps them out after the screen is made again.
	yWaited(m)
	reviewSendOf(m).key(m, "p")
	fresh2 := fresh
	fresh2.Lines = []readmodel.ReviewItem{{ThreadID: "t1", Label: "b.go:1 (RIGHT)", Body: "x", CanSend: true, Selected: true}}
	fresh2.Body = &readmodel.ReviewItem{ThreadID: "t0", Label: "本文", Body: "b", CanSend: true, Selected: true}
	fresh2.UnpickBlocked()
	m.gotReviewPrep(reviewPrepMsg{id: "c1", pv: fresh2})
	got = *reviewSendOf(m).rev
	if !got.IsPending() || got.Lines[0].Selected || got.Body.Selected {
		t.Errorf("pending chosen by the user: mode %q, line %v, body %v", got.SendMode, got.Lines[0].Selected, got.Body.Selected)
	}
}
