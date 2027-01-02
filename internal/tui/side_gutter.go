package tui

// The gutter between the two sides of the diff (openspec/changes/archive/2027-01-02-side-diff design.md 5 章):
// each block of lines changed has a bracket along it on each side, and a line joins the two.
// A block on one side only is joined to the place between two rows where it goes in on the
// other.

// sideGutter is how many cells wide the gutter is: a bracket at each end, and between them
// the rails, where the lines go up and down.
const (
	sideGutter = 5
	sideRails  = sideGutter - 2
)

// sideChange is what a block does to the file: the gutter's lines are coloured by it.
type sideChange uint8

const (
	changeNone sideChange = iota
	changeAdded
	changeDeleted
	changeBoth // lines deleted and lines added
)

// gutterLine is a line drawn in a cell of the gutter.
type gutterLine uint8

const (
	gutterNone        gutterLine = iota
	gutterAcross                 // ─
	gutterDown                   // │
	gutterTopLeft                // ╭
	gutterTopRight               // ╮
	gutterBottomLeft             // ╰
	gutterBottomRight            // ╯
	gutterTeeRight               // ├
	gutterTeeLeft                // ┤
	gutterTeeDown                // ┬
	gutterTeeUp                  // ┴
	gutterUnder                  // ▁ the lower edge of a row
	gutterOver                   // ▔ the upper edge of a row
)

// glyph is what l is drawn with in the set g: one cell.
func (l gutterLine) glyph(g *glyphSet) string {
	switch l {
	case gutterAcross:
		return g.Rule
	case gutterDown:
		return g.Sep
	case gutterTopLeft:
		return g.Round.TopLeft
	case gutterTopRight:
		return g.Round.TopRight
	case gutterBottomLeft:
		return g.Round.BottomLeft
	case gutterBottomRight:
		return g.Round.BottomRight
	case gutterTeeRight:
		return g.Tee
	case gutterTeeLeft:
		return g.TeeLeft
	case gutterTeeDown:
		return g.TeeDown
	case gutterTeeUp:
		return g.TeeUp
	case gutterUnder:
		return g.Under
	case gutterOver:
		return g.Over
	}
	return " "
}

// gutterCell is a cell of the gutter: its line, and the change of the block it is of.
type gutterCell struct {
	line   gutterLine
	change sideChange
}

// gutter is the gutter's rows, room of them, with the sides starting at the cells left and
// right (tops) and the cursor on the screen's row cursorY.
func (s *sides) gutter(left, right, room, cursorY int) [][sideGutter]gutterCell {
	room = max(room, 0)
	out := make([][sideGutter]gutterCell, room)
	for _, j := range s.joins([2]int{left, right}, room, cursorY) {
		j.draw(room, func(y, x int, l gutterLine) {
			out[y][x] = gutterCell{l, j.change}
		})
	}
	return out
}

// gutterJoin is a block as the gutter draws it: its rows on the screen (those out of it
// too, above 0 or from room on) and the line that joins them.
type gutterJoin struct {
	change   sideChange
	top, end [2]int // the rows of each side, from top up to end
	// met: a line joins the sides, from the row at[sideLeft] to at[sideRight]. On a side
	// with no lines it is at the edge of that row, edge (gutterUnder or gutterOver).
	met  bool
	at   [2]int
	edge gutterLine
	rail int // the cell it goes up or down in (1 to sideRails), when the two rows differ
}

func (j *gutterJoin) turns() bool { return j.met && j.at[sideLeft] != j.at[sideRight] }
func (j *gutterJoin) goesDown() bool {
	return j.at[sideLeft] < j.at[sideRight]
}
func (j *gutterJoin) low() int  { return min(j.at[sideLeft], j.at[sideRight]) }
func (j *gutterJoin) high() int { return max(j.at[sideLeft], j.at[sideRight]) }

// far is how far from the row y the farther end of j's line is.
func (j *gutterJoin) far(y int) int {
	return max(max(j.low()-y, y-j.low()), max(j.high()-y, y-j.high()))
}

// joins are the blocks seen on the screen, from the top, with their lines set.
func (s *sides) joins(tops [2]int, room, cursorY int) []*gutterJoin {
	var out []*gutterJoin
	for _, b := range s.blocks {
		j := &gutterJoin{change: b.change}
		seen := false
		for side := range tops {
			j.top[side], j.end[side] = b.top[side]-tops[side], b.end[side]-tops[side]
			if j.top[side] == j.end[side] { // an edge: the lower one of the last row too
				seen = seen || (j.top[side] >= 0 && j.top[side] <= room)
			} else {
				seen = seen || (j.end[side] > 0 && j.top[side] < room)
			}
		}
		if seen {
			j.meet(room)
			out = append(out, j)
		}
	}
	setRails(out, cursorY)
	return out
}

// meet sets where j's line starts and ends.
func (j *gutterJoin) meet(room int) {
	for side, other := range [2]int{sideRight, sideLeft} {
		if j.top[side] == j.end[side] {
			j.meetEdge(side, other)
			return
		}
	}
	l, r := sideLeft, sideRight
	first := max(j.top[l], j.top[r], 0)
	switch {
	case first < min(j.end[l], j.end[r], room): // both are on this row: straight across
		j.met, j.at = true, [2]int{first, first}
	case j.top[r] >= j.end[l]:
		j.met, j.at = true, [2]int{j.end[l] - 1, j.top[r]}
	case j.top[l] >= j.end[r]:
		j.met, j.at = true, [2]int{j.top[l], j.end[r] - 1}
	}
	// Otherwise they are level only out of the screen: no line.
}

