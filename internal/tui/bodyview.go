package tui

import (
	"fmt"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/amasok/yugao/internal/domain/anchor"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
)

// The title and body's screen (#253, openspec/changes/archive/2026-12-23-body-threads design-screens.md 1・2 章):
// one's own change's title and body as they are now, raw and by their lines, with the threads
// of talk about them framed under the lines they are on, as the diff frames its own
// (threadCard). It is put on the screen it is opened from, and esc goes back there.

// bodyNarrow is the width under which the numbers and the frames are put in less, as the
// diff's.
const bodyNarrow = 60

// bodyView is the screen (a view, a rowsView and an mdView, view.go).
type bodyView struct {
	rowList
	// base is the digest of the texts the rows were made of: a range started on others is
	// dropped, as its lines may be other ones now.
	base string
	// texts are those the rows were made of: the cursor follows its line to the next ones.
	texts review.BodyTexts
	// frame is the cells before the cursor's mark on a thread's rows.
	frame int
}

func newBodyView() *bodyView { return &bodyView{rowList: rowList{anchor: -1}} }

// openBody opens the title and body's screen on thread id, opened, or ("") on the first
// thread not resolved, else on the title.
func (m *Model) openBody(id string) {
	b := newBodyView()
	if id != "" {
		m.dview.setOpen(m, id, true)
	}
	m.pushView(b)
	b.build(m)
	for i, r := range b.rows {
		if r.kind != rowThread {
			continue
		}
		if th := m.findThread(r.thread); r.thread == id || id == "" && th != nil && th.State != "resolved" {
			b.cursor = i
			// Its frames in sight, not its heading alone.
			b.off = scrollSpan(0, i, max(b.lastCard(r.thread), i)+1, b.shownRows(m), len(b.rows))
			return
		}
	}
}

// bodyThreads are how many threads on the title and body are not resolved, and how many
// proposals of the agents wait on them (on a resolved one too: it can still be accepted).
func (m *Model) bodyThreads() (unresolved, waiting int) {
	if m.ov == nil {
		return 0, 0
	}
	for _, th := range m.ov.Threads {
		if th.About == nil {
			continue
		}
		if th.State != "resolved" {
			unresolved++
		}
		for _, p := range threadProposals(th) {
			if p.Proposal == "waiting" {
				waiting++
			}
		}
	}
	return unresolved, waiting
}

// aboutWhere is where a thread about the title or the body is, in words.
func aboutWhere(l i18n.Lang, a *readmodel.ThreadAbout) string {
	switch {
	case a.Part == string(review.PartTitle):
		return tBodyAtTitle.In(l)
	case a.Changed:
		return tBodyAtChanged.In(l)
	case a.Line <= 0:
		return tBodyAtBody.In(l)
	case a.StartLine > 0 && a.StartLine != a.Line:
		return tBodyAtLines.F(l, a.StartLine, a.Line)
	}
	return tBodyAtLine.F(l, a.Line)
}

func (b *bodyView) list() *rowList { return &b.rowList }

func (*bodyView) help(m *Model) []string { return helpOf(m, tBodyHelp) }

// showsMD: the threads' frames draw their words as Markdown (the title and body stay raw).
func (b *bodyView) showsMD(m *Model) bool {
	b.build(m)
	return b.cards
}

// title is the change's branches, whose texts these are and the threads not resolved: with
// little room the branches go first, then whose they are.
func (b *bodyView) title(m *Model) string {
	l := m.lang
	head := tPlaceBody.In(l)
	if m.ov == nil {
		return head
	}
	sep := tSep.In(l)
	unresolved, waiting := m.bodyThreads()
	threads := tBodyUnresolved.F(l, unresolved)
	if waiting > 0 {
		threads = tBodyUnresolvedProp.F(l, unresolved, gl().Agent, waiting)
	}
	named := head + " " + gl().Rule + " " + oneLine(m.ov.Head) + " " + gl().RightArrow + " " + oneLine(m.ov.Base)
	room := max(m.width, 20)
	if c := m.opt.Crumb; c != "" {
		room -= cellWidth(c) + 1
	}
	out := ""
	for _, s := range []string{named + sep + b.whose(m) + sep + threads, head + sep + b.whose(m) + sep + threads, head + sep + threads} {
		if out = s; cellWidth(s) <= room {
			break
		}
	}
	return out
}

