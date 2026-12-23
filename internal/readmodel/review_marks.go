package readmodel

import (
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/i18n"
)

// The words of a review's marks (openspec/changes/approval-marks design.md 4 章), the same on
// `yugao approval list` and on the TUI's dashboard. They are fixed: no value of the store is
// put in them but the counts.
var (
	tProposedApprove  = i18n.New("案: 承認", "proposed: approve")
	tProposedComment  = i18n.New("案: コメント", "proposed: comment")
	tProposedChanges  = i18n.New("案: 変更の依頼", "proposed: request changes")
	tProposedNone     = i18n.New("案なし", "no proposal")
	TextToAccept      = i18n.New("受け入れ待ち %d", "%d to accept")
	TextReady         = i18n.New("済み %d", "%d ready")
	TextProposalOld   = i18n.New("⚠ 案が古い", "⚠ outdated proposal")
	TextMarkSep       = i18n.New(" ・ ", " · ")
	proposedEventText = map[string]i18n.Text{review.EventApprove: tProposedApprove,
		review.EventComment: tProposedComment, review.EventRequestChanges: tProposedChanges}
)

// ProposedText is the kind an agent proposed for a review, in words (no proposal for "" and
// for a value that is no kind).
func ProposedText(l i18n.Lang, event string) string {
	if t, ok := proposedEventText[event]; ok {
		return t.In(l)
	}
	return tProposedNone.In(l)
}
