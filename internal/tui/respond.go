package tui

import (
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/amasok/yugao/internal/domain/outbox"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/termsafe"
)

// Sending the replies, the resolves and the review request of one's own pull request
// (openspec/changes/archive/2026-12-04-review-response design.md 5.4): S on the overview
// reads it (the sync it runs when it opens) into the screen to send (sendall.go,
// openspec/changes/archive/2026-12-17-tui-redesign design-send.md 2.3), whose y approves what it shows.

type (
	respPrepMsg struct {
		id   string
		pv   readmodel.RespondPreview
		err  error
		note string
	}
	respApprovedMsg struct {
		id  string
		err error
	}
	respDiffMsg struct {
		d   readmodel.Diff
		err error
	}
)

// prepareRespond opens (or reads again) the screen to send of the open change.
func (m *Model) prepareRespond(again bool, note string) tea.Cmd {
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
		pv, err := p.PrepareRespond(m.ctx, me, id, again)
		return respPrepMsg{id: id, pv: pv, err: err, note: note}
	}
}

func (m *Model) gotRespPrep(msg respPrepMsg) tea.Cmd {
	pv := msg.pv
	// The mode chosen with p holds while the screen is open, also when it is made again
	// (e, a change seen at the approval) (design-pending.md 1 章).
	if old := m.sendShown(msg.id); old != nil && old.resp != nil && old.resp.SendMode != "" {
		pv.SendMode = old.resp.SendMode
	}
	pv.UnpickBlocked()
	return m.gotSendPrep(msg.id, &sendAllView{resp: &pv}, msg.err, msg.note)
}

func (m *Model) gotRespApproved(msg respApprovedMsg) tea.Cmd { return m.gotSendApproved(msg.err) }

// gotSendApproved closes the screen to send once its approval is in (or reads it again when
// what it showed changed).
func (m *Model) gotSendApproved(err error) tea.Cmd {
	ss := viewOf[*sendAllView](m)
	if ss != nil {
		ss.busy = false
	}
	if shownAgain(err) {
		if ss == nil {
			return nil
		}
		return ss.again(m, againNote(err))
	}
	if ss != nil {
		m.drop(ss)
	}
	m.sendKept = nil
	if err != nil {
		m.setErr(err)
		return m.reload()
	}
	m.setStatus(own("承認しました。送っています…"))
	return tea.Batch(m.reload(), m.send())
}

func (m *Model) gotRespDiff(msg respDiffMsg) {
	ss := viewOf[*sendAllView](m)
	if ss == nil {
		return
	}
	if msg.err != nil {
		ss.diffErr = termsafe.ErrorText(msg.err).String()
		return
	}
	d := msg.d
	ss.diff = &d
}

func check(on bool) string {
	if on {
		return "[✓]"
	}
	return "[ ]"
}

// hasConversation reports whether the screen has the conversation's reply.
func hasConversation(pv readmodel.RespondPreview) bool {
	for _, r := range pv.Replies {
		if r.Kind == string(outbox.KindComment) {
			return true
		}
	}
	return false
}

// opName is an operation's name in the progress (design.md 5.4).
func opName(o readmodel.PublishOp, nth, of int) string {
	switch o.Kind {
	case "create_pr":
		return "PR の作成"
	case "pending_review":
		return "下書きのレビュー"
	case "review_body":
		return "本文"
	case "reply_thread":
		if of > 1 {
			return "返信 " + itoa(nth) + "/" + itoa(of)
		}
		return "返信"
	case "comment_pr":
		return "PR へのコメント"
	case "resolve_thread":
		if of > 1 {
			return "解決 " + itoa(nth) + "/" + itoa(of)
		}
		return "解決"
	case "request_reviews":
		// Who it asks (openspec/changes/archive/2026-12-05-request-reviewers design.md 9.1).
		if len(o.Reviewers) > 0 {
			names := make([]string, 0, len(o.Reviewers))
			for _, n := range o.Reviewers {
				names = append(names, oneLine(n))
			}
			return "レビューの依頼 (" + strings.Join(names, ", ") + ")"
		}
		return "レビューの依頼"
	case "merge_pr":
		return "merge"
	case "submit_review":
		return "レビュー"
	case "review_thread":
		if of > 1 {
			return "行のコメント " + itoa(nth) + "/" + itoa(of)
		}
		return "行のコメント"
	case "push_branch":
		return "push"
	case "update_pr":
		return "題と本文の書き換え"
	}
	return o.Kind
}

// responding reports whether the latest approval responds to the review (not one making
// the pull request).
func (m *Model) responding() bool {
	return m.ov != nil && len(m.ov.Outbox) > 0 && m.ov.Outbox[0].Approval == string(outbox.ApprovalRespond)
}

// reviewing reports whether the latest approval sends the review of another person's pull
// request (its replies and resolves too).
func (m *Model) reviewing() bool {
	return m.ov != nil && len(m.ov.Outbox) > 0 && m.ov.Outbox[0].Approval == string(outbox.ApprovalReview)
}
