package tui

import (
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"
)

// #206: the lists' items take 1 or 2 lines, the one under the cursor marked on all its
// lines, and the list scrolls by lines so that the cursor's item shows whole.

func TestScrollSpan(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name               string
		off, s, e, room, n int
		want               int
	}{
		{"in sight", 0, 2, 4, 6, 20, 0},
		{"below: its last line at the bottom", 0, 6, 8, 6, 20, 2},
		{"above: its first line at the top", 10, 4, 6, 6, 20, 4},
		{"taller than room: its first line", 0, 4, 12, 6, 20, 4},
		{"no room left empty below", 18, 18, 20, 6, 20, 14},
		{"fewer lines than room", 3, 0, 2, 10, 4, 0},
		{"no room: its first line", 0, 5, 7, 0, 20, 5},
	} {
		if got := scrollSpan(tc.off, tc.s, tc.e, tc.room, tc.n); got != tc.want {
			t.Errorf("%s: scrollSpan(%d, %d, %d, %d, %d) = %d, want %d", tc.name, tc.off, tc.s, tc.e, tc.room, tc.n, got, tc.want)
		}
	}
}

func TestTallRowsThreshold(t *testing.T) {
	t.Parallel()
	if tallRows(2*minTallItems - 1) {
		t.Errorf("room %d: 2 lines with less room than %d items", 2*minTallItems-1, minTallItems)
	}
	if !tallRows(2 * minTallItems) {
		t.Errorf("room %d: not 2 lines", 2*minTallItems)
	}
}

func TestItemLinesViewMarksTheCursorsLines(t *testing.T) {
	t.Parallel()
	var items itemLines
	for i := range 6 {
		items.add("  title "+itoa(i), stDim.Render("    meta "+itoa(i)))
	}
	off := 0
	got := items.view(&off, 4, 6, 30)
	if off != 4 {
		t.Fatalf("off = %d, want 4 (item 4's lines 8 and 9 at the bottom)", off)
	}
	if len(got) != 6 {
		t.Fatalf("%d lines, want 6", len(got))
	}
	plain := make([]string, len(got))
	for i, l := range got {
		plain[i] = ansi.Strip(l)
	}
	if !strings.HasPrefix(plain[4], "▌ title 4") || !strings.HasPrefix(plain[5], "▌   meta 4") {
		t.Errorf("the cursor's lines are not marked: %q", plain)
	}
	for i := range 4 {
		if strings.Contains(plain[i], "▌") {
			t.Errorf("line %d is marked: %q", i, plain[i])
		}
	}
	for i, l := range plain[4:] {
		if w := ansi.StringWidth(l); w != 30 {
			t.Errorf("the cursor's line %d is %d wide, want 30", i, w)
		}
	}
	if strings.Contains(got[5], "\x1b[2m") {
		t.Errorf("the cursor's second line kept its dim style: %q", got[5])
	}
	// Up to item 1: its first line at the top.
	got = items.view(&off, 1, 6, 30)
	if off != 2 || !strings.HasPrefix(ansi.Strip(got[0]), "▌ title 1") {
		t.Errorf("off = %d, first = %q", off, ansi.Strip(got[0]))
	}
}

// The top line is an item's first, not the second line of one cut off above, with items
// of 1 and 2 lines and an odd room.
func TestItemLinesViewStartsOnAnItem(t *testing.T) {
	t.Parallel()
	var items itemLines
	items.add("  a")
	items.add("  b1", "  b2")
	items.add("  c1", "  c2")
	items.add("  d")
	off := 0
	got := items.view(&off, 2, 3, 20)
	if off != 3 || !strings.Contains(ansi.Strip(got[0]), "c1") {
		t.Errorf("off = %d, lines %q: want the top at item 2's first line", off, got)
	}
	var two itemLines
	for i := range 6 {
		two.add("  h"+itoa(i), "  m"+itoa(i))
	}
	off = 0
	got = two.view(&off, 3, 7, 20)
	if off%2 != 0 || !strings.Contains(ansi.Strip(got[0]), "h") {
		t.Errorf("room 7: off = %d, top %q", off, ansi.Strip(got[0]))
	}
}

