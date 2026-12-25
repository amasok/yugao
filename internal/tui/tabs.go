package tui

// The review screen's tabs (openspec/changes/archive/2026-12-17-tui-redesign design-review.md 1 章): one view on
// the stack, which shows the view of its tab. Changing the tab does not grow the stack; the
// history (nav.go) records it, as the place on show changes. The overview's tab shows the
// Model's oview, the diff's its dview; the comments', openspec's and agent's are grey until
// they have their content (tasks.md stages 4, 5 and 9).

import (
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/amasok/yugao/internal/i18n"
)

// tabKind is a tab of the review screen, in the order of their keys 1 to 5.
type tabKind int

const (
	tabOverview tabKind = iota
	tabComments
	tabDiff
	tabSpec
	tabAgent
	tabCount
)

// tabNames are the tabs' headings, and tabShort the short ones of a width under 100.
var (
	tabNames = [tabCount]i18n.Text{tTabOverview, tTabComments, tTabDiff, tTabSpec, tTabAgent}
	tabShort = [tabCount]i18n.Text{tTabOverviewShort, tTabCommentsShort, tTabDiffShort, tTabSpecShort, tTabAgentShort}
)

// tabOpen reports whether tab k has its content: the others are not gone to. The openspec
// tab opens even when grey (no change found: it says so, design-review.md 7.2).
func tabOpen(k tabKind) bool {
	return k >= tabOverview && k < tabCount
}

// tabGrey reports whether tab k is drawn grey: one with no content yet, and openspec when
// no change was found.
func (m *Model) tabGrey(k tabKind) bool {
	if k == tabSpec {
		return m.specFound() <= 0
	}
	return !tabOpen(k)
}

// tabsView is the review screen (a view, an mdView, an underView and an agentView, view.go):
// the tab on show and the views of the tabs.
type tabsView struct {
	cur   tabKind
	ov    *overviewView
	com   *commentsTab
	diff  *diffView
	spec  *openspecTab
	agent *agentTab
}

// newTabs is the open change's review screen on tab cur.
func (m *Model) newTabs(cur tabKind) *tabsView {
	return &tabsView{cur: cur, ov: m.oview, com: &commentsTab{}, diff: m.dview, spec: &openspecTab{}, agent: &agentTab{}}
}

// inner is the view of the tab on show.
func (t *tabsView) inner() view {
	switch t.cur {
	case tabDiff:
		return t.diff
	case tabComments:
		return t.com
	case tabSpec:
		return t.spec
	case tabAgent:
		return t.agent
	}
	return t.ov
}

func (*tabsView) asksAgent() {}

func (t *tabsView) title(m *Model) string { return t.inner().title(m) }

func (t *tabsView) keys(m *Model) string { return t.inner().keys(m) }

func (t *tabsView) help(m *Model) []string {
	return append([]string{tTabsHelp.In(m.lang), tTabsHelpCopy.In(m.lang), tTabsHelpStack.In(m.lang)}, t.inner().help(m)...)
}

// tabsHead is how many lines the tabs' heading takes above the tab's view; a layer of a
// stack has one more, the line of where it is (stackPosLine).
const tabsHead = 2

// tabRoom is how many of a screen's room lines the tab's view has under the heading.
func (m *Model) tabRoom(room int) int {
	head := tabsHead
	if m.stackShown() != nil {
		head++
	}
	return max(room-head, 1)
}

// roomInTab is room for a view that may be a tab's: inside the panel under the tabs'
// heading when the review screen is on show (tabsView.lines, #270).
func (m *Model) roomInTab(keys string) int {
	if _, ok := m.top().(*tabsView); ok {
		return panelRoom(max(m.width, 20), m.tabRoom(m.frameRoom(keys)))
	}
	return m.room(keys)
}

