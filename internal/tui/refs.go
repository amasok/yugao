package tui

import (
	"strings"

	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
)

// The change's references outside (any keys; #216, openspec/changes/change-refs design.md
// 6.1): the overview shows them on one line under the branches. The screen to change
// them (R) comes in stage 2.

var (
	tRefsLine    = i18n.New("参照 %s", "refs %s")
	tRefsByUser  = i18n.New("%s=%s (あなた)", "%s=%s (you)")
	tRefsCleared = i18n.New("%s なし (あなたが空にした)", "%s none (you cleared it)")
)

// refsOfSummary are the references of s as rows, checked again as the store's reading
// does (review.RefsOf): only a key of its form with a value of its form, or one the user
// cleared, is kept.
func refsOfSummary(s readmodel.ChangeSummary) review.Refs {
	rows := make([]review.Ref, 0, len(s.RefsBy))
	for k, by := range s.RefsBy {
		rows = append(rows, review.Ref{Key: k, Value: s.Refs[k], By: actor.Kind(by)})
	}
	return review.RefsOf(rows)
}

// refsLine is the overview's line of the references, cut to w cells ("" when there are
// none): in the order of the keys, key=value, the user's marked, and the keys the user
// cleared. An agent's are not marked (most are an agent's).
func refsLine(l i18n.Lang, s readmodel.ChangeSummary, w int) string {
	r := refsOfSummary(s)
	if len(r) == 0 {
		return ""
	}
	parts := make([]string, 0, len(r))
	for _, x := range r {
		switch {
		case x.Value == "":
			parts = append(parts, tRefsCleared.F(l, x.Key))
		case x.By == actor.KindUser:
			parts = append(parts, tRefsByUser.F(l, x.Key, x.Value))
		default:
			parts = append(parts, x.Key+"="+x.Value)
		}
	}
	return cut(" "+tRefsLine.F(l, strings.Join(parts, " ・ ")), w)
}