// whose is what the texts shown are: the draft of the pull request to be, the rewrite
// proposed, or GitHub's.
func (*bodyView) whose(m *Model) string {
	l := m.lang
	switch {
	case m.ov.State == string(review.StateClosed):
		return tListClosed.In(l)
	case beforePR(m.ov):
		return tOvBeforePR.In(l)
	case m.ov.PREdit != nil:
		return tBodyAfterPR.In(l) + tSep.In(l) + tBodyOfEdit.In(l)
	}
	return tBodyAfterPR.In(l) + tSep.In(l) + tBodyOfGitHub.In(l)
}

// keys are the most used of where the cursor is: on a thread with a rewrite waiting, a, e
// and x first.
func (b *bodyView) keys(m *Model) string {
	b.build(m)
	var items []i18n.Text
	next := func() {
		if m.hasBodyThread() {
			items = append(items, tBodyKeyNext)
		}
	}
	if b.anchor >= 0 {
		return hintJoin(m.lang, tKeyWiden, tBodyKeyRange, tKeyCancel)
	}
	r, ok := b.at()
	switch {
	case !ok:
	case r.inThread():
		th := m.findThread(r.thread)
		if th == nil {
			break
		}
		if !m.dview.threadOpen(m, *th) {
			return hintJoin(m.lang, tKeyUnfold, tKeyReadAll, tKeyThreads)
		}
		if waitingProposal(*th) {
			return hintJoin(m.lang, m.threadHints(*th)...)
		}
		items = append(items, tKeyTalk)
		if canResolve(*th) {
			x := tKeyResolveX
			if th.State == "resolved" {
				x = tKeyReopenX
			}
			items = append(items, x)
		}
		items = append(items, tKeyFold, tKeyReadAll, tKeyThreads)
	case r.line.New == 0:
		if m.canBodyThread() {
			items = append(items, tBodyKeyTitle)
		}
		next()
	default:
		if m.canBodyThread() {
			items = append(items, tBodyKeyLine, tKeyRange)
		}
		next()
	}
	return hintJoin(m.lang, items...)
}

// hasBodyThread reports whether the title or the body has a thread, resolved or not.
func (m *Model) hasBodyThread() bool {
	if m.ov != nil {
		for _, th := range m.ov.Threads {
			if th.About != nil {
				return true
			}
		}
	}
	return false
}

// at is the row under the cursor (false: none).
func (b *bodyView) at() (row, bool) {
	if b.cursor < 0 || b.cursor >= len(b.rows) {
		return row{}, false
	}
	return b.rows[b.cursor], true
}

// build makes the rows when what they show changed: the title, the threads on it, the
// heading of the body and its lines, each with its threads under it. The cursor stays on
// what it was on; a range is dropped when the texts are others.
func (b *bodyView) build(m *Model) {
	if m.ov == nil {
		b.rows, b.built, b.cards, b.mdJobs = nil, "", false, nil
		return
	}
	w := max(m.width, 20)
	mdGen := -1 // (every frame drawn: a drawing of another screen ending changes nothing)
	if len(b.mdJobs) > 0 {
		mdGen = m.md.gen
	}
	key := fmt.Sprintf("%s/%d/%d/%s/%v", m.changeID, w, mdGen, m.cardsKey(), clustersWhole.Load())
	if key == b.built {
		return
	}
	var cur, anc rowID
	keep := b.built != "" && b.cursor < len(b.rows)
	if keep {
		cur = idOf(b.rows[b.cursor])
		if b.anchor >= 0 && b.anchor < len(b.rows) {
			anc = idOf(b.rows[b.anchor])
		}
	}
	b.built = key
	var jobs []mdJob
	record := m.md.record
	m.md.record = &jobs
	b.rows = b.made(m, w)
	m.md.record, b.mdJobs = record, jobs
	b.cards = false
	for _, r := range b.rows {
		b.cards = b.cards || r.kind == rowCard
	}
	was := b.base
	b.base = m.ov.TextBase
	before := b.texts
	b.texts = review.BodyTexts{Title: m.ov.TextTitle.String(), Body: review.NormalizeNL(m.ov.TextBody.String())}
	if keep {
		if cur.kind == rowBody && was != b.base {
			// The cursor stays on its line, not on its number: c would write on another one.
			changed := before.Title != b.texts.Title
			if cur.new > 0 {
				p := review.FollowBody(review.BodyPlace{Part: review.PartBody, StartLine: cur.new, Line: cur.new},
					anchor.TextHunks(before.Body, b.texts.Body), b.texts)
				cur.new, changed = p.Line, p.Changed
			}
			if changed {
				cur.nth = 0
				b.tell(m, tBodyLineRewritten)
			}
		}
		if cur.kind == rowBody && b.find(cur) < 0 {
			cur.nth = 0 // (a line broken into fewer rows now)
		}
		b.keepCursor(cur)
	}
	b.cursor = b.rest(b.cursor)
	if b.anchor < 0 {
		return
	}
	anc.nth = 0
	if b.anchor = b.find(anc); b.anchor < 0 || was != b.base {
		b.anchor = -1
		b.tell(m, tBodyRangeDropped)
	}
}

