package tui

import (
	"fmt"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/termsafe"
)

// largeLines is how many lines of a file's diff are shown without asking: a bigger one
// is folded (design.md 3.3).
const largeLines = 5000

type rowKind int

const (
	rowInfo   rowKind = iota // a note: renamed, binary, direction controls, a group's title
	rowHunk                  // @@ -a,b +c,d @@
	rowLine                  // a line of a hunk
	rowThread                // a line of a thread put in the diff
	rowLarge                 // the folded big file (enter opens it)
)

// row is one line of the diff screen.
type row struct {
	kind   rowKind
	hunk   int // the hunk of a line row
	line   readmodel.DiffLine
	thread string    // the thread of a thread row
	head   bool      // the first row of a thread
	shape  lineShape // a thread row's line (diff_tree.go)
	text   string    // what an info, hunk or thread row says
	warn   bool      // an info row to stand out
}

// diffState is the diff screen's place.
type diffState struct {
	file   int
	cursor int
	off    int
	anchor int // where the range V started (-1: no range)
	fold   bool
	tree   bool // t: the file tree shown under a width of 100 (diff_tree.go)
	// treeFocus: the keys go to the file tree left of the diff (h, ctrl+w h; #205), where
	// treeCur is the file under its cursor. treeW is the tree's width when the diff was last
	// drawn (0: not shown), so that h and f go to it only when it is on the screen.
	treeFocus bool
	treeCur   int
	treeW     int
	open      map[string]bool // big files opened
	rows      []row
	built     string // what rows were made for
	rowsPath  string // the file rows were made of
	rowsDiff  *readmodel.Diff
}

// diffView is the diff screen (a view, an underView and an agentView, view.go): its place and the
// range it shows. The Model keeps the open change's one (Model.dview), so that d opens it
// where it was left, and F from a thread screen puts it on top again.
type diffView struct {
	diffState
	rng rangeState
	// want is the place the history went back to, put on once the diff is read
	// (Model.applyDiffWant; nil: none).
	want *navPlace
	// fromSend: the diff opened from the screen to send (R6-2): its threads sent are marked
	// and } / { go over them only.
	fromSend *sendJump
}

func newDiffView() *diffView { return &diffView{diffState: diffState{anchor: -1}} }

func (*diffView) asksAgent() {}

// rowID is what a row is, apart from where it is: a line by its kind and numbers, a
// thread by its id.
type rowID struct {
	kind     rowKind
	lineKind string
	old, new int
	thread   string
	text     string
}

func idOf(r row) rowID {
	switch r.kind {
	case rowLine:
		return rowID{kind: rowLine, lineKind: r.line.Kind, old: r.line.Old, new: r.line.New}
	case rowThread:
		return rowID{kind: rowThread, thread: r.thread}
	}
	return rowID{kind: r.kind, text: r.text}
}

// find is the first row that is id (-1 when none is).
func (d *diffState) find(id rowID) int {
	for i, r := range d.rows {
		if idOf(r) == id {
			return i
		}
	}
	return -1
}

func (d *diffState) clamp(m *Model) {
	sd := m.shown()
	if sd == nil {
		return
	}
	d.file = max(min(d.file, len(sd.Files)-1), 0)
	d.build(m)
	d.cursor = max(min(d.cursor, len(d.rows)-1), 0)
	if d.anchor >= len(d.rows) {
		d.anchor = -1
	}
}

// file is the file on the screen, in the range it shows (nil before the diff is read or
// when it has none).
func (m *Model) diffFile() *readmodel.DiffFile {
	sd := m.shown()
	if sd == nil || len(sd.Files) == 0 {
		return nil
	}
	return &sd.Files[max(min(m.dview.file, len(sd.Files)-1), 0)]
}

// rowsKey is fileKey with the fix commits' diff told apart from the other ranges: its
// lines are of other commits, so the cursor does not stay on "the same line" when going
// to it or back (esc goes back to the place before), and a large file opened in one is
// not opened in the other.
func (m *Model) rowsKey(f *readmodel.DiffFile) string {
	if m.dview.rng.mode == app.RangeThread {
		return "fix:" + fileKey(f)
	}
	return fileKey(f)
}

