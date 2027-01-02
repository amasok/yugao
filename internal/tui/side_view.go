package tui

// The diff's screen side by side (|, openspec/changes/archive/2027-01-02-side-diff design.md 2, 4 and 6 章): the
// same rows and the same cursor as the one column's, each row drawn on the side it is of.
// side_path.go works out what is level with what, side_gutter.go the lines between the two;
// here are when they are shown, how the rows are put on them, and the keys.

import (
	"fmt"
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
)

const (
	// sideColLeast is the least width of a side: the cursor's mark, the number (4), the
	// range's mark, the sign (2) and 36 of the text.
	sideColLeast = 44
	// sideLeastW is the least width of the diff, its panel's frame (3) in it, for the two.
	sideLeastW = 2*sideColLeast + sideGutter + 3
	// sideTreeW is the least width for the file tree beside them: a quarter of it is the
	// tree's (treeWidth).
	sideTreeW = 127
)

var (
	tSideOn        = i18n.New("左右に並べました ・ h/l で前と後へ ・ | で 1 列に戻す", "side by side · h/l go before and after · | for one column")
	tSideOff       = i18n.New("1 列に戻しました ・ | で左右に並べる", "one column · | for side by side")
	tSideNarrow    = i18n.New("左右に並べるには、あと %d 桁要ります。広げると並びます ・ | でやめる", "side by side needs more cells: %d; shown once widened · | stops it")
	tSideAlone     = i18n.New("片側の行だけのファイルなので、1 列で出します ・ | でやめる", "one column: this file has lines on one side only · | stops it")
	tSideEmpty     = i18n.New("行のあるファイルを左右に並べます ・ | でやめる", "files that show lines are put side by side · | stops it")
	tSideRange     = i18n.New("範囲を選んでいる途中です (esc で範囲をやめてから |)", "a range is being picked (esc drops it, then |)")
	tSideRangeMove = i18n.New("範囲を選んでいる途中です (esc で範囲をやめてから h・l)", "a range is being picked (esc drops it, then h or l)")
	// The lines of the range picked, by the numbers of the side it is on.
	tSidePickedBefore  = i18n.New("%d 行目 (前) を選んでいます", "line %d (before) picked")
	tSidePickedBefores = i18n.New("%d〜%d 行目 (前) を選んでいます", "lines %d-%d (before) picked")
	tSidePickedAfter   = i18n.New("%d 行目 (後) を選んでいます", "line %d (after) picked")
	tSidePickedAfters  = i18n.New("%d〜%d 行目 (後) を選んでいます", "lines %d-%d (after) picked")
	// tSideBetween: where the base's side takes nothing.
	tSideBetween = i18n.New("間に足した行があるので、後 (l) で選びます", "added lines are between them: pick the range on the side after (l)")
	// What an input's title says more of the side its lines were picked on (inputNotes).
	tSideBasePlace = i18n.New("%s ・ 前 (base)", "%s · before (base)")
	tSideSameLine  = i18n.New("%s ・ 前の %d 行と同じ行", "%s · the same as line %d before")
	tSideSameLines = i18n.New("%s ・ 前の %d〜%d 行と同じ行", "%s · the same as lines %d-%d before")
	tSideTree      = i18n.New("左右に並べている間、ファイルの木は幅 127 から出ます (f でファイル一覧)", "side by side, the file tree is shown from a width of 127 (f lists the files)")
	// tSideTreeOn: t where the tree is there already.
	tSideTreeOn = i18n.New("左右に並べている間、幅 127 からはファイルの木をいつも出します", "side by side, the file tree is always shown from a width of 127")
	tSideShort  = i18n.New("左右まであと %d 桁", "side by side: %d more cells")
	tSideAdded  = i18n.New("追加だけ", "added only")
	tSideGone   = i18n.New("削除だけ", "deleted only")
	tKeySides   = i18n.New("h/l 前・後", "h/l before/after")
	tSideUnkept = i18n.New("差分の並べ方を残せません (この TUI の中では効きます): %w", "side by side or one column cannot be kept (it holds in this TUI): %w")
)

// sideChosen reports whether the diff is to be side by side where it can be: one choice for
// every change and every screen of the TUI.
func (m *Model) sideChosen() bool {
	if m.opt.Layout != nil {
		return m.opt.Layout.DiffSide()
	}
	return m.sideBy
}

// diffAreaW is the width the diff is drawn in, its file tree in it: the screen's without the
// conversation's pane.
func (m *Model) diffAreaW() int { return m.diffAreaOf(max(m.width, 20)) }

