package tui

import (
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/textfit"
)

// The words of an agent's proposal on the review's confirmation screen (#168,
// openspec/changes/archive/2026-12-15-review-proposal-web-picks design.md 5.1).
var (
	tProposalMark      = i18n.New("[agent の案]", "[agent's proposal]")
	tProposalReason    = i18n.New("%s の理由: %s", "%s's reason: %s")
	tProposalApprove   = i18n.New("⚠ agent は承認を勧めています。承認するなら v で選んでください (%s)", "⚠ the agent recommends approving. To approve, pick it with v (%s)")
	tProposalReasonBy  = i18n.New("理由: %s", "reason: %s")
	tProposalOld       = i18n.New("前の head への agent の案があります (使っていません)", "there is an agent's proposal for an earlier head (not used)")
	tProposalSentAfter = i18n.New("この案のあとに送ったレビューがあります (agent の案は使っていません)", "a review was sent after the agent's proposal (it is not used)")
)

// maxProposalReasonRunes is how much of a proposal's reason the screen shows, on one line.
const maxProposalReasonRunes = 120

// proposalReason is the agent's reason as one line of at most maxProposalReasonRunes
// characters (it went through termsafe when the screen was made).
func proposalReason(v *readmodel.ReviewProposalView) string {
	return textfit.Clip(textfit.OneLine(v.Reason), maxProposalReasonRunes)
}

// sendModeProposed reports whether the screen's way of sending is the agent's proposal.
func sendModeProposed(pv readmodel.ReviewPreview) bool {
	v := pv.Proposal
	return v.Used() && v.SendMode != "" && v.SendMode == pv.SendMode
}

// eventProposed reports whether the screen's kind is the agent's proposal.
func eventProposed(pv readmodel.ReviewPreview) bool {
	v := pv.Proposal
	return v.Used() && v.Event != "" && v.Event == pv.Event
}

// proposalUnder are the lines below the kind's: the agent's APPROVE it did not make the
// first choice, and its reason.
func proposalUnder(pv readmodel.ReviewPreview, l i18n.Lang) (warn, plain []string) {
	v := pv.Proposal
	if !v.Used() {
		return nil, nil
	}
	reason := proposalReason(v)
	// Also when stacking on the pending review: the kind is then picked on GitHub, where
	// the recommendation still matters (as the browser shows it).
	if v.Event == readmodel.ReviewApprove && (pv.Event != readmodel.ReviewApprove || pv.IsPending()) {
		warn = append(warn, tProposalApprove.F(l, v.By))
		if reason != "" {
			plain = append(plain, tProposalReasonBy.F(l, reason))
		}
		return warn, plain
	}
	if reason != "" {
		plain = append(plain, tProposalReason.F(l, v.By, reason))
	}
	return nil, plain
}

// proposalNote is the screen's note of a proposal it did not use, "" when none. The warning
// of an agent's body left out (OldBodyUnused) says the same of an earlier head's proposal.
func proposalNote(pv readmodel.ReviewPreview, l i18n.Lang) string {
	switch v := pv.Proposal; {
	case v == nil, !v.Current && pv.OldBody == readmodel.OldBodyUnused:
		return ""
	case !v.Current:
		return tProposalOld.In(l)
	case v.SentAfter:
		return tProposalSentAfter.In(l)
	}
	return ""
}
