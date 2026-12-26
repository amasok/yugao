package tui

import (
	"fmt"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/charmbracelet/x/ansi"

	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/termsafe"
)

// #208 段 2, attacks: the width functions at their edges, the caret's column, the
// language filter's lifetime, and the screens that carry text from outside.
//
// They change the process's set of glyphs, so none of them is parallel (archtest
// serialTests).

var (
	tGlyphAtkLoad   = i18n.New("読み込み中…", "loading…")
	tGlyphAtkArg    = i18n.New("読み込み中… %s", "loading… %s")
	tGlyphAtkArgN   = i18n.NewN("%d 件… %s", "%d item… %s", "%d items… %s")
	tGlyphAtkLegend = i18n.New("凡例 %s", "legend %s")
)

// widthSamples are texts the width functions get at their edges. none: has no glyph of
// ambiguous width (the ASCII set's count is ansi's).
var widthSamples = []struct {
	name string
	s    string
	two  int // cellWidth with the ASCII set (an ambiguous glyph two cells)
	one  int // cellWidth with the current set
}{
	{"empty", "", 0, 0},
	{"ascii", "abc", 3, 3},
	{"ambiguous", "●", 2, 1},
	{"mixed", "a●b…", 6, 4},
	{"sgr", "\x1b[1;31m●\x1b[0m", 2, 1},
	{"osc8 url not counted", "\x1b]8;;https://x.test/…→●\x1b\\●\x1b]8;;\x1b\\", 2, 1},
	{"osc8 bel", "\x1b]8;;https://x.test/…\x07●\x1b]8;;\x07", 2, 1},
	{"apc caret", caretMark + "●" + caretMark, 2, 1},
	{"combining on ascii", "é", 1, 1},
	{"combining on ambiguous", "●́", 2, 1},
	{"zwj emoji", "👨‍👩‍👧", 2, 2},
	{"fullwidth", "あい", 4, 4},
	{"zero width", "a​b", 2, 2},
	{"newline", "●\n●", 4, 2},
	{"tab and cr", "a\t\r●", 3, 2},
}

func TestGlyphContentWidthTable(t *testing.T) {
	for _, ascii := range []bool{true, false} {
		useASCIIGlyphs(ascii)
		for _, c := range widthSamples {
			want := c.one
			if ascii {
				want = c.two
			}
			if got := cellWidth(c.s); got != want {
				t.Errorf("ascii=%v %s: cellWidth(%q) = %d, want %d", ascii, c.name, c.s, got, want)
			}
		}
	}
	useASCIIGlyphs(false)
}

// With the current set every width function is ansi's, whatever the text.
func TestGlyphContentCurrentSetIsAnsi(t *testing.T) {
	useASCIIGlyphs(false)
	for _, c := range widthSamples {
		if got, want := cellWidth(c.s), ansi.StringWidth(c.s); got != want {
			t.Errorf("%s: cellWidth = %d, ansi %d", c.name, got, want)
		}
		for w := -1; w <= 6; w++ {
			for _, tail := range []string{"", "...", "…"} {
				if got, want := truncCells(c.s, w, tail), ansi.Truncate(c.s, w, tail); got != want {
					t.Errorf("%s: truncCells(%d, %q) = %q, ansi %q", c.name, w, tail, got, want)
				}
			}
			if got, want := hardwrapCells(c.s, w, true), ansi.Hardwrap(c.s, w, true); got != want {
				t.Errorf("%s: hardwrapCells(%d) = %q, ansi %q", c.name, w, got, want)
			}
			if got, want := hardwrapCells(c.s, w, false), ansi.Hardwrap(c.s, w, false); got != want {
				t.Errorf("%s: hardwrapCells(%d, false) = %q, ansi %q", c.name, w, got, want)
			}
		}
	}
}

