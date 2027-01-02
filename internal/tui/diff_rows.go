package tui

import (
	"fmt"
	"sort"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/readmodel"
)

// The rows of the diff screen (diffState.build): the file's notes, its hunks' lines with the
// threads under them, and the threads that have no line in them.

// fileThreads are the change's threads as the diff of one file shows them.
type fileThreads struct {
	lines []readmodel.Thread // those at a line of the file, outdated ones too
	file  []readmodel.Thread // GitHub's on the whole file
	wide  int                // the comments on the whole pull request
}

// threadsOf divides the change's threads for f's diff.
func (m *Model) threadsOf(f *readmodel.DiffFile) fileThreads {
	var ft fileThreads
	// The fix commits' diff has the lines of each commit, not the head's: no thread is
	// at its lines.
	if m.ov == nil || m.dview.rng.mode == app.RangeThread {
		return ft
	}
	for _, th := range m.ov.Threads {
		switch {
		case th.Anchor != nil:
			if threadPath(th) == f.Path {
				ft.lines = append(ft.lines, th)
			}
		case fileThread(th):
			if th.GitHub.Path == f.Path {
				ft.file = append(ft.file, th)
			}
		case th.About != nil:
			// The title's and the body's are on their own screen (bodyview.go).
		default:
			ft.wide += commentCount(th)
		}
	}
	return ft
}

// rowMaker makes the rows of the file f in w cells.
type rowMaker struct {
	d    *diffState
	m    *Model
	f    *readmodel.DiffFile
	w    int
	numW int // the cells of a line's number
	// col is the cells after the cursor's mark to the start of a line's text, where the
	// threads' frames start; cardW is their width.
	col   int
	cardW int
	sides bool // side by side: col and cardW are a side's (inSides)
}

func newRowMaker(d *diffState, m *Model, f *readmodel.DiffFile, w int) *rowMaker {
	numW := numWidth(f)
	col := 2*numW + 4
	if w < 60 {
		col = 1
	}
	return &rowMaker{d: d, m: m, f: f, w: w, numW: numW, col: col, cardW: max(w-1-col, 1)}
}

// rows are all the rows of the file.
func (k *rowMaker) rows() []row {
	ft := k.m.threadsOf(k.f)
	rows := k.notes(ft.wide)
	// A file's comments (GitHub's file threads) at its top, before the hunks (design-diff.md
	// 2.7).
	rows = append(rows, k.group("file", tGroupFile.F(k.m.lang, len(ft.file)), ft.file)...)
	lt := k.m.atLines(ft.lines)
	if r, ok := k.notShown(lt); ok {
		rows = append(rows, r)
		return append(rows, k.group("lines", tGroupFile.F(k.m.lang, len(ft.lines)), ft.lines)...)
	}
	body, placed := k.hunks(lt)
	before := lt.between(k.f, placed)
	for hi, hr := range body {
		rows = append(rows, k.outside(before[hi])...)
		rows = append(rows, hr...)
	}
	rows = append(rows, k.outside(before[len(k.f.Hunks)])...)
	// The outdated threads at the file's end (design-diff.md 2.6), folded at first.
	return append(rows, k.group("outdated", tGroupOutdated.F(k.m.lang, len(lt.outdated)), lt.outdated)...)
}

// notes are the rows at the top: what the diff, its range and the file are. wide is the count
// of the comments on the whole pull request.
func (k *rowMaker) notes(wide int) []row {
	m, f, sd := k.m, k.f, k.m.shown()
	var rows []row
	if sd.Note != "" {
		rows = append(rows, row{kind: rowInfo, warn: true, text: "⚠ " + sd.Note.String()})
	}
	// A layer of a stack: that the lower layer changed, what the diff from the trunk has.
	rows = append(rows, m.stackNotes()...)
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
	rows = append(rows, k.spaceNotes()...)
	if f.OldPath != "" {
		rows = append(rows, row{kind: rowInfo, text: statusLetter(f.Status) + " " + oneLine(f.OldPath) + " " + gl().RightArrow + " " + oneLine(f.Path)})
	}
	return rows
}

