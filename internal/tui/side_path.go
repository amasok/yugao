package tui

// The diff side by side (openspec/changes/side-diff design.md 2 and 3 章): which rows of
// the diff are on the left (before) and on the right (after), what is level with what, and
// which row each side starts at for a cursor. It knows nothing of what a row says: the
// screen gives it each row's side, kind and height (sideRow).
//
// A row of the diff takes one or more lines of the screen (a long line is folded); a line of
// the screen is called a cell here, so that it is not taken for a line of the diff.

// The two sides, the index of every pair here.
const (
	sideLeft  = 0 // before: the lines deleted
	sideRight = 1 // after: the lines added
)

// sideOn is where a row of the diff is shown.
type sideOn uint8

const (
	onBoth sideOn = iota
	onLeft
	onRight
)

// has is whether a row shown on is on side s.
func (on sideOn) has(s int) bool {
	return on == onBoth || (on == onLeft) == (s == sideLeft)
}

// sideKind is what a row is to the sides.
type sideKind uint8

const (
	sideText    sideKind = iota // a line not changed, a hunk's heading, a note
	sideChanged                 // a line deleted (on the left) or added (on the right)
	sideCard                    // a thread's heading or a line of its frames
)

// sideRow is a row of the diff, as the sides need it.
type sideRow struct {
	on   sideOn
	kind sideKind
	tall [2]int // how many cells it takes on each side (less than 1: one)
	prop int    // the proposal it is a line of, its rows next to each other (0: none)
}

// height is how many cells r takes on side s.
func (r sideRow) height(s int) int { return max(r.tall[s], 1) }

// sideCell is a cell of a side: the part-th cell (from 0) of a row.
type sideCell struct{ row, part int }

// sideBlock is a run of lines changed: on each side the cells from top up to end, the
// frames between its lines counted, those after its last line not. A side with no line has
// top == end, the place the other side's lines go in.
type sideBlock struct {
	top, end [2]int
	change   sideChange
}

// sides is a file's diff side by side.
type sides struct {
	rows  []sideRow
	cells [2][]sideCell
	// path is the steps through the file, in order: the cell of the left and the cell of the
	// right that are level with each other. A side that has no more cells is at their number.
	path [][2]int
	// step is the step of each cell of a side: what it is level with. A line's is the first
	// one at it, a frame's its own. (One more at the end, where a side waits past its last.)
	step   [2][]int
	first  [2][]int // for each row, its first cell on a side (-1: not on it)
	blocks []sideBlock
}

// makeSides puts rows side by side.
func makeSides(rows []sideRow) *sides {
	s := &sides{rows: rows}
	for side := range s.first {
		s.first[side] = make([]int, len(rows))
		for i := range s.first[side] {
			s.first[side][i] = -1
		}
	}
	for i := 0; i < len(rows); {
		if rows[i].on == onBoth {
			s.addBoth(i)
			i++
			continue
		}
		end := i
		for end < len(rows) && rows[end].on != onBoth {
			end++
		}
		s.addRun(i, end)
		i = end
	}
	return s
}

// addCells puts row i's cells on a side.
func (s *sides) addCells(i, side int) {
	s.first[side][i] = len(s.cells[side])
	for part := range s.rows[i].height(side) {
		s.cells[side] = append(s.cells[side], sideCell{i, part})
	}
}

// addBoth puts row i on both sides: level with itself, the side it takes fewer cells of
// waiting at its last one.
func (s *sides) addBoth(i int) {
	l, r := len(s.cells[sideLeft]), len(s.cells[sideRight])
	s.addCells(i, sideLeft)
	s.addCells(i, sideRight)
	// A side that waited while the run before went by waited at this row's first cell: those
	// steps are not its own.
	s.step[sideLeft], s.step[sideRight] = s.step[sideLeft][:l], s.step[sideRight][:r]
	nl, nr := s.rows[i].height(sideLeft), s.rows[i].height(sideRight)
	for t := range max(nl, nr) {
		s.addStep(l+min(t, nl-1), r+min(t, nr-1))
	}
}

// addStep puts a step at the end of the path. A cell keeps the first step that is at it:
// the steps are in order, so a cell not met yet is the next one of its side.
func (s *sides) addStep(l, r int) {
	for side, c := range [2]int{l, r} {
		if c == len(s.step[side]) {
			s.step[side] = append(s.step[side], len(s.path))
		}
	}
	s.path = append(s.path, [2]int{l, r})
}

