package tui

import (
	tea "charm.land/bubbletea/v2"

	"github.com/amasok/yugao/internal/readmodel"
)

// Sending the review of another person's pull request (openspec/changes/archive/
// 2026-12-06-review-others design-review.md 2 章): S on its overview reads it (the sync it
// runs when it opens) into the screen to send (sendall.go, openspec/changes/archive/2026-12-17-tui-redesign
// design-send.md 2.1); only the user picks the kind of the review (v) and approves it (y).

// readingAgain is what y says while the screen to send is read again.
const readingAgain = "読み直しています。新しい内容が出てから y で承認してください"

type (
	reviewPrepMsg struct {
		id   string
		pv   readmodel.ReviewPreview
		err  error
		note string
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
	if ss := viewOf[*sendAllView](m); ss != nil {
		ss.loading = true
		ss.reads++
	}
	m.setStatus(own("GitHub から取り込んでいます…"))
	return func() tea.Msg {
		pv, err := p.PrepareReview(m.ctx, me, id, again)
		return reviewPrepMsg{id: id, pv: pv, err: err, note: note}
	}
}

func (m *Model) gotReviewPrep(msg reviewPrepMsg) tea.Cmd {
	pv := msg.pv
	// The mode and the kind chosen hold while the screen is open (also when it is made again).
	if old := m.sendShown(msg.id); old != nil && old.rev != nil {
		// What the screen's first choice (an agent's proposal of pending, #168) put out is
		// put back: the way the user chose decides again below.
		pv.RestoreUnpicked()
		if old.rev.SendMode != "" {
			pv.SendMode = old.rev.SendMode
		}
		if old.rev.Event != "" {
			pv.Event = old.rev.Event
		}
	}
	pv.UnpickBlocked()
	return m.gotSendPrep(msg.id, &sendAllView{rev: &pv}, msg.err, msg.note)
}

func eventText(e string) string {
	switch e {
	case readmodel.ReviewApprove:
		return "承認 (Approve)"
	case readmodel.ReviewRequestChanges:
		return "変更を求める (Request changes)"
	}
	return "コメント (Comment)"
}

func (m *Model) gotReviewApproved(msg reviewApprovedMsg) tea.Cmd { return m.gotSendApproved(msg.err) }
