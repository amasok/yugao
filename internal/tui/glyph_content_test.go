package tui

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"

	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/termsafe"
)

// #208 段 2: the ASCII set puts only yugao's own glyphs in ASCII. What it shows from outside
// (a diff's lines, a comment's body, a path) keeps its glyphs, which the widths count two
// cells (as the terminal that gets the ASCII set draws them): every line keeps to the
// screen's width and the frames' right edges stay in line.

const (
	contentBody = "… を ... に → ● ─ も直す"
	contentDel  = `msg := "読み込み中…" // ─ ●`
	contentAdd  = `msg := "読み込み中..." // ─ ●`
	contentPath = "docs/…→●.md"
)

func contentThreads() []readmodel.Thread {
	at := time.Now().Add(-time.Hour)
	return []readmodel.Thread{comThread("th_content0001", 3, actor.Actor("agent:cli"), contentBody, at, "new")}
}

func contentFiles() []readmodel.DiffFile {
	f := sampleFile()
	f.Path = contentPath
	f.Hunks[0].Lines[2].Text = contentDel
	f.Hunks[0].Lines[4].Text = contentAdd
	return []readmodel.DiffFile{f}
}

// screenWidth is how wide the terminal draws a line: a glyph of ambiguous width two cells
// with the ASCII set, one with the current set.
func screenWidth(ascii bool, l string) int {
	if ascii {
		return eastAsian.StringWidth(ansi.Strip(l))
	}
	return ansi.StringWidth(l)
}

// frameEdges fails unless every line of the comment's frame on screen ends at the same
// column (its right edge), and there is a frame.
func frameEdges(t *testing.T, name string, ascii bool, screen string) {
	t.Helper()
	e := gl().Heavy
	var at []int
	for _, l := range strings.Split(ansi.Strip(screen), "\n") {
		s := strings.TrimLeft(l, " ")
		lead := l[:len(l)-len(s)]
		for _, k := range [][2]string{{e.TopLeft + e.Top, e.TopRight}, {e.Left + " ", e.Right}, {e.BottomLeft + e.Bottom, e.BottomRight}} {
			if !strings.HasPrefix(s, k[0]) {
				continue
			}
			// The right edge: the first of its glyph after the left one (the body has none).
			i := strings.Index(s[len(k[0]):], k[1])
			if i < 0 {
				t.Errorf("%s: a frame's line has no right edge: %q", name, l)
				break
			}
			at = append(at, screenWidth(ascii, lead+s[:len(k[0])+i+len(k[1])]))
			break
		}
	}
	if len(at) < 3 {
		t.Fatalf("%s: no frame on the screen:\n%s", name, ansi.Strip(screen))
	}
	for _, n := range at[1:] {
		if n != at[0] {
			t.Errorf("%s: the frame's right edges are at %v:\n%s", name, at, ansi.Strip(screen))
			return
		}
	}
}

func checkContentScreen(t *testing.T, name string, ascii bool, screen string, w int, want ...string) {
	t.Helper()
	plain := ansi.Strip(screen)
	for i, l := range strings.Split(plain, "\n") {
		if n := screenWidth(ascii, l); n > w {
			t.Errorf("%s: line %d is %d cells wide (> %d): %q", name, i, n, w, l)
		}
	}
	for _, s := range want {
		if !strings.Contains(plain, s) {
			t.Errorf("%s: %q is not shown as it is:\n%s", name, s, plain)
		}
	}
}