func (t *tabsView) lines(m *Model, w, room int) []string {
	room = m.tabRoom(room)
	switch t.cur {
	case tabDiff:
		if m.convPane {
			return append(t.bar(m, w), m.withConvPane(t.diff, w, room)...)
		}
	case tabOverview, tabSpec, tabAgent:
		// The tab's view in a panel titled with the tab's name (#209); the diff and the
		// comments draw their panels themselves.
		return append(t.bar(m, w), inPanel(tabNames[t.cur].In(m.lang), w, room, true, func(w, room int) []string {
			return t.inner().lines(m, w, room)
		})...)
	}
	return append(t.bar(m, w), t.inner().lines(m, w, room)...)
}

// under is the diff's rows kept in sight under the input (none on the overview's tab).
func (t *tabsView) under(m *Model, w, room int) []string {
	if u, ok := t.inner().(underView); ok {
		return u.under(m, w, room)
	}
	return nil
}

// showsMD: the tab's view draws Markdown, and with the input open only the one kept in
// sight under it (as Model.showsMD asks of the screen on show).
func (t *tabsView) showsMD(m *Model) bool {
	in := t.inner()
	if m.input != nil {
		if _, ok := in.(underView); !ok {
			return false
		}
	}
	if v, ok := in.(mdView); ok {
		return v.showsMD(m)
	}
	return false
}

// hidesMD: as the tab's view says (the agent's tab takes no m, the openspec's shows files).
func (t *tabsView) hidesMD(m *Model) bool {
	v, ok := t.inner().(hidesView)
	return ok && v.hidesMD(m)
}

func (t *tabsView) key(m *Model, s string) tea.Cmd {
	switch s {
	case "1", "2", "3", "4", "5":
		return t.switchTo(m, tabKind(s[0]-'1'))
	case "gt":
		return t.step(m, 1)
	case "gT":
		return t.step(m, -1)
	case "J":
		// The layer under and over in the change's stack, on this tab (overview_stack.go).
		return t.stackStep(m, -1)
	case "K":
		return t.stackStep(m, 1)
	case "y", "Y":
		// The change's pull request copied, on every tab (copyref.go). The confirmations
		// and the input took y before the screen's keys (Model.key).
		return m.copyKey(s == "Y")
	case "S", "M":
		if m.ov == nil || m.ov.State != "published" && !isTheirs(m.ov.BoardItem) {
			break // (the overview says why there is nothing)
		}
		if cmd, ok := m.sendKey(s, t.sendRow(m)); ok {
			return cmd
		}
	}
	return t.inner().key(m, s)
}

// sendRow is the row of what to send S opens on: the thread under the cursor ("": none).
func (t *tabsView) sendRow(m *Model) string {
	id := ""
	switch t.cur {
	case tabComments:
		if th := t.com.selected(m); th != nil {
			id = th.ID
		}
	case tabDiff:
		if d := t.diff; d.fromSend == nil && d.cursor >= 0 && d.cursor < len(d.rows) && d.rows[d.cursor].inThread() {
			id = d.rows[d.cursor].thread
		}
	}
	if id == "" {
		return ""
	}
	return sendThreadKey + id
}

// switchTo shows tab k: a grey one is not gone to. The diff is read when its tab opens (as
// d did).
func (t *tabsView) switchTo(m *Model, k tabKind) tea.Cmd {
	if !tabOpen(k) {
		m.setStatus(tTabLater.In(m.lang))
		return nil
	}
	if k == t.cur {
		return nil
	}
	t.cur = k
	m.dview.treeFocus = false // the diff's tab comes back with the keys on its lines (#205)
	switch k {
	case tabDiff:
		return tea.Batch(m.loadGit(false), m.loadRange(false))
	case tabSpec:
		return m.loadSpec()
	case tabAgent:
		return m.loadConv()
	}
	return nil
}

