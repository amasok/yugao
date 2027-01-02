package tui

// Attacks on the folds of the diff side by side (openspec/changes/archive/2027-01-02-side-diff design-fold.md):
// keys in any order, screens changed under them, lines numbered far, files of any length.

import (
	"context"
	"fmt"
	"math/rand/v2"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/termsafe"
)

// marks are n ideographs, each found once: a wrap cannot cut one in two.
func attackMarks(n int) []string {
	out := make([]string, n)
	for i := range out {
		out[i] = string(rune(0x4e00 + i))
	}
	return out
}

// attackBody is a proposal with marks all through it, in one of the shapes of Markdown.
func attackBody(rnd *rand.Rand) (string, []string) {
	marks := attackMarks(3 + rnd.IntN(10))
	var b strings.Builder
	switch rnd.IntN(4) {
	case 0: // one long paragraph
		for _, k := range marks {
			b.WriteString(k + strings.Repeat(" long word", rnd.IntN(8)) + " ")
		}
	case 1: // a list with clusters
		for _, k := range marks {
			b.WriteString("- " + strings.Repeat([]string{"1️⃣", "👍🏽", "word ", "👩‍👩‍👧"}[rnd.IntN(4)], rnd.IntN(25)) + k + "\n")
		}
	case 2: // code, its lines wider than a side
		b.WriteString("```go\n")
		for _, k := range marks {
			b.WriteString("\t" + strings.Repeat("ab ", rnd.IntN(40)) + k + "\n")
		}
		b.WriteString("```\n")
	default: // paragraphs and long words
		for _, k := range marks {
			b.WriteString(strings.Repeat("x", rnd.IntN(150)) + k + "\n\n")
		}
	}
	return b.String(), marks
}

// attackFile has long and short lines of every kind around line 30, where the thread is.
func attackFile(t *testing.T, rnd *rand.Rand) readmodel.DiffFile {
	t.Helper()
	ls := []string{"@@ -1,60 +1,60 @@", " a", " b", " c"}
	for range 10 + rnd.IntN(30) {
		sign := []string{" ", " ", "-", "+", "+"}[rnd.IntN(5)]
		text := "w "
		switch rnd.IntN(4) {
		case 0:
			text += strings.Repeat("word ", rnd.IntN(60))
		case 1:
			text = "\t\t" + strings.Repeat("幅", rnd.IntN(90))
		case 2:
			text += strings.Repeat("x", rnd.IntN(900))
		}
		ls = append(ls, sign+text)
	}
	return patchFile(t, "a.go", strings.Join(ls, "\n"))
}

// screenClipped is the screen as a terminal of either count shows it: what is past the
// width is not there.
func screenClipped(raw string, w int) []string {
	var out []string
	for _, clip := range []func(string, int, string) string{ansi.Truncate, clipRunes} {
		var b strings.Builder
		for _, l := range strings.Split(raw, "\n") {
			b.WriteString(ansi.Strip(clip(l, w, "")) + "\n")
		}
		out = append(out, b.String())
	}
	return out
}

