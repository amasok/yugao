package tui

import (
	"fmt"
	"sort"
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/domain/review"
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
	rowThread                // a thread's heading (▾ open, ▸ folded) put in the diff
	rowLarge                 // the folded big file (enter opens it)
	rowCard                  // a line of a thread's frames (threadcard.go), drawn already
	rowBody                  // a line of a pull request's title or body (bodyview.go)
)

// row is one line of the diff screen.
type row struct {
	kind   rowKind
	hunk   int // the hunk of a line row
	line   readmodel.DiffLine
	lineAt int       // the number of a line row in its hunk's lines
	thread string    // the thread of a thread or card row
	head   bool      // the first row of a thread
	shape  lineShape // a thread row's line (diff_tree.go)
	text   string    // what an info, hunk or thread row says; a card row's drawn line
	warn   bool      // an info row to stand out
	dim    bool      // an info row in grey: a band, the line of the whole PR's comments
	// block is the element of a thread's flow a card row is of (threadcard.go's flowItem
	// id), nth its line in that element: the cursor stays on it when the rows are made
	// again (openspec/changes/archive/2026-12-22-review-layout design-diff.md 5 章).
	block string
	nth   int
	cut   bool // of a proposal waiting whose body is not drawn whole (cardLine.cut)
	// picked is text with its heading marked as the proposal a, e and x act on: the first
	// row of a proposal of a thread that has two ("" for the others).
	picked string
	// indent is how far a thread's heading is put in, numW the cells of a line's numbers
	// (4, or 5 in a file of 10000 lines and more).
	indent int
	numW   int
	// cardW is the width of the line of an agent replying, which is drawn again with the
	// clock (drawnRow), indent cells in; 0 for the other rows.
	cardW int
	// ranged: a line of a range thread (start_line to line), its bar in rangeShape's color
	// (design-diff.md 2.3).
	ranged     bool
	rangeShape lineShape
	// Put on when the row is drawn (diffView.searchRow): the matches of the search on a
	// line, the number of the one gone to in them (outside them: none), and whether an agent
	// pointed at the line.
	found   []searchHit
	foundAt int
	pointed bool
}

// inThread reports whether r is a thread's row: its heading or a line of its frames.
func (r row) inThread() bool { return r.kind == rowThread || r.kind == rowCard }

// rowList is the rows of a screen that puts threads between its lines (the diff, and the
// title and body's, bodyview.go) and its place in them.
type rowList struct {
	cursor int
	off    int
	anchor int // where the range V started (-1: no range)
	// mdJobs are the frames' bodies drawn raw for want of their drawing: asked for again each
	// time the rows are drawn, and the rows are made again when a drawing ends (Model.md.gen).
	// cards: the rows have frames (showsMD).
	mdJobs []mdJob
	cards  bool
	rows   []row
	built  string // what rows were made for
}

// diffState is the diff screen's place.
type diffState struct {
	rowList
	file int
	tree bool // t: the file tree shown under a width of 100 (diff_tree.go)
	// treeFocus: the keys go to the file tree left of the diff (h, ctrl+w h; #205), where
	// treeCur is the file under its cursor. treeW is the tree's width when the diff was last
	// drawn (0: not shown), so that h and f go to it only when it is on the screen.
	treeFocus bool
	treeCur   int
	treeW     int
	open      map[string]bool // big files opened
	// folds are the threads the user opened (true) or folded (false) with z or Z, by change
	// and thread (foldKey): kept when the file changes and over a read again (ovGen), for the
	// process only. A thread not in it has its first way (defaultOpen). foldGen counts the
	// changes, so that the rows are made again.
	folds   map[string]bool
	foldGen int
	// codes are the lines read for the threads (diff_code.go) by codeKey, codeWants the
	// reads the rows last made asked for, and codeGen counts the reads ended, so that the
	// rows are made again.
	codes     map[string]*codeRead
	codeWants []codeWant
	codeGen   int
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
	search   diffSearch // the search that is on (/, diff_search.go)
}

func newDiffView() *diffView {
	return &diffView{diffState: diffState{rowList: rowList{anchor: -1}}}
}

func (*diffView) asksAgent() {}

func (d *diffView) list() *rowList { return &d.rowList }

// showsMD: the threads' frames under the lines draw their comments as Markdown
// (openspec/changes/archive/2026-12-22-review-layout design-diff.md 5 章).
func (d *diffView) showsMD(m *Model) bool {
	d.build(m) // (made only when what they show changed)
	return d.cards
}

func (*diffView) hidesMD(*Model) bool { return true }

// askMD asks again for the frames' bodies not drawn yet (build asked for them once; the
// drawing command collects what a drawing of the screen asks for).
func (d *rowList) askMD(m *Model) {
	for _, j := range d.mdJobs {
		m.mdWant(j.body, j.width, j.whole)
	}
}

// rowID is what a row is, apart from where it is: a line by its kind and numbers, a
// thread's heading by its id, a line of its frames by the thread, the flow's element and
// the line in it.
type rowID struct {
	kind     rowKind
	lineKind string
	old, new int
	thread   string
	block    string
	nth      int
	text     string
}

func idOf(r row) rowID {
	switch r.kind {
	case rowLine:
		return rowID{kind: rowLine, lineKind: r.line.Kind, old: r.line.Old, new: r.line.New}
	case rowThread:
		return rowID{kind: rowThread, thread: r.thread}
	case rowCard:
		return rowID{kind: rowCard, thread: r.thread, block: r.block, nth: r.nth}
	case rowBody:
		return rowID{kind: rowBody, new: r.line.New, nth: r.nth}
	case rowInfo:
		if r.block != "" { // a band (build)
			return rowID{kind: rowInfo, block: r.block}
		}
	}
	return rowID{kind: r.kind, text: r.text}
}

