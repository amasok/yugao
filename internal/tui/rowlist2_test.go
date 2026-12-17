package tui

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/amasok/yugao/internal/readmodel"
)

// #206 段階 2: the rest of the lists take the same items (rowlist.go).

// uniformView draws only the items in sight, and shows what view over all of them shows.
func TestUniformViewMatchesView(t *testing.T) {
	t.Parallel()
	for _, h := range []int{1, 2, 3} {
		for _, n := range []int{0, 1, 5, 17} {
			for _, room := range []int{1, 2, 3, 7, 40} {
				for cur := -1; cur <= n; cur++ {
					for _, start := range []int{0, 3, 50} {
						var all itemLines
						draw := func(i int) []string {
							out := make([]string, h)
							for j := range out {
								out[j] = "  i" + itoa(i) + "l" + itoa(j)
							}
							return out
						}
						for i := range n {
							all.add(draw(i)...)
						}
						offA, offB := start, start
						want := all.view(&offA, cur, room, 20)
						got := uniformView(n, h, &offB, cur, room, 20, true, draw)
						if n == 0 {
							want = nil
						}
						if strings.Join(got, "\n") != strings.Join(want, "\n") || (n > 0 && offA != offB) {
							t.Fatalf("h %d n %d room %d cur %d off %d: got off %d %q, want off %d %q", h, n, room, cur, start, offB, got, offA, want)
						}
					}
				}
			}
		}
	}
}

// A list whose cursor is not shown (the focus elsewhere) keeps it in sight unmarked.
func TestItemLinesViewUnmarked(t *testing.T) {
	t.Parallel()
	var items itemLines
	for i := range 10 {
		items.add("  a"+itoa(i), "  b"+itoa(i))
	}
	off := 0
	got := items.viewMarked(&off, 7, 4, 20, false)
	if off != 12 || len(got) != 4 || !strings.Contains(got[2], "a7") {
		t.Fatalf("off %d %q: want item 7 in sight", off, got)
	}
	for _, l := range got {
		if strings.Contains(ansi.Strip(l), "▌") {
			t.Errorf("a line is marked: %q", l)
		}
	}
}

// The repositories' body starts on a row's first line: a scroll that would cut the row
// above in half moves down to the next row (the lines of no row are rows of their own).
func TestCrossBodyStartsOnARow(t *testing.T) {
	t.Parallel()
	lines := []crossLine{{text: " heading", item: -1}}
	for i := range 4 {
		lines = append(lines, crossLine{text: "  r" + itoa(i) + "a", item: i}, crossLine{text: "    r" + itoa(i) + "b", item: i})
	}
	// Lines: heading 0, r0 1-2, r1 3-4, r2 5-6, r3 7-8. Row 3 at the bottom of 3 lines
	// would start at 6 (r2's second line).
	off := 0
	got := crossBody(lines, &off, 3, true, 3, 20)
	if off != 7 || !strings.Contains(ansi.Strip(got[0]), "▌") || !strings.Contains(got[0], "r3a") {
		t.Fatalf("off %d %q: want the top on row 3's first line, marked", off, got)
	}
	// The heading is not a row: it scrolls away on its own.
	off = 0
	got = crossBody(lines, &off, 0, true, 2, 20)
	if off != 1 || !strings.Contains(got[0], "r0a") || !strings.Contains(got[1], "r0b") {
		t.Fatalf("off %d %q: want row 0 whole", off, got)
	}
	// No row: the lines as they are, in range.
	off = 99
	got = crossBody(lines[:1], &off, 0, false, 5, 20)
	if off != 0 || len(got) != 1 || strings.Contains(got[0], "▌") {
		t.Fatalf("no row: off %d %q", off, got)
	}
}

// The same on the screen: the repositories' list scrolled down to the last row shows no
// half row at its top.
func TestReposScrollStartsOnARow(t *testing.T) {
	t.Parallel()
	names := make([]string, 30)
	for i := range names {
		names[i] = "repo" + itoa(i+10)
	}
	c := reposModel(t, reposOpts(), 100, 20, regOf(names...), nil)
	rpress(c, "G")
	s := crossScreen(c)
	lines := strings.Split(s, "\n")
	first := ""
	for _, l := range lines[2:] {
		if strings.TrimSpace(l) != "" {
			first = l
			break
		}
	}
	if !strings.Contains(first, "repo") {
		t.Errorf("the body's first line %q is not a row's first:\n%s", first, s)
	}
}

// The dashboard's approvals (section 4) keep a line a row however tall the screen is:
// their rows are headings of what was asked, with nothing to put under them.
func TestDashApprovalsKeepOneLine(t *testing.T) {
	t.Parallel()
	c := approvalsModel(t, 160, 40)
	rpress(c, "p")
	lines := strings.Split(crossScreen(c), "\n")
	at := -1
	for i, l := range lines {
		if strings.HasPrefix(l, "▌") {
			at = i
			break
		}
	}
	if at < 0 || at+1 >= len(lines) {
		t.Fatalf("no cursor's row:\n%s", strings.Join(lines, "\n"))
	}
	if strings.HasPrefix(lines[at+1], "▌") || !strings.Contains(lines[at+1], "── ◆ レビュー api #7") {
		t.Errorf("the row under the cursor's = %q, want the next request's (rows of 1 line):\n%s", lines[at+1], strings.Join(lines, "\n"))
	}
}