// threadPath is the path a thread points at now.
func threadPath(th readmodel.Thread) termsafe.Text {
	if th.Anchor.Current != nil {
		return th.Anchor.Current.Path
	}
	return th.Anchor.Path
}

type place struct {
	side string
	line int
}

// build makes the rows of the file on the screen, when what they show changed.
func (d *diffState) build(m *Model) {
	f := m.diffFile()
	if f == nil {
		d.rows, d.built = nil, ""
		return
	}
	w := m.diffWidth(max(m.width, 20))
	sd := m.shown()
	key := fmt.Sprintf("%p/%s/%d/%d/%v/%v/%d", sd, m.dview.rng.mode, d.file, m.ovGen, d.fold, d.open[m.rowsKey(f)], w)
	if key == d.built {
		return
	}
	d.built = key
	// The cursor and the range's start stay on the same line when the rows are made
	// again (a thread added above them, z, a new width), not on the same row number.
	var cur, anc rowID
	keep := d.rowsPath == m.rowsKey(f) && d.cursor < len(d.rows)
	if keep {
		cur = idOf(d.rows[d.cursor])
		if d.anchor >= 0 && d.anchor < len(d.rows) {
			anc = idOf(d.rows[d.anchor])
		}
	}
	sameDiff := d.rowsDiff == sd
	defer func() {
		d.rowsPath, d.rowsDiff = m.rowsKey(f), sd
		if !keep {
			// Another file: a range on the file before means nothing here.
			if d.anchor >= 0 {
				d.anchor = -1
				m.setStatus("差分が変わったので、範囲をやめました")
			}
			return
		}
		d.cursor = min(d.cursor, max(len(d.rows)-1, 0))
		if i := d.find(cur); i >= 0 {
			d.cursor = i
		}
		if d.anchor < 0 {
			return
		}
		d.anchor = -1
		if i := d.find(anc); sameDiff && i >= 0 {
			d.anchor = i
		} else {
			m.setStatus("差分が変わったので、範囲をやめました")
		}
	}()
	d.rows = nil
	var ths []readmodel.Thread
	// The fix commits' diff has the lines of each commit, not the head's: no thread is
	// at its lines.
	if m.ov != nil && m.dview.rng.mode != app.RangeThread {
		for _, th := range m.ov.Threads {
			if th.Anchor != nil && threadPath(th) == f.Path {
				ths = append(ths, th)
			}
		}
	}
	var rows []row
	if sd.Note != "" {
		rows = append(rows, row{kind: rowInfo, warn: true, text: "⚠ " + sd.Note.String()})
	}
	if m.dview.rng.mode == app.RangeThread {
		// The fix commits as one diff: the oldest's first parent to the newest (design.md 3.3).
		th := m.findThread(m.dview.rng.thread)
		n := len(sd.FixCommits) // those in the diff: not the lost ones, nor those out of the range
		text := "修正コミット " + shortOID(sd.HeadOID) + " " + m.commitSubject(sd.HeadOID)
		switch {
		case th != nil && theirsThread(*th):
			// openspec/changes/archive/2026-12-06-review-others design-review.md 4.2.
			text = "スレッドを立てた " + shortOID(sd.BaseOID) + " から今の head " + shortOID(sd.HeadOID) + " まで (このファイルだけ)"
		case n > 1:
			text = "修正コミット " + itoa(n) + " 個 " + shortOID(sd.BaseOID) + own("…") + shortOID(sd.HeadOID) + " (最初の親から最後まで)"
		}
		if th != nil {
			text += "  (" + short(th.ID) + " " + firstLine(*th) + ")"
		}
		rows = append(rows, row{kind: rowInfo, text: text})
	}
	// Judged on the file's own characters (readmodel), not on the ⟨U+202E⟩ shown: a file
	// that has that text written in it is not warned of.
	if f.Marked {
		rows = append(rows, row{kind: rowInfo, warn: true, text: "⚠ 見えない文字・向きを変える文字・改行などを含む (⟨U+202E⟩ のように見える形で出す)"})
	}
	if f.OldPath != "" {
		rows = append(rows, row{kind: rowInfo, text: statusLetter(f.Status) + " " + oneLine(f.OldPath) + " " + gl().RightArrow + " " + oneLine(f.Path)})
	}
	if f.Binary {
		rows = append(rows, row{kind: rowInfo, text: "バイナリ"})
		d.rows = append(rows, groupRows(m.lang, "このファイルのスレッド", ths, w)...)
		return
	}
	n := 0
	for _, h := range f.Hunks {
		n += len(h.Lines)
	}
	if n > largeLines && !d.open[m.rowsKey(f)] {
		rows = append(rows, row{kind: rowLarge, warn: true, text: "大きいので畳んだ (" + itoa(n) + " 行。enter で開く)"})
		d.rows = append(rows, groupRows(m.lang, "このファイルのスレッド", ths, w)...)
		return
	}

	// Since the last hand-off, the base's side is the head handed off, not the change's
	// base: a thread on the base's side has no line here (design.md 3.3: 範囲の中にない行
	// のスレッドは出さない).
	narrow := m.sinceNarrowed()
	at := map[place][]readmodel.Thread{}
	var outdated []readmodel.Thread
	for _, th := range ths {
		if isOutdated(th) {
			outdated = append(outdated, th)
			continue
		}
		if narrow && th.Anchor.Side == "LEFT" {
			continue
		}
		p := place{th.Anchor.Side, th.Anchor.Current.Line}
		at[p] = append(at[p], th)
	}
	placed := map[string]bool{}
	var body []row
	for hi, h := range f.Hunks {
		body = append(body, row{kind: rowHunk, text: fmt.Sprintf("@@ -%d,%d +%d,%d @@", h.OldStart, h.OldLines, h.NewStart, h.NewLines)})
		for _, l := range h.Lines {
			body = append(body, row{kind: rowLine, hunk: hi, line: l})
			var here []readmodel.Thread
			if l.Kind != "del" {
				here = append(here, at[place{"RIGHT", l.New}]...)
			}
			if l.Kind != "add" {
				here = append(here, at[place{"LEFT", l.Old}]...)
			}
			for _, th := range here {
				if !placed[th.ID] {
					placed[th.ID] = true
					body = append(body, threadRows(m.lang, th, d.fold, w)...)
				}
			}
		}
	}
	var lost []readmodel.Thread
	for _, th := range ths {
		if !narrow && !placed[th.ID] && !isOutdated(th) {
			lost = append(lost, th)
		}
	}
	rows = append(rows, groupRows(m.lang, "outdated のスレッド", outdated, w)...)
	rows = append(rows, groupRows(m.lang, "差分の中にない行のスレッド", lost, w)...)
	d.rows = append(rows, body...)
}

