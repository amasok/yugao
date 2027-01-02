package tui

import (
	"context"
	"fmt"
	"math/rand/v2"
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/amasok/yugao/internal/codelex"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/termsafe"
)

// foldOf are the cells text is folded to, as they are drawn (… where it is cut).
func foldOf(text string, width, most int) []string {
	f := foldLine(context.Background(), text, width, most)
	if f == nil {
		return []string{spreadTabs(text)}
	}
	var out []string
	for n := range f.parts {
		r := row{kind: rowLine, line: readmodel.DiffLine{Text: termsafe.VisibleText(text)}}.foldedAt(f, n)
		out = append(out, strings.TrimRight(fit(r.piece, width), " "))
	}
	return out
}

func TestFoldLine(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, text string
		w, most    int
		want       []string
	}{
		{"fits", "return nil", 10, 5, []string{"return nil"}},
		{"at a word", "alpha beta gamma delta", 12, 9, []string{"alpha beta", "  gamma", "  delta"}},
		{"a word ends at the edge, its space is not drawn", "alpha betas gamma", 11, 9, []string{"alpha betas", "  gamma"}},
		{"one space alone is not drawn", "alpha betas   gamma", 11, 9, []string{"alpha betas", "    gamma"}},
		{"a space at the end alone", "alpha betas ", 11, 9, []string{"alpha betas"}},
		{"a sign is a word", "f(aaaa,bbbb)", 8, 9, []string{"f(aaaa,", "  bbbb)"}},
		{"no word ends near", strings.Repeat("x", 30), 14, 9, []string{strings.Repeat("x", 14), "  " + strings.Repeat("x", 12), "  xxxx"}},
		{"a word ends 12 cells back", "ab " + strings.Repeat("x", 20), 15, 9, []string{"ab", "  " + strings.Repeat("x", 13), "  " + strings.Repeat("x", 7)}},
		{"and 13", "ab " + strings.Repeat("x", 20), 16, 9, []string{"ab " + strings.Repeat("x", 13), "  " + strings.Repeat("x", 7)}},
		{"the indent goes on", "    if aaaa bbbb {", 12, 9, []string{"    if aaaa", "    bbbb {"}},
		{"only spaces in the first", strings.Repeat(" ", 60) + "return x", 36, 20, []string{"", strings.Repeat(" ", 35), strings.Repeat(" ", 12) + "return x"}},
		{"a tab is spread before", "\tif aaaa bbbb {", 12, 9, []string{"    if aaaa", "    bbbb {"}},
		{"tabs in the line", "a\tb\tcccc dddd", 12, 9, []string{"a   b   cccc", "  dddd"}},
		{"wide letters", "漢字漢字漢字漢字", 9, 9, []string{"漢字漢字", "  漢字漢", "  字"}},
		{"kinds of Japanese", "最後に返すものだけ", 12, 9, []string{"最後に返", "  すものだけ"}},
		{"accents stay", strings.Repeat("x", 9) + "é́" + "yy", 10, 9, []string{strings.Repeat("x", 9) + "é́", "  yy"}},
		{"cut", "aaaa bbbb cccc dddd eeee", 9, 2, []string{"aaaa bbbb", "  cccc d…"}},
		{"just as many", "aaaa bbbb cccc", 9, 2, []string{"aaaa bbbb", "  cccc"}},
		{"one cell alone", "aaaa bbbb cccc", 9, 1, []string{"aaaa bbb…"}},
	} {
		if got := foldOf(tc.text, tc.w, tc.most); !slices.Equal(got, trimmed(tc.want)) {
			t.Errorf("%s:\n got %q\nwant %q", tc.name, got, trimmed(tc.want))
		}
	}
}

func trimmed(ls []string) []string {
	out := slices.Clone(ls)
	for i := range out {
		out[i] = strings.TrimRight(out[i], " ")
	}
	return out
}

// foldPieces are what the lines of the random tests are made of.
var foldPieces = []string{"a", "word", "_x9", " ", " ", "  ", "\t", "(", ")", "\"", "漢字", "かな", "カナー", "幅", "é́", "👍", "👩‍👩‍👧", "…", "→", "●", "ｶﾞ", "🇯🇵", "　", "1️⃣", "#️⃣", "a\ufe0f", "❤️"}

