package tui

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/termsafe"
)

// Ranges side by side and where what is written on them goes (openspec/changes/archive/2027-01-02-side-diff
// design.md 4 章): the place is what GitHub is sent.

// rangeOn starts a range on the line of kind numbered n and takes it to row to with j or k,
// and gives the rows it stopped at.
func rangeOn(t *testing.T, m *Model, from, side, to int) (ok bool) {
	t.Helper()
	d := m.dview
	d.anchor, d.cursor, d.side = -1, from, side
	d.settle()
	if d.side != side {
		t.Fatalf("row %d is not on side %d", from, side)
	}
	press(m, "V")
	key := "j"
	if to < from {
		key = "k"
	}
	for d.cursor != to {
		at := d.cursor
		press(m, key)
		if d.cursor == at {
			return false
		}
		if d.side != side || d.anchor != from {
			t.Fatalf("%s from row %d: side %d, range from %d", key, at, d.side, d.anchor)
		}
	}
	return true
}

// Every range of every hunk, on both sides, from both ends, goes to the lines picked and no
// others: on the base when the side before has a removed line in it or an added one between,
// on the head otherwise.
func TestSideRangePlaces(t *testing.T) {
	t.Parallel()
	type numbered struct{ old, now int }
	for _, tc := range []struct {
		name  string
		files []readmodel.DiffFile
		space bool
		w     int
	}{
		{"as it is", attackFiles(t), false, 160},
		{"folded", attackFiles(t), false, 96},
		{"spaces hidden", append(attackFiles(t), spaceFiles()...), true, 130},
	} {
		base, head, paired := 0, 0, 0
		m := diffModel(tc.files, sideAttackThreads()...)
		m.stack = nil
		m.pushView(m.newTabs(tabDiff))
		m.width, m.height, m.sideBy = tc.w, 30, true
		if tc.space {
			spacesHidden(m)
		}
		d := m.dview
		for file := range tc.files {
			m.gotoFile(file)
			if d.sides == nil {
				continue
			}
			for side := range 2 {
				for a, ra := range d.rows {
					if ra.kind != rowLine || !d.sides.rows[a].on.has(side) {
						continue
					}
					for b, rb := range d.rows {
						if rb.kind != rowLine || rb.hunk != ra.hunk || !d.sides.rows[b].on.has(side) || b-a > 14 || a-b > 14 {
							continue
						}
						if !rangeOn(t, m, a, side, b) {
							t.Fatalf("%s, file %d, side %d: row %d not reached from %d", tc.name, file, side, b, a)
						}
						var picked []numbered
						var del, add, pair bool
						for i := min(a, b); i <= max(a, b); i++ {
							r := d.rows[i]
							if r.kind != rowLine {
								continue
							}
							if !d.sides.rows[i].on.has(side) {
								add = add || r.line.Kind == "add"
								continue
							}
							picked = append(picked, numbered{r.line.Old, r.line.New})
							del, pair = del || r.line.Kind == "del", pair || isPair(r.line)
						}
						want := "RIGHT"
						if side == sideLeft && (del || add) {
							want = "LEFT"
							base++
						} else {
							head++
						}
						if pair {
							paired++
						}
						_, got, start, line, bad := m.lineTarget()
						if bad != "" || got != want {
							t.Fatalf("%s, file %d, side %d, rows %d-%d: %s %q, want %s", tc.name, file, side, a, b, got, bad, want)
						}
						// The lines of the hunk read that the place takes in are those picked.
						var in, of []int
						for _, l := range tc.files[file].Hunks[ra.hunk].Lines {
							n := l.New
							if want == "LEFT" {
								n = l.Old
							}
							if n > 0 && n >= start && n <= line {
								in = append(in, n)
							}
						}
						for _, p := range picked {
							if want == "LEFT" {
								of = append(of, p.old)
							} else {
								of = append(of, p.now)
							}
						}
						if !slices.Equal(in, of) {
							t.Fatalf("%s, file %d, side %d, rows %d-%d: %s %d-%d takes %v, picked %v", tc.name, file, side, a, b, got, start, line, in, of)
						}
					}
				}
			}
		}
		if base < 100 || head < 100 || tc.space && paired < 20 {
			t.Errorf("%s: %d ranges on the base, %d on the head, %d with a line of spaces", tc.name, base, head, paired)
		}
	}
}