// Without a glyph of ambiguous width the ASCII set cuts and wraps as ansi does.
func TestGlyphContentASCIISetMatchesAnsiWithoutAmbiguous(t *testing.T) {
	useASCIIGlyphs(true)
	defer useASCIIGlyphs(false)
	for _, s := range []string{
		"", "abc", "hello world foo", "あいうえお", "a\x1b[1mbc\x1b[0md", "ab\ncd", "ééx",
		"👨‍👩‍👧x", "a​b", "\x1b]8;;http://x\x1b\\link\x1b]8;;\x1b\\ tail",
	} {
		// From 2: at 1 ansi puts an empty line before a wide glyph, which is not wanted.
		for w := 2; w <= 8; w++ {
			for _, tail := range []string{"", "...", "~"} {
				if got, want := truncCells(s, w, tail), ansi.Truncate(s, w, tail); got != want {
					t.Errorf("truncCells(%q, %d, %q) = %q, ansi %q", s, w, tail, got, want)
				}
			}
			if got, want := hardwrapCells(s, w, true), ansi.Hardwrap(s, w, true); got != want {
				t.Errorf("hardwrapCells(%q, %d, true) = %q, ansi %q", s, w, got, want)
			}
			if got, want := hardwrapCells(s, w, false), ansi.Hardwrap(s, w, false); got != want {
				t.Errorf("hardwrapCells(%q, %d, false) = %q, ansi %q", s, w, got, want)
			}
		}
	}
}

// truncCells never returns more than w cells (counted as the terminal does), for any w,
// tail and text; it returns the text itself when it fits.
func TestGlyphContentTruncBounds(t *testing.T) {
	useASCIIGlyphs(true)
	defer useASCIIGlyphs(false)
	tails := []string{"", ".", "...", "…", "●", "●●●●●●", "\x1b[1m...\x1b[0m"}
	for _, c := range widthSamples {
		for w := -3; w <= 12; w++ {
			for _, tail := range tails {
				got := truncCells(c.s, w, tail)
				if n := cellWidth(got); n > max(w, 0) {
					t.Errorf("truncCells(%q, %d, %q) = %q is %d cells", c.s, w, tail, got, n)
				}
				if cellWidth(c.s) <= w && got != c.s {
					t.Errorf("truncCells(%q, %d, %q) = %q, the text fits", c.s, w, tail, got)
				}
			}
		}
	}
}

// What is cut keeps its styles closed and the link closed; nothing of the cut-off text
// is left, and the tail is only where something was cut.
func TestGlyphContentTruncKeepsCloses(t *testing.T) {
	useASCIIGlyphs(true)
	defer useASCIIGlyphs(false)
	got := truncCells("\x1b[1m\x1b[31mab●cdef\x1b[0m", 3, "")
	if got != "\x1b[1m\x1b[31mab\x1b[0m" {
		t.Errorf("sgr: %q", got)
	}
	got = truncCells("\x1b]8;;http://x\x1b\\ab●cd\x1b]8;;\x1b\\", 3, "")
	if got != "\x1b]8;;http://x\x1b\\ab\x1b]8;;\x1b\\" {
		t.Errorf("osc 8: %q", got)
	}
	got = truncCells("ab●cd", 5, "...")
	if got != "ab..." {
		t.Errorf("tail: %q", got)
	}
	// The tail wider than w: nothing, not a tail cut in two.
	if got := truncCells("●●●●", 2, "..."); got != "" {
		t.Errorf("tail wider than w: %q", got)
	}
	// A wide glyph that does not fit leaves its place to the tail, not half of it.
	if got := truncCells("a●●", 2, ""); got != "a" {
		t.Errorf("a glyph that does not fit: %q", got)
	}
	// A newline is zero cells and does not stop the cut.
	got = truncCells("●●\n●●", 4, "")
	if cellWidth(got) > 4 {
		t.Errorf("newline: %q", got)
	}
	// The caret mark in the cut-off part still goes through (it is zero cells).
	got = truncCells("ab●cd"+caretMark, 3, "")
	if !strings.HasSuffix(got, caretMark) || strings.Contains(got, "cd") {
		t.Errorf("caret after the cut: %q", got)
	}
}