func randomLine(rnd *rand.Rand, n int) string {
	var b strings.Builder
	if rnd.IntN(3) == 0 {
		b.WriteString(strings.Repeat(" ", rnd.IntN(50)))
	}
	for range rnd.IntN(n) {
		b.WriteString(foldPieces[rnd.IntN(len(foldPieces))])
	}
	return string(termsafe.VisibleText(b.String()))
}

// widest is how many cells s takes at most, on a terminal of either count (nextWidest).
func widest(s string) int { return max(cellWidth(s), ansi.StringWidthWc(s)) }

// clustersWidest is widest of each cluster of s, put together: what a line is folded by.
func clustersWidest(s string) int {
	total := 0
	for len(s) > 0 {
		c, _ := ansi.FirstGraphemeCluster(s, ansi.GraphemeWidth)
		total, s = total+max(cellWidth(c), ansi.StringWidthWc(c)), s[len(c):]
	}
	return total
}

// Whatever the letters, and however the terminal counts them (1️⃣ is two cells where clusters
// are drawn whole, 👍🏽 four where they are not), no side is wider than its room: what is before
// never pushes a proposal after, which counts as shown, off the screen.
func TestSidesNeverPushed(t *testing.T) {
	t.Parallel()
	for _, unit := range []string{"1️⃣", "#️⃣", "a\ufe0f", "❤️", "👍🏽", "👩‍👩‍👧", "🇯🇵", "é́", "क्षि", "ำ", "1️⃣ 👍🏽 word "} {
		for _, threadSide := range []string{"LEFT", "RIGHT"} {
			m, _ := sidePlan(t, threadSide, "直す所 "+strings.Repeat(unit, 60)+" END1", false)
			ls := []string{"@@ -1,60 +1,60 @@ " + strings.Repeat(unit, 90), " 1", " " + strings.Repeat(unit, 120)}
			for range 12 {
				ls = append(ls, "-"+strings.Repeat(unit, 100), "+"+strings.Repeat(unit, 7))
			}
			m.diff = &readmodel.Diff{Files: []readmodel.DiffFile{patchFile(t, "a.go", strings.Join(append(ls, " 5"), "\n"))}}
			m.width, m.height, m.sideBy = 111, 70, true
			m.dview.build(m)
			d := m.dview
			if d.sides == nil {
				t.Fatal("not side by side")
			}
			w := m.diffWidth(m.diffAreaW())
			for d.cursor = 0; d.cursor < len(d.rows); d.cursor++ {
				for y, l := range d.sideLines(m, d.drawing(m), w, d.shownRows(m)) {
					if got := widest(ansi.Strip(l)); got > w {
						t.Fatalf("%q %s row %d line %d: %d cells of %d: %q", unit, threadSide, d.cursor, y, got, w, ansi.Strip(l))
					}
				}
			}
		}
	}
}

// A proposal taken by the first a was all on the screen, on a terminal of either count: with
// clusters in it, in the lines before it and in the names of the file tree, in one column
// (the keycaps, which every terminal with whole clusters draws in two cells) and side by side.
func TestClustersReadFirst(t *testing.T) {
	t.Parallel()
	took := 0
	for _, unit := range []string{"1️⃣", "👍🏽", "👩‍👩‍👧", "क्षि", "ำ"} {
		for _, where := range []string{"in", "words", "before", "tree"} {
			for _, sides := range []bool{true, false} {
				if !sides && unit != "1️⃣" {
					continue
				}
				for n := 1; n <= 30; n++ {
					body, file, del := "直す所 終", "b.go", "-old"
					switch where {
					case "in":
						body = "直す所 " + strings.Repeat(unit, n) + "終"
					case "words":
						body = "直す所 " + strings.Repeat("手順 "+unit+" 取得、", n) + "終"
					case "before":
						del += strings.Repeat(unit, n*9)
					case "tree":
						file = "b" + strings.Repeat(unit, n) + ".go"
					}
					m, w := sidePlan(t, "RIGHT", body, false)
					ls := []string{"@@ -1,60 +1,10 @@", " 1", " 2"}
					for range 30 {
						ls = append(ls, del)
					}
					m.diff = &readmodel.Diff{Files: []readmodel.DiffFile{patchFile(t, "a.go", strings.Join(append(ls, "+three", "+four", " 5"), "\n")),
						patchFile(t, file, "@@ -1,1 +1,1 @@\n-a\n+b")}}
					m.height, m.sideBy = 45, sides
					m.dview.build(m)
					m.dview.cursor = slices.IndexFunc(m.dview.rows, row.inThread)
					m.dview.settle()
					raw := strings.Split(m.render(), "\n")
					runCmd(m, keyCmd(m, "a"))
					if w.got() == "" {
						continue
					}
					took++
					for name, clip := range map[string]func(string, int, string) string{"runes": ansi.TruncateWc, "clusters": ansi.Truncate} {
						seen := ""
						for _, l := range raw {
							seen += ansi.Strip(clip(l, m.width, "")) + "\n"
						}
						units := strings.Count(seen, unit)
						if !strings.Contains(seen, "直す所") || !strings.Contains(seen, "終") || (where == "in" || where == "words") && units != n {
							t.Fatalf("%s %q ×%d, side by side %v, counted by %s: taken, not all on the screen (%d):\n%s", where, unit, n, sides, name, units, seen)
						}
					}
				}
			}
		}
	}
	if took < 300 {
		t.Errorf("taken by the first a %d times alone", took)
	}
}