// groupRows is a title and ths folded to one row each.
func groupRows(l i18n.Lang, title string, ths []readmodel.Thread, w int) []row {
	if len(ths) == 0 {
		return nil
	}
	rows := []row{{kind: rowInfo, text: title + " (" + itoa(len(ths)) + ")"}}
	for _, th := range ths {
		rows = append(rows, threadRows(l, th, true, w)...)
	}
	return rows
}

// threadRows are the rows of a thread under its line: every comment with its writer's
// mark (from the author column) on a line of its own and the body indented below it, or
// one row when folded. Each comment's rows have its line's shape (diff_tree.go): a draft
// ┃ and "未送信", a sent one │, the agent's draft ◆. The first row names who started the
// thread and its state (threadHead).
func threadRows(l i18n.Lang, th readmodel.Thread, fold bool, w int) []row {
	right := threadHead(l, th)
	draft := ghDraftHead(th)
	add := func(rows []row, shape lineShape, head bool, text string) []row {
		return append(rows, row{kind: rowThread, thread: th.ID, head: head, shape: shape, text: text})
	}
	if fold || (len(th.Comments) == 0 && draft == "") {
		shape := threadShape(th)
		bar := threadIndent + shape.bar()
		text := bar + threadMark(th) + " " + where(th) + "  " + firstLine(th) + "  (" + itoa(len(th.Comments)) + " 件)"
		if onlyGHDraft(th) {
			what := "  (下書き・未送信)"
			if th.Lost() != nil {
				what = "  (下書き・届いていません)"
			}
			text = bar + threadMark(th) + " " + where(th) + "  " + firstLine(th) + what
		}
		return add(nil, shape, true, spread(cut(text, w-cellWidth(right)-2), right, w-1))
	}
	var rows []row
	for i, c := range th.Comments {
		shape := shapeSent
		if c.Draft {
			shape = shapeDraft
		}
		bar := threadIndent + shape.bar()
		head := bar + who(c)
		if c.Round != nil {
			head += " (ラウンド " + itoa(*c.Round) + ")"
		}
		if c.Draft {
			head += " ・ " + tUnsent.In(l)
		}
		if i == 0 {
			head = spread(head, right, w-1)
		}
		rows = add(rows, shape, i == 0, head)
		for _, line := range wrap(c.Body, bar+"  ", w-1) {
			rows = add(rows, shape, false, line)
		}
	}
	if draft != "" {
		// The draft to GitHub, under the comments, marked as not sent (#81); the agent's is
		// its proposal.
		r := ghDraft(th)
		shape := draftShape(r)
		bar := threadIndent + shape.bar()
		head := bar + draft
		if len(rows) == 0 {
			// The thread's id and state on the right give way to the mark of the draft
			// (who wrote it, not sent) when both do not fit (#209: the diff's panel is
			// narrower than the screen).
			r := right
			if cellWidth(head)+cellWidth(right)+2 > w-1 {
				r = ""
			}
			head = spread(cut(head, w-cellWidth(r)-2), r, w-1)
		}
		rows = add(rows, shape, len(rows) == 0, head)
		for _, line := range wrap(r.Body, bar+"  ", w-1) {
			rows = add(rows, shape, false, line)
		}
	}
	for _, fc := range th.FixCommits {
		rows = add(rows, shapeSent, false, threadIndent+shapeSent.bar()+fixLine(fc)+"  (F で差分)")
	}
	return rows
}

