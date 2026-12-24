package tui

import (
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/domain/outbox"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/termsafe"
	"github.com/amasok/yugao/internal/tui/late"
)

// Sending the replies, the resolves and the review request of one's own pull request
// (openspec/changes/archive/2026-12-04-review-response design.md 5.4): S on the overview
// reads it (the sync it runs when it opens) into the screen to send (sendall.go,
// openspec/changes/archive/2026-12-17-tui-redesign design-send.md 2.3), whose y approves what it shows.

type (
	respPrepMsg struct {
		prepAsk
		late.Reply[changeTicket, prepRead[readmodel.RespondPreview]]
	}
	respApprovedMsg struct {
		id  string
		err error
	}
	respDiffMsg struct {
		change string // the screen's it was asked for
		late.Reply[diffOf, diffRead]
	}
	// diffRead is the diff d of a confirmation screen, read for its diffOf.
	diffRead struct {
		d   readmodel.Diff
		err error
	}
)

// diffOf is what the diff d shows on a confirmation screen is of: the change, and the
// commits it goes from and to.
type diffOf struct{ change, base, head string }

// refused is why d, read for of, is not to be shown ("" when it is): the reading failed, or
// the commits moved meanwhile, so that it is not what the screen approves.
func (of diffOf) refused(d readmodel.Diff, err error) string {
	if err == nil && (d.BaseOID != of.base || d.HeadOID != of.head) {
		err = app.ErrChanged
	}
	if err == nil {
		return ""
	}
	return termsafe.ErrorText(err).String()
}

// sendTarget is the change whose screen to send is about to be read: the open one, or that
// of the screen on show, gone back to before its overview is read ("": none).
func (m *Model) sendTarget() string {
	if m.ov != nil {
		return m.ov.ID
	}
	if ss, ok := topAs[*sendAllView](m); ok {
		return ss.changeID()
	}
	return ""
}

// prepareRespond opens (or reads again) the screen to send of the open change.
func (m *Model) prepareRespond(again bool, note string) tea.Cmd {
	id, p := m.sendTarget(), m.opt.Publish
	if p == nil || id == "" {
		return nil
	}
	reread := m.sendRereads(note)
	m.setStatus(tPullingGitHub.In(m.lang))
	ask := prepAsk{id: id, note: note, reread: reread, at: askedFor[*sendAllView](m)}
	return func() tea.Msg {
		pv, err := p.PrepareRespond(m.ctx, me, id, again)
		return respPrepMsg{prepAsk: ask, Reply: late.Of(ask.ticket(), prepRead[readmodel.RespondPreview]{pv, err})}
	}
}

// sendRereads reports whether the screen to send about to be read is the one open (on show,
// or read again for note), which then waits for it; else one is opened anew, over another
// change's or the group's screen say.
func (m *Model) sendRereads(note string) bool {
	ss := viewOf[*sendAllView](m)
	if ss == nil || m.top() != view(ss) && note == "" {
		return false
	}
	ss.loading = true
	ss.reads++
	return true
}

func (m *Model) gotRespPrep(msg respPrepMsg) tea.Cmd {
	got, ok := msg.Take(m.sendSlot(msg.prepAsk))
	if !ok {
		return m.sendNotTaken(msg.prepAsk)
	}
	pv := got.pv
	// The mode chosen with p holds while the screen is open, also when it is made again
	// (e, a change seen at the approval) (design-pending.md 1 章).
	if old := m.sendShown(msg.id); old != nil && old.resp != nil && old.resp.SendMode != "" {
		pv.SendMode = old.resp.SendMode
	}
	pv.UnpickBlocked()
	return m.gotSendPrep(msg.prepAsk, &sendAllView{resp: &pv}, got.err)
}

func (m *Model) gotRespApproved(msg respApprovedMsg) tea.Cmd {
	return m.gotSendApproved(msg.id, msg.err)
}

// gotSendApproved closes the screen to send of the change id once its approval is in (or
// reads it again when what it showed changed). Another change's screen, on show or kept, is
// left as it is.
func (m *Model) gotSendApproved(id string, err error) tea.Cmd {
	ss := confirmOn[*sendAllView](m, id)
	if ss != nil {
		ss.busy = false
	}
	if ss != nil && id == m.changeID && shownAgain(err) {
		return ss.again(m, againNote(m.lang, err))
	}
	if ss != nil {
		m.drop(ss)
	}
	if k := m.sendKept; k != nil && k.changeID() == id {
		m.sendKept = nil
	}
	if err != nil {
		m.setErr(err)
		return m.reload()
	}
	m.setStatus(tApprovedSending.In(m.lang))
	return tea.Batch(m.reload(), m.send())
}