// fitWidest takes the spaces at the end first, cuts with … what is still too wide, keeps what
// ends the styles, and leaves what fits as it is.
func TestFitWidest(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		s    string
		w    int
		want string
	}{
		{"\x1b[1mab 漢 \x1b[m", 6, "\x1b[1mab 漢 \x1b[m"},
		{"\x1b[1m👍🏽    \x1b[m", 6, "\x1b[1m👍🏽  \x1b[m"},
		{"\x1b[1m👍🏽👍🏽  \x1b[m", 6, "\x1b[1m👍🏽…\x1b[m "},
		{"1️⃣1️⃣1️⃣", 4, "1️⃣…" + " "},
	} {
		if got := fitWidest(tc.s, tc.w); got != tc.want {
			t.Errorf("%q in %d: %q, want %q", tc.s, tc.w, got, tc.want)
		}
	}
}

// Once the terminal says it draws a cluster whole, the sides are as wide as cellWidth counts
// (it changes what the process counts with).
func TestClustersWhole(t *testing.T) {
	t.Cleanup(func() { clustersWhole.Store(false) })
	s := strings.Repeat("👍🏽", 3)
	p := &glyphProbe{Model: diffModel(nil), width: 1}
	p.Update(tea.ModeReportMsg{Mode: ansi.ModeUnicodeCore, Value: ansi.ModeNotRecognized})
	if got := fitWidest(s, 6); got == s {
		t.Error("counted whole on a terminal that does not know the mode")
	}
	p.Update(tea.ModeReportMsg{Mode: ansi.ModeUnicodeCore, Value: ansi.ModeReset})
	if got := fitWidest(s, 6); got != s {
		t.Errorf("cut on a terminal that draws clusters whole: %q", got)
	}
}

// checkFold checks what holds of every line folded: put together the cells are the line but
// for a space where it is folded, none is wider than its room, and none begins inside what
// is drawn as one character.
func checkFold(t *testing.T, text string, w, most int) {
	t.Helper()
	full := spreadTabs(text)
	f := foldLine(context.Background(), text, w, most)
	if f == nil {
		if clustersWidest(full) > w {
			t.Fatalf("%q in %d cells: not folded", full, w)
		}
		return
	}
	if len(f.parts) > most {
		t.Fatalf("%q: %d cells, %d at most", full, len(f.parts), most)
	}
	at := 0
	for n, p := range f.parts {
		if gap := full[at:p.from]; gap != "" && gap != " " || n == 0 && gap != "" {
			t.Fatalf("%q in %d cells: %q is lost before cell %d", full, w, gap, n)
		}
		if p.from >= p.to {
			t.Fatalf("%q in %d cells: cell %d is empty", full, w, n)
		}
		at = p.to
		last := f.cut && n == len(f.parts)-1
		if got := p.indent + clustersWidest(full[p.from:p.to]); got > w != last {
			t.Fatalf("%q in %d cells: cell %d takes %d (cut %v)", full, w, n, got, last)
		}
		if n > 0 && drawnOnLast(full[p.from:]) {
			t.Fatalf("%q in %d cells: cell %d begins inside a character", full, w, n)
		}
	}
	if rest := full[at:]; !f.cut && rest != "" && rest != " " {
		t.Fatalf("%q in %d cells: %q is lost at the end", full, w, rest)
	}
	if f.cut && len(f.parts) != most {
		t.Fatalf("%q in %d cells: cut at %d cells of %d", full, w, len(f.parts), most)
	}
}

