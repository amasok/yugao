package tui

import (
	"strings"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/domain/outbox"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/termsafe"
)

// The words of what was sent, and what is known of the diffs shown on the confirmation
// screens (d).

// diffRead is the diff d of a confirmation screen, read for its diffOf.
type diffRead struct {
	d   readmodel.Diff
	err error
}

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

func check(on bool) string {
	if on {
		return "[✓]"
	}
	return "[ ]"
}

// eventText is the kind of a review in words.
func eventText(l i18n.Lang, e string) string {
	switch e {
	case readmodel.ReviewApprove:
		return tEventApprove.In(l)
	case readmodel.ReviewRequestChanges:
		return tEventRequest.In(l)
	}
	return tEventComment.In(l)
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
	case "publish_stack":
		if o.Layers == 1 {
			return tToSendPublish.In(l)
		}
		return tOpPublishStack.In(l)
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
