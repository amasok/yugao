package tui

import (
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/termsafe"
)

// sideScreens are the screens of testdata/side_screens.txt, held against the design's comps
// by hand: the comps' file at the widths of its boards.
var sideScreens = []struct {
	name string
	w, h int
	kind string // the line the cursor is on
	n    int
}{
	{"base 160", 160, 34, "add", 19},
	{"tree 128", 128, 28, "add", 36},
	{"more lines after 120", 120, 28, "add", 36},
	{"added only 120", 120, 28, "add", 61},
	{"its last line 120", 120, 28, "add", 65},
	{"before 120", 120, 28, "del", 34},
	{"narrowest 96", 96, 28, "add", 19},
	{"too narrow 95", 95, 28, "add", 19},
}

// sideScreen is the screen without what the terminal strips and the spaces at the ends.
func sideScreen(m *Model) string {
	ls := strings.Split(screenOf(m), "\n")
	for i := range ls {
		ls[i] = strings.TrimRight(ls[i], " ")
	}
	return strings.Join(ls, "\n")
}

func sideGolden(t *testing.T) map[string]string {
	t.Helper()
	b, err := os.ReadFile("testdata/side_screens.txt")
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]string{}
	for _, s := range strings.Split(string(b), "\n== ")[1:] {
		name, screen, _ := strings.Cut(s, "\n")
		out[name] = strings.TrimSuffix(screen, "\n")
	}
	return out
}

func TestSideScreens(t *testing.T) {
	t.Parallel()
	want := sideGolden(t)
	for _, tc := range sideScreens {
		m := sideModel(t, tc.w, tc.h)
		onDiffLine(t, m, tc.kind, tc.n)
		if got := sideScreen(m); got != want[tc.name] {
			t.Errorf("%s:\n%s\nwant:\n%s", tc.name, got, want[tc.name])
		}
	}
}

// Without colours the lines and the signs tell the same, and in ASCII the columns are where
// they are: no glyph of ambiguous width is drawn. (They change what the process draws with.)
func TestSideScreensPlain(t *testing.T) {
	useColors(Colors{NoColor: true})
	t.Cleanup(func() { useColors(Colors{}) })
	want := sideGolden(t)
	mk := func() *Model {
		m := sideModel(t, 96, 28)
		onDiffLine(t, m, "add", 19)
		return m
	}
	if got := sideScreen(mk()); got != want["narrowest 96"] {
		t.Errorf("NO_COLOR:\n%s", got)
	}
	inASCII(t)
	got := sideScreen(mk())
	if got != want["ascii 96"] {
		t.Errorf("ASCII:\n%s", got)
	}
	noAmbiguous(t, got)
}

// Every line of the screen is w cells at most, and the two sides begin at the same column on
// each, whatever is in the lines: wide letters, tabs, long words, threads, a proposal.
func TestSideColumns(t *testing.T) {
	t.Parallel()
	f := patchFile(t, "a.go", strings.Join([]string{"@@ -1,5 +1,6 @@",
		" " + strings.Repeat("幅", 90), "-\t\t" + strings.Repeat("あa", 60), "-" + strings.Repeat("x", 300),
		"+\t\t" + strings.Repeat("い", 60), "+é́" + strings.Repeat("👍", 50), "+", " \t…●→", " 終"}, "\n"))
	for w := sideLeastW; w < 175; w++ {
		for _, pane := range []bool{false, true} {
			m := diffModel([]readmodel.DiffFile{f}, planThread("th_plan0000001", planOf("waiting", 1, longText(3)+strings.Repeat("長い文", 40))),
				lineThread("th_LEFT0000003", "LEFT", 2, 3, false, readmodel.Comment{ID: "c", AuthorKind: "user", Author: "user:tui", Body: termsafe.Text(strings.Repeat("前の側", 50))}))
			m.stack = nil
			m.pushView(m.newTabs(tabDiff))
			m.width, m.height, m.sideBy, m.convPane = w, 30, true, pane
			for _, k := range []string{"", "j", "j", "j", "h", "j", "l", "G"} {
				if k != "" {
					press(m, k)
				}
				s := m.render()
				for i, l := range strings.Split(s, "\n") {
					if n := cellWidth(ansi.Strip(l)); n > w {
						t.Fatalf("width %d pane %v after %q: line %d is %d cells: %q", w, pane, k, i, n, ansi.Strip(l))
					}
				}
				d := m.dview
				if d.sides == nil {
					continue
				}
				area := m.diffWidth(m.diffAreaW())
				if d.sideCol < sideColLeast {
					t.Fatalf("width %d: a side of %d cells", w, d.sideCol)
				}
				for i, l := range d.sideLines(m, d.drawing(m), area, 20) {
					if n := cellWidth(ansi.Strip(l)); n > area {
						t.Fatalf("width %d: row %d is %d cells (> %d): %q", w, i, n, area, ansi.Strip(l))
					}
				}
			}
		}
	}
}