func TestFoldLineKeepsAll(t *testing.T) {
	t.Parallel()
	rnd := rand.New(rand.NewPCG(4, 1))
	for range 6000 { // (10: a family of 6 cells has room past the indent)
		checkFold(t, randomLine(rnd, 90), 10+rnd.IntN(60), 1+rnd.IntN(20))
	}
}

// The same with the glyphs of ambiguous width two cells wide (it changes what the process
// draws with).
func TestFoldLineKeepsAllInASCII(t *testing.T) {
	inASCII(t)
	rnd := rand.New(rand.NewPCG(4, 2))
	for range 3000 {
		checkFold(t, randomLine(rnd, 90), 10+rnd.IntN(60), 1+rnd.IntN(20))
	}
}

// A line of a million characters is read no further than it is shown, whatever it is of.
func TestFoldLineReadsNoMore(t *testing.T) {
	t.Parallel()
	const w, most = 36, 18
	for _, unit := range []string{"x", "word ", " ", "\t", "\tab", "幅", "👩‍👩‍👧", "é́ "} {
		text := strings.Repeat(unit, 1_000_000/len(unit))
		f := foldLine(context.Background(), text, w, most)
		if f == nil || !f.cut || len(f.parts) != most {
			t.Fatalf("%q: %+v", unit, f)
		}
		if f.src > 40*w*most {
			t.Errorf("%q: %d bytes read for %d cells", unit, f.src, most)
		}
		r := row{kind: rowLine, line: readmodel.DiffLine{Text: termsafe.VisibleText(text)}}
		if got := r.foldedAt(f, most-1).piece; len(got) > 40*w {
			t.Errorf("%q: a cell of %d bytes", unit, len(got))
		}
	}
}

// What is known of a line (its colours, its words that changed, the matches on it) is on the
// same letters when it is folded, in each of the cells it goes over.
func TestFoldedAtMovesMarks(t *testing.T) {
	t.Parallel()
	rnd := rand.New(rand.NewPCG(4, 3))
	over := 0
	for range 3000 {
		text := randomLine(rnd, 60)
		w, most := 10+rnd.IntN(30), 1+rnd.IntN(8)
		f := foldLine(context.Background(), text, w, most)
		if f == nil {
			continue
		}
		// Bytes of the text, at its runes, one after another.
		var cuts []int
		for i := range text {
			if rnd.IntN(5) == 0 {
				cuts = append(cuts, i)
			}
		}
		r := row{kind: rowLine, line: readmodel.DiffLine{Text: termsafe.VisibleText(text)}, foundAt: -1}
		for i := 0; i+1 < len(cuts); i += 2 {
			r.spans = append(r.spans, codelex.Span{From: cuts[i], To: cuts[i+1], Kind: codelex.String})
			r.words = append(r.words, wordSpan{cuts[i], cuts[i+1]})
			r.found = append(r.found, searchHit{from: cuts[i], to: cuts[i+1]})
		}
		gone := -1
		if len(r.found) > 0 {
			gone = rnd.IntN(len(r.found))
			r.foundAt = gone
		}
		// The letters marked, cell by cell, are those of the spans in the parts drawn.
		full, place := spreadTabs(text), placeIn("", text)
		var at [][2]int
		for _, s := range r.words {
			a := place(s.from)
			at = append(at, [2]int{a, place(s.to)})
		}
		goneSeen := false
		for n, p := range f.parts {
			c := r.foldedAt(f, n)
			var want []string
			for _, a := range at {
				if from, to := max(a[0], p.from), min(a[1], p.to); from < to {
					want = append(want, full[from:to])
				}
			}
			var spans, words, found []string
			for _, s := range c.spans {
				spans = append(spans, c.piece[s.From:s.To])
			}
			for _, s := range c.words {
				words = append(words, c.piece[s.from:s.to])
			}
			past := false
			for i, h := range c.found {
				if h.from == len(c.piece) {
					past = true
					if i != c.foundAt || i != len(c.found)-1 {
						t.Fatalf("a match past the cut that is not the one gone to: %+v", c.found)
					}
					continue
				}
				found = append(found, c.piece[h.from:h.to])
			}
			if !slices.Equal(spans, want) || !slices.Equal(words, want) || !slices.Equal(found, want) {
				t.Fatalf("%q cell %d of %+v:\nspans %q\nwords %q\nfound %q\n want %q", full, n, f, spans, words, found, want)
			}
			if c.foundAt >= 0 {
				goneSeen = true
				if a := at[gone]; !past && c.piece[c.found[c.foundAt].from:c.found[c.foundAt].to] != full[max(a[0], p.from):min(a[1], p.to)] {
					t.Fatalf("%q cell %d: another match is the one gone to", full, n)
				}
				if past != (at[gone][0] >= p.to) {
					t.Fatalf("%q cell %d: past the cut %v", full, n, past)
				}
				if past {
					over++
				}
			}
		}
		// (One of a space at the fold alone is not drawn.)
		if gone >= 0 && !goneSeen && full[at[gone][0]:at[gone][1]] != " " {
			t.Fatalf("%q: the match gone to, %q, is nowhere in %+v", full, full[at[gone][0]:at[gone][1]], f)
		}
	}
	if over == 0 {
		t.Error("no match past the cut was tried")
	}
}