// step goes to the next tab with content in the direction dir, round: a grey one (openspec
// with no change found) is passed over, as 4 still opens it.
func (t *tabsView) step(m *Model, dir int) tea.Cmd {
	k := t.cur
	for range tabCount {
		k = (k + tabKind(dir) + tabCount) % tabCount
		if tabOpen(k) && (!m.tabGrey(k) || k == t.cur) {
			return t.switchTo(m, k)
		}
	}
	return nil
}

// tabCounts are the numbers by the headings (-1: none): the comments' are the threads and
// the comments on no line, the diff's its files (design-review.md 1 章).
func (m *Model) tabCounts() [tabCount]int {
	c := [tabCount]int{-1, -1, -1, -1, -1}
	if m.ov != nil {
		c[tabComments] = len(m.ov.Threads)
	}
	if m.diff != nil {
		c[tabDiff] = len(m.diff.Files)
	}
	c[tabSpec] = m.specFound()
	if m.convHere() {
		// Those to accept, as the overview's and the dashboard's ◆ count them.
		c[tabAgent] = 0
		for _, p := range m.proposals() {
			if p.Proposal == "waiting" {
				c[tabAgent]++
			}
		}
	}
	return c
}

// bar is the tabs' heading and the rule under it: each tab a pill, the one on show on the
// accent's ground (reversed with NO_COLOR), the grey tabs dim; under a width of 100 the
// short headings.
func (t *tabsView) bar(m *Model, w int) []string {
	wide := w >= navWide
	hints := []string{tTabsHintTiny.In(m.lang)}
	if wide {
		hint := tTabsHint.In(m.lang)
		hints = []string{hint}
		if s := m.seenHead; s.change == m.changeID && s.oid != "" && m.ov != nil && s.oid != m.ov.HeadOID {
			// The head the user saw last, when it has moved since (design-review.md 3.3).
			hints = []string{tSeenBefore.F(m.lang, shortOID(s.oid)) + "  " + hint, hint}
		}
	}
	left, right := t.pills(m, wide), stDim.Render(hints[0])
	if labels, warn := m.toSendLabels(); len(labels) > 0 {
		// How much there is to send, the room for it made in this order: no hint, the short
		// headings, the short number (openspec/changes/send-all design-entry.md 2 章).
		short := t.pills(m, false)
		type try struct{ left, n, hint string }
		var tries []try
		for _, h := range hints {
			tries = append(tries, try{left, labels[0], "  " + h})
		}
		tries = append(tries, try{left, labels[0], ""})
		for _, n := range labels {
			tries = append(tries, try{short, n, ""})
		}
		for i, x := range tries {
			if cellWidth(x.left)+2+cellWidth(x.n)+cellWidth(x.hint) > w-1 && i < len(tries)-1 {
				continue
			}
			left, right = x.left, x.n+stDim.Render(x.hint)
			if warn {
				right = stWarn.Render(x.n) + stDim.Render(x.hint)
			}
			break
		}
	}
	out := []string{spread(left, right, w-1)}
	if pos := m.stackPosLine(w); pos != "" {
		out = append(out, pos)
	}
	return append(out, rule("", w-1))
}

// pills are the tabs, each a pill; wide: with their whole headings.
func (t *tabsView) pills(m *Model, wide bool) string {
	counts := m.tabCounts()
	var parts []string
	for k := range tabCount {
		var label string
		if wide {
			label = itoa(int(k)+1) + " " + tabNames[k].In(m.lang)
			if counts[k] >= 0 {
				label += " " + itoa(counts[k])
			}
		} else {
			label = itoa(int(k)+1) + tabShort[k].In(m.lang)
			if counts[k] >= 0 {
				label += itoa(counts[k])
			}
		}
		// Each tab a pill (#209): the one on show on the accent's ground, the grey ones
		// dim.
		label = " " + label + " "
		switch {
		case k == t.cur:
			label = th().pillOn.Render(label)
		case m.tabGrey(k):
			label = th().pillOff.Render(label)
		}
		parts = append(parts, label)
	}
	sep := ""
	if wide {
		sep = " "
	}
	return strings.Join(parts, sep)
}