func (d *diffView) keys(m *Model) string {
	if d.treeFocus {
		return tTreeKeys.In(m.lang)
	}
	if m.convPane {
		return m.withAsk(tConvPaneKeys.In(m.lang) + "  " + m.diffKeysBase())
	}
	return m.withAsk(m.diffKeysBase())
}

func (*diffView) help(m *Model) []string { return helpOf(m, tDiffHelp) }

func (m *Model) diffKeysBase() string {
	// f goes to the file tree when it is beside the diff, to the full list when not (#205).
	files := tFilesKeyHint.In(m.lang)
	if m.dview.treeW > 0 {
		files = tTreeKeyHint.In(m.lang)
	}
	if m.dview.rng.mode == app.RangeThread {
		return "j/k 行  n/N ファイル  " + files + "  R 全体に  esc 戻る"
	}
	keys := "j/k 行  V 範囲  c コメント  C 全体のコメント  enter スレッド  }/{ スレッド  n/N ファイル  R 範囲  F 修正コミット  " + files + "  z スレッドを畳む"
	if m.dview.fromSend != nil {
		keys = "H/esc 送る前の確認に戻る  }/{ 送るコメント  j/k 行  n/N ファイル  enter スレッド"
	}
	if f := m.diffFile(); f != nil && !m.inRange() && isMarkdown(f.Path) && f.Status != "deleted" {
		keys += "  p プレビュー"
	}
	return keys + "  q 戻る"
}

// title is the change's branches and the range, with the file and its number when there
// is one.
func (d *diffView) title(m *Model) string {
	head := ""
	if m.ov != nil {
		head = oneLine(m.ov.Head) + " " + gl().RightArrow + " " + oneLine(m.ov.Base) + "  " + m.rangeTitle()
	}
	if j := d.fromSend; j != nil {
		head = tSendBack.F(m.lang, j.nth, j.of) + "  " + head
	}
	f := m.diffFile()
	if f == nil {
		return head
	}
	return spread(head, oneLine(f.Path)+" ("+itoa(d.file+1)+"/"+itoa(len(m.shown().Files))+")", max(m.width, 20)-1)
}

