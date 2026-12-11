package tui

import (
	"context"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/readmodel"
)

// The screen to send the review of another person's pull request (openspec/changes/
// review-others design-review.md 2 章): v goes through the kinds, only when submitting; p
// switches the mode and puts out what cannot be stacked; y refuses an empty comment and a
// submit over a pending review before anything is approved.

func reviewModel(pv readmodel.ReviewPreview) *Model {
	m := &Model{ctx: context.Background(), width: 100, height: 40}
	m.rsnd = &reviewSendState{pv: pv}
	m.stack = []screen{scrOverview, scrReviewSend}
	return m
}

func reviewPV() readmodel.ReviewPreview {
	return readmodel.ReviewPreview{ChangeID: "c1", Repo: "octo/hello", Number: 2, HeadOID: strings.Repeat("a", 40),
		SendMode: readmodel.SendSubmit, Event: readmodel.ReviewComment,
		Lines: []readmodel.ReviewItem{{ThreadID: "t1", Label: "b.go:1 (RIGHT)", Body: "x", CanSend: true, Selected: true}}}
}

func TestReviewSendKinds(t *testing.T) {
	t.Parallel()
	m := reviewModel(reviewPV())
	want := []string{readmodel.ReviewApprove, readmodel.ReviewRequestChanges, readmodel.ReviewComment}
	for _, w := range want {
		m.reviewSendKey("v")
		if m.rsnd.pv.Event != w {
			t.Fatalf("event = %q, want %q", m.rsnd.pv.Event, w)
		}
	}
	m.reviewSendKey("p")
	if !m.rsnd.pv.IsPending() {
		t.Fatal("p did not switch to pending")
	}
	m.reviewSendKey("v")
	if m.rsnd.pv.Event != readmodel.ReviewComment {
		t.Errorf("v changed the kind while pending: %q", m.rsnd.pv.Event)
	}
	if out := m.renderReviewSend(); !strings.Contains(out, "Submit するときに選びます") {
		t.Errorf("screen = %s", out)
	}
}

func TestReviewSendPendingOfAnotherCommitPutsLinesOut(t *testing.T) {
	t.Parallel()
	pv := reviewPV()
	pv.PendingReview = &readmodel.RespondPending{NodeID: "PRR_1", CommitOID: strings.Repeat("b", 40)}
	m := reviewModel(pv)
	m.reviewSendKey("p")
	if m.rsnd.pv.Lines[0].Selected {
		t.Fatal("a line stays in, stacked on a pending review of another commit")
	}
	m.reviewSendKey("space")
	if m.rsnd.pv.Lines[0].Selected {
		t.Error("space put the line in")
	}
}

func TestReviewSendYRefusesBeforeApproving(t *testing.T) {
	t.Parallel()
	// Nothing picked, a comment: refused (Publish is nil, so an approval would panic).
	pv := reviewPV()
	pv.Lines[0].Selected = false
	m := reviewModel(pv)
	if cmd := m.reviewSendKey("y"); cmd != nil || !m.isErr {
		t.Errorf("an empty comment: cmd %v, status %q", cmd != nil, m.status)
	}
	// A pending review there and submitting: refused.
	pv = reviewPV()
	pv.PendingReview = &readmodel.RespondPending{NodeID: "PRR_1", CommitOID: pv.HeadOID}
	m = reviewModel(pv)
	if cmd := m.reviewSendKey("y"); cmd != nil || !m.isErr {
		t.Errorf("submit over a pending review: cmd %v, status %q", cmd != nil, m.status)
	}
	// Approve with nothing written goes on (a command to approve is made).
	pv = reviewPV()
	pv.Lines[0].Selected = false
	pv.Event = readmodel.ReviewApprove
	m = reviewModel(pv)
	if cmd := m.reviewSendKey("y"); cmd == nil || !m.rsnd.busy {
		t.Errorf("an approval with nothing written was refused: %q", m.status)
	}
}