// tell says what another text did to the cursor or the range; not while an input is open:
// that one's place is fixed, and why its save was refused must stay.
func (b *bodyView) tell(m *Model, s i18n.Text) {
	if m.input == nil {
		m.setStatus(s.In(m.lang))
	}
}

// rest is row i, or the nearest one the cursor may be on.
func (b *bodyView) rest(i int) int {
	i = max(min(i, len(b.rows)-1), 0)
	for j := i; j >= 0 && j < len(b.rows); j-- {
		if b.rows[j].kind != rowInfo {
			return j
		}
	}
	return i
}

// made are the rows in w cells.
func (b *bodyView) made(m *Model, w int) []row {
	l := m.lang
	body := review.NormalizeNL(m.ov.TextBody.String())
	n := review.BodyLines(body)
	numW := max(len(itoa(n)), 2)
	text, frame := numW+5, numW+2 // the cells before a line's text, and after the mark's to a frame
	if w < bodyNarrow {
		text, frame = numW+2, 0
	}
	b.frame = frame
	broken := func(s string, line, indent int) []row {
		var out []row
		for i, t := range strings.Split(hardwrapCells(expandTabs(s), max(w-indent, 1), true), "\n") {
			out = append(out, row{kind: rowBody, line: readmodel.DiffLine{New: line}, nth: i, text: t, indent: indent, numW: numW})
		}
		return out
	}
	// The threads by the line of the body they are under: 0 the title's, and those of a body
	// with no line left.
	at := map[int][]readmodel.Thread{}
	for _, th := range m.ov.Threads {
		if a := th.About; a != nil {
			line := 0
			if a.Part == string(review.PartBody) {
				line = max(min(a.Line, n), 0)
			}
			at[line] = append(at[line], th)
		}
	}
	threads := func(line int) []row {
		var out []row
		for _, th := range at[line] {
			out = append(out, m.dview.threadCard(m, th, frame+1, frame, max(w-1-frame, 1))...)
		}
		return out
	}
	rows := broken(oneLine(m.ov.TextTitle), 0, max(text, cellWidth(tBodyTitleLabel.In(l))+2))
	rows = append(rows, threads(0)...)
	rows = append(rows, row{kind: rowInfo, dim: true, block: "band:body", text: band(tBodyRaw.In(l), w)})
	if n == 0 {
		return append(rows, row{kind: rowInfo, dim: true, block: "empty", text: "  " + tBodyEmpty.In(l)})
	}
	for i, s := range strings.Split(body, "\n")[:n] {
		rows = append(rows, broken(s, i+1, text)...)
		rows = append(rows, threads(i+1)...)
	}
	return rows
}

