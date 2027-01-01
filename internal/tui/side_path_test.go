package tui

import (
	"fmt"
	"math/rand/v2"
	"slices"
	"testing"
)

// Each step of the path is level as design.md 3 章 says.
func TestSidePath(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, rows string
		want       [][2]int
	}{
		{"not changed", "==", [][2]int{{0, 0}, {1, 1}}},
		{"added: the left waits", "=++=", [][2]int{{0, 0}, {1, 1}, {1, 2}, {1, 3}}},
		{"in proportion", "=--++++=", [][2]int{{0, 0}, {1, 1}, {1, 2}, {2, 3}, {2, 4}, {3, 5}}},
		{"folded lines count", "-2+4=", [][2]int{{0, 0}, {0, 1}, {1, 2}, {1, 3}, {2, 4}}},
		{"a frame in the block: the left waits", "--+>>+=", [][2]int{{0, 0}, {1, 1}, {1, 2}, {1, 3}, {2, 4}}},
		{"frames on both sides", "=<>=", [][2]int{{0, 0}, {1, 1}, {2, 1}, {2, 2}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := makeSides(sideRowsOf(t, tc.rows)).path; !slices.Equal(got, tc.want) {
				t.Errorf("got  %v\nwant %v", got, tc.want)
			}
		})
	}
	// A row on both sides with fewer cells on one: that one waits at its last.
	s := makeSides([]sideRow{{tall: [2]int{1, 3}}, {}})
	if want := [][2]int{{0, 0}, {0, 1}, {0, 2}, {1, 3}}; !slices.Equal(s.path, want) {
		t.Errorf("got  %v\nwant %v", s.path, want)
	}
	// Frames at one place on both sides: the left's go by first, and those of the right are
	// level with what comes after them, the first too.
	s = makeSides(sideRowsOf(t, "=<<>>="))
	if got, want := s.step[sideRight][1:3], []int{3, 4}; !slices.Equal(got, want) {
		t.Errorf("the right's frames are at the steps %v, want %v", got, want)
	}
}

func TestSideAcross(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, rows       string
		cursor, to, want int
	}{
		{"its own row", "==-+=", 1, sideLeft, 1},
		{"its own row, after a run", "=+++=", 4, sideLeft, 4},
		{"the line level with it", "=--++++=", 5, sideLeft, 2},
		{"the line level with it, folded", "=-3+=", 1, sideRight, 2},
		{"the row after the place they go in", "=++=", 2, sideLeft, 3},
		{"past the last row", "=++", 2, sideLeft, 0},
		{"a frame there: the line above", "=-<<++++=", 6, sideLeft, 1},
		// A frame on the other side goes by before the line that is level: not taken for it.
		{"past a frame of the row before", "==>>>>>-+==", 7, sideRight, 8},
		{"and back", "==>>>>>-+==", 8, sideLeft, 7},
		{"past a frame on the left", "==<<<<-+==", 7, sideLeft, 6},
		{"past a frame in the block", "--+>>>>+==", 1, sideRight, 7},
		{"already there", "=-+=", 2, sideRight, 2},
		{"no row on that side", "++", 1, sideLeft, 1},
		{"no rows", "", 3, sideLeft, 3},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := makeSides(sideRowsOf(t, tc.rows)).across(tc.cursor, tc.to); got != tc.want {
				t.Errorf("got %d, want %d", got, tc.want)
			}
		})
	}
}

// Nothing to show and no room are not a crash, and the cursor past the rows is on the last.
func TestSideSmall(t *testing.T) {
	t.Parallel()
	for _, rows := range []string{"", "=", "+", "-", "<", "=-+>=", "=9-9+9="} {
		s := makeSides(sideRowsOf(t, rows))
		for room := -1; room <= 3; room++ {
			for cursor := -1; cursor <= len(s.rows); cursor++ {
				for side := range 2 {
					l, r := s.tops(cursor, side, room)
					if l < 0 || r < 0 || l > len(s.cells[sideLeft]) || r > len(s.cells[sideRight]) {
						t.Errorf("%q room %d: tops %d %d", rows, room, l, r)
					}
					if g := s.gutter(l, r, room, 0); len(g) != max(room, 0) {
						t.Errorf("%q room %d: a gutter of %d rows", rows, room, len(g))
					}
				}
			}
		}
	}
	for room, want := range map[int][2]int{0: {0, 1}, 1: {0, 1}, 2: {0, 2}, 3: {1, 2}, 22: {7, 15}} {
		if sideHigh(room) != want[0] || sideMost(room) != want[1] {
			t.Errorf("room %d: high %d, most %d, want %v", room, sideHigh(room), sideMost(room), want)
		}
	}
	// Room for one cell: the cursor's row is the one seen, on both sides.
	s := makeSides(sideRowsOf(t, "=-+="))
	if l, r := s.tops(3, sideRight, 1); l != 2 || r != 2 {
		t.Errorf("tops %d %d, want 2 2", l, r)
	}
}