// The widths where the two sides and the tree come: 96 and 127. Under them the title tells
// how much is missing, and with the file tree chosen (t) one column is as it is now.
func TestSideWidths(t *testing.T) {
	t.Parallel()
	for w, want := range map[int]struct{ sides, tree bool }{80: {false, false}, 95: {false, false}, 96: {true, false}, 100: {true, false}, 126: {true, false}, 127: {true, true}, 200: {true, true}} {
		m := sideModel(t, w, 30)
		s := screenOf(m)
		if got := m.dview.sides != nil; got != want.sides {
			t.Errorf("width %d: side by side %v", w, got)
		}
		if got := m.dview.treeW > 0; got != want.tree {
			t.Errorf("width %d: tree %v", w, got)
		}
		if got := strings.Contains(s, fmt.Sprintf("左右まであと %d 桁", 96-w)); got != !want.sides {
			t.Errorf("width %d: the cells missing told %v:\n%s", w, got, s)
		}
		// A file in one column does not make the tree come or go.
		m.gotoFile(1)
		if screenOf(m); m.dview.treeW > 0 != want.tree {
			t.Errorf("width %d: the tree of a file of added lines only is another", w)
		}
	}
	m := sideModel(t, 80, 30)
	m.sideBy = false
	press(m, "|")
	if want := tSideNarrow.F(m.lang, 16); m.status != want {
		t.Errorf("status %q, want %q", m.status, want)
	}
	m.width = 120
	if screenOf(m); m.dview.sides == nil {
		t.Error("not side by side once widened")
	}
}

// With the conversation's pane beside it, the rows are made for what the diff has left.
func TestSideBesideThePane(t *testing.T) {
	t.Parallel()
	m := sideModel(t, 160, 34)
	m.convPane = true
	s := screenOf(m)
	if m.dview.sides == nil || m.diffAreaW() != 160-160/3-3 || m.dview.sideCol != (m.diffAreaW()-3-sideGutter)/2 {
		t.Errorf("area %d, side %d:\n%s", m.diffAreaW(), m.dview.sideCol, s)
	}
	// The cells missing are the terminal's: that many more and the two sides are there.
	m.width = 130
	missing := m.sideMissing()
	if s := screenOf(m); m.dview.sides != nil || missing == 0 || !strings.Contains(s, fmt.Sprintf("左右まであと %d 桁", missing)) {
		t.Fatalf("width 130, %d missing:\n%s", missing, s)
	}
	m.width += missing - 1
	if screenOf(m); m.dview.sides != nil {
		t.Error("side by side a cell too soon")
	}
	m.width++
	if screenOf(m); m.dview.sides == nil {
		t.Error("not side by side with the cells told")
	}
}

