package tui

import (
	"fmt"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/amasok/yugao/internal/env"
	"github.com/amasok/yugao/internal/mdrender"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/termsafe"
)

// unframed is a line drawn in a panel without the panel's left side (#209): a line of a
// list in a panel starts as the list's line did (it brings its own cell of room).
func unframed(l string) string {
	for _, left := range []string{glyphsCurrent.Round.Left, glyphsASCII.Round.Left} {
		if s, ok := strings.CutPrefix(l, left); ok {
			return s
		}
	}
	return l
}

// panelText is a line of a screen in one panel (styles taken off) without the panel's
// sides and the spaces before the right one: the line as it was before the panels (#209).
func panelText(l string) string {
	l = strings.TrimRight(unframed(ansi.Strip(l)), " ")
	for _, right := range []string{glyphsCurrent.Round.Right, glyphsASCII.Round.Right} {
		if s, ok := strings.CutSuffix(l, right); ok {
			return strings.TrimRight(s, " ")
		}
	}
	return l
}

// bodyLines are the lines of a screen (styles taken off) unframed, without the panels'
// top and bottom lines: the body as it was before the panels (#209).
func bodyLines(screen string) []string {
	var out []string
	for _, l := range strings.Split(ansi.Strip(screen), "\n") {
		if isFrameEdge(l) {
			continue
		}
		out = append(out, unframed(l))
	}
	return out
}

// isFrameEdge reports whether l is a panel's top or bottom line.
func isFrameEdge(l string) bool {
	for _, g := range []*glyphSet{glyphsCurrent, glyphsASCII} {
		if strings.HasPrefix(l, g.Round.TopLeft) || strings.HasPrefix(l, g.Round.BottomLeft) {
			return true
		}
	}
	return false
}

// checkFramed fails unless every line of lines takes w cells and starts and ends on the
// frame of the set in use (lines with ANSI styles).
func checkFramed(t *testing.T, name string, lines []string, w int) {
	t.Helper()
	e := gl().Round
	for i, l := range lines {
		plain := ansi.Strip(l)
		if got := cellWidth(l); got != w {
			t.Errorf("%s: line %d takes %d cells, not %d: %q", name, i, got, w, plain)
		}
		first, last := e.Left, e.Right
		switch i {
		case 0:
			first, last = e.TopLeft, e.TopRight
		case len(lines) - 1:
			first, last = e.BottomLeft, e.BottomRight
		}
		if !strings.HasPrefix(plain, first) || !strings.HasSuffix(plain, last) {
			t.Errorf("%s: line %d is not on the frame: %q", name, i, plain)
		}
	}
}

// A panel's lines all take its width, and its right side stays in line, in the current
// set and in the ASCII set (#208's widths), whatever the lines and the title hold: text
// of East Asian width, glyphs of ambiguous width, styles, lines too long.
func TestPanelLinesAlign(t *testing.T) {
	defer useASCIIGlyphs(false)
	body := []string{
		"plain",
		"日本語のファイル名.go を見る",
		"… → ● ─ ━ ┃ ▌ · ※ ①",
		stAdd.Render("+ 足した") + " " + stDim.Render("控えめ…"),
		strings.Repeat("長い行です…", 40),
		"",
		"\x1b[1mbold\x1b[0m の後",
	}
	for _, ascii := range []bool{false, true} {
		useASCIIGlyphs(ascii)
		for _, w := range []int{80, 120} {
			for _, focus := range []bool{false, true} {
				for _, title := range []string{"", "題 … ●1 ・ 並び", strings.Repeat("とても長い題", 30)} {
					name := fmt.Sprintf("ascii=%v w=%d focus=%v title=%.12q", ascii, w, focus, title)
					lines := panel(title, body, w, 0, focus)
					if len(lines) != len(body)+2 {
						t.Errorf("%s: %d lines", name, len(lines))
					}
					checkFramed(t, name, lines, w)
					// Given a height: the room padded, the lines past it left out.
					if got := panel(title, body, w, 5, focus); len(got) != 5 {
						t.Errorf("%s: h 5 gives %d lines", name, len(got))
					} else {
						checkFramed(t, name+" h=5", got, w)
					}
					if got := panel(title, body, w, 20, focus); len(got) != 20 {
						t.Errorf("%s: h 20 gives %d lines", name, len(got))
					} else {
						checkFramed(t, name+" h=20", got, w)
					}
				}
			}
		}
	}
	// Too narrow for a frame: the lines cut to the width, none wider.
	for _, l := range panel("題", body, 4, 0, false) {
		if cellWidth(l) != 4 {
			t.Errorf("narrow: %q", ansi.Strip(l))
		}
	}
}

// The panel's ground goes on again after each reset in its lines, so that a styled piece
// does not leave the rest of the line on the terminal's ground; with NO_COLOR there is none.
func TestPanelGround(t *testing.T) {
	t.Parallel()
	th := makeTheme(Colors{})
	got := th.onPanel(stAdd.Render("a") + " b")
	if !strings.HasPrefix(got, th.panelOn) || strings.Count(got, th.panelOn) < 2 || !strings.HasSuffix(got, "\x1b[m") {
		t.Errorf("onPanel: %q", got)
	}
	if ansi.Strip(got) != "a b" {
		t.Errorf("onPanel changed the text: %q", ansi.Strip(got))
	}
	// The ground comes with the table's text colour: plain text on a panel is not left in
	// the terminal's colour (unreadable on the other table's ground).
	for _, light := range []bool{false, true} {
		k := makeTheme(Colors{Light: light})
		fg := (ansi.Style{}).ForegroundColor(k.pal.Fg).String()
		if !strings.Contains(k.panelOn, strings.TrimSuffix(strings.TrimPrefix(fg, "\x1b["), "m")) {
			t.Errorf("light=%v: the panel's ground %q has no text colour %q", light, k.panelOn, fg)
		}
	}
	none := makeTheme(Colors{NoColor: true})
	if s := none.onPanel("x"); s != "x" || none.panelOn != "" {
		t.Errorf("NO_COLOR: %q", s)
	}
}