// draw is row i in w cells: the cursor's mark is left of a frame, of a line's number or of
// the title. picked: the row is in the range.
func (b *bodyView) draw(m *Model, i int, cursor, inCard, picked bool, w int) string {
	r := b.drawnRow(m, i)
	mark := " "
	switch {
	case cursor:
		mark = stCursor.Render(gl().Bar)
	case inCard:
		mark = stDim.Render(gl().Bar)
	}
	pad := func(n int) string { return strings.Repeat(" ", max(n, 0)) }
	wide := w >= bodyNarrow
	switch r.kind {
	case rowBody:
		if r.line.New == 0 {
			label := ""
			if r.nth == 0 {
				label = tBodyTitleLabel.In(m.lang)
			}
			return mark + stHeader.Render(label) + pad(r.indent-1-cellWidth(label)) + r.text
		}
		num := ""
		if r.nth == 0 {
			num = itoa(r.line.New)
		}
		before, gap := "", 1
		if wide {
			before, gap = " ", 3
		}
		num = pad(r.numW-len(num)) + num
		if picked {
			return before + mark + stSelect.Render(fit(num+pad(gap)+r.text, w-1-len(before)))
		}
		return before + mark + stDim.Render(num) + pad(gap) + r.text
	case rowThread, rowCard:
		// Both are put in by the cells of a frame; the mark takes the one left of it.
		s := r.text
		if r.kind == rowThread {
			s = threadRowText(r, w)
		}
		return pad(b.frame) + mark + strings.TrimPrefix(s, pad(b.frame))
	}
	return " " + stDim.Render(cut(r.text, w-1)) // the body's heading, or that there is none
}

func (b *bodyView) lines(m *Model, w, room int) []string {
	if m.ov == nil {
		return []string{tListLoading.In(m.lang)}
	}
	b.build(m)
	b.askMD(m)
	b.off = scrollSpan(b.off, b.cursor, b.cursor+1, room, len(b.rows))
	from, to := b.span()
	cur, _ := b.at()
	var out []string
	for i := b.off; i < len(b.rows) && i < b.off+room; i++ {
		r := b.rows[i]
		inCard := cur.kind == rowCard && cur.block != "" && !strings.HasPrefix(cur.block, cardGap) &&
			r.kind == rowCard && r.thread == cur.thread && r.block == cur.block
		picked := b.anchor >= 0 && r.kind == rowBody && r.line.New >= from && r.line.New <= to
		out = append(out, b.draw(m, i, i == b.cursor, inCard, picked, w))
	}
	return out
}

// under are the rows around the cursor, above an input not put under one of them.
func (b *bodyView) under(m *Model, w, room int) []string {
	b.build(m)
	var out []string
	off := scrollSpan(b.off, b.cursor, b.cursor+1, room, len(b.rows))
	for i := off; i < len(b.rows) && i < off+room; i++ {
		out = append(out, b.draw(m, i, i == b.cursor, false, false, w))
	}
	return out
}

func (b *bodyView) underAt(m *Model, w, room int) (above, below []string) {
	b.build(m)
	return b.around(m, room, func(i int, cursor bool) string { return b.draw(m, i, cursor, false, false, w) })
}

// shownRows is how many of the rows the screen shows.
func (b *bodyView) shownRows(m *Model) int { return m.frameRoom(b.keys(m)) }

// span are the lines of the body c writes on: the range's, or the cursor's.
func (b *bodyView) span() (from, to int) {
	r, ok := b.at()
	if !ok || r.kind != rowBody {
		return 0, 0
	}
	from, to = r.line.New, r.line.New
	if b.anchor >= 0 {
		a := b.rows[b.anchor].line.New
		from, to = min(a, to), max(a, to)
	}
	return from, to
}

// move puts the cursor step rows on, on one it may be on: with a range started, only on the
// lines of the body.
func (b *bodyView) move(step int) {
	dir := 1
	if step < 0 {
		dir = -1
	}
	to := b.cursor + step
	for i := b.cursor + dir; i >= 0 && i < len(b.rows); i += dir {
		r := b.rows[i]
		if r.kind == rowInfo || b.anchor >= 0 && (r.kind != rowBody || r.line.New == 0) {
			continue
		}
		b.cursor = i
		if (i-to)*dir >= 0 {
			return
		}
	}
}