// hardwrapCells and wrapCells: no line over w cells for any w >= 2 (a glyph is at most
// two cells), and the text's characters stay in order (no loss but the spaces at a break).
func TestGlyphContentWrapBounds(t *testing.T) {
	useASCIIGlyphs(true)
	defer useASCIIGlyphs(false)
	texts := []string{
		"", "●", "a●b●c●d", "● ● ● ● ●", strings.Repeat("…→", 20), "あ●い…う→",
		"\x1b[1m●●●●●●\x1b[0m●●", "\x1b]8;;http://x/…\x1b\\●●●●●\x1b]8;;\x1b\\",
		"a b\n●●●●●●\nc", "👨‍👩‍👧●👨‍👩‍👧●", "é●́●́●́",
		"● ", " ●●●●● ", strings.Repeat("x", 30),
	}
	strip := func(s string) string {
		return strings.Join(strings.Fields(strings.ReplaceAll(ansi.Strip(s), "\n", "")), "")
	}
	for _, s := range texts {
		for w := 2; w <= 9; w++ {
			for name, got := range map[string]string{
				"hardwrap true":  hardwrapCells(s, w, true),
				"hardwrap false": hardwrapCells(s, w, false),
				"wrap":           wrapCells(s, w),
			} {
				for _, l := range strings.Split(got, "\n") {
					if n := cellWidth(l); n > w {
						t.Errorf("%s(%q, %d): line %q is %d cells", name, s, w, l, n)
					}
				}
				if strip(got) != strip(s) {
					t.Errorf("%s(%q, %d) = %q lost or reordered text", name, s, w, got)
				}
			}
		}
	}
}

// w of 0, 1 and negative: no panic, no endless loop, and the text is not lost (a glyph
// wider than the line has to stand alone).
func TestGlyphContentWrapTinyWidths(t *testing.T) {
	useASCIIGlyphs(true)
	defer useASCIIGlyphs(false)
	for _, w := range []int{-5, -1, 0, 1} {
		for _, s := range []string{"", "●●●", "a●b", "ab cd", "\x1b[1m●\x1b[0m", "x\n●"} {
			h := hardwrapCells(s, w, true)
			wr := wrapCells(s, w)
			tr := truncCells(s, w, "")
			if ansi.Strip(strings.ReplaceAll(h, "\n", "")) != ansi.Strip(strings.ReplaceAll(s, "\n", "")) && w < 1 {
				t.Errorf("hardwrapCells(%q, %d) = %q", s, w, h)
			}
			if w >= 1 {
				// One cell: every glyph of two cells alone on its line, none dropped.
				if strings.Count(ansi.Strip(h), "●") != strings.Count(s, "●") {
					t.Errorf("hardwrapCells(%q, %d) = %q dropped a glyph", s, w, h)
				}
				if strings.Count(ansi.Strip(wr), "●") != strings.Count(s, "●") {
					t.Errorf("wrapCells(%q, %d) = %q dropped a glyph", s, w, wr)
				}
			}
			if cellWidth(tr) > max(w, 0) {
				t.Errorf("truncCells(%q, %d) = %q", s, w, tr)
			}
		}
	}
}

// Invalid UTF-8 and stray controls: no panic, widths within the bound.
func TestGlyphContentInvalidInput(t *testing.T) {
	useASCIIGlyphs(true)
	defer useASCIIGlyphs(false)
	for _, s := range []string{
		"\xff", "a\xffb", "●\xe2\x97", "\xe2\x97", "\x80\x9f", "\xc3", "ab\xc3(", "\x1b", "\x1b[", "\x1b]8;;",
		"\x1b_unterminated", "\x1b[1;●m", "●\x1b", "\x00●\x00", "\x7f●", "\u0085●",
	} {
		for w := -1; w <= 6; w++ {
			func() {
				defer func() {
					if r := recover(); r != nil {
						t.Errorf("%q w=%d: panic %v", s, w, r)
					}
				}()
				_ = cellWidth(s)
				tr := truncCells(s, w, "...")
				if n := cellWidth(tr); n > max(w, 0) {
					t.Errorf("truncCells(%q, %d) = %q is %d cells", s, w, tr, n)
				}
				_ = hardwrapCells(s, w, true)
				_ = wrapCells(s, w)
				_ = fitLines([]string{s}, w)
			}()
		}
	}
	// A valid text stays valid after the cut.
	if got := truncCells("あ●い…う", 5, ""); !utf8.ValidString(got) {
		t.Errorf("cut text is not valid UTF-8: %q", got)
	}
}