func TestGlyphsKeepTheContent(t *testing.T) {
	for _, ascii := range []bool{true, false} {
		useASCIIGlyphs(ascii)
		for _, w := range []int{80, 120} {
			name := fmt.Sprintf("ascii=%v w=%d", ascii, w)

			// The diff: its lines and the file's path as they are.
			d := diffModel(contentFiles(), contentThreads()...)
			d.width, d.height = w, 30
			checkContentScreen(t, name+" diff", ascii, d.render(), w, contentDel, contentAdd, contentPath)

			// The comments: the body as it is, in its frame, drawn and raw.
			for _, raw := range []bool{false, true} {
				m, _, _ := comModel(t, w, 40, contentThreads()...)
				m.raw = raw
				s := m.render()
				n := fmt.Sprintf("%s comments raw=%v", name, raw)
				checkContentScreen(t, n, ascii, s, w, contentBody)
				frameEdges(t, n, ascii, s)
				if ascii && !strings.Contains(ansi.Strip(s), "+=") {
					t.Errorf("%s: the frame is not the ASCII set's:\n%s", n, ansi.Strip(s))
				}
			}

			// The thread's screen.
			tm, _, _ := comModel(t, w, 40, contentThreads()...)
			tm.pushView(&threadView{thread: "th_content0001"})
			checkContentScreen(t, name+" thread", ascii, tm.render(), w, contentBody)
		}
	}
	useASCIIGlyphs(false)
}

// The widths: cellWidth, truncCells, hardwrapCells and wrapCells count a glyph of ambiguous
// width two cells with the ASCII set, and are ansi's with the current set.
func TestGlyphWidths(t *testing.T) {
	s := "\x1b[1ma…b─\x1b[0m●"
	useASCIIGlyphs(false)
	if cellWidth(s) != ansi.StringWidth(s) || truncCells(s, 3, "") != ansi.Truncate(s, 3, "") ||
		hardwrapCells(s, 2, true) != ansi.Hardwrap(s, 2, true) {
		t.Errorf("the current set's widths are not ansi's")
	}
	useASCIIGlyphs(true)
	defer useASCIIGlyphs(false)
	if n := cellWidth(s); n != 8 {
		t.Errorf("cellWidth = %d, want 8", n)
	}
	for _, tc := range []struct {
		w    int
		want string
	}{
		{8, s},
		{7, "\x1b[1ma…b─\x1b[0m"},
		{4, "\x1b[1ma…b\x1b[0m"},
		{2, "\x1b[1ma\x1b[0m"},
		{0, "\x1b[1m\x1b[0m"},
	} {
		if got := truncCells(s, tc.w, ""); got != tc.want {
			t.Errorf("truncCells(%d) = %q, want %q", tc.w, got, tc.want)
		}
	}
	if got := truncCells("●●●●", 7, "..."); got != "●●..." {
		t.Errorf("truncCells with a tail = %q", got)
	}
	if got := hardwrapCells("a…b─●", 3, true); got != "a…\nb─\n●" {
		t.Errorf("hardwrapCells = %q", got)
	}
	for _, l := range strings.Split(wrapCells("● ● ● ● ● ● ● ● ●●●●●●●●", 7), "\n") {
		if n := eastAsian.StringWidth(l); n > 7 {
			t.Errorf("wrapCells made a line of %d cells: %q", n, l)
		}
	}
	// Markdown drawn by glamour (one cell a glyph) is kept to the width.
	for _, l := range fitLines([]string{"●●●●● ", "●●●●●●●●"}, 10) {
		if n := eastAsian.StringWidth(l); n > 10 {
			t.Errorf("fitLines left a line of %d cells: %q", n, l)
		}
	}
}

// With the ASCII set, a frame of a big diff whose long lines carry glyphs of ambiguous width
// allocates about as much as with the current set: the widths read a line only as far as
// they need and keep nothing of it.
func TestBigDiffDrawsFastASCII(t *testing.T) {
	defer useASCIIGlyphs(false)
	for _, long := range []int{2000, 20000} {
		var cost [2]uint64
		for i, ascii := range []bool{false, true} {
			useASCIIGlyphs(ascii)
			big := bigDiffModel(4999, strings.Repeat("長いコード… ─ ● ", long), 2001, 2000)
			// (fewer under -race, which draws several times slower: the bytes a frame
			// allocates do not change with it)
			const frames = 10 / raceSlow
			for f := 0; f < frames; f++ {
				cost[i] += drawFrame(big, "j", "j", "ctrl+d").bytes / frames
			}
		}
		t.Logf("a line of %d pieces: a frame allocates %d bytes with the current set, %d with the ASCII set", long, cost[0], cost[1])
		if cost[1] > cost[0]*3/2+256<<10 {
			t.Errorf("a line of %d pieces: a frame allocates %d bytes with the ASCII set, %d with the current set", long, cost[1], cost[0])
		}
	}
}