// keepCursor puts the cursor back on cur, the row it was on, once the rows are made again:
// where that is gone, on its thread's heading.
func (d *rowList) keepCursor(cur rowID) {
	d.cursor = min(d.cursor, max(len(d.rows)-1, 0))
	if i := d.find(cur); i >= 0 {
		d.cursor = i
	} else if last := d.lastCard(cur.thread); last >= 0 && (cur.block == noteReplying || cur.block == notePlanUnwatched) {
		// A line that goes with the agents watching: to the thread's last row, near it.
		d.cursor = last
	} else if cur.kind == rowCard {
		// Its frame is gone (folded, or the comment deleted): to the thread's heading.
		if i := d.find(rowID{kind: rowThread, thread: cur.thread}); i >= 0 {
			d.cursor = i
		}
	}
}

// find is the first row that is id (-1 when none is).
func (d *rowList) find(id rowID) int {
	for i, r := range d.rows {
		if idOf(r) == id {
			return i
		}
	}
	return -1
}

// lastCard is the last row of thread's frames (-1 when it has none: folded, or gone).
func (d *rowList) lastCard(thread string) int {
	for i := len(d.rows) - 1; i >= 0; i-- {
		if d.rows[i].kind == rowCard && d.rows[i].thread == thread {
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

// cardsKey is what the threads' frames put between a screen's lines are made for: the rows
// are made again when it changes.
func (m *Model) cardsKey() string {
	// The conversation read (the words said on the threads, design-thread.md 2.2) comes after
	// the overview; whether an agent watches is said under the accepted plans (planNotes), and
	// that one replies at the end of the threads awaiting it: how long ago is drawn with the
	// row (drawnRow), so that the clock does not make the rows again.
	took := int64(0) // (when its wait ended: it moves only when another wait ends)
	if x := m.replying(); x != nil {
		took = x.Ended.UnixNano()
	}
	unread := 0 // (marked read in place, with no overview read again: gotRead)
	if m.ov != nil {
		for _, t := range m.ov.Threads {
			unread += t.Unread
		}
	}
	return fmt.Sprintf("%d/%d/%v/%v/%v/%p/%s/%d/%v/%d/%d", m.ovGen, m.dview.foldGen, m.raw, m.hides(), gl().ascii, th(),
		m.conv.key, len(m.conv.msgs), m.unwatched(), took, unread)
}

// build makes the rows of the file on the screen, when what they show changed.
func (d *diffState) build(m *Model) {
	f := m.diffFile()
	if f == nil {
		d.rows, d.built, d.cards, d.mdJobs = nil, "", false, nil
		return
	}
	w := m.diffWidth(max(m.width, 20))
	sd := m.shown()
	// The frames are drawn in the rows: made again when the threads fold, the Markdown is
	// drawn or raw, or the glyphs and the theme change (not when the cursor moves).
	mdGen := -1 // (every frame drawn: a drawing of another screen ending changes nothing)
	if len(d.mdJobs) > 0 {
		mdGen = m.md.gen
	}
	key := fmt.Sprintf("%p/%s/%d/%v/%d/%d/%d/%s", sd, m.dview.rng.mode, d.file, d.open[m.rowsKey(f)], w, mdGen, d.codeGen, m.cardsKey())
	if key == d.built {
		return
	}
	d.built = key
	d.codeWants = nil
	var jobs []mdJob
	record := m.md.record
	m.md.record = &jobs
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
		m.md.record, d.mdJobs = record, jobs
		d.cards = false
		for _, r := range d.rows {
			if r.kind == rowCard {
				d.cards = true
				break
			}
		}
		if !keep {
			// Another file: a range on the file before means nothing here.
			if d.anchor >= 0 {
				d.anchor = -1
				m.setStatus(tDiffRangeDropped.In(m.lang))
			}
			return
		}
		d.keepCursor(cur)
		if d.anchor < 0 {
			return
		}
		d.anchor = -1
		if i := d.find(anc); sameDiff && i >= 0 {
			d.anchor = i
		} else {
			m.setStatus(tDiffRangeDropped.In(m.lang))
		}
	}()
	d.rows = nil
	var ths, fileThs []readmodel.Thread
	wide := 0 // the comments on the whole pull request
	// The fix commits' diff has the lines of each commit, not the head's: no thread is
	// at its lines.
	threads := m.ov != nil && m.dview.rng.mode != app.RangeThread
	if threads {
		for _, th := range m.ov.Threads {
			switch {
			case th.Anchor != nil:
				if threadPath(th) == f.Path {
					ths = append(ths, th)
				}
			case fileThread(th):
				if th.GitHub.Path == f.Path {
					fileThs = append(fileThs, th)
				}
			case th.About != nil:
				// The title's and the body's are on their own screen (bodyview.go).
			default:
				wide += commentCount(th)
			}
		}
	}
	numW := numWidth(f)
	col := 2*numW + 4 // the cells after the cursor's mark to the start of a line's text
	if w < 60 {
		col = 1
	}
	cardW := max(w-1-col, 1)
	var rows []row
	if sd.Note != "" {
		rows = append(rows, row{kind: rowInfo, warn: true, text: "⚠ " + sd.Note.String()})
	}
	if wide > 0 {
		text := tDiffPRWide.N(m.lang, wide, wide)
		if beforePR(m.ov) {
			text = tDiffChangeWide.N(m.lang, wide, wide)
		}
		rows = append(rows, row{kind: rowInfo, dim: true, text: text})
	}
	if m.dview.rng.mode == app.RangeThread && !m.ownFixRange() {
		// Since a thread on another person's pull request (openspec/changes/archive/
		// 2026-12-06-review-others design-review.md 4.2). The fix commits' diff of one's own
		// change says what it is around it (rangeTitle, rangeNotes, fixSideLines).
		text := tDiffSinceThread.F(m.lang, shortOID(sd.BaseOID), shortOID(sd.HeadOID))
		if th := m.findThread(m.dview.rng.thread); th != nil {
			text += "  (" + short(th.ID) + " " + firstLine(*th) + ")"
		}
		rows = append(rows, row{kind: rowInfo, text: text}, row{kind: rowInfo, dim: true, text: tDiffFixNote.In(m.lang)})
	}
	// Judged on the file's own characters (readmodel), not on the ⟨U+202E⟩ shown: a file
	// that has that text written in it is not warned of.
	if f.Marked {
		rows = append(rows, row{kind: rowInfo, warn: true, text: tDiffMarked.In(m.lang)})
	}
	if f.OldPath != "" {
		rows = append(rows, row{kind: rowInfo, text: statusLetter(f.Status) + " " + oneLine(f.OldPath) + " " + gl().RightArrow + " " + oneLine(f.Path)})
	}
	thread := func(th readmodel.Thread) []row { return d.threadCard(m, th, col, col, cardW) }
	// A band's row is told by its id (block), not by its text of counts and rules, so that
	// the cursor on it stays there when the rows are made again.
	group := func(id, title string, ths []readmodel.Thread) []row {
		if len(ths) == 0 {
			return nil
		}
		out := []row{{kind: rowInfo, dim: true, block: "band:" + id, text: band(title, w)}}
		for _, th := range ths {
			out = append(out, thread(th)...)
		}
		return out
	}
	// A file's comments (GitHub's file threads) at its top, before the hunks (design-diff.md
	// 2.7).
	rows = append(rows, group("file", tGroupFile.F(m.lang, len(fileThs)), fileThs)...)
	if f.Binary {
		rows = append(rows, row{kind: rowInfo, text: tBinary.In(m.lang)})
		d.rows = append(rows, group("lines", tGroupFile.F(m.lang, len(ths)), ths)...)
		return
	}
	if n := lineCount(f); n > largeLines && !d.open[m.rowsKey(f)] {
		rows = append(rows, row{kind: rowLarge, warn: true, text: tDiffLarge.F(m.lang, n)})
		d.rows = append(rows, group("lines", tGroupFile.F(m.lang, len(ths)), ths)...)
		return
	}

	// Since the last hand-off, the base's side is the head handed off, not the change's
	// base: a thread on the base's side has no line here (design.md 3.3: 範囲の中にない行
	// のスレッドは出さない).
	narrow := m.sinceNarrowed()
	at := map[place][]readmodel.Thread{}
	var outdated []readmodel.Thread
	type span struct {
		side      string
		from, to  int
		shapeOfIt lineShape
	}
	var spans []span
	for _, th := range ths {
		if isOutdated(th) {
			outdated = append(outdated, th)
			continue
		}
		if narrow && th.Anchor.Side == "LEFT" {
			continue
		}
		cur := th.Anchor.Current
		p := place{th.Anchor.Side, cur.Line}
		at[p] = append(at[p], th)
		if cur.StartLine > 0 && cur.StartLine < cur.Line {
			spans = append(spans, span{th.Anchor.Side, cur.StartLine, cur.Line, threadShape(th)})
		}
	}
	// ranged is the shape of the first range thread over line l (design-diff.md 2.3: one bar
	// when they overlap, in the first one's color).
	ranged := func(l readmodel.DiffLine) (lineShape, bool) {
		for _, s := range spans {
			n := l.New
			if s.side == "LEFT" {
				if l.Kind == "add" {
					continue
				}
				n = l.Old
			} else if l.Kind == "del" {
				continue
			}
			if n >= s.from && n <= s.to {
				return s.shapeOfIt, true
			}
		}
		return 0, false
	}
	placed := map[string]bool{}
	var body [][]row // each hunk's rows
	for hi, h := range f.Hunks {
		hr := []row{{kind: rowHunk, text: fmt.Sprintf("@@ -%d,%d +%d,%d @@", h.OldStart, h.OldLines, h.NewStart, h.NewLines)}}
		for li, l := range h.Lines {
			r := row{kind: rowLine, hunk: hi, line: l, lineAt: li, numW: numW}
			r.rangeShape, r.ranged = ranged(l)
			hr = append(hr, r)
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
					hr = append(hr, thread(th)...)
				}
			}
		}
		body = append(body, hr)
	}
	// The threads on lines outside the hunks, in the order of their lines between the hunks
	// before and after them, each under a band naming its line (design-diff.md 2.5; the
	// line itself is read in stage 2).
	before := make([][]readmodel.Thread, len(f.Hunks)+1)
	if !narrow {
		var lost []readmodel.Thread
		for _, th := range ths {
			if !placed[th.ID] && !isOutdated(th) {
				lost = append(lost, th)
			}
		}
		sort.SliceStable(lost, func(i, j int) bool { return lost[i].Anchor.Current.Line < lost[j].Anchor.Current.Line })
		for _, th := range lost {
			line, hi := th.Anchor.Current.Line, len(f.Hunks)
			for i, h := range f.Hunks {
				start := h.NewStart
				if th.Anchor.Side == "LEFT" {
					start = h.OldStart
				}
				if start > line {
					hi = i
					break
				}
			}
			before[hi] = append(before[hi], th)
		}
	}
	outside := func(ths []readmodel.Thread) []row {
		var out []row
		last := ""
		for _, th := range ths {
			line := th.Anchor.Current.Line
			if id := "band:out:" + th.Anchor.Side + ":" + itoa(line); id != last {
				out = append(out, row{kind: rowInfo, dim: true, block: id, text: band(tDiffOutside.F(m.lang, line), w)})
				last = id
				// The head's line under the band (design-diff.md 2.5): a LEFT line is not on
				// the head, so its band is all.
				if th.Anchor.Side == "RIGHT" {
					out = append(out, d.headRows(m, th, id, numW)...)
				}
			}
			out = append(out, thread(th)...)
		}
		return out
	}
	for hi, hr := range body {
		rows = append(rows, outside(before[hi])...)
		rows = append(rows, hr...)
	}
	rows = append(rows, outside(before[len(f.Hunks)])...)
	// The outdated threads at the file's end (design-diff.md 2.6), folded at first.
	d.rows = append(rows, group("outdated", tGroupOutdated.F(m.lang, len(outdated)), outdated)...)
}