// | keeps the cursor on its row, and going back to one column as high on the screen.
func TestSideToggleKeepsTheRow(t *testing.T) {
	t.Parallel()
	th := lineThread("th_RIGHT000018", "RIGHT", 18, 18, false,
		readmodel.Comment{ID: "c1", Author: "github:mona", AuthorKind: "github", Body: termsafe.Text(strings.Repeat("長い文を書く。", 12))})
	th.Anchor.Path, th.Anchor.Current.Path = sideClientPath, sideClientPath
	m := sideModel(t, 120, 30, th)
	m.sideBy = false
	m.dview.build(m)
	d := m.dview
	for i := range d.rows {
		d.cursor = i
		screenOf(m)
		was := d.rows[i]
		press(m, "|")
		screenOf(m)
		now := d.rows[d.cursor]
		same := idOf(now) == idOf(was)
		if was.kind == rowCard {
			same = now.kind == rowCard && now.block == was.block
		}
		if d.sides == nil || !same {
			t.Fatalf("row %d: on %+v, was %+v", i, idOf(now), idOf(was))
		}
		side, cell, ok := d.sides.place(d.cursor, d.side)
		if !ok || side != d.side || (was.kind == rowLine && was.line.Kind == "del") != (side == sideLeft) && was.kind == rowLine && was.line.Kind != "context" {
			t.Fatalf("row %d: on side %d", i, d.side)
		}
		high := cell - d.shownFrom(d.shownRows(m))[side]
		press(m, "|")
		screenOf(m)
		if d.sides != nil {
			t.Fatal("still side by side")
		}
		if was.kind != rowCard && d.cursor != i {
			t.Fatalf("row %d: back on %d", i, d.cursor)
		}
		// (At the file's start the one column cannot be as far down.)
		if got := d.cursor - d.off; got != min(high, d.cursor) {
			t.Errorf("row %d: %d rows down in one column, %d side by side", i, got, high)
		}
	}
	onDiffLine(t, m, "add", 18)
	press(m, "V", "|")
	if m.sideBy || d.anchor < 0 || m.status != tSideRange.In(m.lang) {
		t.Errorf("| in a range: %v %d %q", m.sideBy, d.anchor, m.status)
	}
}

// A range on its way ends, told, when the width puts the diff side by side; V there is refused.
func TestSideRangeEnds(t *testing.T) {
	t.Parallel()
	m := sideModel(t, 90, 30)
	onDiffLine(t, m, "add", 18)
	press(m, "V", "j")
	if m.dview.anchor < 0 {
		t.Fatal("no range in one column")
	}
	m.width = 120
	screenOf(m)
	if m.dview.anchor >= 0 || m.status != tDiffRangeDropped.In(m.lang) {
		t.Errorf("anchor %d, %q", m.dview.anchor, m.status)
	}
	press(m, "V")
	if m.dview.anchor >= 0 || m.status != tSideNoV.In(m.lang) {
		t.Errorf("V side by side: anchor %d, %q", m.dview.anchor, m.status)
	}
}

