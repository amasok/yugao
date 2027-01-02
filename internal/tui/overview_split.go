package tui

import (
	tea "charm.land/bubbletea/v2"

	"github.com/amasok/yugao/internal/i18n"
)

// The two columns of the overview (openspec/changes/archive/2026-12-23-overview-split design.md 1・2 章): how
// wide the left is, kept by Options.Layout for every change, and one of them shown alone.

var (
	tOvSplit      = i18n.New("説明 %d%% ・ 右 %d%% (= で元に戻す)", "description %d%%, right %d%% (= resets)")
	tOvSplitEnd   = i18n.New("これ以上は動かせません", "it cannot be moved further")
	tOvSplitAlone = i18n.New("z で両方に戻すと動かせます", "press z to show both, then move it")
	tOvSplitFlat  = i18n.New("この幅では縦に並べています。割合は端末の幅を広げると変えられます",
		"one column at this width; widen the terminal to move the split")
	tOvSplitUnkept = i18n.New("幅を残せません (この TUI の中では効きます): %w", "the width cannot be kept (it holds in this TUI): %w")
	tOvLeftAlone   = i18n.New(" 説明だけを表示中 ・ z で右だけ", " the description only (z: the right only)")
	tOvRightAlone  = i18n.New(" 右だけを表示中 ・ z で両方", " the right only (z: both)")
)

// The left's part of the width, in percent.
const (
	splitDefault = 40 // (the right has the longer lines: it is the wider)
	splitMin     = 20
	splitMax     = 80
	splitStep    = 5
	splitCells   = 30 // the narrowest either column gets
)

// ovSide is which of the overview's columns are shown.
type ovSide int

const (
	ovBoth ovSide = iota
	ovLeft
	ovRight
	ovSides // how many
)

// memoryLayout is the Layout of a screen given none: nothing is kept.
type memoryLayout struct {
	left int
	side bool
}

func (l *memoryLayout) OverviewLeft() int       { return l.left }
func (l *memoryLayout) SetOverviewLeft(pct int) { l.left = pct }
func (l *memoryLayout) DiffSide() bool          { return l.side }
func (l *memoryLayout) SetDiffSide(on bool)     { l.side = on }
func (l *memoryLayout) Save() error             { return nil }

// splitWidths are the columns' cells with the left at pct of w, a line between them.
func splitWidths(w, pct int) (left, right int) {
	left = w * pct / 100
	return left, w - left - 1
}

// splitFits reports whether the left may be at pct of w.
func splitFits(w, pct int) bool {
	l, r := splitWidths(w, pct)
	return pct >= splitMin && pct <= splitMax && l >= splitCells && r >= splitCells
}

// splitAt is the part the left is drawn at in w cells (navWide or more): the one kept, or
// the nearest to it both columns have room at.
func (m *Model) splitAt(w int) int {
	pct := splitDefault
	if m.opt.Layout != nil {
		pct = m.opt.Layout.OverviewLeft()
	}
	for pct < splitDefault && !splitFits(w, pct) {
		pct += splitStep
	}
	for pct > splitDefault && !splitFits(w, pct) {
		pct -= splitStep
	}
	return pct
}

// overviewWidth is how many cells the overview's lines have on the screen (inPanel's).
func (m *Model) overviewWidth(o *overviewView) int {
	w, room := max(m.width, 20), m.frameRoom(o.keys(m))
	if _, ok := m.top().(*tabsView); ok {
		room = m.tabRoom(room)
	}
	if w < panelLeastW || room < panelLeastH {
		return w
	}
	return panelInner(w)
}

// splitKept is the place the overview was at when its split moved: the scroll, and whether
// the selected row was on the screen.
type splitKept struct {
	off int
	row bool
}

// keepPlace puts the overview, just laid out, back at the place its split moved from. The
// Markdown is raw at a new width until it is drawn, and longer or shorter then: every layout
// until that one starts from the same place.
func (o *overviewView) keepPlace(m *Model) {
	if o.kept == nil {
		return
	}
	o.off = o.kept.off
	if o.kept.row {
		o.selMoved, o.selOn = true, true // the row selected stays in sight
	}
	if len(m.md.want) == 0 && !m.md.busy {
		o.kept = nil
	}
}

// layoutMsg is the end of a write of the layout that failed: unkept says what is not kept.
type layoutMsg struct {
	unkept i18n.Text
	err    error
}