// lineCount is how many lines f's diff has.
func lineCount(f *readmodel.DiffFile) int {
	n := 0
	for _, h := range f.Hunks {
		n += len(h.Lines)
	}
	return n
}

// openLarge opens the file on the screen when it is big enough to be folded.
func (d *diffState) openLarge(m *Model) {
	f := m.diffFile()
	if f == nil || lineCount(f) <= largeLines {
		return
	}
	if d.open == nil {
		d.open = map[string]bool{}
	}
	d.open[m.rowsKey(f)] = true
}

// fileThread reports whether th is GitHub's thread on a whole file (no line).
func fileThread(th readmodel.Thread) bool {
	return th.Anchor == nil && th.GitHub != nil && th.GitHub.Subject == string(review.SubjectFile)
}

// numWidth is the cells of f's line numbers: 4, more for a file of 10000 lines and more.
func numWidth(f *readmodel.DiffFile) int {
	most := 0
	for _, h := range f.Hunks {
		most = max(most, h.OldStart+h.OldLines, h.NewStart+h.NewLines)
	}
	return max(len(itoa(most)), 4)
}

// band is a title with a rule after it to w cells: the line above a group of threads.
func band(title string, w int) string {
	s := gl().Rule + gl().Rule + " " + title + " "
	return s + strings.Repeat(gl().Rule, max(w-2-cellWidth(s), 0))
}