// h goes after, before, tree and l back; j and k go over the rows of the cursor's side; h
// and l at once come back to the very row.
func TestSideKeys(t *testing.T) {
	t.Parallel()
	m := sideModel(t, 128, 30)
	d := m.dview
	screenOf(m)
	onDiffLine(t, m, "add", 42)
	at := d.cursor
	press(m, "h")
	if r := d.rows[d.cursor]; d.side != sideLeft || r.line.Kind != "del" {
		t.Fatalf("h: side %d on %+v", d.side, r)
	}
	press(m, "l")
	if d.side != sideRight || d.cursor != at {
		t.Fatalf("l: side %d on row %d, was on %d", d.side, d.cursor, at)
	}
	press(m, "h", "h")
	if !d.treeFocus || d.side != sideLeft {
		t.Fatalf("h h: tree %v side %d", d.treeFocus, d.side)
	}
	press(m, "l")
	if d.treeFocus || d.side != sideLeft {
		t.Fatalf("l from the tree: tree %v side %d", d.treeFocus, d.side)
	}
	press(m, "ctrl+w", "l")
	if d.side != sideRight {
		t.Error("ctrl+w l does not go after")
	}
	for side, skipped := range map[int]string{sideLeft: "add", sideRight: "del"} {
		press(m, "g", "g")
		d.side = side
		n := 1
		for last := -1; d.cursor != last; n++ {
			last = d.cursor
			press(m, "j")
			if r := d.rows[d.cursor]; r.kind == rowLine && r.line.Kind == skipped || d.side != side {
				t.Fatalf("j on side %d stopped on %+v (side %d)", side, r.line, d.side)
			}
		}
		has := 0
		for _, c := range d.sides.cells[side] {
			if c.part == 0 {
				has++
			}
		}
		if n-1 != has {
			t.Errorf("side %d: %d rows with j, it has %d", side, n-1, has)
		}
	}
	// On a line of both sides, h changes the side alone.
	onDiffLine(t, m, "context", 30)
	d.side = sideRight
	at = d.cursor
	press(m, "h")
	if d.cursor != at || d.side != sideLeft {
		t.Errorf("h on a context line: row %d side %d", d.cursor, d.side)
	}

	press(m, "t")
	if m.status != tSideTreeOn.In(m.lang) {
		t.Errorf("t with the tree there: %q", m.status)
	}

	m = sideModel(t, 120, 30) // (no room for the tree)
	screenOf(m)
	onDiffLine(t, m, "del", 34)
	press(m, "h")
	if m.dview.treeFocus || m.dview.side != sideLeft || m.status != tSideTree.In(m.lang) {
		t.Errorf("h before, with no tree: %q", m.status)
	}
	m.status = ""
	press(m, "t")
	if m.dview.tree || m.status != tSideTree.In(m.lang) {
		t.Errorf("t: tree %v %q", m.dview.tree, m.status)
	}
}

// What moves the cursor says by the row which side it is on; :42 is of the head.
func TestSideOfJumps(t *testing.T) {
	t.Parallel()
	left := lineThread("th_LEFT0000034", "LEFT", 34, 34, false, readmodel.Comment{ID: "c", Author: "user:tui", AuthorKind: "user", Body: "消すの?"})
	left.Anchor.Path, left.Anchor.Current.Path = sideClientPath, sideClientPath
	m := sideModel(t, 120, 30, left)
	d := m.dview
	screenOf(m)
	on := func(what string, side int, kind string, n int) {
		t.Helper()
		screenOf(m)
		r := d.rows[d.cursor]
		if got := r.line.New; d.side != side || r.line.Kind != kind || (got != n && r.line.Old != n) {
			t.Errorf("%s: side %d on %+v", what, d.side, r.line)
		}
	}
	press(m, "/", "l", "e", "g", "a", "c", "y", "enter")
	on("search", sideLeft, "del", 32)
	press(m, "n")
	on("next match", sideLeft, "del", 33)
	press(m, "esc", ":", "3", "0", "enter")
	on(":30", sideRight, "context", 30)
	press(m, ":", "4", "2", "enter")
	on(":42", sideRight, "add", 42)
	press(m, "g", "g", "}")
	if r := d.rows[d.cursor]; r.kind != rowThread || d.side != sideLeft {
		t.Errorf("}: side %d on %+v", d.side, r)
	}
	press(m, "H")
	screenOf(m)
	if d.sides == nil || !d.sides.rows[d.cursor].on.has(d.side) {
		t.Errorf("H: side %d, row %d", d.side, d.cursor)
	}
}

