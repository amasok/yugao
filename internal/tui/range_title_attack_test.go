package tui

import (
	"fmt"
	"regexp"
	"strings"
	"testing"
	"unicode"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/termsafe"
)

// attackRange is rangeModel with a first file of 200 added lines, each named by its number,
// and long and wide names around it.
func attackRange(t *testing.T, w, h int, mode string, l i18n.Lang) *Model {
	t.Helper()
	m := rangeModel(t, w, h, mode)
	m.lang = l
	var lines []readmodel.DiffLine
	for i := 1; i <= 200; i++ {
		lines = append(lines, readmodel.DiffLine{Kind: "add", New: i, Text: termsafe.Text(fmt.Sprintf("r%03d 長い行", i))})
	}
	f := &m.shown().Files[0]
	f.Hunks = []readmodel.DiffHunk{{NewStart: 1, NewLines: 200, Lines: lines}}
	if f.Commit != nil {
		f.Commit.Subject = termsafe.TextOf("sort: 期限のないタスクを最後に並べる " + strings.Repeat("とても長い題", 20))
	}
	m.dview.built = "" // the whole change's rows were made of the file before (rangeModel)
	return m
}

var attackRowMark = regexp.MustCompile(`r(\d{3}) `)

func attackRows(s string) []string {
	var out []string
	for _, m := range attackRowMark.FindAllStringSubmatch(s, -1) {
		out = append(out, m[1])
	}
	return out
}

// At every size, in both languages and every range: no line is wider than the screen, the
// screen is no higher than the whole change's, the cursor's row shows, and a page moves by
// no more than what shows.
func TestAttackRangeScreenSizes(t *testing.T) {
	t.Parallel()
	for _, mode := range []string{app.RangeAll, app.RangeSinceReview, app.RangeSent, app.RangeThread} {
		for _, l := range []i18n.Lang{i18n.Ja, i18n.En} {
			t.Run(fmt.Sprintf("%s %v", mode, l), func(t *testing.T) {
				t.Parallel()
				for _, w := range []int{20, 21, 30, 39, 40, 41, 50, 59, 60, 61, 79, 80, 99, 100, 119, 120, 121, 160, 200} {
					for _, h := range []int{5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 15, 16, 20, 24, 30, 40, 60} {
						attackOneSize(t, mode, l, w, h)
					}
				}
			})
		}
	}
}

func attackOneSize(t *testing.T, mode string, l i18n.Lang, w, h int) {
	t.Helper()
	m := attackRange(t, w, h, mode, l)
	check := func(step string) []string {
		s := screenOf(m)
		ls := strings.Split(strings.TrimSuffix(s, "\n"), "\n")
		if len(ls) > max(h, 6) {
			t.Errorf("%dx%d %s: %d lines\n%s", w, h, step, len(ls), s)
		}
		for _, line := range ls {
			if cellWidth(line) > max(w, 20) {
				t.Errorf("%dx%d %s: %d cells: %q", w, h, step, cellWidth(line), line)
			}
		}
		return ls
	}
	first := check("opened")
	whole := attackRange(t, w, h, app.RangeAll, l)
	if n := len(strings.Split(strings.TrimSuffix(screenOf(whole), "\n"), "\n")); n != len(first) {
		t.Errorf("%dx%d: %d lines, the whole change has %d\n%s", w, h, len(first), n, strings.Join(first, "\n"))
	}
	// Lower screens have no room for a row of the diff under the tabs' heading.
	if m.diffFile() == nil || w < 40 || h < 8 {
		return
	}
	// The cursor's row shows after each way of moving.
	for _, k := range []string{"home", "ctrl+f", "ctrl+f", "ctrl+d", "j", "ctrl+b", "ctrl+u", "G", "k", "home"} {
		press(m, k)
		s := strings.Join(check(k), "\n")
		d := m.dview
		if d.cursor < len(d.rows) && d.rows[d.cursor].kind == rowLine {
			want := fmt.Sprintf("r%03d ", d.rows[d.cursor].line.New)
			if !strings.Contains(s, want) {
				t.Errorf("%s %v %dx%d after %s: the cursor's row %q (%d of %d, off %d, room %d) does not show\n%s", mode, l, w, h, k, want,
					d.cursor, len(d.rows), d.off, m.diffRoom(max(w, 20), m.frameRoom(d.keys(m))), s)
				return
			}
		}
	}
	// The fix commits' diff has no threads among its rows: as many of its lines show as a
	// page counts with, so the note above it is counted.
	if mode == app.RangeThread && w >= 80 {
		press(m, "G")
		want := m.dview.shownRows(m)
		if got := len(attackRows(screenOf(m))); got != want {
			t.Errorf("%v %dx%d: %d lines show, the room is %d\n%s", l, w, h, got, want, screenOf(m))
		}
	}
}

// What the names, the subjects and the thread's place are made of does not reach the
// terminal, wide screen or narrow.
func TestAttackRangeControlCharacters(t *testing.T) {
	t.Parallel()
	const bad = "x\x1b]52;c;QUFB\a\r\n\t‮⁦y"
	for _, mode := range []string{app.RangeSinceReview, app.RangeSent, app.RangeThread} {
		for _, w := range []int{40, 80, 120, 200} {
			m := attackRange(t, w, 30, mode, i18n.Ja)
			safe := termsafe.VisibleText(bad) // (what the read model's strings have been through)
			m.ov.Base, m.ov.Head = safe, safe
			f := &m.shown().Files[0]
			f.Path, f.Commit.Subject = termsafe.PathText(bad), termsafe.TextOf(bad)
			m.shown().Files[1].Path = termsafe.PathText("d" + bad + "/e" + bad)
			th := &m.ov.Threads[0]
			th.Anchor.Path = safe
			s := screenOf(m)
			for _, r := range s {
				if r != '\n' && (unicode.IsControl(r) || unicode.Is(unicode.Bidi_Control, r)) {
					t.Errorf("%s %d: %U reaches the terminal\n%q", mode, w, r, s)
					break
				}
			}
		}
	}
}

// A file named longer than the tree keeps its numbers, and huge numbers keep the tree's
// width.
func TestAttackFixTreeNarrow(t *testing.T) {
	t.Parallel()
	m := rangeModel(t, 120, 30, app.RangeThread)
	f := &m.dview.rng.diff.Files[0]
	f.Path = termsafe.Text(strings.Repeat("深い/", 10) + strings.Repeat("長い名前", 20) + ".go")
	m.dview.rng.diff.Files[1].Binary = true
	m.dview.rng.diff.Files[1].Hunks = nil
	for _, w := range []int{16, 17, 20, 24, 26, 40} { // (the tree is 16 cells at the least)
		for _, room := range []int{0, 1, 2, 5, 6, 7, 8, 9, 10, 11, 12, 20} {
			for _, line := range plainLines(m.treeRows(w, room, false)) {
				if cellWidth(line) > w {
					t.Errorf("w %d room %d: %d cells: %q", w, room, cellWidth(line), line)
				}
			}
		}
	}
	s := strings.Join(plainLines(m.treeRows(26, 20, false)), "\n")
	for _, want := range []string{"+2 −1", "バイナリ"} {
		if !strings.Contains(s, want) {
			t.Errorf("no %q in\n%s", want, s)
		}
	}
}