// addRun puts the rows from i up to end, each on one side only. The two sides' lines go in
// proportion, so that both come to the end of the run together; a frame is not counted in
// it: the other side waits while it goes by.
func (s *sides) addRun(i, end int) {
	at := [2]int{len(s.cells[sideLeft]), len(s.cells[sideRight])}
	var lines [2][]int // the cells of the run's lines, the frames left out
	var b sideBlock
	var changed [2]bool
	for ; i < end; i++ {
		side := sideLeft
		if s.rows[i].on == onRight {
			side = sideRight
		}
		if s.rows[i].kind == sideChanged {
			if !changed[sideLeft] && !changed[sideRight] {
				for o := range b.top { // where they go in on a side that has none
					b.top[o], b.end[o] = len(s.cells[o]), len(s.cells[o])
				}
			}
			if !changed[side] {
				b.top[side], changed[side] = len(s.cells[side]), true
			}
		}
		from := len(s.cells[side])
		s.addCells(i, side)
		if s.rows[i].kind != sideCard {
			for c := from; c < len(s.cells[side]); c++ {
				lines[side] = append(lines[side], c)
			}
		}
		if s.rows[i].kind == sideChanged {
			b.end[side] = len(s.cells[side])
		}
	}
	switch {
	case changed[sideLeft] && changed[sideRight]:
		b.change = changeBoth
	case changed[sideLeft]:
		b.change = changeDeleted
	case changed[sideRight]:
		b.change = changeAdded
	}
	if b.change != changeNone {
		s.blocks = append(s.blocks, b)
	}

	n, m := len(lines[sideLeft]), len(lines[sideRight])
	for side := range lines {
		lines[side] = append(lines[side], len(s.cells[side]))
	}
	most := max(n, m)
	for t := 0; t <= most; t++ {
		a, c := 0, 0
		if most > 0 {
			a, c = t*n/most, t*m/most
		}
		for side, line := range [2]int{lines[sideLeft][a], lines[sideRight][c]} {
			for ; at[side] < line; at[side]++ { // the frames before the line
				s.addStep(at[sideLeft], at[sideRight])
				// Its own step: not one where it waited for the other side's frames.
				s.step[side][at[side]] = len(s.path) - 1
			}
		}
		if t == most {
			break
		}
		s.addStep(at[sideLeft], at[sideRight])
		if (t+1)*n/most > a {
			at[sideLeft]++
		}
		if (t+1)*m/most > c {
			at[sideRight]++
		}
	}
}

// sideHigh is how far down the screen the cursor's row starts (from 0), of room cells.
func sideHigh(room int) int { return max(room, 0) / 3 }

// sideMost is how many cells a row takes at most: those from sideHigh down, so that the
// cursor's row is always seen whole.
func sideMost(room int) int { return max(room-sideHigh(room), 1) }

// place is the side the cursor is on and the first cell of its row there: side, or the
// other one when its row is not on side. ok is false when there are no rows.
func (s *sides) place(cursor, side int) (at, cell int, ok bool) {
	if len(s.rows) == 0 {
		return side, 0, false
	}
	cursor = min(max(cursor, 0), len(s.rows)-1)
	if s.first[side][cursor] < 0 {
		side = 1 - side
	}
	return side, s.first[side][cursor], true
}

// tops is the cell each side starts at, with the cursor on a row and a side and room cells
// of height. It goes by the cursor alone: its row (or in a proposal, a line of it that
// shows it whole: held) is put sideHigh down, and the other side's cell that is level with
// it beside it; at the ends of the file each side stops at its own.
func (s *sides) tops(cursor, side, room int) (left, right int) {
	side, cell, ok := s.place(cursor, side)
	if !ok {
		return 0, 0
	}
	p := s.path[s.step[side][s.held(side, cell, room)]]
	top := func(side int) int {
		return max(min(p[side]-sideHigh(room), len(s.cells[side])-room), 0)
	}
	return top(sideLeft), top(sideRight)
}

// held is the cell of a side that is put sideHigh down when the cursor's row starts at
// cell: that one, or in a proposal the line below it that leaves the whole proposal on the
// screen (one taller than the screen fills it).
func (s *sides) held(side, cell, room int) int {
	cells := s.cells[side]
	prop := s.rows[cells[cell].row].prop
	if prop == 0 {
		return cell
	}
	from, end := cell, cell+1
	for from > 0 && s.rows[cells[from-1].row].prop == prop {
		from--
	}
	for end < len(cells) && s.rows[cells[end].row].prop == prop {
		end++
	}
	high := sideHigh(room)
	return max(cell, from+min(max(high+end-from-room, 0), high))
}

// across is the row the cursor goes to on side to: its own when that is on both sides,
// otherwise the one level with it; from a frame there, the nearest line above it, and past
// the last row, the last one.
func (s *sides) across(cursor, to int) int {
	from, cell, ok := s.place(cursor, 1-to)
	if !ok || from == to || len(s.cells[to]) == 0 {
		return cursor
	}
	row := s.cells[from][cell].row
	if s.rows[row].on == onBoth {
		return row
	}
	c := min(s.path[s.step[from][cell]][to], len(s.cells[to])-1)
	for c > 0 && s.rows[s.cells[to][c].row].kind == sideCard {
		c--
	}
	return s.cells[to][c].row
}