// c side by side is on the line under the cursor, on the base for a removed one alone; while
// it is written the diff is in one column, and side by side again after.
func TestSideComment(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		kind  string
		n     int // of the head, the base's for a removed line
		cross bool
		side  string
	}{{"add", 42, false, "RIGHT"}, {"del", 34, false, "LEFT"}, {"context", 30, false, "RIGHT"}, {"context", 30, true, "RIGHT"}} {
		m := sideModel(t, 160, 34)
		screenOf(m)
		onDiffLine(t, m, tc.kind, tc.n)
		if tc.cross {
			press(m, "h")
		}
		at, side := m.dview.cursor, m.dview.side
		if path, got, start, line, bad := m.lineTarget(); bad != "" || path != sideClientPath || got != tc.side || start != tc.n || line != tc.n {
			t.Errorf("%s %d: %s %s %d-%d %q", tc.kind, tc.n, path, got, start, line, bad)
		}
		press(m, "c")
		if s := screenOf(m); m.input == nil || m.dview.sides != nil || !strings.Contains(s, fmt.Sprintf("%d 行 (%s)", tc.n, tc.side)) {
			t.Errorf("c on %s %d:\n%s", tc.kind, tc.n, s)
		}
		press(m, "esc")
		if screenOf(m); m.input != nil || m.dview.sides == nil || m.dview.cursor != at || m.dview.side != side {
			t.Errorf("after esc: input %v, sides %v, row %d side %d (was %d, %d)", m.input != nil, m.dview.sides != nil, m.dview.cursor, m.dview.side, at, side)
		}
	}
}

// sidePlan is planModel side by side, the thread on side.
func sidePlan(t *testing.T, side, body string, pane bool) (*Model, *convWrites) {
	t.Helper()
	const id = "th_plan0000001"
	th := planThread(id, planOf("waiting", 2, body))
	th.Anchor.Side, th.Stage = side, "plan_waiting"
	m, w := planModel(t, th)
	m.stack = nil
	m.pushView(m.newTabs(tabDiff))
	m.width, m.sideBy = 170, true
	if pane {
		m.convPane = true
		m.conv = convState{key: "k", change: m.changeID, drafts: []readmodel.DraftItem{{Thread: id, Kind: "plan", Path: "a.go", Line: 3,
			Body: termsafe.TextOf(body), AuthorKind: "agent", Proposal: "waiting", Version: 2}}}
	}
	m.dview.build(m)
	return m, w
}

// A proposal is taken by the first a only when all of it is on the screen, from every row of
// its thread, at every height, on both sides and with the pane; else a brings it to the screen
// (all that fits), and the next a takes it.
func TestSideReadFirst(t *testing.T) {
	t.Parallel()
	for _, side := range []string{"LEFT", "RIGHT"} {
		for _, pane := range []bool{false, true} {
			first, second := 0, 0
			for h := 12; h <= 40; h++ {
				m0, _ := sidePlan(t, side, longText(8), pane)
				for i, r := range m0.dview.rows {
					if !r.inThread() && !(pane && r.kind == rowLine) {
						continue
					}
					m, w := sidePlan(t, side, longText(8), pane)
					m.height = h
					m.dview.cursor = i
					s := screenOf(m)
					if m.dview.sides == nil {
						t.Fatal("not side by side")
					}
					whole := true
					for n := range 8 {
						whole = whole && strings.Contains(s, fmt.Sprintf("直す所%02d", n+1))
					}
					runCmd(m, keyCmd(m, "a"))
					got := w.got()
					if got != "" && !whole {
						t.Fatalf("%s pane %v height %d row %d: taken, not all on the screen:\n%s", side, pane, h, i, s)
					}
					if got != "" {
						first++
						continue
					}
					second++
					if m.status != tPropOpened.In(m.lang) {
						t.Fatalf("%s pane %v height %d row %d: %q", side, pane, h, i, m.status)
					}
					runCmd(m, keyCmd(m, "a"))
					if got := w.got(); got != "accept-plan user:tui th_plan0000001 v2" {
						t.Fatalf("%s pane %v height %d row %d: a again wrote %q (%q)", side, pane, h, i, got, m.status)
					}
				}
			}
			if first == 0 || second == 0 {
				t.Errorf("%s pane %v: %d taken at once, %d shown first", side, pane, first, second)
			}
		}
	}
}