// notShown is the row in place of the lines of a file that does not show them: a binary one,
// or a big one not opened.
func (k *rowMaker) notShown(lt *lineThreads) (row, bool) {
	if k.f.Binary {
		return row{kind: rowInfo, text: tBinary.In(k.m.lang)}, true
	}
	if n := k.shownCount(lt); n > largeLines && !k.d.open[k.m.rowsKey(k.f)] {
		return row{kind: rowLarge, warn: true, text: tDiffLarge.F(k.m.lang, n)}, true
	}
	return row{}, false
}

// thread is th's heading and, open, its frames.
func (k *rowMaker) thread(th readmodel.Thread) []row {
	return k.d.threadCard(k.m, th, k.col, k.col, k.cardW)
}

// group is a band and ths under it (nothing without threads). A band's row is told by its id
// (block), not by its text of counts and rules, so that the cursor on it stays there when the
// rows are made again.
func (k *rowMaker) group(id, title string, ths []readmodel.Thread) []row {
	if len(ths) == 0 {
		return nil
	}
	out := []row{{kind: rowInfo, dim: true, block: "band:" + id, text: band(title, k.w)}}
	for _, th := range ths {
		out = append(out, k.thread(th)...)
	}
	return out
}

// hunks are each hunk's rows: its heading and its lines, the threads under theirs. placed are
// the threads put there, by id.
func (k *rowMaker) hunks(lt *lineThreads) (body [][]row, placed map[string]bool) {
	placed = map[string]bool{}
	marks := k.m.marksOf(k.f) // (nil until they are read: the rows are made again then)
	pointed := k.m.pointedHere()
	for hi, h := range k.f.Hunks {
		lines := k.m.hunkLines(k.d.file, hi, h)
		if k.foldsHunk(hi, lines, lt, pointed) {
			body = append(body, []row{k.foldedHunk(hi, lines)})
			continue
		}
		hr := []row{{kind: rowHunk, text: hunkText(h)}}
		for li, l := range lines {
			r := row{kind: rowLine, hunk: hi, line: l.DiffLine, lineAt: li, codeAt: l.at, numW: k.numW}
			if l.del >= 0 {
				r.was, r.wasAt = &h.Lines[l.del], l.del
			}
			r.rangeShape, r.ranged = lt.ranged(r.line)
			if k.sides && r.ranged {
				r.bars = [2]rangeBar{lt.barOn("LEFT", r.line), lt.barOn("RIGHT", r.line)}
			}
			r.mark = k.m.lineMark(marks, r.line)
			hr = append(hr, r)
			for _, th := range lt.under(r.line) {
				if !placed[th.ID] {
					placed[th.ID] = true
					if isPair(r.line) && th.Anchor.Side == "LEFT" {
						hr = append(hr, k.oldThread(th)...)
					} else {
						hr = append(hr, k.thread(th)...)
					}
				}
			}
		}
		body = append(body, hr)
	}
	return body, placed
}

// hunkText is a hunk's heading.
func hunkText(h readmodel.DiffHunk) string {
	return fmt.Sprintf("@@ -%d,%d +%d,%d @@", h.OldStart, h.OldLines, h.NewStart, h.NewLines)
}

// outside are the threads on lines outside the hunks, each line's under a band naming it
// (design-diff.md 2.5).
func (k *rowMaker) outside(ths []readmodel.Thread) []row {
	var out []row
	last := ""
	for _, th := range ths {
		line := th.Anchor.Current.Line
		if id := "band:out:" + th.Anchor.Side + ":" + itoa(line); id != last {
			out = append(out, row{kind: rowInfo, dim: true, block: id, text: band(tDiffOutside.F(k.m.lang, line), k.w)})
			last = id
			// The head's line under the band (design-diff.md 2.5): a LEFT line is not on
			// the head, so its band is all.
			if th.Anchor.Side == "RIGHT" {
				out = append(out, k.d.headRows(k.m, th, id, k.numW)...)
			}
		}
		out = append(out, k.thread(th)...)
	}
	return out
}