// A proposal is put where all of it is seen; one taller than the screen fills it, and then
// goes by with the cursor.
func TestSideTopsProposal(t *testing.T) {
	t.Parallel()
	of := func(n int) *sides {
		rows := sideRowsOf(t, "==========+")
		for range n {
			rows = append(rows, sideRow{on: onRight, kind: sideCard, prop: 1})
		}
		return makeSides(append(rows, sideRowsOf(t, "====================")...))
	}
	for _, tc := range []struct{ tall, cursor, want int }{
		{5, 11, 8},   // it fits below the cursor's place (3)
		{8, 11, 9},   // one line more than fits there
		{10, 11, 11}, // as tall as the screen
		{15, 11, 11}, // taller: the screen is full of it
		{15, 14, 11}, // its fourth line comes to the cursor's place
		{15, 20, 17}, // and then it goes by with the cursor
	} {
		if _, r := of(tc.tall).tops(tc.cursor, sideRight, 10); r != tc.want {
			t.Errorf("a proposal of %d, the cursor on %d: the right starts at %d, want %d", tc.tall, tc.cursor, r, tc.want)
		}
	}
}

// randomSides is a diff made from rnd for a screen of room cells: blocks of every shape,
// lines folded (rows on both sides not always to the same height), frames and proposals.
func randomSides(rnd *rand.Rand, room int) []sideRow {
	var rows []sideRow
	folds := []float64{0, .15, .5}[rnd.IntN(3)]
	prop := 0
	tall := func() int {
		switch {
		case rnd.Float64() >= folds:
			return 1
		case rnd.Float64() < .2:
			return 1 + rnd.IntN(sideMost(room))
		}
		return min(2+rnd.IntN(3), sideMost(room))
	}
	add := func(n int, on sideOn, kind sideKind) {
		for range n {
			h := tall()
			r := sideRow{on: on, kind: kind, tall: [2]int{h, h}}
			if on == onBoth && rnd.Float64() < .1 {
				r.tall[sideRight] = tall()
			}
			rows = append(rows, r)
		}
	}
	cards := func(on sideOn, n int) {
		for left := n; left > 0; {
			of := 1 + rnd.IntN(left)
			p := 0
			if rnd.Float64() < .6 {
				prop++
				p = prop
			}
			for range of {
				rows = append(rows, sideRow{on: on, kind: sideCard, prop: p})
			}
			left -= of
		}
	}
	shapes := [][2]int{{0, 1}, {0, 3}, {0, 30}, {3, 0}, {1, 1}, {2, 5}, {6, 2}, {1, 3}, {20, 4}}
	rows = append(rows, sideRow{})
	for range 1 + rnd.IntN(9) {
		add(1+rnd.IntN(5), onBoth, sideText)
		if rnd.Float64() < .25 {
			cards([]sideOn{onLeft, onRight}[rnd.IntN(2)], 1+rnd.IntN(8))
			if rnd.Float64() < .5 {
				add(1, onBoth, sideText)
			}
		}
		if rnd.Float64() < .1 { // a line out of the hunks with its thread
			add(1, onBoth, sideText)
			add(1, onRight, sideText)
			cards(onRight, 1+rnd.IntN(4))
			add(1, onBoth, sideText)
		}
		shape := shapes[rnd.IntN(len(shapes))]
		for side, on := range []sideOn{onLeft, onRight} {
			for range shape[side] {
				add(1, on, sideChanged)
				if rnd.Float64() < .08 {
					cards(on, 1+rnd.IntN(6))
				}
			}
		}
	}
	if rnd.Float64() < .7 {
		add(1+rnd.IntN(3), onBoth, sideText)
	}
	return rows
}

// gutterArms are the sides of a cell a line comes to: l, r, u and d, and B and T for the
// lower and the upper edge of a row.
var gutterArms = map[gutterLine]string{
	gutterAcross: "lr", gutterDown: "ud",
	gutterTopLeft: "dr", gutterTopRight: "dl", gutterBottomLeft: "ur", gutterBottomRight: "ul",
	gutterTeeRight: "udr", gutterTeeLeft: "udl", gutterTeeDown: "lrd", gutterTeeUp: "lru",
	gutterUnder: "B", gutterOver: "T",
}