func (d *diffView) lines(m *Model, w, room int) []string {
	if m.diffFile() == nil {
		msg := own(" 差分を読み込み中…")
		sd := m.shown()
		switch {
		case m.gitErr != "":
			msg = " git を読めません: " + m.gitErr
		case m.inRange() && d.rng.err != "":
			msg = " 差分を読めません: " + d.rng.err
		case sd != nil && sd.Note != "":
			msg = " " + sd.Note.String()
		case sd != nil && d.rng.mode == app.RangeSinceReview:
			msg = " 前回から変わったところはありません (R で全体に)"
		case sd != nil:
			msg = " 差分がありません"
		}
		d.noteTree(m.treeWidth(w))
		return m.diffPanels([]string{msg}, w, room)
	}
	d.noteTree(m.treeWidth(w))
	rows := room
	room = m.diffRoom(w, room) // the rows inside the diff's panel (#209)
	d.build(m)
	d.off = scrollSpan(d.off, d.cursor, d.cursor+1, room, len(d.rows))
	lo, hi := d.cursor, d.cursor
	if d.anchor >= 0 {
		lo, hi = min(d.anchor, d.cursor), max(d.anchor, d.cursor)
	}
	dw := m.diffWidth(w)
	var pointed map[int]bool
	if !m.inRange() { // (the lines are the head's in the whole change's diff only)
		pointed = m.agentPointed(m.diffFile().Path)
	}
	var body []string
	for i := d.off; i < len(d.rows) && i < d.off+room; i++ {
		r := d.rows[i]
		sel := d.anchor >= 0 && i >= lo && i <= hi
		// With the keys on the file tree, its cursor is the one shown (#205).
		s := renderRow(r, i == d.cursor && !d.treeFocus, sel, dw)
		if r.kind == rowLine && !sel && r.line.Kind != "del" && r.line.New > 0 && pointed[r.line.New] {
			// A line an agent pointed at (design-agent.md): on a purple ground.
			s = stAgentLine.Render(fitStyled(ansi.Strip(s), dw))
		}
		if d.sentRow(d.rows[i]) {
			// A comment the screen to send had selected (R6-2): on a blue ground.
			s = stSendMark.Render(fitStyled(ansi.Strip(s), dw))
		}
		body = append(body, s)
	}
	return m.diffPanels(body, w, rows)
}

// under are the rows around the cursor, shown above the input of c or C.
func (d *diffView) under(m *Model, w, room int) []string {
	if m.diffFile() == nil {
		return nil
	}
	d.build(m)
	var out []string
	off := scrollSpan(d.off, d.cursor, d.cursor+1, room, len(d.rows))
	for i := off; i < len(d.rows) && i < off+room; i++ {
		out = append(out, renderRow(d.rows[i], i == d.cursor, false, w))
	}
	return out
}

// underAt is the diff around the input written under the cursor's line (c, design-send.md
// 1.3): the rows to the cursor's (above the input) and a few after it (below), room in all.
func (d *diffView) underAt(m *Model, w, room int) (above, below []string) {
	if m.diffFile() == nil {
		return nil, nil
	}
	d.build(m)
	n := min(3, room/3)
	top := max(room-n, 1)
	from := max(d.cursor-top+1, 0)
	for i := from; i <= d.cursor && i < len(d.rows); i++ {
		above = append(above, renderRow(d.rows[i], i == d.cursor, false, w))
	}
	for i := d.cursor + 1; i < len(d.rows) && i <= d.cursor+n; i++ {
		below = append(below, renderRow(d.rows[i], false, false, w))
	}
	return above, below
}

// sentRow reports whether r is a row of a thread the screen to send had selected, the
// diff opened from it (R6-2).
func (d *diffView) sentRow(r row) bool {
	return d.fromSend != nil && r.kind == rowThread && d.fromSend.threads[r.thread]
}

func renderRow(r row, cursor, selected bool, w int) string {
	mark := " "
	if cursor {
		mark = gl().Bar
	}
	var s string
	switch r.kind {
	case rowLine:
		num := func(n int) string {
			if n == 0 {
				return "    "
			}
			return fmt.Sprintf("%4d", n)
		}
		sign := " "
		switch r.line.Kind {
		case "add":
			sign = "+"
		case "del":
			sign = "-"
		}
		text := fit(num(r.line.Old)+" "+num(r.line.New)+" "+sign+" "+expandTabs(r.line.Text), w-1)
		switch {
		case selected:
			text = stSelect.Render(text)
		case r.line.Kind == "add":
			text = stAdd.Render(text)
		case r.line.Kind == "del":
			text = stDel.Render(text)
		}
		s = text
	case rowHunk:
		s = stHunk.Render(cut(" "+r.text, w-1))
	case rowThread:
		s = threadRowText(r, w)
	default:
		t := cut(" "+r.text, w-1)
		if r.warn {
			t = stWarn.Render(t)
		}
		s = t
	}
	if cursor {
		return stCursor.Render(mark) + s
	}
	return mark + s
}