// foldModel is the diff's tab side by side of a file with lines of every length, short ones
// numbered so that each is told from the others: L001…, and END at the end of the long ones.
func foldModel(t *testing.T, seed uint64, w, h int, threads ...readmodel.Thread) *Model {
	t.Helper()
	rnd := rand.New(rand.NewPCG(seed, 9))
	ls := []string{"@@ -1,200 +1,200 @@"}
	for i := range 70 {
		sign := []string{" ", " ", "-", "+", "+"}[rnd.IntN(5)]
		text := fmt.Sprintf("L%03d ", i)
		switch rnd.IntN(4) {
		case 0:
			text += strings.Repeat("word ", rnd.IntN(60))
		case 1:
			text = "\t\t" + text + strings.Repeat("幅", rnd.IntN(90))
		case 2:
			text += strings.Repeat("x", rnd.IntN(900))
		}
		ls = append(ls, sign+text)
	}
	m := diffModel([]readmodel.DiffFile{patchFile(t, "a.go", strings.Join(ls, "\n"))}, threads...)
	m.stack = nil
	m.pushView(m.newTabs(tabDiff))
	m.width, m.height, m.sideBy = w, h, true
	m.dview.build(m)
	return m
}

// cellsSeen are the cells of each side on the screen as it is drawn now, by what is in them:
// the lines sideLines draws are those the sides count (shownFrom).
func cellsSeen(t *testing.T, m *Model) (from, to [2]int) {
	t.Helper()
	d := m.dview
	screenOf(m)
	room := d.shownRows(m)
	tops := d.shownFrom(room)
	drawn := d.sideLines(m, d.drawing(m), m.diffWidth(m.diffAreaW()), room)
	for side := range tops {
		from[side], to[side] = tops[side], min(tops[side]+room, len(d.sides.cells[side]))
		for c := from[side]; c < to[side]; c++ {
			at := d.sides.cells[side][c]
			if at.part == 0 {
				continue
			}
			// The rest of a line has the mark in the place of its number.
			l := ansi.Strip(drawn[c-tops[side]])
			if side == sideRight {
				l = ansi.Cut(l, d.sideCol+sideGutter, 2*d.sideCol+sideGutter)
			}
			if !strings.HasPrefix(ansi.Cut(l, 1, 6), "   » ") {
				t.Fatalf("side %d cell %d (row %d part %d) is drawn %q", side, c, at.row, at.part, l)
			}
		}
	}
	return from, to
}