// diffAreaOf is diffAreaW on a screen of w cells.
func (m *Model) diffAreaOf(w int) int {
	if !m.convPane {
		return w
	}
	for _, v := range slices.Backward(m.stack) {
		switch v.(type) {
		case *tabsView:
			w, _ = besideConvPane(w, 1)
			return w
		case *diffView: // (on its own, it has no pane)
			return w
		}
	}
	return w
}

// sideMissing is how many cells wider the screen must be for the two sides (0: it is wide
// enough). With the pane on the diff's right it takes some of them.
func (m *Model) sideMissing() int {
	w := max(m.width, 20)
	for m.diffAreaOf(w) < sideLeastW {
		w++
	}
	return w - max(m.width, 20)
}

// fileSides are the kinds of lines f's diff has: removed, added, and any at all. It goes by
// the diff read, not by the rows, which w folds.
func fileSides(f *readmodel.DiffFile) (before, after, lines bool) {
	for _, h := range f.Hunks {
		for _, l := range h.Lines {
			lines = true
			before = before || l.Kind != "add"
			after = after || l.Kind != "del"
			if before && after {
				return before, after, lines
			}
		}
	}
	return before, after, lines
}

// foldsLarge reports whether f is shown as one row for its size (rowMaker.notShown).
func (d *diffState) foldsLarge(m *Model, f *readmodel.DiffFile) bool {
	if lineCount(f) <= largeLines || d.open[m.rowsKey(f)] {
		return false
	}
	k := &rowMaker{d: d, m: m, f: f}
	return k.shownCount(m.atLines(m.threadsOf(f).lines)) > largeLines
}

// sideCols is how wide each side is when f is shown side by side (0: in one column).
func (d *diffState) sideCols(m *Model, f *readmodel.DiffFile) int {
	if !m.sideChosen() || m.input != nil || m.diffAreaW() < sideLeastW {
		return 0
	}
	if before, after, _ := fileSides(f); !before || !after || d.foldsLarge(m, f) {
		return 0
	}
	return (m.diffWidth(m.diffAreaW()) - sideGutter) / 2
}

// sideNote is what the title of the diff's panel says of f shown in one column though side
// by side was chosen ("": nothing).
func (m *Model) sideNote(f *readmodel.DiffFile) string {
	before, after, lines := fileSides(f)
	switch {
	case !m.sideChosen() || !lines || m.dview.foldsLarge(m, f):
		return ""
	case !before:
		return tSideAdded.In(m.lang)
	case !after:
		return tSideGone.In(m.lang)
	}
	if n := m.sideMissing(); n > 0 {
		return tSideShort.F(m.lang, n)
	}
	return ""
}

// inSides gives the maker k the columns of a side col cells wide.
func (k *rowMaker) inSides(col int) {
	k.sides = true
	k.col = k.numW + 3
	k.cardW = max(col-2-k.col, 1) // (the cursor's mark before it, a cell free after it)
}

// headLine reports whether r is of the head's lines of a thread outside the hunks (headRows).
func (r row) headLine() bool { return r.kind == rowInfo && strings.Contains(r.block, ":code:") }

// sideRow is r as side_path.go needs it, but for its proposal's number.
func (r row) sideRow() sideRow {
	switch {
	case r.inThread() && r.left:
		return sideRow{on: onLeft, kind: sideCard}
	case r.inThread():
		return sideRow{on: onRight, kind: sideCard}
	case r.headLine():
		return sideRow{on: onRight}
	case r.kind != rowLine || isPair(r.line):
		return sideRow{}
	case r.line.Kind == "del":
		return sideRow{on: onLeft, kind: sideChanged}
	case r.line.Kind == "add":
		return sideRow{on: onRight, kind: sideChanged}
	}
	return sideRow{}
}

// putSides puts the rows side by side, those folded as tall as they are on each side, each
// proposal that waits with a number of its own.
func (d *rowList) putSides() *sides {
	rows := d.rows
	out := make([]sideRow, len(rows))
	prop := 0
	for i, r := range rows {
		out[i] = r.sideRow()
		for side, half := range [2]sideOn{onLeft, onRight} {
			if f := d.foldOn(i, half); f != nil {
				out[i].tall[side] = len(f.parts)
			}
		}
		if !r.prop {
			continue
		}
		if i == 0 || !rows[i-1].prop || rows[i-1].thread != r.thread || rows[i-1].block != r.block {
			prop++
		}
		out[i].prop = prop
	}
	return makeSides(out)
}