// The places by hand, on the comps' file, and the lines told as they are picked.
func TestSideRangeByHand(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name     string
		kind     string
		n        int // where it starts: of the head, the base's for a removed line
		side     int
		keys     []string
		to       string
		from, at int
		said     string
	}{
		{"after", "add", 37, sideRight, []string{"j", "j", "j", "j", "j"}, "RIGHT", 37, 42, "37〜42 行目 (後) を選んでいます"},
		{"after, over removed lines", "context", 33, sideRight, []string{"j", "j"}, "RIGHT", 33, 35, "33〜35 行目 (後) を選んでいます"},
		{"before, removed lines", "del", 32, sideLeft, []string{"j"}, "LEFT", 32, 33, "32〜33 行目 (前) を選んでいます"},
		{"before, from a line not changed", "context", 33, sideLeft, []string{"j", "j"}, "LEFT", 30, 32, "30〜32 行目 (前) を選んでいます"},
		{"before, up", "del", 33, sideLeft, []string{"k", "k", "k"}, "LEFT", 30, 33, "30〜33 行目 (前) を選んでいます"},
		{"before, lines not changed", "context", 32, sideLeft, []string{"j"}, "RIGHT", 32, 33, "29〜30 行目 (前) を選んでいます"},
		{"before, over added lines", "context", 59, sideLeft, []string{"j", "j"}, "LEFT", 46, 48, "46〜48 行目 (前) を選んでいます"},
		{"one line", "context", 30, sideLeft, nil, "RIGHT", 30, 30, "27 行目 (前) を選んでいます"},
	} {
		m := sideModel(t, 120, 30)
		onDiffLine(t, m, tc.kind, tc.n)
		m.dview.side = tc.side
		press(m, append([]string{"V"}, tc.keys...)...)
		if _, side, start, line, bad := m.lineTarget(); bad != "" || side != tc.to || start != tc.from || line != tc.at {
			t.Errorf("%s: %s %d-%d %q, want %s %d-%d", tc.name, side, start, line, bad, tc.to, tc.from, tc.at)
		}
		if m.status != tc.said {
			t.Errorf("%s: %q, want %q", tc.name, m.status, tc.said)
		}
		press(m, "c")
		if m.input == nil || m.dview.anchor >= 0 {
			t.Fatalf("%s: c: input %v, range from %d (%q)", tc.name, m.input != nil, m.dview.anchor, m.status)
		}
		if got := m.input.target; got.Path != sideClientPath || got.Side != tc.to || got.StartLine != tc.from || got.Line != tc.at {
			t.Errorf("%s: written on %+v", tc.name, got)
		}
		if s := screenOf(m); strings.Contains(s, tDiffRangeDropped.In(m.lang)) {
			t.Errorf("%s: told as dropped:\n%s", tc.name, s)
		}
	}
}

// Paging with a range stays in its hunk, on its side, its end on a line.
func TestSideRangePaging(t *testing.T) {
	t.Parallel()
	for _, w := range []int{96, 130} {
		m := sideModel(t, w, 30, sideAttackThreads()...)
		d := m.dview
		for side := range 2 {
			for i, r := range d.rows {
				if r.kind != rowLine || !d.sides.rows[i].on.has(side) {
					continue
				}
				for _, k := range []string{"ctrl+d", "ctrl+u", "ctrl+f", "ctrl+b", "G", "home"} {
					d.anchor, d.cursor, d.side = -1, i, side
					press(m, "V", k, k)
					at := d.rows[d.cursor]
					if d.anchor != i || d.side != side || at.kind != rowLine || at.hunk != r.hunk || !d.sides.rows[d.cursor].on.has(side) {
						t.Fatalf("width %d, side %d, %s from row %d: on row %d (%+v), side %d", w, side, k, i, d.cursor, idOf(at), d.side)
					}
				}
			}
		}
	}
}