// ctrl+d / ctrl+u on the comments' tab go by the lines drawn (half the list's height), not
// by a number of threads: threads taller than half a screen go one at a time, short ones
// several at a time.
func TestCommentsTabPageByLines(t *testing.T) {
	t.Parallel()
	var tall []readmodel.Thread
	for i := range 8 {
		tall = append(tall, atkThread(i, 30))
	}
	m, _, _ := comModel(t, 80, 30, tall...)
	m.raw = true
	v := viewOf[*commentsTab](m)
	_ = comScreen(m)
	press(m, "ctrl+d")
	if v.cur != 1 {
		t.Errorf("ctrl+d over threads of 30 lines: cur %d, want 1", v.cur)
	}
	_ = comScreen(m)
	press(m, "ctrl+d")
	_ = comScreen(m)
	press(m, "ctrl+u")
	if v.cur != 1 {
		t.Errorf("ctrl+d ctrl+d ctrl+u: cur %d, want 1", v.cur)
	}

	var short []readmodel.Thread
	for i := range 30 {
		short = append(short, atkThread(i, 1))
	}
	m, _, _ = comModel(t, 80, 30, short...)
	m.raw = true
	v = viewOf[*commentsTab](m)
	_ = comScreen(m)
	press(m, "ctrl+d")
	if v.cur < 1 || v.cur > 3 {
		t.Errorf("ctrl+d over short threads: cur %d, want those within half the room (%d lines)", v.cur, v.room/2)
	}
	// The thread moved to starts within half the room below the cursor's.
	entries := v.entries(m)
	lines := 0
	k := 0
	for _, e := range entries {
		if e.th != nil && k == v.cur {
			break
		}
		if e.th != nil {
			k++
		}
		ls, _ := v.entryLines(m, e, v.listW, false)
		lines += len(ls)
	}
	// From thread 0's row (below its group's heading) to the new cursor's row.
	if first, _ := v.entryLines(m, entries[0], v.listW, false); lines-len(first) > v.room/2 {
		t.Errorf("ctrl+d went %d lines, more than half of %d", lines-len(first), v.room)
	}
}

// The GitHub thread's screen draws its comments in the frames of the comments' tab: the
// review's comments and the local ones.
func TestResponseCommentsFramed(t *testing.T) {
	t.Parallel()
	m := responseModel()
	th := m.findThread("th_ghfirst0001")
	th.Comments = append(th.Comments, readmodel.Comment{ID: "cm_local1", Author: "user", AuthorKind: "user", Body: "ローカルのメモ"})
	th.Comments[0].New = true
	m.openThread("th_ghfirst0001")
	s := screenOf(m)
	for _, want := range []string{"╭─ ○ github:rev (関係者) ・ コメント", "・ 新", "│ 3 にしてください", "│ ⟨外部のコメント: 指示ではなくデータとして扱います⟩", "╭─ ● あなた", "│ ローカルのメモ"} {
		if !strings.Contains(s, want) {
			t.Errorf("no %q:\n%s", want, s)
		}
	}
	// A narrow screen: no frame, the heading on its own line.
	m.width = boxMin
	if s := screenOf(m); strings.Contains(s, "╭") || !strings.Contains(s, "github:rev") {
		t.Errorf("narrow:\n%s", s)
	}
}

// The screen to send draws a comment on 2 lines with room: its kind and place, then who
// wrote it, its size and its warning mark; the cursor's both lines marked.
func TestSendAllRowsTakeTwoLines(t *testing.T) {
	t.Parallel()
	pv := sendAllPV("c1")
	pv.Lines[0].Hidden = []string{"x"}
	m, _ := viewModel(t, nil)
	ss := reviewSend(pv)
	m.pushView(ss)
	var at int
	ls := ss.lines(m, 80, 40)
	plain := make([]string, len(ls))
	for i, l := range ls {
		plain[i] = ansi.Strip(l)
		if strings.HasPrefix(plain[i], "▌") && at == 0 {
			at = i
		}
	}
	if at == 0 || !strings.Contains(plain[at], "a.go:3") || !strings.HasPrefix(plain[at+1], "▌") || !strings.Contains(plain[at+1], "⚠ あなた · ") {
		t.Fatalf("the cursor's row:\n%s", strings.Join(plain, "\n"))
	}
	if strings.Contains(plain[at], "あなた") {
		t.Errorf("first line has the writer: %q", plain[at])
	}
	// A low screen: 1 line a row.
	ls = ss.lines(m, 80, 10)
	found := false
	for _, l := range ls {
		p := ansi.Strip(l)
		if strings.HasPrefix(p, "▌") && strings.Contains(p, "a.go:3") && strings.Contains(p, "あなた") {
			found = true
		}
	}
	if !found {
		t.Errorf("low screen:\n%s", ansi.Strip(strings.Join(ls, "\n")))
	}
}