// cardHeir is the line of a frame for the cursor that was on id in frames of another width:
// id itself, or the last line its part of the thread has before it.
func (d *rowList) cardHeir(id rowID) rowID {
	if id.kind != rowCard {
		return id
	}
	last := id
	for _, r := range d.rows {
		if r.kind == rowCard && r.thread == id.thread && r.block == id.block && r.nth <= id.nth {
			last.nth = r.nth
		}
	}
	return last
}

// settle puts the cursor on a side its row is on: the one it was on when the row is on both.
// It is called where the rows are made and where a key ends, not where the cursor is moved.
func (d *rowList) settle() {
	if d.sides != nil {
		d.side, _, _ = d.sides.place(d.cursor, d.side)
	}
}

// onSide reports whether row i is on the side the cursor is on (in one column, always).
func (d *rowList) onSide(i int) bool {
	return d.sides == nil || d.sides.rows[i].on.has(d.side)
}

// picked are the lines the cursor, or the range V started, picks: side by side, those of the
// side it is on alone. between: lines added, not on that side, are between them.
func (d *rowList) picked() (lines []readmodel.DiffLine, between bool) {
	d.settle()
	lo, hi := d.cursor, d.cursor
	if d.anchor >= 0 {
		lo, hi = min(d.anchor, d.cursor), max(d.anchor, d.cursor)
	}
	for i := lo; i <= hi; i++ {
		switch r := d.rows[i]; {
		case r.kind != rowLine:
		case d.onSide(i):
			lines = append(lines, r.line)
		default:
			between = between || r.line.Kind == "add"
		}
	}
	return lines, between
}

// addedBetween reports whether the lines picked are on the base's side for the lines added
// between them alone: none of them was removed.
func (d *rowList) addedBetween() bool {
	lines, between := d.picked()
	return between && !slices.ContainsFunc(lines, func(l readmodel.DiffLine) bool { return l.Kind == "del" })
}

// pickedNumbers are the first and the last of the lines picked, by the numbers of side.
func (d *rowList) pickedNumbers(side int) (from, to int) {
	lines, _ := d.picked()
	if len(lines) == 0 {
		return 0, 0
	}
	first, last := lines[0], lines[len(lines)-1]
	if side == sideLeft {
		return first.Old, last.Old
	}
	return first.New, last.New
}

// tellRange says which lines are picked, side by side, unless there is something else to say.
func (d *diffView) tellRange(m *Model) {
	if d.sides == nil || d.anchor < 0 || d.treeFocus || m.status != "" {
		return
	}
	one, more := tSidePickedAfter, tSidePickedAfters
	if d.side == sideLeft {
		one, more = tSidePickedBefore, tSidePickedBefores
	}
	from, to := d.pickedNumbers(d.side)
	if from == to {
		m.setStatus(one.F(m.lang, from))
		return
	}
	m.setStatus(more.F(m.lang, from, to))
}

// inputNotes are what the title of an input on the lines picked, which goes to side (LEFT or
// RIGHT), says more side by side: base puts the base's side to a place that names none, same
// that the lines of the head are those picked before. Asked before the range is dropped.
func (d *diffView) inputNotes(m *Model, side string) (base, same func(string) string) {
	as := func(s string) string { return s }
	base, same = as, as
	if d.sides == nil {
		return base, same
	}
	if side == "LEFT" {
		return func(s string) string { return tSideBasePlace.F(m.lang, s) }, same
	}
	from, to := d.pickedNumbers(sideLeft)
	switch {
	case d.side != sideLeft:
	case from == to:
		same = func(s string) string { return tSideSameLine.F(m.lang, s, from) }
	default:
		same = func(s string) string { return tSideSameLines.F(m.lang, s, from, to) }
	}
	return base, same
}

// shownFrom is the first row of the list on a screen of room lines; side by side, the first
// cell of each side, whatever a question takes of its lines (sideRoom). What is drawn and what
// a takes as seen (readIn) both go by it.
func (d *rowList) shownFrom(room int) [2]int {
	if d.sides != nil {
		left, right := d.sides.tops(d.cursor, d.side, d.sideRoom)
		return [2]int{left, right}
	}
	off := scrollSpan(d.off, d.cursor, d.cursor+1, room, len(d.rows))
	return [2]int{off, off}
}

// shownWhole reports whether the rows from up to end are all on a screen of room lines.
func (d *rowList) shownWhole(from, end, room int) bool {
	tops := d.shownFrom(room)
	if d.sides == nil {
		return from >= tops[0] && end <= tops[0]+room
	}
	for i := from; i < end; i++ {
		if !d.sides.seen(i, tops, room) {
			return false
		}
	}
	return true
}

