package app

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/outbox"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/readmodel"
)

// An agent's proposal of the review's kind and way of sending (#168,
// openspec/changes/archive/2026-12-15-review-proposal-web-picks design.md 3.3・4・11 章) on the ports' fakes.

func (w *theirsFix) propose(t *testing.T, id string, in ProposeReviewInput) review.ReviewProposal {
	t.Helper()
	p, err := w.review.ProposeReview(context.Background(), pubAgent, "", id, in)
	if err != nil {
		t.Fatalf("propose: %v", err)
	}
	return p
}

func (w *theirsFix) storedProposal(t *testing.T, id string) (review.ReviewProposal, bool) {
	t.Helper()
	var p review.ReviewProposal
	var ok bool
	err := testStore{w.st}.View(context.Background(), func(tx ReadTx) error {
		var err error
		p, ok, err = tx.ReviewProposal(review.ChangeID(id))
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return p, ok
}

func TestProposeReviewIsTheFirstChoice(t *testing.T) {
	t.Parallel()
	w, id, _ := drafted(t)
	p := w.propose(t, id, ProposeReviewInput{Event: review.EventRequestChanges, SendMode: review.SendModePending, Reason: "境界の値で落ちる"})
	if p.ProposedBy != pubAgent || p.HeadOID != w.head || p.Event != review.EventRequestChanges {
		t.Errorf("%+v", p)
	}
	if got, ok := w.storedProposal(t, id); !ok || got.ProposedBy != pubAgent || got.Reason != "境界の値で落ちる" {
		t.Errorf("stored %v %+v", ok, got)
	}
	pv := w.prepareReview(t, id)
	if pv.Event != readmodel.ReviewRequestChanges || pv.SendMode != readmodel.SendPending {
		t.Errorf("first choice: %q %q", pv.Event, pv.SendMode)
	}
	v := pv.Proposal
	if v == nil || !v.Used() || v.By.String() != string(pubAgent) || v.Reason != "境界の値で落ちる" || v.Event != readmodel.ReviewRequestChanges {
		t.Errorf("proposal = %+v", v)
	}
	// Nothing reached GitHub.
	if ws := w.hub.writesOf(); len(ws) != 0 {
		t.Errorf("wrote: %s", w.hub.opsOf())
	}
}

// Without the setting approve_proposal, APPROVE is not the first choice: the kind stays
// COMMENT, the proposal is shown.
func TestProposeReviewApproveIsNotTheFirstChoice(t *testing.T) {
	t.Parallel()
	w, id, _ := drafted(t)
	w.propose(t, id, ProposeReviewInput{Event: review.EventApprove})
	pv := w.prepareReview(t, id)
	if pv.Event != readmodel.ReviewComment || pv.SendMode != readmodel.SendSubmit {
		t.Errorf("first choice: %q %q", pv.Event, pv.SendMode)
	}
	if pv.Proposal == nil || pv.Proposal.Event != readmodel.ReviewApprove || !pv.Proposal.Used() {
		t.Errorf("proposal = %+v", pv.Proposal)
	}
}

// After the author pushes, the proposal (of the old head) is not the first choice.
func TestProposeReviewOldAfterAPush(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	w, id, _ := drafted(t)
	w.propose(t, id, ProposeReviewInput{Event: review.EventRequestChanges, SendMode: review.SendModePending})
	w.push(addedFile("b.go", 1))
	if _, err := w.sync.SyncPR(ctx, pubUser, id, SyncOptions{}); err != nil {
		t.Fatalf("sync: %v", err)
	}
	pv := w.prepareReview(t, id)
	if pv.Event != readmodel.ReviewComment || pv.SendMode != readmodel.SendSubmit {
		t.Errorf("first choice after a push: %q %q", pv.Event, pv.SendMode)
	}
	if pv.Proposal == nil || pv.Proposal.Current || pv.Proposal.Used() {
		t.Errorf("proposal = %+v", pv.Proposal)
	}
}

// The user picks another kind than the proposal's: what is sent is the user's.
func TestProposeReviewTheUserPicksOtherwise(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	w, id, _ := drafted(t)
	w.propose(t, id, ProposeReviewInput{Event: review.EventRequestChanges, SendMode: review.SendModeSubmit})
	pv := w.prepareReview(t, id)
	if pv.Event != readmodel.ReviewRequestChanges {
		t.Fatalf("first choice: %q", pv.Event)
	}
	pv.Event = readmodel.ReviewComment // v
	pv.Lines[0].Selected = true
	if _, err := w.publish.ApproveReview(ctx, pubUser, pv); err != nil {
		t.Fatal(err)
	}
	w.send(t)
	ws := w.hub.reviewWrites()
	if len(ws) != 1 || ws[0].event != "COMMENT" {
		t.Fatalf("writes = %+v", ws)
	}
}

// Decision 1 C: after a review is approved, the proposal put before it is no longer the
// first choice; put again (later than the approval), it is.
func TestProposeReviewSentAfter(t *testing.T) {
	t.Parallel()
	w, id, _ := drafted(t)
	w.propose(t, id, ProposeReviewInput{Event: review.EventRequestChanges, SendMode: review.SendModePending})
	pv := w.prepareReview(t, id)
	pv.Lines[0].Selected = true
	if _, err := w.publish.ApproveReview(context.Background(), pubUser, pv); err != nil {
		t.Fatal(err)
	}
	w.send(t)
	pv = w.prepareReview(t, id)
	if pv.Proposal == nil || !pv.Proposal.SentAfter || pv.Proposal.Used() || pv.Event != readmodel.ReviewComment ||
		pv.SendMode != readmodel.SendSubmit {
		t.Errorf("after the approval: %q %q %+v", pv.Event, pv.SendMode, pv.Proposal)
	}
	w.propose(t, id, ProposeReviewInput{Event: review.EventRequestChanges, SendMode: review.SendModeSubmit})
	pv = w.prepareReview(t, id)
	if pv.Proposal == nil || !pv.Proposal.Used() || pv.Event != readmodel.ReviewRequestChanges || pv.SendMode != readmodel.SendSubmit {
		t.Errorf("put again: %q %q %+v", pv.Event, pv.SendMode, pv.Proposal)
	}
}

// A pending proposal while the viewer has a pending review of an old commit: the lines and
// the body are put out of the first choice, as the TUI does.
func TestProposeReviewPendingUnpicksTheBlocked(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	w, id, thread := drafted(t)
	if _, err := w.review.PickReply(ctx, pubUser, thread, true); err != nil {
		t.Fatal(err)
	}
	w.hub.edit(2, func(p *hubPR) { p.pending = &hubPending{id: "PRR_old", commit: strings.Repeat("9", 40)} })
	if pv := w.prepareReview(t, id); len(pv.Lines) != 1 || !pv.Lines[0].Selected || pv.IsPending() {
		t.Fatalf("without a proposal: %+v", pv)
	}
	w.propose(t, id, ProposeReviewInput{SendMode: review.SendModePending})
	pv := w.prepareReview(t, id)
	if !pv.IsPending() || pv.Lines[0].Selected {
		t.Errorf("pending proposal: mode %q, lines %+v", pv.SendMode, pv.Lines)
	}
}

// Refused: on one's own pull request, on a closed change, of the user's, of a value out of
// the table; nothing is written.
func TestProposeReviewRefused(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	w, id, _ := drafted(t)
	if _, err := w.review.ProposeReview(ctx, pubAgent, "", w.change, ProposeReviewInput{Event: review.EventComment}); !errors.Is(err, review.ErrNotTheirs) {
		t.Errorf("own PR: %v", err)
	}
	if _, ok := w.storedProposal(t, w.change); ok {
		t.Error("written on one's own")
	}
	for _, by := range []actor.Actor{actor.UserTUI, actor.UserWeb} {
		if _, err := w.review.ProposeReview(ctx, by, "", id, ProposeReviewInput{Event: review.EventComment}); !errors.Is(err, actor.ErrAgentOnly) {
			t.Errorf("%s: %v", by, err)
		}
		if _, err := w.review.DiscardReviewProposal(ctx, by, id); !errors.Is(err, actor.ErrAgentOnly) {
			t.Errorf("%s discard: %v", by, err)
		}
	}
	for _, tc := range []struct {
		field string
		in    ProposeReviewInput
	}{
		{"event", ProposeReviewInput{}},
		{"event", ProposeReviewInput{Event: "DISMISS"}},
		{"send_mode", ProposeReviewInput{SendMode: "later"}},
		{"reason", ProposeReviewInput{Event: review.EventComment, Reason: strings.Repeat("x", review.MaxProposalReason+1)}},
	} {
		_, err := w.review.ProposeReview(ctx, pubAgent, "", id, tc.in)
		var ie *InputError
		if !errors.As(err, &ie) || ie.Field != tc.field {
			t.Errorf("%+v: %v", tc.in, err)
		}
	}
	if _, ok := w.storedProposal(t, id); ok {
		t.Error("written when refused")
	}
	if err := w.review.Close(ctx, pubUser, id); err != nil {
		t.Fatal(err)
	}
	if _, err := w.review.ProposeReview(ctx, pubAgent, "", id, ProposeReviewInput{Event: review.EventComment}); !errors.Is(err, review.ErrChangeClosed) {
		t.Errorf("closed: %v", err)
	}
	if _, err := w.review.DiscardReviewProposal(ctx, pubAgent, id); !errors.Is(err, review.ErrChangeClosed) {
		t.Errorf("closed discard: %v", err)
	}
	if _, ok := w.storedProposal(t, id); ok {
		t.Error("written on a closed change")
	}
}

func TestDiscardReviewProposal(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	w, id, _ := drafted(t)
	if got, err := w.review.DiscardReviewProposal(ctx, pubAgent, id); err != nil || string(got) != id {
		t.Fatalf("none: %q, %v", got, err)
	}
	w.propose(t, id, ProposeReviewInput{Event: review.EventRequestChanges})
	// The change's id comes back from the discard itself: the entry points do not read the
	// change again after the proposal is gone (#168 low).
	if got, err := w.review.DiscardReviewProposal(ctx, actor.AgentMCP("other"), id); err != nil || string(got) != id {
		t.Fatalf("%q, %v", got, err)
	}
	if _, ok := w.storedProposal(t, id); ok {
		t.Error("kept")
	}
	if pv := w.prepareReview(t, id); pv.Proposal != nil || pv.Event != readmodel.ReviewComment {
		t.Errorf("%+v", pv.Proposal)
	}
}

// approval show's submit_review shows the proposal used, as the TUI's screen begins.
func TestProposeReviewInApprovalShow(t *testing.T) {
	t.Parallel()
	w, id, _ := drafted(t)
	w.propose(t, id, ProposeReviewInput{Event: review.EventRequestChanges, SendMode: review.SendModePending, Reason: "理由\x1b[2J"})
	w.change = id
	a, _ := w.showAndList(t, readmodel.ApprovalSchemaVersion)
	s := screenOf(a, readmodel.ScreenReview)
	if s == nil {
		t.Fatalf("no review screen: %+v", a.Screens)
	}
	var submit *readmodel.ApprovalSend
	for i := range s.Sends {
		if s.Sends[i].Op == string(outbox.KindSubmitReview) {
			submit = &s.Sends[i]
		}
	}
	if submit == nil || submit.Event != readmodel.ReviewRequestChanges || submit.SendMode != readmodel.SendPending ||
		submit.ProposedEvent != readmodel.ReviewRequestChanges || submit.ProposedSendMode != readmodel.SendPending ||
		submit.ProposedBy != "agent:cli" || strings.Contains(string(submit.ProposedReason), "\x1b") ||
		!strings.HasPrefix(string(submit.ProposedReason), "理由") {
		t.Errorf("submit = %+v", submit)
	}
}