// checkGutter fails when two lines are in one cell, or a line ends where nothing meets it:
// but for the bracket of one line whose join is not drawn.
func checkGutter(joins []*gutterJoin, room int) error {
	g := make([][sideGutter]gutterLine, room)
	loose := make([][sideGutter]bool, room)
	for _, j := range joins {
		var err error
		j.draw(room, func(y, x int, l gutterLine) {
			if g[y][x] != gutterNone {
				err = fmt.Errorf("two lines at %d,%d", y, x)
			}
			g[y][x], loose[y][x] = l, !j.met
		})
		if err != nil {
			return err
		}
	}
	for y := range g {
		for x, l := range g[y] {
			for _, arm := range gutterArms[l] {
				dy, dx, want := 0, 0, ""
				switch arm {
				case 'l':
					dx, want = -1, "r"
				case 'r':
					dx, want = 1, "l"
				case 'u':
					dy, want = -1, "dB"
				case 'd':
					dy, want = 1, "uT"
				default:
					continue
				}
				if y+dy < 0 || y+dy >= room || x+dx < 0 || x+dx >= sideGutter {
					continue
				}
				met := false
				for _, a := range gutterArms[g[y+dy][x+dx]] {
					for _, w := range want {
						met = met || a == w
					}
				}
				if !met && !(l == gutterAcross && loose[y][x]) {
					return fmt.Errorf("a loose end (%c) at %d,%d", arm, y, x)
				}
			}
		}
	}
	return nil
}

// Diffs made at random, the cursor going down each side of them a row at a time, hold what
// design.md 3 and 5 章 say.
func TestSideRandom(t *testing.T) {
	t.Parallel()
	for seed := range uint64(1000) {
		rnd := rand.New(rand.NewPCG(seed, 7))
		room := 1 + rnd.IntN(40)
		rows := randomSides(rnd, room)
		s := makeSides(rows)
		for side := range 2 {
			if err := walkSide(s, side, room); err != nil {
				t.Errorf("seed %d, room %d, side %d: %v", seed, room, side, err)
				break
			}
		}
	}
}

// walkSide goes down a side of s, a row at a time, and looks at each screen.
func walkSide(s *sides, side, room int) error {
	cells := s.cells[side]
	if len(s.step[side]) < len(cells) {
		return fmt.Errorf("%d cells, %d of them on the path", len(cells), len(s.step[side]))
	}
	last := [2]int{}
	for i, r := range s.rows {
		if !r.on.has(side) {
			if s.first[side][i] >= 0 {
				return fmt.Errorf("row %d is on a side it is not on", i)
			}
			continue
		}
		pos := s.first[side][i]
		level := s.path[s.step[side][pos]]
		if level[side] != pos {
			return fmt.Errorf("row %d: the step is not at it: %v", i, level)
		}
		if r.on == onBoth && level[1-side] != s.first[1-side][i] {
			return fmt.Errorf("row %d: level with another row: %v", i, level)
		}
		if o := level[1-side]; r.kind != sideCard && o < len(s.cells[1-side]) && s.rows[s.cells[1-side][o].row].kind == sideCard {
			return fmt.Errorf("row %d: a line level with a frame", i)
		}
		if r.kind == sideCard && pos+1 < len(cells) && s.rows[cells[pos+1].row].kind == sideCard &&
			s.path[s.step[side][pos+1]][1-side] != level[1-side] {
			return fmt.Errorf("row %d: the other side goes on by a frame", i)
		}
		if to := s.across(i, 1-side); !s.rows[to].on.has(1 - side) {
			return fmt.Errorf("row %d: across to %d, not on that side", i, to)
		}

		l, rt := s.tops(i, side, room)
		tops := [2]int{l, rt}
		for o := range tops {
			if tops[o] < last[o] {
				return fmt.Errorf("row %d: back up from %v to %v", i, last, tops)
			}
			if tops[o] > max(len(s.cells[o])-room, 0) {
				return fmt.Errorf("row %d: past the end: %v", i, tops)
			}
		}
		last = tops
		y := pos - tops[side]
		if y < 0 || y+r.height(side) > room {
			return fmt.Errorf("row %d: at %d, %d tall, not all seen", i, y, r.height(side))
		}
		if r.prop != 0 && s.rows[cells[pos-1].row].prop != r.prop { // on its first line
			tall, seen := 0, 0
			for c, cell := range cells {
				if s.rows[cell.row].prop == r.prop {
					tall++
					if c >= tops[side] && c < tops[side]+room {
						seen++
					}
				}
			}
			if seen != min(tall, room) {
				return fmt.Errorf("row %d: %d of the proposal's %d lines are seen", i, seen, tall)
			}
		}
		if err := checkGutter(s.joins(tops, room, y), room); err != nil {
			return fmt.Errorf("row %d, tops %v: %w", i, tops, err)
		}
	}
	return nil
}