func (b *bodyView) key(m *Model, s string) tea.Cmd {
	if m.ov == nil {
		if s == "q" || s == "esc" {
			m.pop()
		}
		return nil
	}
	if cmd, ok := m.sendKey(s, sendEditKey); ok {
		return cmd
	}
	b.build(m)
	r, _ := b.at()
	var th *readmodel.Thread
	if r.inThread() {
		th = m.findThread(r.thread)
	}
	switch s {
	case "@":
		return m.openAskOn("", spotOn(th))
	case "q":
		m.pop()
		return nil
	case "esc":
		if b.anchor >= 0 {
			b.anchor = -1
			return nil
		}
		m.pop()
		return nil
	case "j", "down":
		b.move(1)
		return nil
	case "k", "up":
		b.move(-1)
		return nil
	case "ctrl+d", "pgdown":
		b.move(pageStep(b.shownRows(m), "ctrl+d"))
		return nil
	case "ctrl+u", "pgup":
		b.move(pageStep(b.shownRows(m), "ctrl+u"))
		return nil
	case "ctrl+f", "ctrl+b":
		b.move(pageStep(b.shownRows(m), s))
		return nil
	case "home":
		b.move(-len(b.rows))
		return nil
	case "G", "end":
		b.move(len(b.rows))
		return nil
	case "}", "{":
		b.nextThread(m, s == "}")
		return nil
	case "Z":
		b.foldAll(m)
		return nil
	case "m":
		m.setStatus(tBodyRawOnly.In(m.lang))
		return nil
	case "c", "V":
		if r.kind != rowBody {
			m.setStatus(tBodyOnLine.In(m.lang))
			return nil
		}
		if s == "V" {
			b.startRange(m, r)
			return nil
		}
		part := review.PartBody
		if r.line.New == 0 {
			part = review.PartTitle
		}
		from, to := b.span()
		cmd := m.openBodyThread(part, from, to)
		if m.input != nil {
			b.anchor = -1
		}
		return cmd
	case "r", "i", "a", "e", "x", "X", "tab", "z", "enter":
		if th == nil {
			m.setStatus(tThreadKeysOn.In(m.lang))
			return nil
		}
	default:
		return nil
	}
	switch s {
	case "enter":
		return m.openThread(th.ID)
	case "z":
		m.dview.setOpen(m, th.ID, !m.dview.threadOpen(m, *th))
		b.build(m)
		return nil
	case "a", "e", "x":
		// Never on a text not shown: judged on the rows of this screen.
		build := func() { b.build(m) }
		if m.unfoldIn(&b.rowList, build, *th) {
			return nil
		}
		if p, ok := m.threadProposal(*th); ok && s == "a" && m.readIn(&b.rowList, b.shownRows(m), build, *th, p) {
			return nil
		}
	}
	cmd, _ := m.threadKey(*th, s)
	return cmd
}

// startRange starts a range on row r, or ends the one started (V).
func (b *bodyView) startRange(m *Model, r row) {
	switch {
	case b.anchor >= 0:
		b.anchor = -1
	case r.line.New == 0:
		m.setStatus(tBodyVOnLine.In(m.lang))
	default:
		b.anchor = b.cursor
		m.setStatus(tBodyRangeStarted.In(m.lang))
	}
}

// nextThread goes to the heading of the next thread, or (not down) of the one before.
func (b *bodyView) nextThread(m *Model, down bool) {
	step := 1
	if !down {
		step = -1
	}
	for i := b.cursor + step; i >= 0 && i < len(b.rows); i += step {
		if b.rows[i].kind == rowThread {
			b.cursor, b.anchor = i, -1
			return
		}
	}
	m.setStatus(tDiffNoMoreThreads.In(m.lang))
}

// foldAll folds every thread when one is open, and opens them all when none is (Z).
func (b *bodyView) foldAll(m *Model) {
	open := false
	var ids []string
	for _, r := range b.rows {
		if r.kind != rowThread {
			continue
		}
		ids = append(ids, r.thread)
		if th := m.findThread(r.thread); th != nil && m.dview.threadOpen(m, *th) {
			open = true
		}
	}
	for _, id := range ids {
		m.dview.setOpen(m, id, !open)
	}
	b.anchor = -1
	b.build(m)
}
