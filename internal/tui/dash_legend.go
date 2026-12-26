package tui

import (
	"strings"

	"github.com/charmbracelet/x/ansi"

	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
)

// The dashboard's legend of the marks where it does not fit whole (openspec/changes/archive/
// 2026-12-25-stacked-prs design-tui.md 10 章, #413): the short names, then only those of the
// marks the rows have; and ⚠, while a layer shown is to be stacked again or has another base.

var (
	tShortNew          = i18n.New("●新しい", "●new")
	tShortUnreplied    = i18n.New("!自分の番", "!you")
	tShortWaiting      = i18n.New("…相手待ち", "…them")
	tShortDraft        = i18n.New("✎下書き", "✎draft")
	tShortProposal     = i18n.New("◆提案", "◆proposal")
	tShortWatched      = i18n.New("◉見張り中", "◉watched")
	tShortPlan         = i18n.New("◆案", "◆to accept")
	tShortAgentSaid    = i18n.New("●agent の答え", "●answered")
	tShortAgentWaiting = i18n.New("…agent 待ち", "…the agent")
	tShortRestack      = i18n.New("⚠積み直し", "⚠restack")
	tShortBaseMoved    = i18n.New("⚠base の変更", "⚠base changed")
	// tShortBothWarn is ⚠ while rows shown have one and the other.
	tShortBothWarn = i18n.New("⚠積み直し・base", "⚠restack, base")
)

// legendItem is one mark of the short legend.
type legendItem struct {
	mark inkMark
	name i18n.Text
}

// dashLegend is the legend under rows, drawn as the lines shown, in w cells.
func (c *CrossModel) dashLegend(rows []readmodel.DashRow, shown []string, local bool, w int) string {
	l := c.lang
	newMark, planMark := inkMark{gl().New, stNew}, inkMark{gl().Agent, stProposal}
	waiting, watched := inkMark{gl().Waiting, stDim}, inkMark{watchMark, stDim}
	whole, items := tDashLegend, []legendItem{{newMark, tShortNew}, {inkMark{"!", stThread}, tShortUnreplied}, {waiting, tShortWaiting},
		{inkMark{"+", stDim}, tMarkFixed}, {inkMark{"✓", stDim}, tMarkResolved}, {inkMark{gl().Draft, stYou}, tShortDraft},
		{planMark, tShortProposal}, {watched, tShortWatched}}
	if local {
		whole, items = tLocalLegend, []legendItem{{planMark, tShortPlan}, {newMark, tShortAgentSaid}, {waiting, tShortAgentWaiting}, {watched, tShortWatched}}
	}
	warn, warned := legendWarn(rows)
	draw := func(s string, items []legendItem) string {
		marks := make([]inkMark, len(items))
		for i, x := range items {
			marks[i] = x.mark
		}
		return dimLegend(s, marks...)
	}
	s := " " + whole.In(l)
	if warned {
		items = append(items, warn)
		s += "  " + warn.name.In(l)
	}
	if cellWidth(s) <= w {
		return draw(s, items)
	}
	short := func(items []legendItem) string {
		var names []string
		for _, x := range items {
			names = append(names, x.name.In(l))
		}
		return " " + strings.Join(names, " ")
	}
	if s = short(items); cellWidth(s) <= w {
		return draw(s, items)
	}
	drawn := ansi.Strip(strings.Join(shown, "\n"))
	var have []legendItem
	for _, x := range items {
		if x.mark.mark == warn.mark.mark || strings.Contains(drawn, x.mark.mark) {
			have = append(have, x)
		}
	}
	if len(have) == 0 {
		have = items
	}
	return draw(cut(short(have), w), have)
}

// legendWarn is what ⚠ says on rows (warned: one of them, or a layer of its stack, has it).
func legendWarn(rows []readmodel.DashRow) (x legendItem, warned bool) {
	stale, moved := false, false
	for _, r := range rows {
		moved = moved || r.Change != nil && r.Change.BaseMoved != nil
		if r.Stack == nil {
			continue
		}
		for _, l := range r.Stack.Layers {
			if l.Elsewhere {
				continue // drawn faint, without the mark
			}
			stale = stale || l.Stale != ""
			moved = moved || l.BaseMoved
		}
	}
	name := tShortBaseMoved
	switch {
	case stale && moved:
		name = tShortBothWarn
	case stale:
		name = tShortRestack
	}
	return legendItem{inkMark{"⚠", stWarn}, name}, stale || moved
}