// seen reports whether row i is whole on a screen of room cells with the sides starting at
// tops, on one side at least.
func (s *sides) seen(i int, tops [2]int, room int) bool {
	for side, top := range tops {
		if c := s.first[side][i]; c >= 0 && c >= top && c+s.rows[i].height(side) <= top+room {
			return true
		}
	}
	return false
}

// walk is the row n cells down (up when n is less than 0) from the cursor on side, at least
// the next one there, stopping at the ends. Up, the row is not farther than n cells, or the
// start of a line folded would leave cells between the two screens not shown on either.
func (s *sides) walk(cursor, side, n int) int {
	side, cell, ok := s.place(cursor, side)
	if !ok || n == 0 {
		return cursor
	}
	cells := s.cells[side]
	to := min(max(cell+n, 0), len(cells)-1)
	if n > 0 {
		to = max(to, min(cell+s.rows[cells[cell].row].height(side), len(cells)-1))
	} else if at := cells[to]; at.part > 0 {
		if next := to - at.part + s.rows[at.row].height(side); next < cell {
			to = next
		}
	}
	return cells[to].row
}

// before is r, a pair shown as one (isPair), with the text of its removed line: the kind, the
// numbers and so what a comment on it goes to are the same.
func (r row) before() row {
	if r.was != nil {
		r.line.Text, r.codeAt = r.was.Text, r.wasAt
	}
	return r
}

// onSide is r as side half draws it: a row on both sides keeps what is of one of them there.
func (r row) onSide(half sideOn) row {
	side := sideLeft
	if half == onRight {
		side = sideRight
	}
	r.half = half
	switch r.kind {
	case rowLine:
		r.ranged, r.rangeShape = r.bars[side].on, r.bars[side].shape
		if half == onLeft {
			r.mark = "" // (a layer's: what the head's line is)
		}
	case rowHunk:
		if f := strings.Fields(r.text); len(f) > 2 { // (hunkText)
			r.text = f[0] + " " + f[1+side]
		}
	}
	return r
}

// sideLead is the number n of a side's line and the cell after it, where a range's bar is. A
// number wider than the side's takes that cell first.
func sideLead(n, numW int) string {
	return fmt.Sprintf("%-*s", numW+1, fmt.Sprintf("%*d", numW, n))
}

// outsideLead is sideLead of the line r outside the hunks, or the mark of the rest of it
// folded in as many cells.
func (r row) outsideLead() string {
	lead := sideLead(r.line.New, r.numW)
	if !r.cont {
		return lead
	}
	w := max(cellWidth(strings.TrimRight(lead, " ")), 1)
	return fitStyled(strings.Repeat(" ", w-1)+gl().Cont, cellWidth(lead))
}

// spansBoth reports whether r, level on both sides, is drawn over the two: a note, a band, or a
// hunk folded.
func (r row) spansBoth() bool { return r.kind == rowInfo || r.kind == rowSpace }

// sideLines are the two sides in w cells and room lines.
func (d *diffView) sideLines(m *Model, g diffDrawing, w, room int) []string {
	s := d.sides
	side, cell, ok := s.place(d.cursor, d.side)
	if !ok {
		return nil
	}
	tops := d.shownFrom(room)
	// The one column starts from here when it comes back: the cursor as high as it is now.
	d.off = d.cursor - (cell - tops[side])
	// (The lines a question hides are still there: the gutter's do not move for it.)
	gutter := s.gutter(tops[sideLeft], tops[sideRight], max(room, d.sideRoom), cell-tops[side])
	blank := strings.Repeat(" ", d.sideCol)
	n := min(max(len(s.cells[sideLeft])-tops[sideLeft], len(s.cells[sideRight])-tops[sideRight]), room)
	out := make([]string, 0, max(n, 0))
	for y := range n {
		at, of := [2]int{-1, -1}, [2]int{}
		for side := range at {
			if c := tops[side] + y; c < len(s.cells[side]) {
				at[side], of[side] = s.cells[side][c].row, s.cells[side][c].part
			}
		}
		if i := at[sideLeft]; i >= 0 && i == at[sideRight] && d.rows[i].spansBoth() && gutter[y] == ([sideGutter]gutterCell{}) {
			out = append(out, fitWidest(d.drawRow(m, g, i, onBoth, w), w))
			continue
		}
		part := [2]string{blank, blank}
		for side, half := range [2]sideOn{onLeft, onRight} {
			if at[side] >= 0 {
				// (No wider on any terminal: a line before would push the one after, a
				// proposal there too, off the screen where it counts as shown.)
				part[side] = fitWidest(fitStyled(d.drawCell(m, g, at[side], of[side], half, d.sideCol), d.sideCol), d.sideCol)
			}
		}
		out = append(out, part[sideLeft]+gutterText(gutter[y])+part[sideRight])
	}
	return out
}

