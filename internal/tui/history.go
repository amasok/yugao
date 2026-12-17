package tui

// The list of the history's places (gh, R9 in openspec/changes/archive/2026-12-17-tui-redesign design.md 2
// 章): enter goes to one; a place whose change is closed or gone is grey and is not gone to.

import tea "charm.land/bubbletea/v2"

// historyView is gh's list (a view, view.go). cur is the place under the cursor. It is no
// place itself: the history does not record it.
type historyView struct {
	cur int
}

func (*historyView) title(m *Model) string { return tHistoryTitle.F(m.lang, len(m.nav.places)) }

func (*historyView) keys(m *Model) string { return tHistoryKeys.In(m.lang) }

func (*historyView) help(m *Model) []string { return []string{tHistoryHelp.In(m.lang)} }

func (h *historyView) lines(m *Model, w, room int) []string {
	ps := m.nav.places
	if len(ps) == 0 {
		return []string{tHistoryEmpty.In(m.lang)}
	}
	h.cur = max(min(h.cur, len(ps)-1), 0)
	lines := make([]string, 0, len(ps))
	for i := range ps {
		mark := "  "
		if i == m.nav.pos {
			mark = gl().New + " "
		}
		label := m.navLabel(ps[i], false)
		gone := !m.canGo(ps[i])
		if gone {
			label += tHistoryGone.In(m.lang)
		}
		line := cut(" "+mark+label, w-1)
		if gone {
			line = stDim.Render(line)
		}
		lines = append(lines, line)
	}
	off := 0
	return oneLineView(lines, &off, h.cur, room, w-1)
}

func (h *historyView) key(m *Model, s string) tea.Cmd {
	n := len(m.nav.places)
	switch s {
	case "q", "esc":
		m.pop()
	case "j", "down":
		h.cur = min(h.cur+1, max(n-1, 0))
	case "k", "up":
		h.cur = max(h.cur-1, 0)
	case "ctrl+d", "ctrl+u", "ctrl+f", "ctrl+b":
		h.cur = pageMove(h.cur, n, m.room(h.keys(m)), s)
	case "home":
		h.cur = 0
	case "G", "end":
		h.cur = max(n-1, 0)
	case "enter":
		return m.navTo(h.cur)
	}
	return nil
}