// moveTo is the next row from the cursor by step that the cursor may stop at: with a
// range started, only the lines of the same hunk.
func (d *diffState) moveTo(step int) int {
	i := d.cursor + step
	if d.anchor < 0 {
		return max(min(i, len(d.rows)-1), 0)
	}
	h := d.rows[d.anchor].hunk
	dir := 1
	if step < 0 {
		dir = -1
	}
	best := d.cursor
	for j := d.cursor + dir; j >= 0 && j < len(d.rows); j += dir {
		r := d.rows[j]
		if r.kind == rowHunk || (r.kind == rowLine && r.hunk != h) {
			break
		}
		if r.kind == rowLine {
			best = j
			if (dir > 0 && j >= i) || (dir < 0 && j <= i) {
				break
			}
		}
	}
	return best
}

func (d *diffView) key(m *Model, s string) tea.Cmd {
	sd := m.shown()
	switch s { // vim's moves between windows (#205), given by Model.motion
	case "ctrl+w h":
		s = "h"
	case "ctrl+w l":
		s = "l"
	}
	if cmd, took := d.treeKey(m, s); took {
		return cmd
	}
	if d.rng.mode == app.RangeThread && (s == "q" || s == "esc") {
		return m.leaveFixes()
	}
	if s == "R" {
		return m.cycleRange()
	}
	if s == "A" {
		return m.askFromDiff()
	}
	if cmd, took := m.paneKey(s); took {
		return cmd
	}
	if sd == nil {
		if s == "q" || s == "esc" {
			m.pop()
		}
		return nil
	}
	d.build(m)
	room := m.diffRoom(max(m.width, 20), m.frameRoom(d.keys(m)))
	switch s {
	case "q":
		m.pop()
	case "esc":
		if d.anchor >= 0 {
			d.anchor = -1
			return nil
		}
		if d.fromSend != nil {
			return m.navBack() // back to the screen to send (R6-2)
		}
		m.pop()
	case "F":
		if d.cursor < len(d.rows) && d.rows[d.cursor].kind == rowThread {
			return m.showFixes(d.rows[d.cursor].thread, false)
		}
		if d.rng.mode == app.RangeThread {
			m.setStatus("修正コミットの差分を出しています (esc で戻る)")
			return nil
		}
		m.setStatus("スレッドの上で F を押してください")
	case "j", "down":
		d.cursor = d.moveTo(1)
	case "k", "up":
		d.cursor = d.moveTo(-1)
	case "ctrl+d", "pgdown":
		d.cursor = d.moveTo(room / 2)
	case "ctrl+u", "pgup":
		d.cursor = d.moveTo(-room / 2)
	case "ctrl+f":
		d.cursor = d.moveTo(room)
	case "ctrl+b":
		d.cursor = d.moveTo(-room)
	case "home":
		d.cursor = d.moveTo(-len(d.rows))
	case "G", "end":
		d.cursor = d.moveTo(len(d.rows))
	case "n", "N":
		step := 1
		if s == "N" {
			step = -1
		}
		next := d.file + step
		if next < 0 || next >= len(sd.Files) {
			m.setStatus("これ以上ファイルはありません")
			return nil
		}
		m.gotoFile(next)
	case "}", "{":
		step := 1
		if s == "{" {
			step = -1
		}
		for i := d.cursor + step; i >= 0 && i < len(d.rows); i += step {
			// From the screen to send, only the comments it sends (R6-2).
			if d.rows[i].kind == rowThread && d.rows[i].head && (d.fromSend == nil || d.sentRow(d.rows[i])) {
				d.cursor, d.anchor = i, -1
				return nil
			}
		}
		if d.fromSend != nil {
			m.setStatus(tSendNoMore.In(m.lang))
			return nil
		}
		m.setStatus("この先にスレッドはありません")
	case "z":
		d.fold = !d.fold
		d.anchor = -1
		d.build(m)
		d.cursor = min(d.cursor, max(len(d.rows)-1, 0))
	case "h":
		// To the file tree left of the diff (#205); with none beside it, f's list.
		if !d.focusTree(len(sd.Files)) {
			m.setStatus(tTreeNotShown.In(m.lang))
		}
	case "l":
		// Already on the diff: nothing to do.
	case "f":
		// The file tree when it is beside the diff (#205), the full list when it is not.
		if !d.focusTree(len(sd.Files)) {
			m.pushView(&filesView{cur: d.file})
		}
	case "t":
		// The file tree (diff_tree.go): always from a width of 100, shown or hidden under it.
		if max(m.width, 20) >= navWide {
			m.setStatus(tTreeWide.In(m.lang))
			return nil
		}
		d.tree = !d.tree
		if !d.tree {
			d.treeFocus, d.treeW = false, 0
		}
		if d.tree {
			m.setStatus(tTreeShown.In(m.lang))
		} else {
			m.setStatus(tTreeHidden.In(m.lang))
		}
	case "V":
		if d.anchor >= 0 {
			d.anchor = -1
			return nil
		}
		if d.rng.mode == app.RangeThread {
			m.setStatus("修正コミットの差分にはコメントを付けられません (esc で戻ってから付けてください)")
			return nil
		}
		if d.cursor < len(d.rows) && d.rows[d.cursor].kind == rowLine {
			d.anchor = d.cursor
			m.setStatus("範囲: j/k で広げて c でコメント (同じ hunk の中だけ)。esc でやめる")
		} else {
			m.setStatus("差分の行の上で V を押してください")
		}
	case "c":
		// A pull request's line comment is a draft (design-send.md 1.2): another person's
		// goes with the review, one's own's is a local memo. Before the pull request it is a
		// local comment for the agent.
		if m.ov != nil && (isTheirs(m.ov.BoardItem) || m.ov.State == "published") {
			return m.openLineDraft()
		}
		return m.openLineComment()
	case "C":
		return m.openWholeComment()
	case "p":
		return m.openPreview()
	case "enter":
		if d.cursor >= len(d.rows) {
			return nil
		}
		r := d.rows[d.cursor]
		switch r.kind {
		case rowThread:
			return m.openThread(r.thread)
		case rowLarge:
			if d.open == nil {
				d.open = map[string]bool{}
			}
			d.open[m.rowsKey(m.diffFile())] = true
			d.build(m)
		}
	}
	return nil
}