// On the heading with the whole proposal on the screen, one a takes it; one that is cut is
// opened first, however much room there is.
func TestSideReadFirstCut(t *testing.T) {
	t.Parallel()
	for _, pane := range []bool{false, true} {
		m, w := sidePlan(t, "RIGHT", longText(8), pane)
		m.height = 60
		onHeading(t, m, "th_plan0000001")
		screenOf(m)
		runCmd(m, keyCmd(m, "a"))
		if got := w.got(); got != "accept-plan user:tui th_plan0000001 v2" {
			t.Errorf("pane %v: all on the screen, a wrote %q (%q)", pane, got, m.status)
		}
		m, w = sidePlan(t, "RIGHT", longText(40), pane)
		m.height = 90
		onHeading(t, m, "th_plan0000001")
		if s := screenOf(m); strings.Contains(s, "直す所40") {
			t.Fatal("the plan is not cut")
		}
		runCmd(m, keyCmd(m, "a"))
		if got := w.got(); got != "" {
			t.Fatalf("pane %v: a on a plan cut wrote %q", pane, got)
		}
		if s := screenOf(m); !strings.Contains(s, "直す所01") || !strings.Contains(s, "直す所40") {
			t.Errorf("pane %v: not opened:\n%s", pane, s)
		}
		runCmd(m, keyCmd(m, "a"))
		if got := w.got(); got == "" {
			t.Errorf("pane %v: a again wrote nothing (%q)", pane, m.status)
		}
	}
}

// Shown in one column beside the pane, for want of room or of a side or as it was never
// chosen, a proposal's frame is not cut at the right: what the first a takes was all on the
// screen.
func TestSideReadFirstInOneColumn(t *testing.T) {
	t.Parallel()
	var words []string
	for i := range 24 {
		words = append(words, fmt.Sprintf("word%02d", i))
	}
	added := patchFile(t, "a.go", "@@ -0,0 +1,3 @@\n+one\n+two\n+three")
	const narrow, alone, never = "no room", "a side alone", "never chosen"
	for _, why := range []string{narrow, alone, never} {
		for w := 100; w <= 200; w++ {
			m, wr := sidePlan(t, "RIGHT", strings.Join(words, " "), true)
			switch why {
			case alone:
				m.diff = &readmodel.Diff{Files: []readmodel.DiffFile{added}}
			case never:
				m.sideBy = false
			}
			m.width, m.height = w, 60
			onHeading(t, m, "th_plan0000001")
			s := screenOf(m)
			if m.dview.sides != nil {
				continue
			}
			runCmd(m, keyCmd(m, "a"))
			took := wr.got() != ""
			for _, x := range words {
				if took && !strings.Contains(s, x) {
					t.Fatalf("%s, width %d: taken with %s not on the screen:\n%s", why, w, x, s)
				}
			}
		}
	}
}

// Opened by the first a, a proposal that fits is all on the screen, and so it is with the
// cursor on any row of it.
func TestSideProposalShownWhole(t *testing.T) {
	t.Parallel()
	for _, side := range []string{"LEFT", "RIGHT"} {
		m, _ := sidePlan(t, side, longText(14), false)
		m.height = 30
		screenOf(m)
		d := m.dview
		rows, room := 0, d.shownRows(m)
		for _, r := range d.rows {
			if r.prop {
				rows++
			}
		}
		if rows == 0 || rows > room || rows < room*2/3 {
			t.Fatalf("%d rows of the proposal in %d", rows, room) // (else any place would do)
		}
		whole := func(what string) {
			t.Helper()
			s := screenOf(m)
			for n := range 14 {
				if x := fmt.Sprintf("直す所%02d", n+1); !strings.Contains(s, x) {
					t.Fatalf("%s %s: no %s:\n%s", side, what, x, s)
				}
			}
		}
		for i, r := range d.rows {
			if r.prop {
				d.cursor = i
				whole(fmt.Sprint("row ", i))
			}
		}
		onHeading(t, m, "th_plan0000001")
		screenOf(m)
		runCmd(m, keyCmd(m, "a"))
		whole("after a")
	}
}