// Every cell of the lines folded is on a screen on the way by ctrl+d, ctrl+f, ctrl+u and
// ctrl+b: no part of a line is passed unread, and the cursor's line is all on the screen.
func TestFoldPaging(t *testing.T) {
	t.Parallel()
	for seed := range uint64(6) {
		for _, h := range []int{14, 24, 41} {
			for _, side := range []int{sideLeft, sideRight} {
				for _, k := range []string{"ctrl+d", "ctrl+f", "ctrl+u", "ctrl+b", "j", "k"} {
					m := foldModel(t, seed, 110, h)
					d := m.dview
					down := k == "ctrl+d" || k == "ctrl+f" || k == "j"
					screenOf(m)
					if !down {
						press(m, "G")
					}
					if side == sideLeft {
						press(m, "h")
					}
					if !down {
						press(m, "G")
					}
					if d.side != side {
						t.Fatalf("seed %d %s: on side %d, not %d", seed, k, d.side, side)
					}
					from, to := cellsSeen(t, m)
					if end := len(d.sides.cells[side]); down && from[side] != 0 || !down && to[side] != end {
						t.Fatalf("seed %d %s: starts at %d to %d of %d", seed, k, from[side], to[side], end)
					}
					for was := -1; d.cursor != was; {
						was = d.cursor
						press(m, k)
						f, e := cellsSeen(t, m)
						if f[side] > to[side] || e[side] < from[side] {
							t.Fatalf("seed %d height %d side %d: %s went from cells %d–%d to %d–%d", seed, h, side, k, from[side], to[side], f[side], e[side])
						}
						if down != (d.cursor > was) && d.cursor != was {
							t.Fatalf("seed %d: %s from row %d to %d", seed, k, was, d.cursor)
						}
						if room := d.shownRows(m); !d.sides.seen(d.cursor, d.shownFrom(room), room) {
							t.Fatalf("seed %d height %d: row %d is not whole on the screen", seed, h, d.cursor)
						}
						from, to = f, e
					}
					if end := len(d.sides.cells[side]); down && to[side] != end || !down && from[side] != 0 {
						t.Fatalf("seed %d %s: ends at %d to %d of %d", seed, k, from[side], to[side], end)
					}
				}
			}
		}
	}
}

// gg and G go to the ends of a file with more cells than rows.
func TestFoldEnds(t *testing.T) {
	t.Parallel()
	ls := []string{"@@ -1,3 +1,3 @@", " FIRST", "-" + strings.Repeat("old ", 200), "+" + strings.Repeat("new ", 200), " LAST"}
	m := diffModel([]readmodel.DiffFile{patchFile(t, "a.go", strings.Join(ls, "\n"))})
	m.width, m.height, m.sideBy = 120, 30, true
	screenOf(m)
	press(m, "G")
	if s := screenOf(m); m.dview.cursor != 4 || !strings.Contains(s, "LAST") {
		t.Errorf("G: row %d\n%s", m.dview.cursor, s)
	}
	press(m, "g", "g")
	if s := screenOf(m); m.dview.cursor != 0 || !strings.Contains(s, "FIRST") {
		t.Errorf("gg: row %d\n%s", m.dview.cursor, s)
	}
}

// A line on both sides takes as many cells on each, whatever the width, and with a layer's
// mark, which is after alone, too; its text is the same on the two, all of it.
func TestFoldSameOnBothSides(t *testing.T) {
	t.Parallel()
	text := "\tfunc " + strings.Repeat("名前 name(arg, ", 14) + "END"
	for w := sideLeastW; w < 190; w++ {
		for _, mark := range []string{"", "↑ #368"} {
			for _, numW := range []int{4, 5} {
				col := (w - 3 - sideGutter) / 2
				r := row{kind: rowLine, numW: numW, mark: mark, line: readmodel.DiffLine{Kind: "context", Old: 7, New: 8, Text: termsafe.VisibleText(text)}}
				f := foldRows(context.Background(), []row{r}, col, 40)[0]
				if f == nil || f.cut {
					t.Fatalf("width %d: %+v", w, f)
				}
				var got [2]string
				for side, half := range []sideOn{onLeft, onRight} {
					for n := range f.parts {
						s := ansi.Strip(renderRow(r.onSide(half).foldedAt(f, n), false, false, col))
						if cellWidth(s) > col || strings.Contains(s, "…") {
							t.Fatalf("width %d side %d cell %d: %d cells of %d: %q", w, side, n, cellWidth(s), col, s)
						}
						if has := strings.HasSuffix(s, mark); mark != "" && has != (half == onRight && n == 0) {
							t.Fatalf("width %d side %d cell %d: the mark %v: %q", w, side, n, has, s)
						}
						got[side] += strings.TrimSpace(strings.TrimSuffix(s[numW+4:], mark)) // (the cursor's cell, the number, the range's, the sign's)
					}
				}
				if want := strings.ReplaceAll(strings.TrimSpace(spreadTabs(text)), " ", ""); strings.ReplaceAll(got[0], " ", "") != want ||
					strings.TrimPrefix(strings.ReplaceAll(got[1], " ", ""), "") != want {
					t.Fatalf("width %d mark %q:\n%q\n%q\nwant %q", w, mark, got[0], got[1], want)
				}
			}
		}
	}
}