// gotoFile shows file i of the diff from its top.
func (m *Model) gotoFile(i int) {
	m.dview.file, m.dview.cursor, m.dview.off, m.dview.anchor, m.dview.want = i, 0, 0, -1, nil
	m.dview.build(m)
}

// lineTarget is where c on the diff puts a comment: the line under the cursor, or the
// range V started. A range is in one hunk; it is on the head's side (RIGHT) unless it
// has removed lines and no added one (design.md 3.4).
func (m *Model) lineTarget() (path, side string, start, line int, err string) {
	d := m.dview
	f := m.diffFile()
	if f == nil || d.cursor >= len(d.rows) || d.rows[d.cursor].kind != rowLine {
		return "", "", 0, 0, "差分の行の上で c を押してください (全体のコメントは C)"
	}
	if f.PathAltered {
		return "", "", 0, 0, "このファイル名にはコメントを付けられません"
	}
	if m.dview.rng.mode == app.RangeThread {
		return "", "", 0, 0, "修正コミットの差分にはコメントを付けられません (esc で戻ってから付けてください)"
	}
	side, start, line = m.pickLines()
	left := side == "LEFT"
	// Since the last hand-off, the base's side is the head handed off; a comment goes on
	// the change's diff (base…head), so the lines must be in one of its hunks too.
	if m.sinceNarrowed() {
		if left {
			return "", "", 0, 0, "前回からの範囲では、消した行にはコメントを付けられません (R で全体に)"
		}
		if !m.inWholeDiff(f.Path, start, line) {
			return "", "", 0, 0, "この行は変更全体の差分の中にないので、コメントを付けられません (R で全体に)"
		}
	}
	return f.Path.String(), side, start, line, "" // the comment's path, for the use case
}