// Keys in any order (moves, searches, a line's number, folds of threads, h and l, the pane,
// the screen made smaller and larger): the cursor's row stays all on the screen, the folds
// are those of the screen there is, and the a at the end takes a proposal only when all of
// it was on the screen.
func TestFoldAttackAnyKeys(t *testing.T) {
	t.Parallel()
	took, kept := 0, 0
	keys := []string{"j", "j", "k", "k", "ctrl+d", "ctrl+u", "ctrl+f", "ctrl+b", "G", "gg", "}", "{", "h", "l", "z", "Z", "n", "N", "m", "|", "search", "line", "size", "size", "pane"}
	for seed := range uint64(24) {
		rnd := rand.New(rand.NewPCG(seed, 41))
		body, marks := attackBody(rnd)
		side := []string{"LEFT", "RIGHT"}[rnd.IntN(2)]
		m, w := sidePlan(t, side, body, seed%2 == 0)
		m.diff = &readmodel.Diff{Files: []readmodel.DiffFile{attackFile(t, rnd)}}
		m.width, m.height = sideLeastW+rnd.IntN(80), 14+rnd.IntN(40)
		m.dview.build(m)
		screenOf(m)
		var did []string
		for step := range 25 {
			k := keys[rnd.IntN(len(keys))]
			switch k {
			case "search":
				search(m, []string{"word", "xx", "幅", "zzz"}[rnd.IntN(4)])
			case "line":
				press(m, ":", itoa(1+rnd.IntN(9)), "enter")
			case "size":
				size := tea.WindowSizeMsg{Width: sideLeastW - 20 + rnd.IntN(120), Height: 8 + rnd.IntN(45)}
				m.Update(size)
				k = fmt.Sprintf("size %dx%d", size.Width, size.Height)
			case "pane":
				m.convPane = !m.convPane
			case "gg":
				press(m, "g", "g")
			default:
				press(m, k)
			}
			did = append(did, k)
			screenOf(m)
			d := m.dview
			if d.sides == nil || d.treeFocus || len(m.stack) == 0 {
				continue
			}
			room := d.shownRows(m)
			if d.sideRoom != room {
				t.Fatalf("seed %d step %d %v: folded for %d lines, %d shown", seed, step, did, d.sideRoom, room)
			}
			if !d.sides.seen(d.cursor, d.shownFrom(room), room) {
				t.Fatalf("seed %d step %d %v: row %d is not whole on the screen:\n%s", seed, step, did, d.cursor, screenOf(m))
			}
			if got := len(d.sideLines(m, d.drawing(m), m.diffWidth(m.diffAreaW()), room)); got > room {
				t.Fatalf("seed %d %v: %d lines in %d", seed, did, got, room)
			}
		}
		// To the thread, then a few moves about it.
		for i, r := range m.dview.rows {
			if r.inThread() {
				m.dview.cursor = i
				m.dview.settle()
				break
			}
		}
		screenOf(m)
		for range rnd.IntN(8) {
			k := []string{"j", "k", "ctrl+d", "ctrl+u", "h", "l"}[rnd.IntN(6)]
			press(m, k)
			did = append(did, k)
		}
		raw := m.render()
		if len(m.propOpen) != 0 {
			t.Fatalf("seed %d: opened with no a", seed)
		}
		runCmd(m, keyCmd(m, "a"))
		if w.got() == "" {
			kept++
			continue
		}
		took++
		for _, s := range screenClipped(raw, m.width) {
			for i, mark := range marks {
				if !strings.Contains(s, mark) {
					t.Fatalf("seed %d %s %dx%d %v: taken, part %d of %d not on the screen:\n%s\n%q", seed, side, m.width, m.height, did, i+1, len(marks), s, body)
				}
			}
		}
	}
	if took == 0 || kept == 0 {
		t.Errorf("%d taken, %d not", took, kept)
	}
}

// With threads and a proposal among the lines folded, the screens on the way by ctrl+d,
// ctrl+f, ctrl+u, ctrl+b, j and k leave no cell of the cursor's side out between them, and
// come to its end, as G does.
func TestFoldAttackPagingThreads(t *testing.T) {
	t.Parallel()
	for seed := range uint64(5) {
		rnd := rand.New(rand.NewPCG(seed, 43))
		body, _ := attackBody(rnd)
		side := []string{"LEFT", "RIGHT"}[rnd.IntN(2)]
		for _, k := range []string{"ctrl+d", "ctrl+f", "ctrl+u", "ctrl+b", "j", "k"} {
			down := k == "ctrl+d" || k == "ctrl+f" || k == "j"
			if (k == "j" || k == "k") && seed > 1 {
				continue // (a screen a row: slow)
			}
			for _, on := range []string{"h", "l"} {
				m, _ := sidePlan(t, side, body, false)
				m.diff = &readmodel.Diff{Files: []readmodel.DiffFile{attackFile(t, rand.New(rand.NewPCG(seed, 44)))}}
				m.width, m.height = sideLeastW+int(seed), 14+int(seed)%30
				m.dview.build(m)
				if press(m, "g", "g"); !down {
					press(m, "G")
				}
				d := m.dview
				want := sideLeft
				if on == "l" {
					want = sideRight
				}
				if d.side != want { // (h on the left side already goes to the file tree)
					press(m, on)
				}
				if d.side != want || d.treeFocus {
					t.Fatalf("seed %d: on side %d, not %d", seed, d.side, want)
				}
				screenOf(m)
				cur, room := d.side, d.shownRows(m)
				from := d.shownFrom(room)[cur]
				to := from + room
				for was := -1; d.cursor != was; {
					was = d.cursor
					press(m, k)
					screenOf(m)
					if d.side != cur {
						break // (from a row of one side alone)
					}
					top := d.shownFrom(d.shownRows(m))[cur]
					end := top + d.shownRows(m)
					// (A screen held lower for a proposal is left out: it is placed as it was
					// before lines were folded, side_path.go held.)
					held := d.sides.rows[was].prop != 0 || d.sides.rows[d.cursor].prop != 0
					if !held && (down && top > to || !down && end < from) {
						t.Fatalf("seed %d %s %s side %d height %d: cells %d–%d, then %d–%d: some are on no screen, row %d:\n%s", seed, side, k, cur, m.height, from, to, top, end, d.cursor, screenOf(m))
					}
					from, to = top, end
				}
				if d.side != cur {
					continue
				}
				if cells := len(d.sides.cells[cur]); down && to < cells || !down && from > 0 {
					t.Fatalf("seed %d %s %s side %d height %d: stopped at cells %d–%d of %d, row %d", seed, side, k, cur, m.height, from, to, cells, d.cursor)
				}
				if press(m, "G"); d.side == cur {
					screenOf(m)
					room := d.shownRows(m)
					if end, cells := d.shownFrom(room)[cur]+room, len(d.sides.cells[cur]); end < cells {
						t.Fatalf("seed %d %s side %d height %d: G shows up to cell %d of %d", seed, side, cur, m.height, end, cells)
					}
				}
			}
		}
	}
}

