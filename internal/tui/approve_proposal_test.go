package tui

import (
	"context"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/outbox"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/termsafe"
)

// The kind on a review's screen read again while the user's setting approve_proposal gave
// an agent's APPROVE (#303, openspec/changes/archive/2026-12-23-approve-proposal design.md 2 章).

// proposedApprovals gives pv as the review's screen; approving gives fail and is recorded.
type proposedApprovals struct {
	lateApprovals
	pv  readmodel.ReviewPreview
	got []readmodel.ReviewPreview
}

func (p *proposedApprovals) PrepareReview(_ context.Context, _ actor.Actor, id string, _ bool) (readmodel.ReviewPreview, error) {
	pv := p.pv
	pv.ChangeID = id
	pv.Lines = append([]readmodel.ReviewItem(nil), p.pv.Lines...)
	return pv, nil
}

func (p *proposedApprovals) ApproveReview(_ context.Context, _ actor.Actor, pv readmodel.ReviewPreview) ([]outbox.Op, error) {
	p.got = append(p.got, pv)
	return nil, p.fail
}

func proposedPV(reason string) readmodel.ReviewPreview {
	pv := reviewPV()
	pv.Event, pv.FromProposal = readmodel.ReviewApprove, true
	pv.Proposal = &readmodel.ReviewProposalView{Event: readmodel.ReviewApprove, Reason: termsafe.Text(reason),
		By: "agent:mcp:claude", At: time.Unix(1, 0), Current: true}
	return pv
}

// proposedModel is a model with the review's screen open on the agent's APPROVE.
func proposedModel(t *testing.T) (*Model, *proposedApprovals, *groupClock) {
	t.Helper()
	p, clk := &proposedApprovals{pv: proposedPV("直っている")}, &groupClock{now: canvasNow}
	m, _ := viewModel(t, func(o *Options) { o.Publish, o.Sync, o.Now = p, p, clk.Now })
	m.ov.State = "published"
	hand(m, msgsOf(m.prepareReview(false, "")))
	if ss := reviewSendOf(m); ss == nil || !ss.rev.FromProposal {
		t.Fatal("the screen is not open on the proposal")
	}
	return m, p, clk
}

func TestReviewSendCarriesTheKind(t *testing.T) {
	t.Parallel()
	off := reviewPV() // taken away, or the setting off
	stale := proposedPV("直っている")
	stale.Event, stale.FromProposal, stale.Proposal.Current = readmodel.ReviewComment, false, false
	changes := proposedPV("直っている")
	changes.Event, changes.FromProposal, changes.Proposal.Event = readmodel.ReviewRequestChanges, false, readmodel.ReviewRequestChanges
	for _, c := range []struct {
		name  string
		v     int // how often v is pressed before the reading
		pv    readmodel.ReviewPreview
		event string
		from  bool
	}{
		{"the same", 0, proposedPV("直っている"), readmodel.ReviewApprove, true},
		{"rewritten", 0, proposedPV("別のわけ"), readmodel.ReviewComment, false},
		{"taken away", 0, off, readmodel.ReviewComment, false},
		{"of an earlier head", 0, stale, readmodel.ReviewComment, false},
		{"another kind", 0, changes, readmodel.ReviewComment, false},
		{"APPROVE picked, rewritten", 3, proposedPV("別のわけ"), readmodel.ReviewApprove, false},
		{"APPROVE picked, the same", 3, proposedPV("直っている"), readmodel.ReviewApprove, false},
		{"COMMENT picked, the same", 2, proposedPV("直っている"), readmodel.ReviewComment, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			m, p, _ := proposedModel(t)
			for range c.v {
				reviewSendOf(m).key(m, "v")
			}
			if c.v > 0 && reviewSendOf(m).rev.FromProposal {
				t.Error("v leaves the kind the proposal's")
			}
			p.pv = c.pv
			hand(m, msgsOf(m.prepareReview(false, "")))
			if r := reviewSendOf(m).rev; r.Event != c.event || r.FromProposal != c.from {
				t.Errorf("%q, from the proposal %v; want %q, %v", r.Event, r.FromProposal, c.event, c.from)
			}
		})
	}
}

// A y refused because the proposal changed reads the screen again; the next y does not
// send the old proposal's APPROVE as if the user had picked it.
func TestAttackApproveProposalSecondY(t *testing.T) {
	t.Parallel()
	m, p, clk := proposedModel(t)
	p.fail, p.pv = app.ErrChanged, reviewPV()
	clk.add(remoteWaitY)
	m.Update(nil)
	_, cmd := m.Update(keyMsg("y"))
	for _, msg := range msgsOf(cmd) {
		_, again := m.Update(msg) // refused: the screen is read again
		hand(m, msgsOf(again))
	}
	if len(p.got) != 1 || !p.got[0].FromProposal {
		t.Fatalf("the first y approved %+v", p.got)
	}
	p.fail = nil
	clk.add(remoteWaitY)
	m.Update(nil)
	yes(m)
	if len(p.got) != 2 {
		t.Fatalf("the second y approved %d (%q)", len(p.got)-1, m.status)
	}
	if e := p.got[1].Event; e != readmodel.ReviewComment {
		t.Errorf("the second y sent %q", e)
	}
}