func (msg layoutMsg) apply(m *Model) tea.Cmd {
	m.setErr(i18n.Errorf(msg.unkept, msg.err))
	return nil
}

// keepLayout writes what was set in layout behind the screen.
func keepLayout(layout Layout, unkept i18n.Text) tea.Cmd {
	return func() tea.Msg {
		if err := layout.Save(); err != nil {
			return layoutMsg{unkept, err}
		}
		return nil
	}
}

// splitKey handles <, >, = and z on the overview.
func (o *overviewView) splitKey(m *Model, s string) tea.Cmd {
	w := m.overviewWidth(o)
	switch {
	case w < navWide:
		m.setStatus(tOvSplitFlat.In(m.lang))
		return nil
	case s == "z":
		o.side = (o.side + 1) % ovSides
		o.off, o.selMoved = 0, false
		return nil
	case o.side != ovBoth:
		m.setStatus(tOvSplitAlone.In(m.lang))
		return nil
	}
	if m.opt.Layout == nil {
		m.opt.Layout = &memoryLayout{left: splitDefault, side: m.sideBy}
	}
	layout, now, to := m.opt.Layout, m.splitAt(w), splitDefault
	switch s {
	case "<":
		to = now - splitStep
	case ">":
		to = now + splitStep
	}
	if !splitFits(w, to) {
		m.setStatus(tOvSplitEnd.In(m.lang))
		return nil
	}
	if s != "=" { // (the split as it was at first says so by itself)
		m.setStatus(tOvSplit.F(m.lang, to, 100-to))
	}
	if to == layout.OverviewLeft() {
		return nil
	}
	if o.kept == nil {
		o.kept = &splitKept{off: o.off, row: m.ov != nil && o.onScreen(o.sel) && (o.selOn || !isTheirs(m.ov.BoardItem))}
	}
	layout.SetOverviewLeft(to)
	return keepLayout(layout, tOvSplitUnkept)
}

// overviewAlone are the overview's lines, w cells wide, with one of its columns shown
// alone: which one, then what is wrong (it is in the right column, which is not shown) and
// the left, or the right.
func (m *Model) overviewAlone(side ovSide, w int) []string {
	if side == ovRight {
		return append([]string{stDim.Render(cut(tOvRightAlone.In(m.lang), w))}, m.rightColumn(w)...)
	}
	out := []string{stDim.Render(cut(tOvLeftAlone.In(m.lang), w))}
	return append(append(out, reflow(m.troubleLines(reflowWidth), w)...), m.overviewLeft(w)...)
}

// troubleLines are the lines of the right column that are not to be missed: another
// person's new push, an approval held or failed, and git that cannot be read.
func (m *Model) troubleLines(w int) []string {
	var out []string
	if isTheirs(m.ov.BoardItem) {
		out = append(out, m.newPushLine(w)...)
	}
	if m.stuck() {
		out = append(out, m.overviewOutbox(w)...)
	}
	return append(out, m.gitErrLine(w)...)
}

// newPushLine says that another person's pull request has a push not fetched (none: nil).
func (m *Model) newPushLine(w int) []string {
	if p := m.ov.PR; p == nil || !p.FetchNeeded {
		return nil
	}
	return []string{stWarn.Render(cut(tTheirsNewPush.In(m.lang), w))}
}

// gitErrLine says why git cannot be read (none: nil).
func (m *Model) gitErrLine(w int) []string {
	if m.gitErr == "" {
		return nil
	}
	return []string{stErr.Render(cut(tOvGitErr.F(m.lang, m.gitErr), w))}
}

// rightColumn is the overview's right column folded to w cells.
func (m *Model) rightColumn(w int) []string {
	// The change's stack first, made at the width it has (overview_stack.go).
	if !beforePR(m.ov) {
		return append(m.ovStackLines(w, true), reflow(m.overviewRight(reflowWidth), w)...)
	}
	// The columns of the commits and of the review are made at the width they have.
	right := append(m.ovStackLines(w, true), reflow(m.overviewSent(reflowWidth), w)...)
	right = append(right, m.commitLines(w, true)...)
	right = append(right, m.reviewStatusLines(w, m.opt.Now())...)
	return append(right, reflow(append(m.askBox(reflowWidth, m.opt.Now()), m.filesAndThreads(reflowWidth)...), w)...)
}