// foldKey is the key of th's fold in diffState.folds: the change and the thread.
func (m *Model) foldKey(id string) string {
	if m.ov == nil {
		return "/" + id
	}
	return m.ov.ID + "/" + id
}

// defaultOpen is how a thread is shown at first (design-diff.md 3 章, Q1): open, but
// resolved, outdated and gone ones are folded, unless a proposal waits on them.
func defaultOpen(th readmodel.Thread) bool {
	switch {
	case waitingProposal(th):
		return true
	case isOutdated(th), th.State == "resolved", th.GitHub != nil && (th.GitHub.Gone || th.GitHub.Resolved):
		return false
	}
	return true
}

// threadOpen reports whether th is open in the diff: as z or Z left it, or as at first.
func (d *diffState) threadOpen(m *Model, th readmodel.Thread) bool {
	if v, ok := d.folds[m.foldKey(th.ID)]; ok {
		return v
	}
	return defaultOpen(th)
}

// setOpen opens or folds the thread id, and has the rows made again.
func (d *diffState) setOpen(m *Model, id string, open bool) {
	if d.folds == nil {
		d.folds = map[string]bool{}
	}
	d.folds[m.foldKey(id)] = open
	d.foldGen++
}

// threadCard is th's rows in the diff: its heading (▾ open, ▸ folded) and, open, its frames
// (threadcard.go) col cells in, cardW wide, and its fix commits. The heading is headCol cells
// in: as the frames in the diff, one more on the title and body's screen (bodyview.go).
func (d *diffState) threadCard(m *Model, th readmodel.Thread, headCol, col, cardW int) []row {
	open := d.threadOpen(m, th)
	shape := threadShape(th)
	headW := cardW - 2 - (headCol - col)
	head := gl().Folded + " " + cardFolded(m.lang, th, headW)
	if open {
		head = gl().Unfold + " " + threadHead(m.lang, th, headW)
	}
	rows := []row{{kind: rowThread, thread: th.ID, head: true, shape: shape, indent: headCol, text: head}}
	if !open {
		return rows
	}
	pad := strings.Repeat(" ", col)
	if a := th.About; a != nil && a.Changed {
		// The text it was made on, rewritten since (body-threads design-screens.md 1.2).
		rows = append(rows, row{kind: rowCard, thread: th.ID, block: "origin",
			text: strings.Repeat(" ", headCol) + stDim.Render(cut(tBodyWas.F(m.lang, oneLine(a.Quote)), headW+2))})
	}
	if isOutdated(th) {
		// Where it was made, before its frames (design-diff.md 2.6).
		rows = append(rows, d.originRows(m, th, col, cardW)...)
	}
	// The proposal tab picked is marked when the rows are drawn (drawnRow), not here: the
	// rows are not made again for it.
	flow := flowOf(m, th, true)
	picks := map[string]string{}
	if m.pickedBlock(th) != "" {
		for _, it := range flow {
			if it.tail || it.keep {
				picks[it.id] = pad + m.pickedLine(it, cardW)
			}
		}
	}
	for _, l := range cardLines(m, th, flow, cardOpt{width: cardW, cut: true, fixKey: true}) {
		r := row{kind: rowCard, thread: th.ID, block: l.block, nth: l.nth, text: pad + l.text, cut: l.cut}
		if l.nth == 0 {
			r.picked = picks[l.block]
		}
		rows = append(rows, r)
	}
	for _, fc := range th.OtherFixes() { // (those linked after its plan are under the plan)
		rows = append(rows, row{kind: rowCard, thread: th.ID, block: "fix:" + fc.OID,
			text: pad + stDim.Render(cut(" + "+fixLine(m.lang, fc)+tFixLineKey.In(m.lang), cardW))})
	}
	if s := m.replyingLine(th, cardW); s != "" {
		rows = append(rows, row{kind: rowCard, thread: th.ID, block: noteReplying, text: pad + s, indent: col, cardW: cardW})
	}
	return rows
}