// A line cut at two thirds of the screen ends with …, also on the side whose line has no
// mark; a match past it that is gone to is marked there.
func TestFoldCut(t *testing.T) {
	t.Parallel()
	r := row{kind: rowLine, numW: 4, mark: "↑ #368", line: readmodel.DiffLine{Kind: "context", Old: 7, New: 8, Text: termsafe.VisibleText(strings.Repeat("word ", 300) + "needle")}}
	f := foldRows(context.Background(), []row{r}, 56, 6)[0]
	if f == nil || !f.cut || len(f.parts) != 6 {
		t.Fatalf("%+v", f)
	}
	for _, half := range []sideOn{onLeft, onRight} {
		if s := ansi.Strip(renderRow(r.onSide(half).foldedAt(f, 5), false, false, 56)); strings.TrimRight(s, " ") != "    »     word word word word word word word wor…" {
			t.Errorf("on %v: %q", half, s)
		}
	}

	ls := []string{"@@ -1,3 +1,3 @@", " a", "-old", "+" + strings.Repeat("word ", 300) + "needle", " b"}
	m := diffModel([]readmodel.DiffFile{patchFile(t, "a.txt", strings.Join(ls, "\n"))})
	m.width, m.height, m.sideBy = 120, 30, true
	search(m, "needle")
	if s := m.render(); !strings.Contains(s, stFoundOn.Render("…")) || strings.Count(s, stFoundOn.Render("…")) != 1 {
		t.Errorf("the match past the cut is not marked:\n%s", ansi.Strip(s))
	}
	// On the way the line goes by with one j, the next one is there under it.
	s, was := screenOf(m), m.dview.cursor
	if !strings.Contains(s, " b") {
		t.Errorf("the line after is not on the screen:\n%s", s)
	}
	press(m, "j")
	if m.dview.cursor != was+1 {
		t.Errorf("j: from row %d to %d", was, m.dview.cursor)
	}
}

// A match, a word that changed, a range's bar and the cursor's go on in the line's next cells.
func TestFoldedMarksOnTheScreen(t *testing.T) {
	t.Parallel()
	pad := strings.Repeat("x", 41) + " "
	ls := []string{"@@ -1,3 +1,3 @@", " a", "-" + pad + "was = first(1)", "+" + pad + "now = first(1)", " b"}
	m := diffModel([]readmodel.DiffFile{patchFile(t, "a.go", strings.Join(ls, "\n"))},
		lineThread("th_range000001", "RIGHT", 1, 2, false, readmodel.Comment{ID: "c", AuthorKind: "user", Author: "user:tui", Body: "見て"}))
	m.width, m.height, m.sideBy = 110, 30, true // (43 cells of text)
	m.Update(m.wordCmd()())
	onDiffLine(t, m, "add", 2)
	s, d := m.render(), m.dview
	f := d.lineFolds[d.cursor]
	if f == nil || len(f.parts) != 2 {
		t.Fatalf("the line is not in two cells: %+v\n%s", f, ansi.Strip(s))
	}
	cell := func(n int) string { return d.drawCell(m, d.drawing(m), d.cursor, n, onRight, d.sideCol) }
	for n, word := range []string{"", "[now]"} {
		if plain := ansi.Strip(cell(n)); !strings.HasPrefix(plain, "▌") || !strings.Contains(plain, "▍+ ") {
			t.Errorf("cell %d: %q", n, plain)
		}
		if got := drawnIn(cell(n), underSGR); got != word {
			t.Errorf("cell %d: the word that changed is %q", n, got)
		}
		if c := ansi.Strip(cell(n)); !strings.Contains(ansi.Strip(s), c) {
			t.Errorf("cell %d is not on the screen: %q", n, c)
		}
	}
	search(m, "x now = f")
	for n, want := range []string{"x ", "now = f"} {
		if c := cell(n); !strings.Contains(c, stFoundOn.Render(want)) {
			t.Errorf("cell %d: no match %q in %q", n, want, c)
		}
	}
}