// fitLines: every line within w, a line with trailing spaces only loses them, and a line
// that fits is kept as it is.
func TestGlyphContentFitLines(t *testing.T) {
	useASCIIGlyphs(true)
	defer useASCIIGlyphs(false)
	for w := 2; w <= 12; w++ {
		in := []string{"", "●●●●●", "●●●●●   ", "abc   ", strings.Repeat("…", 20), "\x1b[1m●●●●\x1b[0m  ", "あ●い"}
		for _, l := range fitLines(in, w) {
			if n := cellWidth(l); n > w {
				t.Errorf("w=%d: %q is %d cells", w, l, n)
			}
		}
	}
	if got := fitLines([]string{"●●  "}, 4); len(got) != 1 || got[0] != "●●" {
		t.Errorf("trailing spaces: %q", got)
	}
	if got := fitLines([]string{"●●"}, 4); len(got) != 1 || got[0] != "●●" {
		t.Errorf("fits: %q", got)
	}
	useASCIIGlyphs(false)
	in := []string{"●●●●●●●●●●"}
	if got := fitLines(in, 4); len(got) != 1 || got[0] != in[0] {
		t.Errorf("the current set keeps the lines: %q", got)
	}
}

// padCells and fitStyled bring any text to exactly w cells when it is short and to at
// most w when it is long, with ambiguous glyphs in it.
func TestGlyphContentPadAndFit(t *testing.T) {
	useASCIIGlyphs(true)
	defer useASCIIGlyphs(false)
	for _, s := range []string{"", "●", "a●b", "…→●─ 長い長い長い", "\x1b[1m●●●\x1b[0m", "abc"} {
		for w := 0; w <= 12; w++ {
			for name, got := range map[string]string{
				"padCells":  padCells(s, w),
				"fitStyled": fitStyled(s, w),
				"fit":       fit(s, w),
			} {
				n := cellWidth(got)
				if n > w {
					t.Errorf("%s(%q, %d) = %q is %d cells", name, s, w, got, n)
				}
				if cellWidth(s) <= w && n != w && name != "fit" {
					t.Errorf("%s(%q, %d) = %q is %d cells, not padded", name, s, w, got, n)
				}
			}
			if n := cellWidth(cut(s, w)); n > w {
				t.Errorf("cut(%q, %d) is %d cells", s, w, n)
			}
		}
	}
}

// placeCaret: the column is the cells before the mark, as the terminal counts them.
func TestGlyphContentPlaceCaretColumn(t *testing.T) {
	for _, tc := range []struct {
		before   string
		two, one int
	}{
		{"", 0, 0},
		{"●", 2, 1},
		{"a●…b", 6, 4},
		{"\x1b[31m●\x1b[0m", 2, 1},
		{"line1\n●●", 4, 2}, // the row is the last line's
		{"あ●", 4, 3},
		{"\x1b]8;;http://x/…\x1b\\●\x1b]8;;\x1b\\", 2, 1},
	} {
		for _, ascii := range []bool{true, false} {
			useASCIIGlyphs(ascii)
			s, c := placeCaret(tc.before + caretMark + "tail")
			want := tc.one
			if ascii {
				want = tc.two
			}
			if c == nil || c.X != want {
				t.Errorf("ascii=%v placeCaret(%q): cursor %+v, want X %d", ascii, tc.before, c, want)
			}
			if strings.Contains(s, caretMark) {
				t.Errorf("the mark is left: %q", s)
			}
		}
	}
	useASCIIGlyphs(false)
}

