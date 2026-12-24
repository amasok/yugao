package tui

import (
	tea "charm.land/bubbletea/v2"

	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/tui/late"
)

// Sending the review of another person's pull request (openspec/changes/archive/
// 2026-12-06-review-others design-review.md 2 章): S on its overview reads it (the sync it
// runs when it opens) into the screen to send (sendall.go, openspec/changes/archive/2026-12-17-tui-redesign
// design-send.md 2.1); only the user picks the kind of the review (v) and approves it (y).

type (
	reviewPrepMsg struct {
		prepAsk
		late.Reply[changeTicket, prepRead[readmodel.ReviewPreview]]
	}
	reviewApprovedMsg struct {
		id  string
		err error
	}
)

// prepareReview opens (or reads again) the screen of the open change.
func (m *Model) prepareReview(again bool, note string) tea.Cmd {
	if m.opt.Publish == nil || m.ov == nil {
		return nil
	}
	id, p := m.ov.ID, m.opt.Publish
	reread := m.sendRereads(note)
	m.setStatus(tPullingGitHub.In(m.lang))
	ask := prepAsk{id: id, note: note, reread: reread, at: askedFor[*sendAllView](m)}
	return func() tea.Msg {
		pv, err := p.PrepareReview(m.ctx, me, id, again)
		return reviewPrepMsg{prepAsk: ask, Reply: late.Of(ask.ticket(), prepRead[readmodel.ReviewPreview]{pv, err})}
	}
}

func (m *Model) gotReviewPrep(msg reviewPrepMsg) tea.Cmd {
	got, ok := msg.Take(m.sendSlot(msg.prepAsk))
	if !ok {
		return m.sendNotTaken(msg.prepAsk)
	}
	pv := got.pv
	back := false
	// The mode and the kind chosen hold while the screen is open (also when it is made again).
	if old := m.sendShown(msg.id); old != nil && old.rev != nil {
		// What the screen's first choice (an agent's proposal of pending, #168) put out is
		// put back: the way the user chose decides again below.
		pv.RestoreUnpicked()
		if old.rev.SendMode != "" {
			pv.SendMode = old.rev.SendMode
		}
		back = carryEvent(&pv, old.rev) || old.kindBack
	}
	pv.UnpickBlocked()
	return m.gotSendPrep(msg.prepAsk, &sendAllView{rev: &pv, kindBack: back}, got.err)
}

// carryEvent keeps on pv, the screen made again, the kind old had
// (openspec/changes/archive/2026-12-23-approve-proposal design.md 2 章). An APPROVE the user did not pick
// stays only while the same proposal still gives it; else the kind is back to Comment, so
// that an old proposal's APPROVE is never left as if the user had picked it. A kind the
// user picked is kept as the user's. back is set when the kind went back.
func carryEvent(pv, old *readmodel.ReviewPreview) (back bool) {
	switch {
	case old.FromProposal:
		if !pv.FromProposal || !pv.Proposal.Same(old.Proposal) {
			pv.Event, pv.FromProposal = readmodel.ReviewComment, false
			return true
		}
	case old.Event != "":
		pv.Event, pv.FromProposal = old.Event, false
	}
	return false
}

func eventText(l i18n.Lang, e string) string {
	switch e {
	case readmodel.ReviewApprove:
		return tEventApprove.In(l)
	case readmodel.ReviewRequestChanges:
		return tEventRequest.In(l)
	}
	return tEventComment.In(l)
}

func (m *Model) gotReviewApproved(msg reviewApprovedMsg) tea.Cmd {
	return m.gotSendApproved(msg.id, msg.err)
}
