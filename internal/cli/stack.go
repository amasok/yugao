package cli

import (
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
)

// The lines of a stack without --json (openspec/changes/archive/2026-12-25-stacked-prs design.md 3.3): where
// the change is in it, and what to do next. The words are made here from the kinds: the
// type has none.
var (
	tStackPosGitHub = i18n.New("重なり %d/%d (土台 %s・GitHub の stack)", "stack %d/%d (trunk %s, a GitHub stack)")
	tStackPosLoose  = i18n.New("重なり %d/%d (土台 %s・base でつないだだけのつなぎ目 %d)", "stack %d/%d (trunk %s, %d joined by the base only)")

	tStackAlignBase = i18n.New("次: GitHub で変わった base に合わせる (TUI の概要の b)", "next: align the base GitHub changed (b on the TUI's overview)")
	tStackFixBase   = i18n.New("次: 下の段は merge 済み。GitHub でこの PR の base を変える", "next: the lower layer is merged. Change this pull request's base on GitHub")
	// (The last %s of these three is the command that says how: restackCommand.)
	tStackRestack = i18n.New("次: %d 段目を下の段に積み直す (手順は %s)", "next: stack layer %d again on the one under it (%s says how)")
	// The bottom layer's two reasons are not about a layer under it.
	tStackRestackLanded = i18n.New("次: %d 段目を土台 %s に積み直す (下の段は土台に入りました。手順は %s)", "next: stack layer %d again on the trunk %s (the layer under it went into the trunk; %s says how)")
	tStackRestackTrunk  = i18n.New("次: GitHub で stack を積み直す (土台が進みました。手順は %s)", "next: rebase the stack on GitHub (the trunk went ahead; %s says how)")
	tStackReply         = i18n.NewN("次: 返事を待っている指摘 %d 件に答える", "next: answer the %d comment waiting for an answer", "next: answer the %d comments waiting for an answer")
	tStackPublish       = i18n.New("次: %d 段目の PR を出す", "next: open the pull request of layer %d")
	tStackWaitLower     = i18n.New("次: 下の %d 段目 (#%d) の承認・CI を待つ", "next: wait for the approval and checks of layer %d (#%d) below")
	tStackMerge         = i18n.New("次: merge できる", "next: it can be merged")
	tStackReviewLower   = i18n.New("次: 下の %d 段目 (#%d) から見るのがおすすめ", "next: layer %d (#%d) below is best looked at first")
)

// stackPosition is the line saying where the change is in its stack s.
func stackPosition(l i18n.Lang, s *readmodel.Stack) string {
	if s.GitHub != 0 {
		return tStackPosGitHub.F(l, s.Position, s.Size, oneLine(s.Trunk))
	}
	return tStackPosLoose.F(l, s.Position, s.Size, oneLine(s.Trunk), s.Loose)
}

// restackCommand is the command that shows how the stack s is stacked again (#413), of the
// change it is seen from; run in that change's repository.
func restackCommand(s *readmodel.Stack) string {
	for _, layer := range s.Layers {
		if layer.Here && layer.ChangeID != "" {
			return "yugao review restack " + oneLine(layer.ChangeID)
		}
	}
	return "yugao review restack"
}

// stackNext is the line saying what to do next in the stack s ("" when nothing).
func stackNext(l i18n.Lang, s *readmodel.Stack) string {
	n := s.Next
	switch n.Kind {
	case readmodel.NextAlignBase:
		return tStackAlignBase.In(l)
	case readmodel.NextFixBase:
		return tStackFixBase.In(l)
	case readmodel.NextRestack:
		why := ""
		for _, layer := range s.Layers {
			if layer.Position == n.Layer {
				why = layer.Stale
			}
		}
		switch why {
		case review.StaleLowerLanded:
			return tStackRestackLanded.F(l, n.Layer, oneLine(s.Trunk), restackCommand(s))
		case review.StaleTrunkMoved:
			return tStackRestackTrunk.F(l, restackCommand(s))
		}
		return tStackRestack.F(l, n.Layer, restackCommand(s))
	case readmodel.NextReply:
		return tStackReply.N(l, n.Count, n.Count)
	case readmodel.NextPublish:
		return tStackPublish.F(l, n.Layer)
	case readmodel.NextWaitLower:
		return tStackWaitLower.F(l, n.Layer, n.Number)
	case readmodel.NextMerge:
		return tStackMerge.In(l)
	case readmodel.NextReviewLower:
		return tStackReviewLower.F(l, n.Layer, n.Number)
	}
	return ""
}
