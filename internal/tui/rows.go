package tui

import (
	"strings"

	"github.com/amasok/yugao/internal/codelex"
	"github.com/amasok/yugao/internal/readmodel"
)

type rowKind int

const (
	rowInfo   rowKind = iota // a note: renamed, binary, direction controls, a group's title
	rowHunk                  // @@ -a,b +c,d @@
	rowLine                  // a line of a hunk
	rowThread                // a thread's heading (▾ open, ▸ folded) put in the diff
	rowLarge                 // the folded big file (enter opens it)
	rowCard                  // a line of a thread's frames (threadcard.go), drawn already
	rowBody                  // a line of a pull request's title or body (bodyview.go)
	rowSpace                 // a hunk changed in spaces only, folded (diff_space.go; enter opens it)
)

// row is one line of the diff screen.
type row struct {
	kind   rowKind
	hunk   int // the hunk of a line row
	line   readmodel.DiffLine
	lineAt int // the number of a line row in its hunk's lines as shown (shownLines)
	codeAt int // its number in the hunk's lines as read: what its colours are kept by
	// was is the removed line of a pair shown as one (isPair), wasAt its codeAt: what the side
	// before shows of the row (before).
	was    *readmodel.DiffLine
	wasAt  int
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
	// mark is what is written right of a line of a layer's diff (diff_stack.go: "↑ #368",
	// "#364"; "" nothing).
	mark string
	// Put on when the row is drawn (diffView.searchRow): the matches of the search on a
	// line, the number of the one gone to in them (outside them: none), and whether an agent
	// pointed at the line.
	found   []searchHit
	foundAt int
	pointed bool
	// coded: a line drawn in the colours of its code, spans what is known of it so far
	// (diff_color.go; Model.codeRowOf).
	coded bool
	spans []codelex.Span
	// words are the parts of a line's text that changed (diff_words.go; Model.wordRowOf).
	words []wordSpan

	// Side by side (side_view.go). left: a thread's row, the thread on the base's side; prop:
	// a line of a proposal that waits; bars are the range threads over a line, of each side.
	left bool
	prop bool
	bars [2]rangeBar
	// half is the side the row is drawn on (onBoth: whole, as in one column), put on when it
	// is drawn (onSide).
	half sideOn
	// A line folded over several cells of its side (side_fold.go; foldedAt): folded, piece is
	// the part of its text in the cell drawn; cont, the cell is not the line's first.
	folded, cont bool
	piece        string
}

// rangeBar is the bar of a range thread beside a line (on: there is one).
type rangeBar struct {
	on    bool
	shape lineShape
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
	// sides are the rows side by side (side_path.go; nil: in one column), and side the one
	// the cursor is on (sideLeft, sideRight).
	sides *sides
	side  int
	// sideRoom is how many lines of the screen the sides were made for, lineFolds the lines
	// that take several of them, by their rows (side_fold.go); wasFolds, those of the pairs
	// as the side before shows them (foldOn).
	sideRoom            int
	lineFolds, wasFolds map[int]*lineFold
}

// askMD asks again for the frames' bodies not drawn yet (build asked for them once; the
// drawing command collects what a drawing of the screen asks for).
func (d *rowList) askMD(m *Model) {
	for _, j := range d.mdJobs {
		m.mdWant(j)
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
		if isPair(r.line) { // as its added line alone: the same line with the spaces shown again
			return rowID{kind: rowLine, lineKind: r.line.Kind, new: r.line.New}
		}
		return rowID{kind: rowLine, lineKind: r.line.Kind, old: r.line.Old, new: r.line.New}
	case rowSpace:
		return rowID{kind: rowSpace, block: r.block}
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