// At the end of a hunk that ends with lines of the other side, the range stops at the last of
// its own, and what is picked is still told when a key moves nothing.
func TestSideRangeStopsOnItsSide(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		patch, kind string
		side        int
		want, said  string
	}{
		{"@@ -1,3 +1,4 @@\n a\n-b\n c\n+d\n+e\n@@ -10,2 +11,2 @@\n x\n-y\n+z", "context", sideLeft, "LEFT 1-3", "1〜3 行目 (前) を選んでいます"},
		{"@@ -1,4 +1,3 @@\n a\n+b\n c\n-d\n-e\n@@ -10,2 +9,2 @@\n x\n-y\n+z", "context", sideRight, "RIGHT 1-3", "1〜3 行目 (後) を選んでいます"},
	} {
		m := diffModel([]readmodel.DiffFile{patchFile(t, "a.go", tc.patch)})
		m.width, m.sideBy = 120, true
		m.dview.build(m)
		onDiffLine(t, m, tc.kind, 1)
		m.dview.side = tc.side
		for _, keys := range [][]string{{"V", "G"}, {"j"}, {"ctrl+d"}} {
			press(m, keys...)
			_, side, start, line, bad := m.lineTarget()
			if got := fmt.Sprintf("%s %d-%d", side, start, line); bad != "" || got != tc.want || m.dview.side != tc.side {
				t.Errorf("side %d, %v: %s %q on side %d, want %s", tc.side, keys, got, bad, m.dview.side, tc.want)
			}
			if m.status != tc.said {
				t.Errorf("side %d, %v: %q, want %q", tc.side, keys, m.status, tc.said)
			}
		}
	}
}

// The ground of the range is on its side alone: a line on both sides has it on one.
func TestSideRangeGround(t *testing.T) {
	t.Parallel()
	m := sideModel(t, 120, 30)
	d := m.dview
	for side := range 2 {
		onDiffLine(t, m, "context", 30)
		d.side = side
		press(m, "V", "j", "j")
		g := d.drawing(m)
		for i := g.lo; i <= g.hi; i++ {
			for s, half := range [2]sideOn{onLeft, onRight} {
				if !d.sides.rows[i].on.has(s) {
					continue
				}
				with := d.drawCell(m, g, i, 0, half, d.sideCol)
				anchor := d.anchor
				d.anchor = -1
				without := d.drawCell(m, d.drawing(m), i, 0, half, d.sideCol)
				d.anchor = anchor
				if (with != without) != (s == side) {
					t.Errorf("picked on side %d, row %d on side %d: %q, without the range %q", side, i, s, with, without)
				}
			}
		}
		press(m, "esc")
	}
}

// h, l and | wait for the range to end; esc ends it. The width and the pane that change
// between one column and two end it, told.
func TestSideRangeKeys(t *testing.T) {
	t.Parallel()
	m := sideModel(t, 128, 30)
	d := m.dview
	for side := range 2 {
		onDiffLine(t, m, "context", 30)
		d.side = side
		press(m, "V", "j")
		at, from := d.cursor, d.anchor
		for _, keys := range [][]string{{"h"}, {"l"}, {"ctrl+w", "h"}, {"ctrl+w", "l"}, {"|"}} {
			press(m, keys...)
			want := tSideRangeMove
			if keys[0] == "|" {
				want = tSideRange
			}
			if d.side != side || d.cursor != at || d.anchor != from || d.treeFocus || !m.sideBy || m.status != want.In(m.lang) {
				t.Errorf("%v on side %d: side %d, row %d, from %d, tree %v, %q", keys, side, d.side, d.cursor, d.anchor, d.treeFocus, m.status)
			}
		}
		press(m, "esc")
		if d.anchor >= 0 || d.cursor != at {
			t.Errorf("esc: row %d, from %d", d.cursor, d.anchor)
		}
	}

	for _, tc := range []struct {
		name     string
		w, to    int
		pane     bool
		sides    bool // at first
		anchored bool
	}{
		{"narrower", 120, 90, false, true, false},
		{"wider", 90, 120, false, false, false},
		{"as side by side as before", 120, 130, false, true, true},
		{"the pane", 130, 130, true, true, false},
		{"the pane on a wide screen", 200, 200, true, true, true},
	} {
		m := sideModel(t, tc.w, 30)
		onDiffLine(t, m, "add", 18)
		press(m, "V", "j")
		if (m.dview.sides != nil) != tc.sides || m.dview.anchor < 0 {
			t.Fatalf("%s: sides %v, range from %d", tc.name, m.dview.sides != nil, m.dview.anchor)
		}
		if m.width = tc.to; tc.pane {
			press(m, "A")
		}
		screenOf(m)
		if got := m.dview.anchor >= 0; got != tc.anchored || got == (m.status == tDiffRangeDropped.In(m.lang)) {
			t.Errorf("%s: a range %v, %q", tc.name, got, m.status)
		}
	}

	// C takes no range: it ends with no word of a diff that changed.
	m = sideModel(t, 120, 30)
	onDiffLine(t, m, "add", 18)
	press(m, "V", "j", "C")
	if s := screenOf(m); m.input == nil || m.dview.anchor >= 0 || strings.Contains(s, tDiffRangeDropped.In(m.lang)) {
		t.Errorf("C: input %v, range from %d\n%s", m.input != nil, m.dview.anchor, s)
	}
}

