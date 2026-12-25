package tui

import (
	"strings"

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

	// The user's setting approve_proposal (#303, openspec/changes/archive/2026-12-23-approve-proposal design.md 4 章).
	tProposalAsIs     = i18n.New("⚠ agent の案のまま承認します。違うなら v で選び直してください", "⚠ approving as the agent proposed; press v to pick another kind")
	tProposalQuoted   = i18n.New("%s の理由: 「%s」", "%s's reason: \"%s\"")
	tProposalKindBack = i18n.New("agent の案が変わったので、種類をコメントに戻しました", "the agent's proposal changed; the kind is back to Comment")
	tProposalNoRoom   = i18n.New("画面が小さく、agent の案のまま承認することを出しきれないので承認しません。画面を広げるか、v で種類を選んでください",
		"not approved: the screen is too small to show that it is approved as the agent proposed; make it larger, or pick the kind with v")
	tProposalNotTaken = i18n.New("設定 approve_proposal を使っていません: %s", "the approve_proposal setting is not used: %s")
)

// maxAsIsReasonLines is how many lines the reason of an APPROVE sent as proposed takes.
const maxAsIsReasonLines = 3

// maxProposalReasonRunes is how much of a proposal's reason the screen shows, on one line.
const maxProposalReasonRunes = 120

// proposalReason is the agent's reason as one line of at most maxProposalReasonRunes
// characters (it went through termsafe when the screen was made).
func proposalReason(v *readmodel.ReviewProposalView) string {
	return textfit.Clip(textfit.OneLine(v.Reason.String()), maxProposalReasonRunes)
}

// sendModeProposed reports whether the screen's way of sending is the agent's proposal.
func sendModeProposed(pv readmodel.ReviewPreview) bool {
	v := pv.Proposal
	return v.Used() && v.SendMode != "" && v.SendMode == pv.SendMode
}

// eventProposed reports whether the screen's kind is the agent's proposal: an APPROVE only
// while the user has not picked it.
func eventProposed(pv readmodel.ReviewPreview) bool {
	v := pv.Proposal
	return v.Used() && v.Event != "" && v.Event == pv.Event && (v.Event != readmodel.ReviewApprove || pv.FromProposal)
}

// asIsReason is the reason of an APPROVE sent as proposed, in at most n lines of w cells:
// between marks and after its writer, the lines after the first with a bar, so that it does
// not read as yugao's words.
func asIsReason(l i18n.Lang, v *readmodel.ReviewProposalView, w, n int) []string {
	reason := v.ReasonToQuote()
	if reason == "" || n <= 0 {
		return nil
	}
	bar := gl().Sep + " "
	w = max(w-cellWidth(bar), 1)
	s := tProposalQuoted.F(l, oneLine(v.By), reason)
	lines := strings.Split(wrapCells(s, w), "\n")
	if cellWidth(lines[0]) < w/2 {
		// Words without spaces (Japanese): broken anywhere, not after the writer.
		lines = strings.Split(hardwrapCells(s, w, true), "\n")
	}
	if len(lines) > n {
		lines = append(lines[:n-1], cut(strings.Join(lines[n-1:], " "), w))
	}
	for i := 1; i < len(lines); i++ {
		lines[i] = stDim.Render(bar) + lines[i]
	}
	return lines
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
		if pv.ApproveProposalRefused != "" {
			plain = append(plain, tProposalNotTaken.F(l, pv.ApproveProposalRefused))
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
