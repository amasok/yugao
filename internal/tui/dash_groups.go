package tui

import (
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
)

// The agents' groups of approvals in the dashboard's section 4 (#213,
// openspec/changes/archive/2026-12-19-approval-groups design-ui.md 1.1): a band for each group (after the
// requests, before the approvals of approval list), the first line of the agent's reason
// under it (dim, 120 characters at most, cut to the width), then its items, whose changes
// are not shown again among the approvals below (readmodel.DashRows). The states here are
// the list's, on the store alone. enter on the band or an item opens the group's screen
// (group.go) in its repository, entered as S enters (dashSendFrom: enterThen); S on an
// item opens its change's confirmation. a, e and x do nothing on them.

var (
	tDashGroupBand  = i18n.New("◆ 組 %s", "◆ group %s")
	tDashGroupNoRow = i18n.New("組の変更が見つかりません (読み直してください)", "none of the group's changes is found (read again)")
)

// dashGroupLines are group band r's lines: the band, then the reason's first line.
func (c *CrossModel) dashGroupLines(r readmodel.DashRow, w int, now time.Time) []string {
	g := r.Group
	if g == nil {
		return []string{" ?"}
	}
	l := c.lang
	s := g.Summary
	parts := []string{tDashGroupBand.F(l, shortGroupID(s.ID))}
	if r.Lane != "" {
		// The group's lane (approval-lane design-ui.md 1.3).
		parts = append(parts, string(r.Lane))
	}
	parts = append(parts, oneLine(s.CreatedBy))
	if a := ago(l, now, s.CreatedAt); a != "" {
		parts = append(parts, a)
	}
	parts = append(parts, tGroupItemsN.N(l, len(g.Items), len(g.Items)))
	if cs := groupCounts(l, g.Items); cs != "" {
		parts = append(parts, cs)
	}
	t := cut(" "+gl().Rule+gl().Rule+" "+strings.Join(parts, tSep.In(l))+" ", w)
	out := []string{stHeader.Render(t + strings.Repeat(gl().Rule, max(w-cellWidth(t), 0)))}
	if line := oneLine(s.ReasonLine); strings.TrimSpace(line) != "" {
		out = append(out, stDim.Render(cut("    "+line, w)))
	}
	return out
}

// dashGroupItemLines is item row r's line: where (the pull request, else the change's
// id), what it sends, its label and its state flush right.
func (c *CrossModel) dashGroupItemLines(r readmodel.DashRow, w int) []string {
	it := r.GroupItem
	if it == nil {
		return []string{" ?"}
	}
	l := c.lang
	where := c.repoLabel(r.Key, r.Repo)
	if r.Number > 0 {
		where += " #" + itoa(r.Number)
	} else {
		where += " " + shortChange(it.ChangeID)
	}
	s := "     " + where + "   " + groupKindWord(l, it.Kind) + " (" + it.Kind + ")"
	if it.Group != "" {
		s += "   " + it.Group
	}
	return []string{spreadCut(s, groupStateWord(l, it.State)+" ", w)}
}

// dashOpenGroup is enter on a group's band or item r: the group's repository entered by
// one of its changes (the item's, else the first found), the group's screen on top.
func (c *CrossModel) dashOpenGroup(r readmodel.DashRow) tea.Cmd {
	if r.Group == nil {
		return nil
	}
	id := r.Group.Summary.ID
	cands := []readmodel.DashRow{}
	if r.Kind == readmodel.DashGroupItem {
		cands = append(cands, r)
	}
	for _, o := range c.dashAll()[readmodel.DashApprovals] {
		if o.Kind == readmodel.DashGroup && o.Key == r.Key && o.Group != nil && o.Group.Summary.ID == id {
			cands = append(cands, o.GroupItems...)
		}
	}
	var under readmodel.DashRow
	found := false
	for _, ir := range cands {
		if u, ok := c.dashRowOf(ir); ok {
			under, found = u, true
			break
		}
	}
	if !found {
		c.setStatus(tDashGroupNoRow.In(c.lang))
		return nil
	}
	c.enterThen = func(m *Model) tea.Cmd { return m.openGroup(id) }
	cmd := c.dashEnterOn(under, tabOverview)
	c.dash.sel[c.dash.sec] = r.ID()
	if cmd == nil {
		c.enterThen = nil
	}
	return cmd
}