// pickLines are the lines the diff's cursor picks (c's and A's): the line under the
// cursor, or the range V started, on rows of lines. A range is in one hunk; it is on the
// head's side (RIGHT) unless it has removed lines and no added one (design.md 3.4).
func (m *Model) pickLines() (side string, start, line int) {
	d := m.dview
	lo, hi := d.cursor, d.cursor
	if d.anchor >= 0 {
		lo, hi = min(d.anchor, d.cursor), max(d.anchor, d.cursor)
	}
	var lines []readmodel.DiffLine
	for i := lo; i <= hi; i++ {
		if d.rows[i].kind == rowLine {
			lines = append(lines, d.rows[i].line)
		}
	}
	// With an added line the range is on the head's side; with removed lines and no added
	// one, on the base's, where the context lines are too; context lines alone, the head's.
	hasAdd, hasDel := false, false
	for _, l := range lines {
		hasAdd = hasAdd || l.Kind == "add"
		hasDel = hasDel || l.Kind == "del"
	}
	left := hasDel && !hasAdd
	side = "RIGHT"
	if left {
		side = "LEFT"
	}
	for _, l := range lines {
		n := l.New
		if left {
			n = l.Old
		} else if l.Kind == "del" {
			continue
		}
		if start == 0 || n < start {
			start = n
		}
		line = max(line, n)
	}
	return side, start, line
}

// inWholeDiff reports whether the head's lines start to line of path are in one hunk of
// the change's whole diff (anchor.Validate).
func (m *Model) inWholeDiff(path termsafe.Text, start, line int) bool {
	if m.diff == nil {
		return false
	}
	for _, f := range m.diff.Files {
		if f.Path != path {
			continue
		}
		for _, h := range f.Hunks {
			if h.NewLines > 0 && start >= h.NewStart && line <= h.NewStart+h.NewLines-1 {
				return true
			}
		}
	}
	return false
}

// Files.

// filesView is the file list of the diff shown (a view, view.go). cur is the file
// under the cursor.
type filesView struct {
	cur int
}

func (*filesView) title(m *Model) string {
	sd := m.shown()
	if sd == nil {
		return "ファイル"
	}
	return "ファイル (" + itoa(len(sd.Files)) + ")"
}

func (*filesView) keys(*Model) string { return "j/k 動く  enter そのファイルへ  q 戻る" }

func (*filesView) help(m *Model) []string { return helpOf(m, tFilesHelp) }

func (fv *filesView) lines(m *Model, w, room int) []string {
	sd := m.shown()
	if sd == nil {
		return []string{own(" 読み込み中…")}
	}
	// On a screen with room, a file takes 2 lines (#206): its letter and path (from where
	// it was moved), then dim its counts and its unresolved threads.
	tall := tallRows(room)
	h := 1
	if tall {
		h = 2
	}
	off := 0
	return uniformView(len(sd.Files), h, &off, fv.cur, room, w-1, true, func(i int) []string {
		f := sd.Files[i]
		add, del := fileStats(f)
		if sd == m.diff {
			add, del = m.fileStat(i)
		}
		stats := "+" + itoa(add) + " -" + itoa(del)
		if f.Binary {
			stats = "バイナリ"
		}
		unresolved := ""
		if n := m.unresolvedIn(f.Path); n > 0 {
			unresolved = "未解決 " + itoa(n)
		}
		p := oneLine(f.Path)
		if f.OldPath != "" {
			p = oneLine(f.OldPath) + " " + gl().RightArrow + " " + p
		}
		if tall {
			return []string{cut("  "+statusLetter(f.Status)+" "+p, w-1), metaLine("    ", w-1, stats, unresolved)}
		}
		extra := stats
		if unresolved != "" {
			extra += "  " + unresolved
		}
		return []string{spread("  "+statusLetter(f.Status)+" "+p, extra, w-1)}
	})
}

func (fv *filesView) key(m *Model, s string) tea.Cmd {
	n := 0
	if sd := m.shown(); sd != nil {
		n = len(sd.Files)
	}
	switch s {
	case "q", "esc":
		m.pop()
	case "j", "down":
		fv.cur = min(fv.cur+1, max(n-1, 0))
	case "k", "up":
		fv.cur = max(fv.cur-1, 0)
	case "ctrl+d", "ctrl+u", "ctrl+f", "ctrl+b":
		fv.cur = pageMove(fv.cur, n, m.room(fv.keys(m)), s)
	case "home":
		fv.cur = 0
	case "G":
		fv.cur = max(n-1, 0)
	case "enter":
		if n == 0 {
			return nil
		}
		m.pop()
		m.gotoFile(fv.cur)
	}
	return nil
}
