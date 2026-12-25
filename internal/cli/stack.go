package cli

import (
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
)

// The lines of a stack without --json (openspec/changes/stacked-prs design.md 3.3): where
// the change is in it, and what to do next. The words are made here from the kinds: the
// type has none.
var (
	tStackPosGitHub = i18n.New("重なり %d/%d (土台 %s・GitHub の stack)", "stack %d/%d (trunk %s, a GitHub stack)")
	tStackPosLoose  = i18n.New("重なり %d/%d (土台 %s・base でつないだだけのつなぎ目 %d)", "stack %d/%d (trunk %s, %d joined by the base only)")

	tStackAlignBase = i18n.New("次: GitHub で変わった base に合わせる (TUI の概要の b)", "next: align the base GitHub changed (b on the TUI's overview)")
	tStackFixBase   = i18n.New("次: 下の段は merge 済み。GitHub でこの PR の base を変える", "next: the lower layer is merged. Change this pull request's base on GitHub")
	tStackRestack   = i18n.New("次: %d 段目を下の段に積み直す", "next: stack layer %d again on the one under it")
	// The bottom layer's two reasons are not about a layer under it.
	tStackRestackLanded = i18n.New("次: %d 段目を土台 %s に積み直す (下の段は土台に入りました)", "next: stack layer %d again on the trunk %s (the layer under it went into the trunk)")
	tStackRestackTrunk  = i18n.New("次: GitHub で stack を積み直す (土台が進みました)", "next: rebase the stack on GitHub (the trunk went ahead)")
	tStackReply         = i18n.NewN("次: 返事を待っている指摘 %d 件に答える", "next: answer the %d comment waiting for an answer", "next: answer the %d comments waiting for an answer")
	tStackPublish       = i18n.New("次: %d 段目の PR を出す", "next: open the pull request of layer %d")
	tStackWaitLower     = i18n.New("次: 下の %d 段目 (#%d) の承認・CI を待つ", "next: wait for the approval and checks of layer %d (#%d) below")
	tStackMerge         = i18n.New("次: merge できる", "next: it can be merged")
	tStackMergeGitHub   = i18n.New("次: GitHub で merge する (GitHub の stack は yugao からまだ merge できません)",
		"next: merge on GitHub (yugao cannot merge a GitHub stack yet)")
	tStackReviewLower = i18n.New("次: 下の %d 段目 (#%d) から見るのがおすすめ", "next: layer %d (#%d) below is best looked at first")
)

// stackPosition is the line saying where the change is in its stack s.
func stackPosition(l i18n.Lang, s *readmodel.Stack) string {
	if s.GitHub != 0 {
		return tStackPosGitHub.F(l, s.Position, s.Size, oneLine(s.Trunk))
	}
	return tStackPosLoose.F(l, s.Position, s.Size, oneLine(s.Trunk), s.Loose)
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
			return tStackRestackLanded.F(l, n.Layer, oneLine(s.Trunk))
		case review.StaleTrunkMoved:
			return tStackRestackTrunk.In(l)
		}
		return tStackRestack.F(l, n.Layer)
	case readmodel.NextReply:
		return tStackReply.N(l, n.Count, n.Count)
	case readmodel.NextPublish:
		return tStackPublish.F(l, n.Layer)
	case readmodel.NextWaitLower:
		return tStackWaitLower.F(l, n.Layer, n.Number)
	case readmodel.NextMerge:
		if s.GitHub != 0 {
			// Until yugao sends the merge of a GitHub stack itself (stacked-prs 段 8a).
			return tStackMergeGitHub.In(l)
		}
		return tStackMerge.In(l)
	case readmodel.NextReviewLower:
		return tStackReviewLower.F(l, n.Layer, n.Number)
	}
	return ""
}