// A question that takes several lines hides the last of the diff, and nothing else of it
// moves: not the folds, nor where it starts, nor the lines between the two.
func TestFoldStaysUnderAQuestion(t *testing.T) {
	t.Parallel()
	for seed := range uint64(4) {
		for _, pane := range []bool{false, true} {
			m := foldModel(t, seed, 200, 34)
			m.convPane = pane
			for range 12 {
				press(m, "ctrl+d")
				before, folds := strings.Split(m.render(), "\n"), m.dview.sides
				m.confirm = &confirmState{text: strings.Repeat("本当に送りますか ", 60) + "(y/N)", yes: func() tea.Cmd { return nil }}
				lost := len(m.questionLines()) - 1
				if lost < 1 {
					t.Fatal("the question takes one line")
				}
				during := strings.Split(m.render(), "\n")
				m.confirm = nil
				if m.dview.sides != folds {
					t.Fatal("put side by side again for the question")
				}
				// (From the heading's lines to the last of the diff's still there.)
				for y := 5; y < len(before)-4-lost; y++ {
					if before[y] != during[y] {
						t.Fatalf("seed %d pane %v: line %d moved:\n%s\n%s", seed, pane, y, ansi.Strip(before[y]), ansi.Strip(during[y]))
					}
				}
			}
		}
	}
}

// With lines folded around it a proposal is taken by the first a only when all of it was on
// the screen, from every row, at every height.
func TestFoldReadFirst(t *testing.T) {
	t.Parallel()
	long := strings.Repeat("とても long line ", 30)
	file := patchFile(t, "a.go", strings.Join([]string{"@@ -1,6 +1,6 @@", " " + long, " 2", "-" + long, "-" + long, "+three " + long, "+" + long, " " + long}, "\n"))
	for _, side := range []string{"LEFT", "RIGHT"} {
		for _, pane := range []bool{false, true} {
			took, kept := 0, 0
			for h := 12; h <= 44; h += 2 {
				mk := func() (*Model, *convWrites) {
					m, w := sidePlan(t, side, longText(6), pane)
					m.diff = &readmodel.Diff{Files: []readmodel.DiffFile{file}}
					m.height = h
					m.dview.build(m)
					return m, w
				}
				m0, _ := mk()
				if m0.dview.sides == nil || len(m0.dview.lineFolds) < 4 {
					t.Fatal("no lines folded side by side")
				}
				for i, r := range m0.dview.rows {
					if !r.inThread() && !(pane && r.kind == rowLine) {
						continue
					}
					m, w := mk()
					m.dview.cursor = i
					s, whole := screenOf(m), true
					for n := range 6 {
						whole = whole && strings.Contains(s, fmt.Sprintf("直す所%02d", n+1))
					}
					runCmd(m, keyCmd(m, "a"))
					switch got := w.got(); {
					case got != "" && !whole:
						t.Fatalf("%s pane %v height %d row %d: taken, not all on the screen:\n%s", side, pane, h, i, s)
					case got != "":
						took++
					default:
						kept++
					}
				}
			}
			if took == 0 || kept == 0 {
				t.Errorf("%s pane %v: %d taken at once, %d shown first", side, pane, took, kept)
			}
		}
	}
}

// The head's lines above a thread outside the hunks are folded as the diff's are.
func TestFoldOutsideTheHunks(t *testing.T) {
	t.Parallel()
	for _, n := range []int{41, 123456} {
		r := row{kind: rowInfo, dim: true, block: "band:out:RIGHT:41:code:0", numW: 4, text: "x",
			line: readmodel.DiffLine{New: n, Text: termsafe.VisibleText(strings.Repeat("word ", 20) + "END")}}
		f := foldRows(context.Background(), []row{r}, 50, 20)[0]
		if f == nil {
			t.Fatal("not folded")
		}
		var all strings.Builder
		for i := range f.parts {
			s := ansi.Strip(renderRow(r.onSide(onRight).foldedAt(f, i), false, false, 50))
			if cellWidth(s) > 50 || strings.Contains(s, "…") || strings.Contains(s, itoa(n)) != (i == 0) || strings.Contains(s, "»") == (i == 0) {
				t.Errorf("line %d cell %d: %q", n, i, s)
			}
			all.WriteString(s)
		}
		if got := strings.Count(all.String(), "word"); got != 20 || !strings.Contains(all.String(), "END") {
			t.Errorf("line %d: %q", n, all.String())
		}
	}
}