// meetEdge is meet for a block that has lines on the side with only: on the side none they
// go in above the row edge. The line is at the lower edge of the row before when it goes
// down to the block or the block is level with it, at the upper edge of the row after when
// it goes up.
func (j *gutterJoin) meetEdge(none, with int) {
	edge, top, last := j.top[none], j.top[with], j.end[with]-1
	j.met, j.edge = true, gutterUnder
	j.at[none] = edge - 1
	switch {
	case top > edge:
		j.at[with] = top
	case last < edge:
		j.edge = gutterOver
		j.at[none], j.at[with] = edge, last
	case edge >= 1:
		j.at[with] = edge
	default: // above the screen
		j.met = false
	}
}

// setRails gives each line that goes up or down its rail, so that no two are in the same
// cell: of those going down together the lower one is more to the left, of those going up
// more to the right. Where there is no rail left, or one going up and the next going down
// want the same row, the line farther from the cursor is not drawn.
func setRails(joins []*gutterJoin, cursorY int) {
	for i := 1; i < len(joins); i++ {
		a, b := joins[i-1], joins[i]
		if a.turns() && b.turns() && a.goesDown() != b.goesDown() && a.high() >= b.low() {
			if a.far(cursorY) >= b.far(cursorY) {
				a.met = false
			} else {
				b.met = false
			}
		}
	}
	var turning []*gutterJoin
	for {
		turning = turning[:0]
		for _, j := range joins {
			if j.turns() {
				turning = append(turning, j)
			}
		}
		if railsFit(turning) {
			break
		}
		farthest := turning[0]
		for _, j := range turning[1:] {
			if j.far(cursorY) > farthest.far(cursorY) {
				farthest = j
			}
		}
		farthest.met = false
	}
	for i, j := range turning {
		alone := (i == 0 || turning[i-1].high() < j.low()) &&
			(i == len(turning)-1 || turning[i+1].low() > j.high())
		if alone {
			j.rail = (1 + sideRails) / 2
		}
	}
}

// railsFit sets the rails of the lines turning, and is whether there are enough.
func railsFit(turning []*gutterJoin) bool {
	fit := true
	set := func(j *gutterJoin, beside []*gutterJoin) {
		j.rail = 1
		for _, o := range beside {
			if o.goesDown() == j.goesDown() && o.low() <= j.high() && j.low() <= o.high() {
				j.rail = max(j.rail, o.rail+1)
			}
		}
		fit = fit && j.rail <= sideRails
	}
	for i := len(turning) - 1; i >= 0; i-- {
		if turning[i].goesDown() {
			set(turning[i], turning[i+1:])
		}
	}
	for i, j := range turning {
		if !j.goesDown() {
			set(j, turning[:i])
		}
	}
	return fit
}

// draw gives put each cell of j on a screen of room rows, once.
func (j *gutterJoin) draw(room int, put func(y, x int, l gutterLine)) {
	on := func(y, x int, l gutterLine) {
		if y >= 0 && y < room {
			put(y, x, l)
		}
	}
	for side := range j.top {
		for y := max(j.top[side], 0); y < min(j.end[side], room); y++ {
			put(y, side*(sideGutter-1), j.bracket(side, y))
		}
	}
	if !j.met {
		return
	}
	if !j.turns() {
		for x := 1; x <= sideRails; x++ {
			on(j.at[sideLeft], x, gutterAcross)
		}
		return
	}
	corner := [2]gutterLine{gutterBottomRight, gutterTopLeft}
	if j.goesDown() {
		corner = [2]gutterLine{gutterTopRight, gutterBottomLeft}
	}
	for side, y := range j.at {
		// The cells from the side to the rail; an edge has no bracket and no corner.
		from, end := 1, j.rail
		if side == sideRight {
			from, end = j.rail+1, sideGutter-1
		}
		line := gutterAcross
		if j.top[side] == j.end[side] {
			line = j.edge
			if side == sideRight {
				from, end = j.rail, sideGutter
			} else {
				from, end = 0, j.rail+1
			}
		} else {
			on(y, j.rail, corner[side])
		}
		for x := from; x < end; x++ {
			on(y, x, line)
		}
	}
	for y := j.low() + 1; y < j.high(); y++ {
		on(y, j.rail, gutterDown)
	}
}

// bracket is the line of j's bracket on a side at the row y, one of its rows.
func (j *gutterJoin) bracket(side, y int) gutterLine {
	first, last := y == j.top[side], y == j.end[side]-1
	joined := j.met && y == j.at[side]
	pick := func(left, right gutterLine) gutterLine {
		if side == sideLeft {
			return left
		}
		return right
	}
	switch {
	case first && last:
		return gutterAcross
	case first && joined:
		return gutterTeeDown
	case first:
		return pick(gutterTopRight, gutterTopLeft)
	case last && joined:
		return gutterTeeUp
	case last:
		return pick(gutterBottomRight, gutterBottomLeft)
	case joined:
		return pick(gutterTeeRight, gutterTeeLeft)
	}
	return gutterDown
}