// Lines numbered past the columns' four digits, before and after, with threads on lines and
// ranges: no line of the sides is wider than the panel, and the two sides begin at the same
// column on every line.
func TestFoldAttackFarNumbers(t *testing.T) {
	t.Parallel()
	for _, first := range []int{99990, 1234560, 99999990} {
		ls := []string{fmt.Sprintf("@@ -%d,9 +%d,9 @@", first, first*10), " " + strings.Repeat("word ", 40), " b",
			"-" + strings.Repeat("old ", 60), "-\t" + strings.Repeat("あa", 50), "+" + strings.Repeat("y", 300),
			"+é́" + strings.Repeat("→…●", 40), "+", " " + strings.Repeat("幅", 90)}
		threads := []readmodel.Thread{
			lineThread("th_LEFT0000001", "LEFT", first, first+3, false, readmodel.Comment{ID: "c1", AuthorKind: "user", Author: "user:tui", Body: termsafe.Text(strings.Repeat("前の側", 40))}),
			lineThread("th_RIGHT000001", "RIGHT", first*10, first*10+4, false, readmodel.Comment{ID: "c2", AuthorKind: "user", Author: "user:tui", Body: "見て"}),
			lineThread("th_OUT00000001", "RIGHT", first*10+60, first*10+60, false, readmodel.Comment{ID: "c3", AuthorKind: "user", Author: "user:tui", Body: "外"}),
		}
		m := diffModel([]readmodel.DiffFile{patchFile(t, "a.go", strings.Join(ls, "\n"))}, threads...)
		for width := sideLeastW; width < sideLeastW+30; width += 13 {
			m.width, m.height, m.sideBy = width, 30, true
			screenOf(m)
			d := m.dview
			if d.sides == nil {
				t.Fatalf("%d/%d: not side by side", first, width)
			}
			w, room := m.diffWidth(m.diffAreaW()), d.shownRows(m)
			for d.cursor = 0; d.cursor < len(d.rows); d.cursor++ {
				d.settle()
				for y, l := range d.sideLines(m, d.drawing(m), w, room) {
					if got := widest(ansi.Strip(l)); got > w {
						t.Fatalf("%d/%d row %d line %d: %d cells of %d: %q", first, width, d.cursor, y, got, w, ansi.Strip(l))
					}
				}
			}
		}
	}
}