// The titles say the side: of the lines before that are the head's too, and, where the title
// names none (a draft to GitHub, a question), of the base's. One column's stay as they are.
func TestSideInputTitles(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		key    string
		theirs bool
		kind   string
		n      int
		side   int
		keys   []string
		want   string
		one    string // in one column
	}{
		{"c", false, "context", 66, sideLeft, nil, "client.go の 66 行 (RIGHT) に付けます ・ 前の 48 行と同じ行", "client.go の 66 行 (RIGHT) に付けます"},
		{"c", false, "context", 66, sideRight, nil, "client.go の 66 行 (RIGHT) に付けます", "client.go の 66 行 (RIGHT) に付けます"},
		{"c", false, "context", 66, sideLeft, []string{"V", "j"}, "client.go の 66〜67 行 (RIGHT) に付けます ・ 前の 48〜49 行と同じ行", "client.go の 66〜67 行 (RIGHT) に付けます"},
		{"c", false, "del", 33, sideLeft, nil, "client.go の 33 行 (LEFT) に付けます", "client.go の 33 行 (LEFT) に付けます"},
		{"c", true, "del", 33, sideLeft, []string{"V", "j"}, "client.go:33-34 ・ 前 (base) ・ あなた", "client.go:33-34 ・ あなた"},
		{"c", true, "context", 66, sideLeft, nil, "client.go:66 ・ あなた ・ 前の 48 行と同じ行", "client.go:66 ・ あなた"},
		{"c", true, "add", 42, sideRight, nil, "client.go:42 ・ あなた", "client.go:42 ・ あなた"},
		{"i", true, "del", 33, sideLeft, nil, "client.go:33 ・ 前 (base) ・ あなた", "client.go:33 ・ あなた"},
		{"i", true, "context", 66, sideLeft, nil, "client.go:66 ・ あなた ・ 前の 48 行と同じ行", "client.go:66 ・ あなた"},
	} {
		for _, sides := range []bool{true, false} {
			m := sideModel(t, 120, 30)
			m.sideBy = sides
			if tc.theirs {
				m.ov.Role = "theirs"
			}
			m.dview.build(m)
			onDiffLine(t, m, tc.kind, tc.n)
			m.dview.side = tc.side
			press(m, append(slices.Clone(tc.keys), tc.key)...)
			if m.input == nil {
				t.Fatalf("%+v: no input (%q)", tc, m.status)
			}
			want := tc.want
			if !sides {
				want = tc.one
			}
			if s := screenOf(m); !strings.Contains(s, want+" ─") {
				t.Errorf("%+v, sides %v: no %q:\n%s", tc, sides, want, s)
			}
		}
	}
}