type place struct {
	side string
	line int
}

// threadRange is the lines of a range thread, and the shape of their bar.
type threadRange struct {
	side     string
	from, to int
	shape    lineShape
}

// lineThreads are a file's threads by the line they point at now.
type lineThreads struct {
	all      []readmodel.Thread
	at       map[place][]readmodel.Thread
	ranges   []threadRange
	outdated []readmodel.Thread // those with no line now
	narrow   bool               // the diff is since the last hand-off (sinceNarrowed)
}

// atLines puts ths by their lines.
func (m *Model) atLines(ths []readmodel.Thread) *lineThreads {
	// Since the last hand-off, the base's side is the head handed off, not the change's
	// base: a thread on the base's side has no line here (design.md 3.3: 範囲の中にない行
	// のスレッドは出さない).
	lt := &lineThreads{all: ths, at: map[place][]readmodel.Thread{}, narrow: m.sinceNarrowed()}
	for _, th := range ths {
		if isOutdated(th) {
			lt.outdated = append(lt.outdated, th)
			continue
		}
		if lt.narrow && th.Anchor.Side == "LEFT" {
			continue
		}
		cur := th.Anchor.Current
		p := place{th.Anchor.Side, cur.Line}
		lt.at[p] = append(lt.at[p], th)
		if cur.StartLine > 0 && cur.StartLine < cur.Line {
			lt.ranges = append(lt.ranges, threadRange{th.Anchor.Side, cur.StartLine, cur.Line, threadShape(th)})
		}
	}
	return lt
}

// under are the threads at line l, the head's side first.
func (lt *lineThreads) under(l readmodel.DiffLine) []readmodel.Thread {
	var here []readmodel.Thread
	if l.Kind != "del" {
		here = append(here, lt.at[place{"RIGHT", l.New}]...)
	}
	if l.Kind != "add" || isPair(l) {
		here = append(here, lt.at[place{"LEFT", l.Old}]...)
	}
	return here
}

// ranged is the shape of the first range thread over line l (design-diff.md 2.3: one bar
// when they overlap, in the first one's color).
func (lt *lineThreads) ranged(l readmodel.DiffLine) (lineShape, bool) {
	return rangedBy(lt.ranges, l)
}

// barOn is the bar of the first range thread of side over line l.
func (lt *lineThreads) barOn(side string, l readmodel.DiffLine) rangeBar {
	var of []threadRange
	for _, s := range lt.ranges {
		if s.side == side {
			of = append(of, s)
		}
	}
	shape, on := rangedBy(of, l)
	return rangeBar{on: on, shape: shape}
}

// rangedBy is the shape of the first of ranges over line l.
func rangedBy(ranges []threadRange, l readmodel.DiffLine) (lineShape, bool) {
	for _, s := range ranges {
		n := l.New
		if s.side == "LEFT" {
			if l.Kind == "add" && !isPair(l) {
				continue
			}
			n = l.Old
		} else if l.Kind == "del" {
			continue
		}
		if n >= s.from && n <= s.to {
			return s.shape, true
		}
	}
	return 0, false
}

// between are the threads on lines outside f's hunks (not placed), in the order of their
// lines: [i] those before hunk i, the last those after them all. None since the last hand-off.
func (lt *lineThreads) between(f *readmodel.DiffFile, placed map[string]bool) [][]readmodel.Thread {
	before := make([][]readmodel.Thread, len(f.Hunks)+1)
	if lt.narrow {
		return before
	}
	var lost []readmodel.Thread
	for _, th := range lt.all {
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
	return before
}