// A file of more than 5,000 lines opened, and lines of a megabyte: each fold reads no more
// than the screen takes, short lines are not folded at all, and the ends are reached.
func TestFoldAttackLargeFile(t *testing.T) {
	t.Parallel()
	const long = 1 << 20
	ls := []string{fmt.Sprintf("@@ -1,%d +1,%d @@", largeLines+100, largeLines+100), " FIRST"}
	for i := range largeLines + 100 {
		ls = append(ls, []string{" ", "-", "+"}[i%3]+"short")
	}
	for range 5 {
		ls = append(ls, "-"+strings.Repeat("old ", long/4), "+"+strings.Repeat("y", long), " "+strings.Repeat("\t", long/8)+"tabbed")
	}
	ls = append(ls, " LAST")
	m := diffModel([]readmodel.DiffFile{patchFile(t, "a.txt", strings.Join(ls, "\n"))})
	m.width, m.height, m.sideBy = 120, 30, true
	screenOf(m)
	if m.dview.sides != nil {
		t.Fatal("side by side though the file is shown as one row")
	}
	m.dview.openLarge(m)
	screenOf(m)
	d := m.dview
	if d.sides == nil {
		t.Fatal("not side by side once opened")
	}
	if len(d.lineFolds) != 15 {
		t.Errorf("%d lines folded, not the 15 long ones", len(d.lineFolds))
	}
	most, col := sideMost(d.sideRoom), d.sideCol
	for i, f := range d.lineFolds {
		if len(f.parts) > most || f.src > 40*col*most {
			t.Errorf("row %d: %d cells of %d, %d bytes read", i, len(f.parts), most, f.src)
		}
	}
	press(m, "G")
	if s := screenOf(m); !strings.Contains(s, "LAST") {
		t.Errorf("G: row %d\n%s", d.cursor, s)
	}
	press(m, "g", "g")
	if s := screenOf(m); d.cursor != 0 || !strings.Contains(s, "FIRST") {
		t.Errorf("gg: row %d\n%s", d.cursor, s)
	}
}

// Back in one column, the screen is as it was before the sides, the frames' emoji and all:
// what was folded for the sides is not kept for it.
func TestFoldAttackOneColumnAgain(t *testing.T) {
	t.Parallel()
	body := strings.Repeat("👍🏽 1️⃣ 👩‍👩‍👧 word ", 12) // (all on the screen, so that neither scrolls for it)
	for _, width := range []int{100, 130, 171} {
		m, _ := sidePlan(t, "RIGHT", body, false)
		m.width, m.height, m.sideBy = width, 40, false
		before := screenOf(m)
		press(m, "|")
		screenOf(m)
		press(m, "|")
		m.status = ""
		if after := screenOf(m); after != before {
			t.Errorf("width %d:\n%s\nbefore:\n%s", width, after, before)
		}
	}
}

// With no colours and the ASCII set, lines of glyphs of ambiguous width, tabs, marks of a
// layer and wide letters stay in their sides (it changes what the process draws with).
func TestFoldAttackPlainASCII(t *testing.T) {
	useColors(Colors{NoColor: true})
	t.Cleanup(func() { useColors(Colors{}) })
	inASCII(t)
	rnd := rand.New(rand.NewPCG(4, 44))
	pieces := []string{"…", "→", "●", "\t", "word ", "幅", "é́", "1️⃣", "ｶﾞ", "　", "│", "▌"}
	for n := range 150 {
		var text strings.Builder
		for range rnd.IntN(120) {
			text.WriteString(pieces[rnd.IntN(len(pieces))])
		}
		r := row{kind: rowLine, numW: 4 + rnd.IntN(4), mark: []string{"", "↑ #3", "↑ #123456"}[rnd.IntN(3)], foundAt: -1,
			line: readmodel.DiffLine{Kind: "context", Old: 7, New: 8, Text: termsafe.VisibleText(text.String())}}
		col := sideColLeast + rnd.IntN(30)
		f := foldRows(context.Background(), []row{r}, col, 1+rnd.IntN(12))[0]
		if f == nil {
			continue
		}
		for _, half := range []sideOn{onLeft, onRight} {
			for i := range f.parts {
				s := ansi.Strip(renderRow(r.onSide(half).foldedAt(f, i), i == 0, false, col))
				if got := cellWidth(s); got > col {
					t.Fatalf("%d: cell %d: %d cells of %d: %q", n, i, got, col, s)
				}
				if !f.cut && strings.Contains(s, "...") {
					t.Fatalf("%d: cell %d of a line all folded is cut: %q", n, i, s)
				}
			}
		}
	}
}