// Where the base's side takes nothing, a range before refused for the added lines between its
// own says so, not that a line was removed; the range stays.
func TestSideRangeBetween(t *testing.T) {
	t.Parallel()
	open := func(theirs, pane bool) *Model {
		m := sideModel(t, 200, 30)
		if m.convPane = pane; theirs {
			m.ov.Role = "theirs"
		}
		screenOf(m)
		return m
	}
	between := func(m *Model) { // 46〜48 before, the head's 61〜65 between
		onDiffLine(t, m, "context", 59)
		m.dview.side = sideLeft
		press(m, "V", "j", "j")
	}
	removed := func(m *Model) {
		onDiffLine(t, m, "del", 33)
		press(m, "V", "j")
	}
	narrowed := func(m *Model) {
		since := *m.diff
		since.BaseOID = "since"
		m.ov.BaseOID = "base"
		m.dview.rng.mode, m.dview.rng.diff = app.RangeSinceReview, &since
		m.dview.build(m)
	}
	trunk := func(m *Model) {
		m.dview.rng.mode, m.dview.rng.diff = app.RangeTrunk, m.diff
		m.dview.build(m)
	}
	for _, tc := range []struct {
		name         string
		theirs, pane bool
		in           func(*Model)
		key          string
		del          i18n.Text // what a removed line is told
	}{
		{"since, c", false, false, narrowed, "c", tDiffNoCommentRemoved},
		{"since, i", true, false, narrowed, "i", tDiffNoCommentRemoved},
		{"from the trunk, c", false, false, trunk, "c", tDiffTrunkNoRemoved},
		{"the pane, i", false, true, nil, "i", tConvLeftSide},
	} {
		for _, pick := range []string{"between", "removed"} {
			m := open(tc.theirs, tc.pane)
			if tc.in != nil {
				tc.in(m)
			}
			want := tc.del
			if pick == "between" {
				between(m)
				want = tSideBetween
			} else {
				removed(m)
			}
			press(m, tc.key)
			if m.status != want.In(m.lang) {
				t.Errorf("%s, %s: %q, want %q", tc.name, pick, m.status, want.In(m.lang))
			}
			if pick == "between" && (m.input != nil || m.dview.anchor < 0) {
				t.Errorf("%s: input %v, range from %d", tc.name, m.input != nil, m.dview.anchor)
			}
		}
	}
	m := open(false, false)
	between(m)
	if spot := m.spotInDiff(); spot.refuse != tSideBetween.In(m.lang) || m.dview.anchor < 0 {
		t.Errorf("@: %+v, range from %d", spot, m.dview.anchor)
	}
	// Where the base's side is taken, it is not refused.
	press(m, "c")
	if m.input == nil || m.input.target.Side != "LEFT" {
		t.Errorf("c on the whole diff: %q", m.status)
	}
}

// A line changed in spaces only (~) is the head's from either side; with a removed line beside
// it, a range before is on the base with it.
func TestSideRangeOfSpaces(t *testing.T) {
	t.Parallel()
	f := patchFile(t, "a.go", strings.Join([]string{"@@ -1,4 +1,5 @@", " top", "-if x {", "-gone", "+  if x {", " mid", "+new", " end"}, "\n"))
	m := diffModel([]readmodel.DiffFile{f})
	m.width, m.sideBy = 120, true
	spacesHidden(m)
	m.dview.build(m)
	d := m.dview
	at := slices.IndexFunc(d.rows, func(r row) bool { return r.kind == rowLine && isPair(r.line) })
	if at < 0 || d.sides == nil {
		t.Fatal("no line with its spaces hidden")
	}
	for _, tc := range []struct {
		side  int
		keys  []string
		want  string
		title string
	}{
		{sideLeft, nil, "RIGHT 2-2", "2 行 (RIGHT) に付けます ・ 前の 2 行と同じ行"},
		{sideRight, nil, "RIGHT 2-2", "2 行 (RIGHT) に付けます"},
		{sideLeft, []string{"V", "k"}, "RIGHT 1-2", "1〜2 行 (RIGHT) に付けます ・ 前の 1〜2 行と同じ行"},
		{sideLeft, []string{"V", "j"}, "LEFT 2-3", "2〜3 行 (LEFT) に付けます"},
		{sideRight, []string{"V", "j"}, "RIGHT 2-3", "2〜3 行 (RIGHT) に付けます"},
	} {
		d.cursor, d.side, d.anchor = at, tc.side, -1
		press(m, tc.keys...)
		_, side, start, line, bad := m.lineTarget()
		if got := fmt.Sprintf("%s %d-%d", side, start, line); bad != "" || got != tc.want {
			t.Errorf("side %d %v: %s %q, want %s", tc.side, tc.keys, got, bad, tc.want)
		}
		press(m, "c")
		if m.input == nil || !strings.HasSuffix(m.input.title, termsafe.Text(tc.title).String()) {
			t.Fatalf("side %d %v: input %+v, want %q", tc.side, tc.keys, m.input, tc.title)
		}
		press(m, "esc")
		m.dview.build(m)
	}
}