// groupRows is a title and ths folded to one row each: the Markdown preview's (preview.go;
// the diff draws its threads with threadCard).
func groupRows(l i18n.Lang, title i18n.Text, ths []readmodel.Thread, w int) []row {
	if len(ths) == 0 {
		return nil
	}
	rows := []row{{kind: rowInfo, text: title.F(l, len(ths))}}
	for _, th := range ths {
		rows = append(rows, threadRows(l, th, true, w)...)
	}
	return rows
}

// threadRows are the rows of a thread under a block of the Markdown preview (preview.go;
// the diff draws its threads framed, threadCard): every comment with its writer's
// mark (from the author column) on a line of its own and the body indented below it, or
// one row when folded. Each comment's rows have its line's shape (diff_tree.go): a draft
// ┃ and "未送信", a sent one │, the agent's draft ◆. The first row names who started the
// thread and its state (threadHead).
func threadRows(l i18n.Lang, th readmodel.Thread, fold bool, w int) []row {
	right := threadHeadShort(l, th)
	draft := ghDraftHead(l, th)
	add := func(rows []row, shape lineShape, head bool, text string) []row {
		return append(rows, row{kind: rowThread, thread: th.ID, head: head, shape: shape, text: text})
	}
	if fold || (len(th.Comments) == 0 && draft == "") {
		shape := threadShape(th)
		bar := threadIndent + shape.bar()
		n := len(th.Comments)
		if th.Talk != nil {
			n += th.Talk.Says // (a talk's words are in its flow too)
		}
		what := tFoldCount.N(l, n, n)
		if onlyGHDraft(th) {
			what = tFoldUnsent.In(l)
			if th.Lost() != nil {
				what = tFoldLost.In(l)
			}
		}
		text := bar + threadMark(th) + " " + where(l, th) + "  " + firstLine(th) + what
		return add(nil, shape, true, spread(cut(text, w-cellWidth(right)-2), right, w-1))
	}
	var rows []row
	for i, c := range th.Comments {
		shape := shapeSent
		if c.Draft {
			shape = shapeDraft
		}
		bar := threadIndent + shape.bar()
		head := bar + who(l, c)
		if c.Round != nil {
			head += tRoundParen.F(l, *c.Round)
		}
		if c.Draft {
			head += tSep.In(l) + tUnsent.In(l)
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
		rows = add(rows, shapeSent, false, threadIndent+shapeSent.bar()+fixLine(l, fc)+tFixLineKey.In(l))
	}
	return rows
}

func (d *diffView) keys(m *Model) string {
	if m.mo.slash {
		return hintJoin(m.lang, tSearchKeyType, tSearchKeyGo, tKeyCancel)
	}
	items := d.hintItems(m)
	if d.search.term != "" && !d.treeFocus && d.anchor < 0 {
		// n, N and esc are the search's now: what they did before is not shown.
		out := []i18n.Text{tSearchKeyNext, tSearchKeyEnd}
		for _, t := range items {
			if t != tKeyFiles && t != tKeyFixBack && t != tKeySendBack {
				out = append(out, t)
			}
		}
		items = out
	}
	return hintJoin(m.lang, items...)
}

func (*diffView) help(m *Model) []string { return helpOf(m, tDiffHelp) }

// hintItems are the keys' line of the diff by where the cursor is and the state (openspec
// key-hints design-screens.md 1.1〜1.4), the most used first.
func (d *diffView) hintItems(m *Model) []i18n.Text {
	switch {
	case d.treeFocus:
		return []i18n.Text{tKeyToFile, tKeyTreeBack}
	case d.rng.mode == app.RangeThread:
		return []i18n.Text{tKeyFixBack, tKeyFiles}
	case d.anchor >= 0:
		if !m.canLineComment() {
			return []i18n.Text{tKeyWiden, tKeyCancel}
		}
		return []i18n.Text{tKeyWiden, tKeyRangeComment, tKeyCancel}
	case d.fromSend != nil:
		return []i18n.Text{tKeySendComments, tKeyThread, tKeySendBack}
	}
	var r *row
	if d.cursor >= 0 && d.cursor < len(d.rows) {
		r = &d.rows[d.cursor]
	}
	if r != nil && r.inThread() {
		if th := m.findThread(r.thread); th != nil {
			if !d.threadOpen(m, *th) {
				return []i18n.Text{tKeyUnfold, tKeyReadAll, tKeyThreads}
			}
			// After review-layout's stage 3 (design-screens.md 1.4): what is written on it
			// first; F, }/{, Z and m wait in ?.
			return m.threadHints(*th)
		}
	}
	f := m.diffFile()
	line := r != nil && r.kind == rowLine
	// R: since the last review, since the last sending and back; none when there is neither
	// (it is refused).
	var rk []i18n.Text
	switch next := m.nextRange(); {
	case next == app.RangeSinceReview:
		rk = []i18n.Text{tKeySince}
	case next == app.RangeSent:
		rk = []i18n.Text{tKeySent}
	case m.inRange():
		rk = []i18n.Text{tKeyWholeRange}
	}
	comment := line && m.canLineComment()
	// p works on any row of a Markdown file: it takes n/N's place.
	files := tKeyFiles
	if f != nil && !m.inRange() && isMarkdown(f.Path) && f.Status != "deleted" && !f.PathAltered {
		files = tDiffKeyPreview
	}
	if m.convPane {
		out := []i18n.Text{tKeyOnLine}
		if _, ok := m.paneProposal(); ok {
			out = append(out, tKeyAccept, tKeyEditIt, tKeyDropProposal)
			if comment {
				out = append(out, tKeyComment)
			}
			return out
		}
		if comment {
			out = append(out, tKeyComment, tKeyRange)
		}
		return append(out, tKeyThreads, tKeyFiles)
	}
	switch {
	case r != nil && r.kind == rowLarge:
		return []i18n.Text{tKeyOpenLarge, files}
	case f != nil && f.Binary:
		return []i18n.Text{tKeyFiles}
	case !line:
		return append([]i18n.Text{tKeyThreads, files}, rk...)
	}
	var out []i18n.Text
	if comment {
		out = append(out, tKeyComment, tKeyRange)
	}
	out = append(out, tKeyThreads, files)
	if len(rk) == 0 && m.canWholeComment() {
		// No last review: R is refused, so the comment on the whole takes its place.
		return append(out, tKeyWholeComment)
	}
	return append(out, rk...)
}

// canLineComment reports whether c may put a comment on a line of the open change (the
// way c goes, key): an open change, or one's own published pull request's local memo. A
// draft for a pull request (theirs, or one's own published) takes the whole diff only, so
// it is refused in a range (openLineDraft).
func (m *Model) canLineComment() bool {
	if m.ov == nil {
		return false
	}
	theirs := isTheirs(m.ov.BoardItem)
	if !theirs && m.ov.State != "published" {
		return m.ov.State == "open"
	}
	if theirs && m.ov.State != "open" {
		return false
	}
	return !m.inRange()
}

// hintJoin is items in l as a keys' line (two spaces between).
func hintJoin(l i18n.Lang, items ...i18n.Text) string {
	parts := make([]string, 0, len(items))
	for _, t := range items {
		parts = append(parts, t.In(l))
	}
	return strings.Join(parts, "  ")
}

// title is the change's branches and the range, with the file and its number when there
// is one.
func (d *diffView) title(m *Model) string {
	head := ""
	if m.ov != nil {
		head = oneLine(m.ov.Head) + " " + gl().RightArrow + " " + oneLine(m.ov.Base) + "  "
	}
	if j := d.fromSend; j != nil {
		head = tSendBack.F(m.lang, j.nth, j.of) + "  " + head
	}
	w := max(m.width, 20) - 1
	f, right := m.diffFile(), ""
	if f != nil {
		right = oneLine(f.Path) + " (" + itoa(d.file+1) + "/" + itoa(len(m.shown().Files)) + ")"
	}
	free := w - cellWidth(head) - cellWidth(right)
	if c := m.opt.Crumb; c != "" {
		free -= cellWidth(c) + 1
	}
	if m.ov != nil {
		s := m.rangeTitle(free - 1) // (a space before the file)
		head += s
		free -= cellWidth(s)
	}
	if f == nil {
		return head
	}
	// Who watches, when there is much room between the two (local-canvas design-review.md
	// 2.4): whole or not at all.
	if free >= diffWatchRoom {
		if s := m.watchShort(free - 4); s != "" {
			right = s + "  " + right
		}
	}
	return spread(head, right, w)
}

// diffWatchRoom is the least room between the diff's heading and its file for who watches.
const diffWatchRoom = 30

func (d *diffView) lines(m *Model, w, room int) []string {
	if m.diffFile() == nil {
		msg := tDiffLoading.In(m.lang)
		sd := m.shown()
		switch {
		case m.gitErr != "":
			msg = tOvGitErr.F(m.lang, m.gitErr)
		case m.inRange() && d.rng.err != "":
			msg = tDiffReadErr.F(m.lang, d.rng.err)
		case sd != nil && sd.Note != "":
			msg = " " + sd.Note.String()
		case sd != nil && d.rng.mode == app.RangeSinceReview:
			msg = tDiffNoChangeSince.In(m.lang)
		case sd != nil && d.rng.mode == app.RangeSent:
			msg = tDiffNoChangeSent.In(m.lang)
		case sd != nil:
			msg = tDiffEmpty.In(m.lang)
		}
		d.noteTree(m.treeWidth(w))
		return m.diffPanels([]string{msg}, w, room)
	}
	d.noteTree(m.treeWidth(w))
	rows := room               // all the lines: the panels' and the notes' around them
	room = m.diffRoom(w, room) // the rows inside the diff's panel (#209)
	d.build(m)
	d.askMD(m)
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
	// The frame the cursor is in: its rows marked when they are drawn, so that j and k do
	// not make the rows again (design-diff.md 5 章).
	var cur row
	if d.cursor < len(d.rows) {
		cur = d.rows[d.cursor]
	}
	var body []string
	for i := d.off; i < len(d.rows) && i < d.off+room; i++ {
		r := d.searchRow(m, i)
		sel := d.anchor >= 0 && i >= lo && i <= hi
		// A line an agent pointed at (design-agent.md): on a purple ground.
		r.pointed = r.kind == rowLine && !sel && r.line.Kind != "del" && r.line.New > 0 && pointed[r.line.New]
		inCard := !d.treeFocus && cur.kind == rowCard && cur.block != "" && !strings.HasPrefix(cur.block, cardGap) &&
			r.kind == rowCard && r.thread == cur.thread && r.block == cur.block
		// With the keys on the file tree, its cursor is the one shown (#205).
		s := renderRowIn(r, i == d.cursor && !d.treeFocus, inCard, sel, dw)
		if r.pointed && len(r.found) == 0 { // (with matches, renderRowIn puts the ground around them)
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
		out = append(out, renderRow(d.searchRow(m, i), i == d.cursor, false, w))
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
	return d.around(m, room, func(i int, cursor bool) string { return renderRow(d.searchRow(m, i), cursor, false, w) })
}

// around are the rows drawn by draw above and below the input written under the cursor's
// row, room in all.
func (d *rowList) around(m *Model, room int, draw func(i int, cursor bool) string) (above, below []string) {
	n := min(3, room/3)
	top := max(room-n, 1)
	// Written on a thread: under its last row (its frames, design-diff.md 4 章).
	end := d.cursor
	if in := m.input; in != nil && in.thread != "" {
		for i, r := range d.rows {
			if r.inThread() && r.thread == in.thread {
				end = i
			}
		}
	}
	// A line of the body broken into rows: under its last one.
	for end >= 0 && end+1 < len(d.rows) && d.rows[end].kind == rowBody && d.rows[end+1].kind == rowBody && d.rows[end+1].line.New == d.rows[end].line.New {
		end++
	}
	from := max(end-top+1, 0)
	for i := from; i <= end && i < len(d.rows); i++ {
		above = append(above, draw(i, i == d.cursor))
	}
	for i := end + 1; i < len(d.rows) && i <= end+n; i++ {
		below = append(below, draw(i, false))
	}
	return above, below
}

// sentRow reports whether r is a row of a thread the screen to send had selected, the
// diff opened from it (R6-2).
func (d *diffView) sentRow(r row) bool {
	return d.fromSend != nil && r.inThread() && d.fromSend.threads[r.thread]
}

// drawnRow is row i as it is drawn now: a proposal's heading marked when it is the one a, e
// and x act on (tab moves the mark with no row made again), and how long ago the agent
// replying took it, now.
func (d *rowList) drawnRow(m *Model, i int) row {
	r := d.rows[i]
	if r.cardW > 0 {
		if th := m.findThread(r.thread); th != nil {
			if s := m.replyingLine(*th, r.cardW); s != "" {
				r.text = strings.Repeat(" ", r.indent) + s
			}
		}
		return r
	}
	if r.picked == "" {
		return r
	}
	if th := m.findThread(r.thread); th != nil && m.pickedBlock(*th) == r.block {
		r.text = r.picked
	}
	return r
}

func renderRow(r row, cursor, selected bool, w int) string {
	return renderRowIn(r, cursor, false, selected, w)
}

// renderRowIn is renderRow with the mark of the frame the cursor is in (inCard): its rows
// have the cursor's bar, dim, in the mark's column (design-diff.md 2.1).
func renderRowIn(r row, cursor, inCard, selected bool, w int) string {
	mark := " "
	if cursor || inCard {
		mark = gl().Bar
	}
	var s string
	switch r.kind {
	case rowLine:
		nw := max(r.numW, 4)
		num := func(n int) string {
			if n == 0 {
				return strings.Repeat(" ", nw)
			}
			return fmt.Sprintf("%*d", nw, n)
		}
		sign := " "
		switch r.line.Kind {
		case "add":
			sign = "+"
		case "del":
			sign = "-"
		}
		style := func(t string) string {
			switch {
			case selected:
				return stSelect.Render(t)
			case r.pointed:
				return stAgentLine.Render(t)
			case r.line.Kind == "add":
				return stAdd.Render(t)
			case r.line.Kind == "del":
				return stDel.Render(t)
			}
			return t
		}
		nums := num(r.line.Old) + " " + num(r.line.New)
		rest := sign + " " + expandTabs(r.line.Text)
		if len(r.found) > 0 && w-1 > cellWidth(nums)+1 {
			sep := style(" ")
			if r.ranged {
				sep = r.rangeShape.style().Render(gl().RangeBar)
			}
			s = style(nums) + sep + paintFound(sign+" ", string(r.line.Text), r.found, r.foundAt, w-2-cellWidth(nums), style)
		} else if r.ranged && w-1 > cellWidth(nums)+1 {
			// A range thread's line: its bar between the numbers and the sign (design-diff.md 2.3).
			s = style(nums) + r.rangeShape.style().Render(gl().RangeBar) + style(fit(rest, w-2-cellWidth(nums)))
		} else {
			s = style(fit(nums+" "+rest, w-1))
		}
	case rowHunk:
		s = stHunk.Render(cut(" "+r.text, w-1))
	case rowThread:
		s = threadRowText(r, w)
	case rowCard:
		s = r.text // drawn when the rows were made, w-1 cells
	default:
		t := cut(" "+r.text, w-1)
		switch {
		case r.warn:
			t = stWarn.Render(t)
		case r.dim:
			t = stDim.Render(t)
		}
		s = t
	}
	switch {
	case cursor:
		return stCursor.Render(mark) + s
	case inCard:
		return stDim.Render(mark) + s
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

// shownRows is how many of the diff's rows show on the screen, as they are drawn: in the
// review screen, under the tabs' heading and with the conversation's pane when it is open
// (tabsView.lines), or on its own (#270).
func (d *diffView) shownRows(m *Model) int {
	w, room := max(m.width, 20), m.frameRoom(d.keys(m))
	if _, ok := m.top().(*tabsView); ok {
		room = tabRoom(room)
		if m.convPane {
			w, room = besideConvPane(w, room)
		}
	}
	return m.diffRoom(w, room)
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
	if d.search.term != "" {
		switch {
		case s == "esc" && d.anchor < 0: // (a range begun ends first)
			d.search = diffSearch{}
			return nil
		case s == "n":
			d.searchStep(m, 1)
			return nil
		case s == "N":
			d.searchStep(m, -1)
			return nil
		}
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
	if s == "m" {
		toggleRaw(m) // the frames' Markdown drawn or raw
		return nil
	}
	if sd != nil {
		d.build(m)
	}
	// The keys of the thread the cursor is in come first; the conversation's pane takes its
	// keys outside the threads only (design-diff.md 4 章).
	var at *readmodel.Thread
	if sd != nil && d.anchor < 0 && d.cursor < len(d.rows) && d.rows[d.cursor].inThread() && d.rng.mode != app.RangeThread {
		at = m.findThread(d.rows[d.cursor].thread)
	}
	if at != nil {
		switch s {
		case "a", "e", "x":
			if m.unfoldFirst(*at) {
				return nil
			}
			if p, ok := m.threadProposal(*at); ok && s == "a" && m.readFirst(*at, p) {
				return nil
			}
		}
		if cmd, took := m.threadKey(*at, s); took {
			return cmd
		}
	} else if cmd, took := m.paneKey(s); took {
		return cmd
	}
	if sd == nil {
		if s == "q" || s == "esc" {
			m.pop()
		}
		return nil
	}
	switch s {
	case "r", "i", "a", "e", "x", "X", "tab":
		if d.anchor < 0 && d.rng.mode != app.RangeThread {
			m.setStatus(tThreadKeysOn.In(m.lang))
			return nil
		}
	}
	room := d.shownRows(m)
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
		if d.cursor < len(d.rows) && d.rows[d.cursor].inThread() {
			return m.showFixes(d.rows[d.cursor].thread, false)
		}
		if d.rng.mode == app.RangeThread {
			m.setStatus(tDiffShowingFixes.In(m.lang))
			return nil
		}
		m.setStatus(tDiffFOnThread.In(m.lang))
	case "j", "down":
		d.cursor = d.moveTo(1)
	case "k", "up":
		d.cursor = d.moveTo(-1)
	case "ctrl+d", "pgdown":
		d.cursor = d.moveTo(pageStep(room, "ctrl+d"))
	case "ctrl+u", "pgup":
		d.cursor = d.moveTo(pageStep(room, "ctrl+u"))
	case "ctrl+f", "ctrl+b":
		d.cursor = d.moveTo(pageStep(room, s))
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
			m.setStatus(tDiffNoMoreFiles.In(m.lang))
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
		m.setStatus(tDiffNoMoreThreads.In(m.lang))
	case "z":
		// The thread at the cursor, or under the diff's line it is on (design-diff.md 3 章).
		id := d.threadAt()
		th := m.findThread(id)
		if th == nil {
			m.setStatus(tDiffNoThreadHere.In(m.lang))
			return nil
		}
		d.setOpen(m, id, !d.threadOpen(m, *th))
		d.anchor = -1
		d.build(m)
	case "Z":
		// Fold every thread when one is open, open them all when none is.
		if m.ov == nil {
			return nil
		}
		// Judged on the threads this file shows (the whole PR's comments, other files' and
		// the hidden ones do not count); set on every thread the diff shows somewhere.
		anyOpen := false
		for _, r := range d.rows {
			if r.kind == rowThread {
				if th := m.findThread(r.thread); th != nil && d.threadOpen(m, *th) {
					anyOpen = true
					break
				}
			}
		}
		for _, th := range m.ov.Threads {
			if th.Anchor != nil || fileThread(th) {
				d.setOpen(m, th.ID, !anyOpen)
			}
		}
		d.anchor = -1
		d.build(m)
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
			m.setStatus(tDiffNoCommentFix.In(m.lang))
			return nil
		}
		if d.cursor < len(d.rows) && d.rows[d.cursor].kind == rowLine {
			d.anchor = d.cursor
			m.setStatus(tDiffRangeStarted.In(m.lang))
		} else {
			m.setStatus(tDiffVOnLine.In(m.lang))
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
		case rowThread, rowCard:
			return m.openThread(r.thread)
		case rowLarge:
			d.openLarge(m)
			d.build(m)
		}
	}
	return nil
}

// threadAt is the thread the cursor is in (its heading or its frames), or, on a diff's line,
// the first thread under that line ("" for none).
func (d *diffState) threadAt() string {
	if d.cursor >= len(d.rows) {
		return ""
	}
	if r := d.rows[d.cursor]; r.inThread() {
		return r.thread
	} else if r.kind != rowLine {
		return ""
	}
	for i := d.cursor + 1; i < len(d.rows) && d.rows[i].inThread(); i++ {
		if d.rows[i].kind == rowThread {
			return d.rows[i].thread
		}
	}
	return ""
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
		return "", "", 0, 0, tDiffCOnLine.In(m.lang)
	}
	if f.PathAltered {
		return "", "", 0, 0, tDiffNoCommentName.In(m.lang)
	}
	if m.dview.rng.mode == app.RangeThread {
		return "", "", 0, 0, tDiffNoCommentFix.In(m.lang)
	}
	side, start, line = m.pickLines()
	left := side == "LEFT"
	// Since the last hand-off, the base's side is the head handed off; a comment goes on
	// the change's diff (base…head), so the lines must be in one of its hunks too.
	if m.sinceNarrowed() {
		if left {
			return "", "", 0, 0, tDiffNoCommentRemoved.In(m.lang)
		}
		if !m.inWholeDiff(f.Path, start, line) {
			return "", "", 0, 0, tDiffNoCommentOutside.In(m.lang)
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
		return tFilesTitle.In(m.lang)
	}
	return tTreeTitle.F(m.lang, len(sd.Files))
}

func (*filesView) keys(m *Model) string { return tKeyToFile.In(m.lang) }

func (*filesView) help(m *Model) []string { return helpOf(m, tFilesHelp) }

func (fv *filesView) lines(m *Model, w, room int) []string {
	sd := m.shown()
	if sd == nil {
		return []string{tListLoading.In(m.lang)}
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
			stats = tBinary.In(m.lang)
		}
		unresolved := ""
		if n := m.unresolvedIn(f.Path); n > 0 {
			unresolved = tListUnresolved.F(m.lang, n)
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