// The preview of a Markdown file keeps a paragraph of glyphs of ambiguous width whole: it is
// broken at the screen's count, not cut behind an ellipsis.
func TestGlyphsPreviewWrapsNotCuts(t *testing.T) {
	inASCII(t)
	const n = 60
	src := strings.TrimSpace(strings.Repeat("●→… ", n)) + "\n"
	f := readmodel.DiffFile{Path: "a.md", Status: "added", Hunks: []readmodel.DiffHunk{{NewStart: 1, NewLines: 1,
		Lines: []readmodel.DiffLine{{Kind: "add", New: 1, Text: termsafe.Text(strings.TrimSpace(src))}}}}}
	for _, w := range []int{40, 80, 120} {
		m, _ := previewOf(t, src, f)
		m.width, m.height, m.raw = w, 60, false
		m.render()
		if !drawMD(m) {
			t.Fatalf("w=%d: the Markdown was not drawn", w)
		}
		s := m.render()
		checkContentScreen(t, fmt.Sprintf("preview w=%d", w), true, s, w)
		for _, g := range []string{"●"} { // (→ is also in the heading: head → base)
			if got := strings.Count(ansi.Strip(s), g); got != n {
				t.Errorf("w=%d: %d of %q shown, want %d:\n%s", w, got, g, n, ansi.Strip(s))
			}
		}
	}
}

// The marks and rules glamour draws (a list's bullet, a table's lines, a quote's bar, a
// rule) are the ASCII set's while it is in use, and the table's lines are whole: no line is
// broken. The text in the cells keeps its glyphs.
func TestGlyphsMarkdownMarks(t *testing.T) {
	defer useASCIIGlyphs(false)
	body := "- one\n- two ●\n\n| a | b |\n|---|---|\n| x … | y |\n\n> quoted\n\n---\n\nend"
	for _, ascii := range []bool{true, false} {
		useASCIIGlyphs(ascii)
		at := contentThreads()
		at[0].Comments[0].Body = termsafe.Text(body)
		m, _, _ := comModel(t, 80, 60, at...)
		m.raw = false
		if !drawMD(m) {
			t.Fatal("the Markdown was not drawn")
		}
		s := m.render()
		plain := ansi.Strip(s)
		checkContentScreen(t, fmt.Sprintf("ascii=%v", ascii), ascii, s, 80, "two ●", "x …")
		frameEdges(t, fmt.Sprintf("ascii=%v", ascii), ascii, s)
		if !ascii {
			if !strings.Contains(plain, "•") || !strings.Contains(plain, "┼") {
				t.Errorf("the current set's marks are gone:\n%s", plain)
			}
			continue
		}
		for _, g := range []string{"•", "┼", "│ quoted", "──"} {
			if strings.Contains(plain, g) {
				t.Errorf("glamour's %q is drawn with the ASCII set:\n%s", g, plain)
			}
		}
		if !strings.Contains(plain, "* one") || !strings.Contains(plain, "-+-") {
			t.Errorf("the ASCII marks are not drawn:\n%s", plain)
		}
		// The table's rule is on one line: one line in the frame holds it, none holds a piece
		// of it broken off.
		rules := 0
		for _, l := range strings.Split(plain, "\n") {
			in, ok := strings.CutPrefix(strings.TrimSpace(l), gl().Heavy.Left+" ")
			if !ok {
				continue
			}
			in = strings.TrimSpace(strings.TrimSuffix(in, gl().Heavy.Right))
			if in != "" && strings.Trim(in, "-+") == "" && strings.Contains(in, "-") {
				rules++
			}
		}
		if rules != 2 { // the table's and the rule (---)
			t.Errorf("%d lines of rules, want 2:\n%s", rules, plain)
		}
	}
}