// The input: a comment typed with glyphs of ambiguous width puts the terminal's cursor at
// the column the terminal draws the text to, and no line of the screen is over the width.
func TestGlyphContentCommentInputCaret(t *testing.T) {
	inASCII(t)
	for _, text := range []string{"●", "a…→b", "─●─●─●", "あ●い", "é●"} {
		m := diffModel([]readmodel.DiffFile{sampleFile()})
		m.width, m.height = 80, 30
		m.openWholeComment()
		typeIn(m, text)
		v := m.View()
		if v.Cursor == nil {
			t.Fatalf("%q: no cursor", text)
		}
		lines := strings.Split(ansi.Strip(v.Content), "\n")
		row := lines[v.Cursor.Y]
		prefix := gl().SepFocus + " " + text
		i := strings.Index(row, prefix)
		if i < 0 {
			t.Fatalf("%q: row %q has no %q", text, row, prefix)
		}
		if want := screenWidth(true, row[:i+len(prefix)]); v.Cursor.X != want {
			t.Errorf("%q: cursor at column %d, the text ends at %d: %q", text, v.Cursor.X, want, row)
		}
	}
}

// A long line typed in the input with ambiguous glyphs: the screen is not wider than the
// terminal draws it, and the cursor stays inside it.
func TestGlyphContentCommentInputLongLine(t *testing.T) {
	inASCII(t)
	for _, w := range []int{40, 80, 120} {
		m := diffModel([]readmodel.DiffFile{sampleFile()})
		m.width, m.height = w, 30
		m.openWholeComment()
		typeIn(m, strings.Repeat("●…→ ", 40))
		v := m.View()
		for i, l := range strings.Split(ansi.Strip(v.Content), "\n") {
			if n := screenWidth(true, l); n > w {
				t.Errorf("w=%d line %d is %d cells: %q", w, i, n, l)
			}
		}
		if v.Cursor != nil && v.Cursor.X >= w {
			t.Errorf("w=%d: cursor at column %d", w, v.Cursor.X)
		}
	}
}

// The filter is the process's: it goes out with the ASCII set, and a screen that is not
// in the ASCII set shows the i18n texts as written.
func TestGlyphContentFilterDoesNotOutlive(t *testing.T) {
	const ja, en = "読み込み中…", "loading…"
	x := tGlyphAtkLoad
	useASCIIGlyphs(true)
	if got := x.In(i18n.En); got != "loading..." {
		t.Errorf("ASCII set: %q", got)
	}
	useASCIIGlyphs(false)
	if got := x.In(i18n.En); got != en {
		t.Errorf("after the current set: %q", got)
	}
	if got := x.In(i18n.Ja); got != ja {
		t.Errorf("after the current set, ja: %q", got)
	}
	// withGlyphs: 2 puts the ASCII set in, 1 takes it out, 0 leaves what is.
	withGlyphs(nil, 2)
	if got := x.In(i18n.En); got != "loading..." {
		t.Errorf("withGlyphs 2: %q", got)
	}
	withGlyphs(nil, 0)
	if got := x.In(i18n.En); got != "loading..." {
		t.Errorf("withGlyphs 0 changed the set: %q", got)
	}
	withGlyphs(nil, 1)
	if got := x.In(i18n.En); got != en {
		t.Errorf("withGlyphs 1: %q", got)
	}
	if gl().ascii {
		t.Errorf("the set is ASCII after withGlyphs 1")
	}
}

