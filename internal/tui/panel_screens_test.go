package tui

import (
	"fmt"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/amasok/yugao/internal/app"
)

// checkScreenPanels fails unless no line of screen is wider than w, and every line drawn
// on a panel (starting on a panel's left side) takes w cells and ends on a right side: the
// panels' right sides stay in line. At least least such lines are wanted.
func checkScreenPanels(t *testing.T, name, screen string, w, least int) {
	t.Helper()
	e := gl().Round
	framed := 0
	for i, l := range strings.Split(screen, "\n") {
		plain := ansi.Strip(l)
		got := cellWidth(l)
		if got > w {
			t.Errorf("%s: line %d takes %d cells in %d: %q", name, i, got, w, plain)
		}
		if !strings.HasPrefix(plain, e.Left) && !strings.HasPrefix(plain, e.TopLeft) && !strings.HasPrefix(plain, e.BottomLeft) {
			continue
		}
		framed++
		if got != w {
			t.Errorf("%s: panel line %d takes %d cells, not %d: %q", name, i, got, w, plain)
		}
		if !strings.HasSuffix(plain, e.Right) && !strings.HasSuffix(plain, e.TopRight) && !strings.HasSuffix(plain, e.BottomRight) {
			t.Errorf("%s: panel line %d does not end on the frame: %q", name, i, plain)
		}
	}
	if framed < least {
		t.Errorf("%s: %d lines on a panel, want %d or more:\n%s", name, framed, least, ansi.Strip(screen))
	}
}

// The screens put in panels in #209 (the list, the diff and its tree, the input, the
// pickers, the dashboard's filter, the repositories) keep every line in the screen's width
// and their panels' right sides in line, at 80 and 120 cells, in the current set and the
// ASCII set (East Asian and ambiguous-width text in the rows). Not parallel: the set is
// the process's.
func TestScreensPanelsAlign(t *testing.T) {
	defer useASCIIGlyphs(false)
	for _, ascii := range []bool{false, true} {
		useASCIIGlyphs(ascii)
		for _, w := range []int{80, 120} {
			at := func(s string) string { return fmt.Sprintf("ascii=%v w=%d %s", ascii, w, s) }

			list := listModelOf(w, 30, 12)
			checkScreenPanels(t, at("list"), list.render(), w, 10)

			d := bigDiffModel(60, "差分の行 … → ●", 4, 2)
			d.Update(winSize(w, 30))
			checkScreenPanels(t, at("diff"), d.render(), w, 10)
			press(d, "j", "c") // onto a line of the diff, a comment on it
			if d.input == nil {
				t.Fatalf("%s: c opened no input", at("diff"))
			}
			checkScreenPanels(t, at("input"), d.render(), w, 4)

			pick := &CrossModel{width: w, height: 30, pick: &regPickState{
				list: []app.Candidate{
					{Name: "api", GitHub: "o/api", Registered: true},
					{Name: "日本語の名前", GitHub: "o/web"},
				},
				chosen: map[string]bool{},
			}}
			checkScreenPanels(t, at("repos pick"), pick.renderPick(), w, 4)

			f := filterModel(t, reposOpts())
			f.width, f.height = w, 30
			rpress(f, "f")
			checkScreenPanels(t, at("dash filter"), f.View().Content, w, 4)

			repos := reposModel(t, reposOpts(), w, 30, regOf("api", "web"), nil)
			checkScreenPanels(t, at("repos"), repos.View().Content, w, 4)
		}
	}
}