// diffOf is what the diff of one's own pull request's screen (d) is of.
func (ss *sendAllView) diffOf() diffOf {
	pv := ss.resp
	switch {
	case pv == nil:
		return diffOf{}
	case pv.Fix != nil:
		return diffOf{pv.ChangeID, pv.Fix.HeadOID, pv.Fix.OID}
	}
	return diffOf{pv.ChangeID, pv.UnreviewedOf, pv.LocalOID}
}

// gotRespDiff shows the diff read on the screen it was asked for; another change's, or the
// same change's of other commits, does not take it.
func (m *Model) gotRespDiff(msg respDiffMsg) {
	ss := m.sendShown(msg.change)
	if ss == nil {
		return
	}
	got, ok := msg.Take(late.At(ss.diffOf()))
	if !ok {
		return
	}
	if ss.diffErr = ss.diffOf().refused(got.d, got.err); ss.diffErr == "" {
		ss.diff = &got.d
	}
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

// reviewParts are the words of what a review sent: its event and how many of each, none for
// 0 (openspec/changes/archive/2026-12-23-review-parity design.md 3.4).
func reviewParts(l i18n.Lang, r readmodel.ReviewSent) []string {
	var parts []string
	switch r.Event {
	case readmodel.ReviewApprove:
		parts = append(parts, tSentApprove.In(l))
	case readmodel.ReviewRequestChanges:
		parts = append(parts, tSentRequest.In(l))
	case readmodel.ReviewComment:
		parts = append(parts, tSentComment.In(l))
	}
	if r.Body {
		parts = append(parts, tSentBodyN.F(l, 1))
	}
	if r.Lines > 0 {
		parts = append(parts, tSentLines.N(l, r.Lines, r.Lines))
	}
	if r.Replies > 0 {
		parts = append(parts, tSentReplies.N(l, r.Replies, r.Replies))
	}
	if r.Resolves > 0 {
		parts = append(parts, tSentResolves.F(l, r.Resolves))
	}
	return parts
}

// reviewSentLine is the line said once review r was sent through. What was stacked on the
// pending review has no event (it is chosen on GitHub's Submit), and the threads resolved
// are told apart: those reached at once.
func reviewSentLine(l i18n.Lang, r readmodel.ReviewSent) string {
	if !r.Stacked {
		return tPubReviewedOf.F(l, strings.Join(reviewParts(l, r), tSep.In(l)))
	}
	n := r.Resolves
	r.Event, r.Resolves = "", 0
	what := strings.Join(reviewParts(l, r), tSep.In(l))
	switch {
	case what == "":
		return tPubStacked.In(l)
	case n > 0:
		return tPubStackedRes.F(l, what, n)
	}
	return tPubStackedOf.F(l, what)
}

// opName is an operation's name in the progress (design.md 5.4).
func opName(l i18n.Lang, o readmodel.PublishOp, nth, of int) string {
	switch o.Kind {
	case "create_pr":
		return tOpCreatePR.In(l)
	case "pending_review":
		return tOpPending.In(l)
	case "review_body":
		return tOpBody.In(l)
	case "reply_thread":
		if of > 1 {
			return tOpReplyN.F(l, nth, of)
		}
		return tOpReply.In(l)
	case "comment_pr":
		return tOpCommentPR.In(l)
	case "resolve_thread":
		if of > 1 {
			return tOpResolveN.F(l, nth, of)
		}
		return tOpResolve.In(l)
	case "request_reviews":
		// Who it asks (openspec/changes/archive/2026-12-05-request-reviewers design.md 9.1).
		if len(o.Reviewers) > 0 {
			names := make([]string, 0, len(o.Reviewers))
			for _, n := range o.Reviewers {
				names = append(names, oneLine(n))
			}
			return tOpAskOf.F(l, strings.Join(names, ", "))
		}
		return tOpAsk.In(l)
	case "merge_pr":
		return "merge"
	case "delete_branch":
		return tOpDeleteBranch.In(l)
	case "submit_review":
		// Its event and how many comments (openspec/changes/archive/2026-12-23-review-parity design.md 3.4).
		if parts := reviewParts(l, readmodel.ReviewSent{Event: o.Event, Body: o.HasBody, Lines: o.Lines}); len(parts) > 0 {
			return tOpReviewOf.F(l, strings.Join(parts, tSep.In(l)))
		}
		return tOpReview.In(l)
	case "review_thread":
		if of > 1 {
			return tOpLineN.F(l, nth, of)
		}
		return tOpLine.In(l)
	case "push_branch":
		return "push"
	case "update_pr":
		return tOpEdit.In(l)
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