// The texts of i18n through the filter: the sentence's side only. An argument with the
// current set's glyphs, in F, N, Errorf, ErrorfN and the error's own Text, is as it came.
func TestGlyphContentFilterSentenceSideOnly(t *testing.T) {
	inASCII(t)
	arg := "題… → ● ─ │"
	x, n := tGlyphAtkArg, tGlyphAtkArgN
	for _, c := range []struct{ got, want string }{
		{x.F(i18n.En, arg), "loading... " + arg},
		{x.F(i18n.Ja, arg), "読み込み中... " + arg},
		{n.N(i18n.En, 1, 1, arg), "1 item... " + arg},
		{n.N(i18n.En, 3, 3, arg), "3 items... " + arg},
		{n.N(i18n.Ja, 2, 2, arg), "2 件... " + arg},
		{i18n.Message(i18n.En, i18n.Errorf(x, arg)), "loading... " + arg},
		{i18n.Message(i18n.Ja, i18n.Errorf(x, arg)), "読み込み中... " + arg},
		{i18n.Message(i18n.En, i18n.ErrorfN(n, 1, 1, arg)), "1 item... " + arg},
		{i18n.Message(i18n.En, i18n.ErrorfN(n, 5, 5, arg)), "5 items... " + arg},
		{i18n.Errorf(x, arg).Error(), "読み込み中... " + arg},
	} {
		if c.got != c.want {
			t.Errorf("got %q, want %q", c.got, c.want)
		}
	}
	// A sentence that is an argument of another keeps its own side: its texts are filtered
	// when it is made, and the outer one's arguments are not filtered again.
	inner := x.F(i18n.En, "…")
	if got := x.F(i18n.En, inner); got != "loading... loading... …" {
		t.Errorf("nested: %q", got)
	}
}

// The waiting mark's names in the texts keep their …, wherever they are in the sentence;
// a title that carries the same words is not a sentence of ours.
func TestGlyphContentWaitingNameOnlyInSentences(t *testing.T) {
	inASCII(t)
	title := "…相手の返事待ち"
	x := tGlyphAtkLegend
	if got := x.F(i18n.Ja, title); got != "凡例 "+title {
		t.Errorf("a title that reads like the waiting name was changed: %q", got)
	}
}

// ---- screens ----

// contentTitle is a title (a PR's, a change's) with the current set's glyphs.
const contentTitle = "Fix … → ● ─ in the │ loader ◆ 長い題名がここに続く…"

// The dashboard: a PR's title from GitHub keeps its glyphs and every line stays within
// the width, in both sets, with a frame-less list of rows and with the tall layout.
func TestGlyphContentDashboardTitles(t *testing.T) {
	for _, ascii := range []bool{true, false} {
		useASCIIGlyphs(ascii)
		for _, w := range []int{40, 80, 120} {
			c := dashModel(t, w, 30)
			giveView(c, othersRead{others: readmodel.Others{ReadAt: reposNow, Viewer: "me", PRs: []readmodel.OtherPR{
				{Key: "web", Repo: "web", Number: 318, Title: contentTitle, Author: "bob●…", Ask: "direct", UpdatedAt: reposNow},
			}}})
			s := c.View().Content
			plain := ansi.Strip(s)
			for i, l := range strings.Split(plain, "\n") {
				if n := screenWidth(ascii, l); n > w {
					t.Errorf("ascii=%v w=%d line %d is %d cells: %q", ascii, w, i, n, l)
				}
			}
			// At least the start of the title is shown as it is (the end may be cut).
			if !strings.Contains(plain, "Fix … →") && w >= 80 {
				t.Errorf("ascii=%v w=%d: the title's glyphs are not kept:\n%s", ascii, w, plain)
			}
			if ascii && strings.Contains(plain, "Fix ... ->") {
				t.Errorf("w=%d: the title was put in ASCII:\n%s", w, plain)
			}
		}
	}
	useASCIIGlyphs(false)
}

// The overview's PR description (Markdown from outside), drawn and raw, at each width.
func TestGlyphContentOverviewDescription(t *testing.T) {
	body := "# … 見出し → ●\n\n本文 … と → と ● と ─ " + strings.Repeat("あ●い… ", 25) +
		"\n\n- 項目 ● → …\n- `code … → ●`\n\n> 引用 ● …\n\n```\nfenced … → ● ─ " + strings.Repeat("─", 50) + "\n```\n\n| a | b |\n|---|---|\n| … | ● |\n"
	for _, ascii := range []bool{true, false} {
		useASCIIGlyphs(ascii)
		for _, w := range []int{40, 80, 120} {
			for _, raw := range []bool{false, true} {
				m, _ := viewModel(t, nil)
				m.width, m.height = w, 40
				m.raw = raw
				m.ov.Body = termsafe.Text(body)
				m.stack[len(m.stack)-1] = m.newTabs(tabOverview)
				drawMD(m)
				s := m.render()
				plain := ansi.Strip(s)
				for i, l := range strings.Split(plain, "\n") {
					if n := screenWidth(ascii, l); n > w {
						t.Errorf("ascii=%v w=%d raw=%v line %d is %d cells: %q", ascii, w, raw, i, n, l)
					}
				}
				if ascii && !strings.Contains(plain, "…") && !strings.Contains(plain, "●") {
					t.Errorf("ascii w=%d raw=%v: the description's glyphs are gone:\n%s", w, raw, plain)
				}
			}
		}
	}
	useASCIIGlyphs(false)
}