func TestListRowsTakeTwoLinesWithRoom(t *testing.T) {
	t.Parallel()
	m := boardModel(3)
	m.opt.Now = time.Now
	m.board[1].Title = "Fix the parser"
	l := m.theList()
	ls := l.lines(m, 100, 10)
	if len(ls) != 6 {
		t.Fatalf("%d lines, want 6 (3 rows of 2):\n%s", len(ls), strings.Join(ls, "\n"))
	}
	plain := make([]string, len(ls))
	for i, s := range ls {
		plain[i] = ansi.Strip(s)
	}
	if !strings.HasPrefix(plain[0], "▌") || !strings.HasPrefix(plain[1], "▌") || strings.HasPrefix(plain[2], "▌") {
		t.Errorf("the cursor's 2 lines are not marked:\n%s", strings.Join(plain, "\n"))
	}
	if !strings.Contains(plain[2], "Fix the parser") || strings.Contains(plain[2], "feat/1") {
		t.Errorf("row 1's first line = %q, want its title", plain[2])
	}
	if !strings.Contains(plain[3], "feat/1 → main") || !strings.Contains(plain[3], "未解決 0") {
		t.Errorf("row 1's second line = %q, want its branch and counts", plain[3])
	}
	// Room for less than a few rows of 2 lines: 1 line each.
	if ls := l.lines(m, 100, 7); len(ls) != 3 || !strings.Contains(ansi.Strip(ls[1]), "feat/1") {
		t.Errorf("short list = %q", ls)
	}
}

func TestDashRowsTakeTwoLinesWithRoom(t *testing.T) {
	t.Parallel()
	c := dashModel(t, 120, 40)
	rpress(c, "2")
	s := crossScreen(c)
	lines := strings.Split(s, "\n")
	at := -1
	for i, l := range lines {
		if strings.Contains(l, "Mine published") {
			at = i
		}
	}
	if at < 0 || at+1 >= len(lines) {
		t.Fatalf("no row of #7:\n%s", s)
	}
	if !strings.Contains(lines[at], "#7") || strings.Contains(lines[at], "CI") {
		t.Errorf("first line = %q, want the number and the title only", lines[at])
	}
	if !strings.Contains(lines[at+1], "CI ✓") || !strings.Contains(lines[at+1], "feat/chg_pub") {
		t.Errorf("second line = %q, want CI and the branch", lines[at+1])
	}
	if strings.Contains(s, "#     題") {
		t.Errorf("the columns' names are shown with rows of 2 lines:\n%s", s)
	}

	short := dashModel(t, 120, 14)
	s = crossScreen(short)
	if !strings.Contains(s, "#     題") {
		t.Errorf("a low screen did not keep the table of 1 line:\n%s", s)
	}
}

func TestReposRowsTakeTwoLinesWithRoom(t *testing.T) {
	t.Parallel()
	c := reposModel(t, reposOpts(), 120, 40, regOf("api", "web"), nil)
	s := crossScreen(c)
	lines := bodyLines(s) // the rows are in a panel (#209)
	at := -1
	for i, l := range lines {
		if strings.HasPrefix(l, "▌") {
			at = i
			break
		}
	}
	if at < 0 || at+1 >= len(lines) {
		t.Fatalf("no cursor's row:\n%s", s)
	}
	if !strings.HasPrefix(lines[at+1], "▌") || !strings.Contains(lines[at+1], "acme/") {
		t.Errorf("second line = %q, want owner/name under the cursor's bar", lines[at+1])
	}
	if strings.Contains(lines[at], "acme/") {
		t.Errorf("first line = %q has owner/name", lines[at])
	}
}