// The dashboard's table and preview are panels side by side (#209): at 80 and 120 cells,
// in both sets, every line of them takes the screen's width and the right sides stay in
// line, with Japanese titles and glyphs of ambiguous width in the rows.
func TestDashPanelsAlign(t *testing.T) {
	defer useASCIIGlyphs(false)
	for _, ascii := range []bool{false, true} {
		useASCIIGlyphs(ascii)
		for _, w := range []int{80, 120} {
			for _, preview := range []string{"", "p"} {
				name := fmt.Sprintf("ascii=%v w=%d preview=%q", ascii, w, preview)
				c := approvalsModel(t, w, 30)
				if preview != "" {
					rpress(c, preview)
				}
				var framed []string
				for _, l := range strings.Split(c.View().Content, "\n") {
					if strings.HasPrefix(ansi.Strip(l), gl().Round.TopLeft) || strings.HasPrefix(ansi.Strip(l), gl().Round.Left) ||
						strings.HasPrefix(ansi.Strip(l), gl().Round.BottomLeft) {
						framed = append(framed, l)
					}
				}
				if len(framed) < 5 {
					t.Fatalf("%s: no panel:\n%s", name, ansi.Strip(c.View().Content))
				}
				for i, l := range framed {
					if got := cellWidth(l); got != w {
						t.Errorf("%s: line %d takes %d cells: %q", name, i, got, ansi.Strip(l))
					}
				}
				if !strings.Contains(ansi.Strip(strings.Join(framed, "\n")), "レビュー api #7") {
					t.Errorf("%s: the rows are not in the panel:\n%s", name, ansi.Strip(strings.Join(framed, "\n")))
				}
			}
		}
	}
}

// The preview's panel keeps its last lines (enter's) under a tab whose body fills the room:
// the body is given the room inside the frame, 2 lines less than before #209.
func TestDashPreviewKeepsItsLastLines(t *testing.T) {
	t.Parallel()
	for _, h := range []int{24, 30, 40} {
		r := peekRigOn(t, 120, h, func(ch *fakeChange) {
			for i := range 40 {
				ch.diff.Files = append(ch.diff.Files, readmodel.DiffFile{Path: termsafe.Text(fmt.Sprintf("dir/f%02d.go", i)), Status: "modified"})
			}
		})
		r.c.dash.tab = tabDiff
		peekPress(r.c, "k", "j")
		s := crossScreen(r.c)
		if !strings.Contains(s, "dir/f00.go") {
			t.Fatalf("h=%d: the diff tab is not previewed:\n%s", h, s)
		}
		if !strings.Contains(s, tDashPrevOpenTab.In(r.c.lang)) {
			t.Errorf("h=%d: enter's line is cut off the preview:\n%s", h, s)
		}
	}
}

// The line of keys: each key in the key's style, its words dim; the text as it was.
func TestKeysStyled(t *testing.T) {
	t.Parallel()
	in := "j/k 行  V 範囲  enter 開く  ?"
	got := keyStyled(in)
	if ansi.Strip(got) != in {
		t.Errorf("text changed: %q", ansi.Strip(got))
	}
	k := th()
	for _, want := range []string{k.key.Render("j/k"), k.keyText.Render(" 行"), k.key.Render("enter"), k.keyText.Render(" 開く"), k.key.Render("?")} {
		if !strings.Contains(got, want) {
			t.Errorf("lacks %q in %q", want, got)
		}
	}
	// Wrapped, a key's style stays on the line it goes to.
	m := &Model{width: 24, height: 20}
	for _, l := range m.keyLines(in + "  F 外す  s 並び") {
		if w := cellWidth(l); w > 24 {
			t.Errorf("a line of keys takes %d cells: %q", w, ansi.Strip(l))
		}
	}
}

// The colours: NO_COLOR (set, not empty) asks for none, and the tab on show is then
// reversed as before #209; a light background gets the light table.
func TestColorsFor(t *testing.T) {
	t.Parallel()
	if c := ColorsFor(mdrender.Dark, env.Map(map[string]string{"NO_COLOR": "1"})); !c.NoColor || c.Light {
		t.Errorf("NO_COLOR=1: %+v", c)
	}
	if c := ColorsFor(mdrender.Dark, env.Map(map[string]string{"NO_COLOR": ""})); c.NoColor {
		t.Errorf("NO_COLOR empty: %+v", c)
	}
	if c := ColorsFor(mdrender.Light, env.Map(nil)); !c.Light || c.NoColor {
		t.Errorf("light: %+v", c)
	}
	if c := ColorsFor(mdrender.Light, nil); !c.Light {
		t.Errorf("no env: %+v", c)
	}
	if !makeTheme(Colors{NoColor: true}).pillOn.GetReverse() {
		t.Error("NO_COLOR: the tab on show is not reversed")
	}
	dark, light := makeTheme(Colors{}), makeTheme(Colors{Light: true})
	if dark.pal == light.pal || dark.panelOn == light.panelOn {
		t.Error("the light table is the dark one")
	}
}