// What to send with a body of glyphs: the draft's text is not put in the ASCII set, and the
// lines fit, on the list and on its own screen.
func TestGlyphContentSendScreens(t *testing.T) {
	inASCII(t)
	for _, w := range []int{40, 80, 120} {
		m, _, _ := sceneOpened(t, w, 30, i18n.Ja, theirsScene, func(f *fakeSend) {
			f.list.Review.Lines[1].Body = termsafe.Text(strings.Repeat("●→… ", 60) + "\n\n- ▌│◆ x\n")
		})
		onSendRow(t, m, "thread:th_b")
		for _, keys := range [][]string{nil, {"enter"}, {"m"}} {
			typ(m, keys...)
			drawMD(m)
			s := ansi.Strip(m.render())
			if len(keys) > 0 && !strings.Contains(s, "→") {
				t.Errorf("w=%d %q: the text's glyphs are gone:\n%s", w, keys, s)
			}
			for i, l := range strings.Split(s, "\n") {
				if n := screenWidth(true, l); n > w {
					t.Errorf("w=%d %q line %d is %d cells: %q", w, keys, i, n, l)
				}
			}
		}
	}
}

// drawMD has the screen's Markdown drawn (as the program's commands would), and says
// whether any was.
func drawMD(m *Model) bool {
	drew := false
	for range 5 {
		cmd := m.mdCmd()
		if cmd == nil {
			break
		}
		drew = true
		m.Update(cmd())
	}
	return drew
}

// A comment's Markdown is wrapped at the screen's count: nothing of a long paragraph of
// ambiguous glyphs is cut off (cut would lose the end of each line behind an ellipsis).
func TestGlyphContentMarkdownWrapsNotCuts(t *testing.T) {
	inASCII(t)
	const n = 60
	body := strings.TrimSpace(strings.Repeat("●→… ", n))
	for _, w := range []int{40, 80, 120} {
		at := contentThreads()
		at[0].Comments[0].Body = termsafe.Text(body)
		m, _, _ := comModel(t, w, 80, at...)
		m.raw = false
		if !drawMD(m) {
			t.Fatalf("w=%d: the Markdown was not drawn by glamour", w)
		}
		plain := ansi.Strip(m.render())
		for _, g := range []string{"●", "→", "…"} {
			if got := strings.Count(plain, g); got != n {
				t.Errorf("w=%d: %d of %q shown, want %d (cut, not wrapped):\n%s", w, got, g, n, plain)
			}
		}
	}
}

// The right edge of the selected (heavy) and the other (round) frames line up, at each
// width, drawn and raw, with a body of ambiguous glyphs of every length.
func TestGlyphContentFrameEdgesWithLongBodies(t *testing.T) {
	inASCII(t)
	for _, n := range []int{1, 7, 13, 29, 61} {
		body := strings.Repeat("●…→ ", n)
		at := contentThreads()
		at[0].Comments[0].Body = termsafe.Text(body)
		for _, w := range []int{40, 80, 120} {
			for _, raw := range []bool{false, true} {
				m, _, _ := comModel(t, w, 40, at...)
				m.raw = raw
				name := fmt.Sprintf("n=%d w=%d raw=%v", n, w, raw)
				s := m.render()
				checkContentScreen(t, name, true, s, w)
				frameEdges(t, name, true, s)
			}
		}
	}
}