// h and l at once come back to the very row, from every line changed.
func TestSideBackAtOnce(t *testing.T) {
	t.Parallel()
	m := sideModel(t, 120, 30)
	screenOf(m)
	d := m.dview
	for i, r := range d.rows {
		if r.kind != rowLine || r.line.Kind == "context" {
			continue
		}
		d.cursor, d.crossed = i, crossing{}
		keys := []string{"h", "l"}
		if r.line.Kind == "del" {
			keys = []string{"l", "h"}
		}
		press(m, keys...)
		if d.cursor != i {
			t.Errorf("%v from %+v: on row %d, was on %d", keys, r.line, d.cursor, i)
		}
	}
}

// The bar of a range thread is beside the lines of its own side, and a thread outside the
// hunks and the head's lines above it are after alone.
func TestSideOfThreads(t *testing.T) {
	t.Parallel()
	say := readmodel.Comment{ID: "c", AuthorKind: "user", Author: "user:tui", Body: "見て"}
	for _, side := range []string{"LEFT", "RIGHT"} {
		m := diffModel([]readmodel.DiffFile{sampleFile()}, lineThread("th_range000001", side, 1, 2, false, say))
		m.width, m.height, m.sideBy = 110, 40, true
		screenOf(m)
		d := m.dview
		g := d.drawing(m)
		for i, r := range d.rows {
			if r.kind != rowLine || r.line.Kind != "context" {
				continue
			}
			for half, s := range map[sideOn]string{onLeft: "LEFT", onRight: "RIGHT"} {
				want := s == side && r.line.New <= 2
				if got := strings.Contains(ansi.Strip(d.drawRow(m, g, i, half, d.sideCol)), "▍"); got != want {
					t.Errorf("%s thread, line %d on %s: bar %v", side, r.line.New, s, got)
				}
			}
		}
	}
	for r, want := range map[*row]sideOn{
		{kind: rowInfo, block: "out:th_1:code:0", line: readmodel.DiffLine{New: 41}}: onRight,
		{kind: rowInfo, block: "band:out"}:                                           onBoth,
		{kind: rowThread, thread: "th_1", left: true}:                                onLeft,
		{kind: rowCard, thread: "th_1"}:                                              onRight,
	} {
		if got := r.sideRow().on; got != want {
			t.Errorf("%+v is on %v, want %v", r, got, want)
		}
	}
}

// h/l is among the keys on a line side by side, of another's pull request and of a Markdown
// file too, and not where it does nothing.
func TestSideHints(t *testing.T) {
	t.Parallel()
	md := sampleFile()
	md.Path = "a.md"
	for name, mod := range map[string]func(m *Model){
		"mine":   func(*Model) {},
		"theirs": func(m *Model) { m.ov.Role = "theirs" },
		"since":  func(m *Model) { m.ov.Role, m.dview.rng.mode = "theirs", app.RangeSinceReview },
	} {
		for _, f := range []readmodel.DiffFile{sampleFile(), md} {
			for _, w := range []int{96, 130} {
				m := diffModel([]readmodel.DiffFile{f})
				m.width, m.sideBy = w, true
				mod(m)
				m.dview.rng.diff = m.diff
				screenOf(m)
				onLine(t, m, "three")
				last := lastLines(screenOf(m), 1)
				if !strings.Contains(last, "h/l 前・後") || !strings.Contains(last, "? すべて") || len(hintItems(last)) > hintMax {
					t.Errorf("%s %s %d: %q", name, f.Path, w, last)
				}
				m.sideBy = false
				m.dview.build(m)
				if last := lastLines(screenOf(m), 1); strings.Contains(last, "h/l") {
					t.Errorf("%s %s %d, one column: %q", name, f.Path, w, last)
				}
			}
		}
	}
}

