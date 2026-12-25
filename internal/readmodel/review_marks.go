package readmodel

import (
	"time"

	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/termsafe"
)

// The words of a review's marks (openspec/changes/archive/2026-12-23-approval-marks design.md 4 章), the same on
// `yugao approval list` and on the TUI's dashboard. They are fixed: no value of the store is
// put in them but the counts.
var (
	tProposedApprove = i18n.New("案: 承認", "proposed: approve")
	tProposedComment = i18n.New("案: コメント", "proposed: comment")
	tProposedChanges = i18n.New("案: 変更の依頼", "proposed: request changes")
	tProposedNone    = i18n.New("案なし", "no proposal")
	TextToAccept     = i18n.New("受け入れ待ち %d", "%d to accept")
	TextReady        = i18n.New("済み %d", "%d ready")
	TextProposalOld  = i18n.New("⚠ 案が古い", "⚠ outdated proposal")
	TextMarkSep      = i18n.New(" ・ ", " · ")
	// TextProposedAt goes right after the kind proposed (when it was put), and TextDraftsAt
	// after the counts (when a draft counted was last changed).
	TextProposedAt    = i18n.New(" (%s)", " (%s)")
	TextDraftsAt      = i18n.New("下書き %s", "drafts %s")
	proposedEventText = map[string]i18n.Text{review.EventApprove: tProposedApprove,
		review.EventComment: tProposedComment, review.EventRequestChanges: tProposedChanges}
)

// ReviewMark is the review of another person's open change as the dashboard marks it
// (openspec/changes/archive/2026-12-23-approval-marks design.md 1, 2 and 7.1 章). Every draft is counted: the
// screen is a person's only.
type ReviewMark struct {
	Event string // the kind proposed ("" for no proposal)
	Old   bool   // the proposal is not of the pull request's head (never with no kind)
	// Waiting and Accepted are the drafts the confirmation screen lists, but the memos: an
	// agent's to accept, and the others.
	Waiting, Accepted int
	Agent             bool          // an agent wrote one of them first
	Mark              string        // the change's (MarkOf)
	Listed            bool          // approval list has its review_pr item
	Head              termsafe.Text // the pull request's branch
	// ProposedAt is when the kind was proposed (zero with no kind: the line says no
	// proposal then), and DraftsAt when one of the drafts counted was last changed, those
	// on threads not handed to an agent too (zero for none;
	// openspec/changes/approval-times design.md 4.2).
	ProposedAt, DraftsAt time.Time
}

// ReviewMarkOf is in as the dashboard's mark, its values checked as approval list's are.
func ReviewMarkOf(in ReviewMarksIn, head string, agent bool, mark string, listed bool) ReviewMark {
	m := reviewMarksOf(in)
	out := ReviewMark{Head: termsafe.VisibleText(head).Clip(256), Event: m.ProposedEvent, Old: m.ProposalOld, Waiting: count(in.Drafts.Waiting),
		Accepted: count(in.Drafts.Accepted), Agent: agent, Mark: mark, Listed: listed}
	if out.Event != "" {
		out.ProposedAt = m.ProposedAt
	}
	if out.Waiting+out.Accepted > 0 && !in.Drafts.UpdatedAt.IsZero() {
		out.DraftsAt = in.Drafts.UpdatedAt.UTC()
	}
	return out
}

// Reviewed reports whether an agent put something in the review not sent yet: a kind or a
// draft (is:reviewed, design.md 3.1).
func (m ReviewMark) Reviewed() bool { return m.Event != "" || m.Agent }

// stuck reports whether the sending is held or failed.
func (m ReviewMark) stuck() bool { return m.Mark == MarkHeld || m.Mark == MarkFailed }

// waits reports whether section 4 has a row of the review: on approval list, with something
// prepared, or its sending held or failed (design.md 1 章).
func (m ReviewMark) waits() bool {
	return m.Listed && (m.Event != "" || m.Waiting > 0 || m.Accepted > 0 || m.stuck())
}

// ProposedText is the kind an agent proposed for a review, in words (no proposal for "" and
// for a value that is no kind).
func ProposedText(l i18n.Lang, event string) string {
	if t, ok := proposedEventText[event]; ok {
		return t.In(l)
	}
	return tProposedNone.In(l)
}