// gutterText is a row of the gutter drawn, in the colours of its blocks.
func gutterText(cells [sideGutter]gutterCell) string {
	var b strings.Builder
	for from := 0; from < len(cells); {
		end, s := from, ""
		for ; end < len(cells) && cells[end].change == cells[from].change; end++ {
			s += cells[end].line.glyph(gl())
		}
		switch cells[from].change {
		case changeAdded:
			s = stAdd.Render(s)
		case changeDeleted:
			s = stDel.Render(s)
		case changeBoth:
			s = stHunk.Render(s)
		}
		b.WriteString(s)
		from = end
	}
	return b.String()
}

// toggleSides is |: one column, or side by side. The cursor stays on its row, and going back
// to one column as high on the screen. What was chosen is kept for the next start.
func (d *diffView) toggleSides(m *Model) tea.Cmd {
	if d.anchor >= 0 {
		m.setStatus(tSideRange.In(m.lang))
		return nil
	}
	if d.sides != nil {
		if side, cell, ok := d.sides.place(d.cursor, d.side); ok {
			d.off = d.cursor - (cell - d.shownFrom(d.shownRows(m))[side])
		}
	}
	on := !m.sideChosen()
	m.sideBy = on
	var keep tea.Cmd
	if layout := m.opt.Layout; layout != nil {
		layout.SetDiffSide(on)
		keep = keepLayout(layout, tSideUnkept)
	}
	d.noteTree(m.treeWidth(m.diffAreaW()))
	d.build(m)
	f, said := m.diffFile(), tSideEmpty.In(m.lang)
	if f != nil {
		before, after, lines := fileSides(f)
		switch {
		case !lines || d.foldsLarge(m, f):
		case !before || !after:
			said = tSideAlone.In(m.lang)
		case d.sides != nil:
			said = tSideOn.In(m.lang)
		default:
			said = tSideNarrow.F(m.lang, m.sideMissing())
		}
	}
	if !on {
		said = tSideOff.In(m.lang)
	}
	m.setStatus(said)
	return keep
}

// crossing is the cursor gone over from a side to the other with h or l: the key back at once
// goes to the very row it came from, which the proportion of a block could miss.
type crossing struct {
	on       bool
	from, to int   // the rows
	fromID   rowID // what they are, should the rows be made again
	toID     rowID
}

// cross puts the cursor on side to, last the crossing just before.
func (d *diffView) cross(to int, last crossing) {
	if len(d.rows) == 0 || len(d.sides.cells[to]) == 0 {
		return
	}
	at := d.sides.across(d.cursor, to)
	if last.on && idOf(d.rows[d.cursor]) == last.toID {
		back := last.from
		if d.cursor != last.to || back >= len(d.rows) || idOf(d.rows[back]) != last.fromID {
			back = d.find(last.fromID)
		}
		if back >= 0 && d.sides.rows[back].on.has(to) {
			at = back
		}
	}
	d.crossed = crossing{on: true, from: d.cursor, to: at, fromID: idOf(d.rows[d.cursor]), toID: idOf(d.rows[at])}
	d.cursor, d.side = at, to
}

// sideKeys is the keys' line items with h/l, which is always there on a line side by side: in
// the place of n/N or p, else before the last of a short line, else for the last that fits.
func (d *diffView) sideKeys(m *Model, items []i18n.Text) []i18n.Text {
	if d.sides == nil || d.treeFocus || d.anchor >= 0 || d.cursor >= len(d.rows) || d.rows[d.cursor].kind != rowLine {
		return items
	}
	if _, ok := m.paneProposal(); ok && m.convPane {
		return items // (the keys that answer it)
	}
	items = slices.Clone(items)
	for i, t := range items {
		if t == tKeyFiles || t == tDiffKeyPreview {
			items[i] = tKeySides
			return items
		}
	}
	most := hintMax - 1 // (? is the last)
	if n := len(items); n < most {
		return slices.Insert(items, max(n-1, 0), tKeySides)
	}
	items[most-1] = tKeySides
	return items[:most]
}