// What is in one column though side by side was chosen, and what its title says.
func TestSideAlone(t *testing.T) {
	t.Parallel()
	gone := patchFile(t, "gone.go", "@@ -1,2 +0,0 @@\n-a\n-b")
	gone.Status = "deleted"
	for name, tc := range map[string]struct {
		f    readmodel.DiffFile
		want string
	}{
		"added":   {patchFile(t, "new.go", "@@ -0,0 +1,2 @@\n+a\n+b"), " ・ 追加だけ"},
		"deleted": {gone, " ・ 削除だけ"},
		"binary":  {readmodel.DiffFile{Path: "x.png", Status: "modified", Binary: true}, ""},
		"renamed": {readmodel.DiffFile{Path: "b.go", OldPath: "a.go", Status: "renamed"}, ""},
	} {
		m := diffModel([]readmodel.DiffFile{tc.f})
		m.width, m.sideBy = 130, true
		s := screenOf(m)
		if m.dview.sides != nil {
			t.Errorf("%s: side by side", name)
		}
		if tc.want == "" && (strings.Contains(s, "だけ") || strings.Contains(s, "左右")) || !strings.Contains(s, tc.want) {
			t.Errorf("%s:\n%s", name, s)
		}
		press(m, "j", "h", "l", "G", "g", "g", "|", "|")
		screenOf(m)
	}
}

// Over 5,000 lines a file is folded, in one column, and side by side once opened; a big one is
// put side by side once, not for each key.
func TestSideLargeFile(t *testing.T) {
	t.Parallel()
	mk := func(n int) *Model {
		ls := []string{fmt.Sprintf("@@ -1,%d +1,%d @@", n/2, n/2)}
		for i := 0; i < n/2; i += 10 {
			for j := range 10 {
				ls = append(ls, fmt.Sprintf("-old %d", i+j))
			}
			for j := range 10 {
				ls = append(ls, fmt.Sprintf("+new %d", i+j))
			}
		}
		m := diffModel([]readmodel.DiffFile{patchFile(t, "a.go", strings.Join(ls, "\n"))})
		m.width, m.sideBy = 130, true
		screenOf(m)
		return m
	}
	if m := mk(5000); m.dview.sides == nil {
		t.Error("5,000 lines: not side by side")
	}
	m := mk(10000)
	if m.dview.sides != nil {
		t.Fatal("10,000 lines: not folded")
	}
	onRow(t, m, func(r row) bool { return r.kind != rowHunk })
	press(m, "enter")
	s := screenOf(m)
	if m.dview.sides == nil || !strings.Contains(s, "old 0") || !strings.Contains(s, "new 0") {
		t.Fatalf("10,000 lines, opened:\n%s", s)
	}
	was := m.dview.sides
	for range 50 {
		press(m, "ctrl+d")
		screenOf(m)
	}
	if m.dview.sides != was {
		t.Error("put side by side again for a move")
	}
	press(m, "G")
	if s := screenOf(m); !strings.Contains(s, "new 4999") {
		t.Errorf("the end:\n%s", s)
	}
}

// The file changes under the cursor, and the two sides follow: no row, no side is out of it.
func TestSideRowsMadeAgain(t *testing.T) {
	t.Parallel()
	m := sideModel(t, 120, 30)
	screenOf(m)
	press(m, "G")
	m.diff = &readmodel.Diff{Files: []readmodel.DiffFile{sampleFile()}}
	m.dview.clamp(m)
	if s := screenOf(m); m.dview.sides == nil || !strings.Contains(s, "three") {
		t.Fatalf("read again:\n%s", s)
	}
	m.diff = &readmodel.Diff{}
	m.dview.clamp(m)
	screenOf(m)
	press(m, "j", "h", "l", "|", "|", "G")
	if m.dview.sides != nil {
		t.Error("side by side with no file")
	}
}
