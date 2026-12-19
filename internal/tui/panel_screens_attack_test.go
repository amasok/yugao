package tui

// Attacks on the screens put in panels in #209 stage 2 (the list, the diff and its tree,
// the input, the pickers, the dashboard's filter, the repositories, the worktrees): every
// line in the screen's width, the panels' right sides in line, at many sizes, in both sets
// of glyphs and in the three colour tables (dark, NO_COLOR, light); the edge of what is
// put in a panel at all; the paging keys against the rows that show. The glyphs and the
// colours in use are the process's: these tests are not parallel (they are in archtest's
// serialTests).

import (
	"fmt"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/termsafe"
)

// evilTexts are what a path, a title or a comment may hold: East Asian width, glyphs of
// ambiguous width, emoji, control characters, a line too long.
var evilTexts = []string{
	"日本語のとても長い題 … → ● ─ ①",
	"ctl\x1b]0;pwn\x07\x1b[2J\u009b31m\t\r\nx\x00y",
	"👨‍👩‍👧 🙂 éé " + strings.Repeat("長い", 60),
}

// colourTables are the three tables of colours a screen is drawn in.
var colourTables = []struct {
	name string
	c    Colors
}{{"dark", Colors{}}, {"nocolor", Colors{NoColor: true}}, {"light", Colors{Light: true}}}

// screenMakers are the screens put in panels, each drawn at w x h with text in its rows.
var screenMakers = []struct {
	name string
	make func(t *testing.T, w, h int, text string) string
}{
	{"list", func(t *testing.T, w, h int, text string) string {
		m := listModelOf(w, h, 14)
		return m.render()
	}},
	{"diff", func(t *testing.T, w, h int, text string) string {
		d := bigDiffModel(60, termsafe.TextOf(text).String(), 5, 2)
		d.Update(winSize(w, h))
		return d.render()
	}},
	{"diff-tree-hidden", func(t *testing.T, w, h int, text string) string {
		d := bigDiffModel(60, termsafe.TextOf(text).String(), 5, 2)
		d.Update(winSize(w, h))
		press(d, "e")
		return d.render()
	}},
	{"input", func(t *testing.T, w, h int, text string) string {
		d := bigDiffModel(60, termsafe.TextOf(text).String(), 4, 2)
		d.Update(winSize(w, h))
		press(d, "j", "c")
		if d.input == nil {
			t.Fatalf("c opened no input at %dx%d", w, h)
		}
		for _, r := range text {
			if r >= ' ' {
				d.input.ta.InsertRune(r)
			}
		}
		return d.render()
	}},
	{"pick", func(t *testing.T, w, h int, text string) string {
		m := listModelOf(w, h, 3)
		var prs []review.OpenPR
		for i := 0; i < 12; i++ {
			prs = append(prs, review.OpenPR{Number: 100 + i, Title: fmt.Sprintf("P%02d %s", i, text), Head: "feat/" + text, Base: "main"})
		}
		m.gh.pick = &pickState{prs: prs}
		return m.render()
	}},
	{"others", func(t *testing.T, w, h int, text string) string {
		m := listModelOf(w, h, 3)
		var prs []readmodel.OtherPR
		for i := 0; i < 12; i++ {
			prs = append(prs, readmodel.OtherPR{Key: "web", Repo: "web", Number: 100 + i, Title: termsafe.TextOf(fmt.Sprintf("P%02d %s", i, text)),
				Author: termsafe.TextOf("作者" + text), Ask: []string{"direct", "team", "none"}[i%3]})
		}
		m.others = &othersPick{prs: prs}
		return m.render()
	}},
	{"repos-pick", func(t *testing.T, w, h int, text string) string {
		var list []app.Candidate
		for i := 0; i < 12; i++ {
			list = append(list, app.Candidate{Name: fmt.Sprintf("c%02d%s", i, text), GitHub: "o/api", Registered: i%4 == 0})
		}
		c := &CrossModel{width: w, height: h, pick: &regPickState{list: list, chosen: map[string]bool{}, excluded: 2, truncated: true}}
		return c.renderPick()
	}},
	{"gh-register", func(t *testing.T, w, h int, text string) string {
		c := reposModel(t, reposOpts(), w, h, regOf("api"), nil)
		var rs []readmodel.OwnerRepo
		for i := 0; i < 12; i++ {
			rs = append(rs, readmodel.OwnerRepo{GitHub: termsafe.TextOf(fmt.Sprintf("o/r%02d%s", i, text)), DiskKiB: 1234})
		}
		c.ghReg = &ghRegState{list: true, input: text, chosen: map[string]ghChoice{}, looks: map[string]app.RepoLook{},
			got: &readmodel.OwnerRepos{Owner: "o", Total: 12, Read: 12, ReadAt: reposNow, Repos: rs}}
		return c.View().Content
	}},
	{"worktree", func(t *testing.T, w, h int, text string) string {
		c := reposModel(t, reposOpts(), w, h, regOf("api"), nil)
		var rows []readmodel.WorktreeRow
		for i := 0; i < 12; i++ {
			rows = append(rows, readmodel.WorktreeRow{Dir: termsafe.TextOf(fmt.Sprintf("wt%02d/%s", i, text)), Branch: termsafe.TextOf("feat/" + text)})
		}
		c.wtPick = &wtPick{key: "api", list: readmodel.RepoWorktrees{Name: "api", Rows: rows, Excluded: 1, More: 2, Unusable: 1}}
		return c.View().Content
	}},
	{"dash-filter", func(t *testing.T, w, h int, text string) string {
		f := filterModel(t, reposOpts())
		f.width, f.height = w, h
		rpress(f, "f")
		return f.View().Content
	}},
	{"repos", func(t *testing.T, w, h int, text string) string {
		return reposModel(t, reposOpts(), w, h, regOf("api", "web", "日本語の名前"), nil).View().Content
	}},
}

// Every line of every screen is within its width, the lines on a panel take it whole and end
// on the frame, no control character reaches the screen, at widths 20-200 and heights 4-60,
// in both sets and in the three colour tables.
func TestScreensAttackEverySize(t *testing.T) {
	defer useASCIIGlyphs(false)
	defer useColors(Colors{})
	widths := raceThin([]int{20, 23, 24, 25, 29, 30, 40, 59, 60, 80, 120, 200})
	heights := raceThin([]int{4, 5, 6, 7, 8, 10, 14, 20, 30, 60})
	for _, tab := range colourTables {
		useColors(tab.c)
		for _, ascii := range []bool{false, true} {
			useASCIIGlyphs(ascii)
			for _, sm := range screenMakers {
				for ti, text := range evilTexts {
					for _, w := range widths {
						for _, h := range heights {
							name := fmt.Sprintf("%s ascii=%v %s text#%d %dx%d", tab.name, ascii, sm.name, ti, w, h)
							// What the screens are given has been through termsafe already.
							raw := sm.make(t, w, h, termsafe.TextOf(text).String())
							W := max(w, 20)
							lines := strings.Split(raw, "\n")
							for i, l := range lines {
								if n := cellWidth(l); n > W {
									t.Errorf("%s: line %d takes %d cells (> %d): %q", name, i, n, W, ansi.Strip(l))
								}
							}
							if s := ansi.Strip(raw); strings.ContainsAny(s, "\x1b\x07\x00\r\t\u009b") {
								t.Errorf("%s: a control character reached the screen:\n%q", name, s)
							}
							checkScreenPanels(t, name, raw, W, 0)
							// The panel's ground: drawn with colours only.
							if tab.c.NoColor && th().panelOn != "" {
								t.Errorf("%s: NO_COLOR but the panel has a ground", name)
							}
						}
					}
				}
			}
		}
	}
}

// What is put in a panel at all: inPanel frames a part of 24 cells and 4 lines or more, and
// gives draw the room inside; below either its lines are as draw made them. panelRoom
// agrees, at each edge.
func TestPanelAttackLeastEdge(t *testing.T) {
	t.Parallel()
	if panelLeastW != 24 || panelLeastH != 4 {
		t.Fatalf("the edge moved: %d x %d", panelLeastW, panelLeastH)
	}
	for _, w := range []int{20, 23, 24, 25, 40} {
		for _, room := range []int{1, 2, 3, 4, 5, 9} {
			var gotW, gotRoom int
			lines := inPanel("題", w, room, true, func(dw, dr int) []string {
				gotW, gotRoom = dw, dr
				out := make([]string, dr)
				for i := range out {
					out[i] = " 日本語 …"
				}
				return out
			})
			framed := w >= 24 && room >= 4
			name := fmt.Sprintf("w=%d room=%d", w, room)
			if panelRoom(w, room) != gotRoom {
				t.Errorf("%s: panelRoom %d, draw was given %d", name, panelRoom(w, room), gotRoom)
			}
			if framed {
				if gotW != panelInner(w) || gotRoom != room-2 || len(lines) != room {
					t.Errorf("%s: framed: draw (%d, %d), %d lines", name, gotW, gotRoom, len(lines))
				}
				checkFramed(t, name, lines, w)
				continue
			}
			if gotW != w || gotRoom != room || len(lines) != room {
				t.Errorf("%s: not framed: draw (%d, %d), %d lines", name, gotW, gotRoom, len(lines))
			}
			for _, l := range lines {
				if strings.HasPrefix(ansi.Strip(l), gl().Round.TopLeft) {
					t.Errorf("%s: a frame where there should be none: %q", name, ansi.Strip(l))
				}
			}
		}
	}
}

// The diff's part is put in a panel from panelLeastW cells: at the edge, whatever the tree's
// width is.
func TestDiffAttackFramedEdge(t *testing.T) {
	t.Parallel()
	for _, tw := range []int{0, 1, 20, 30, 59} {
		if !diffFramed(panelLeastW+tw, tw) || diffFramed(panelLeastW-1+tw, tw) {
			t.Errorf("tree %d: the edge is not at %d cells", tw, panelLeastW)
		}
	}
}

// The diff's panels fall back to the tree beside the rows when the screen is too narrow
// (the diff's part below panelLeastW) or too low: no frame, every line in the width, and the
// diff's room is the whole room then.
func TestDiffAttackFallsBackBesideTheTree(t *testing.T) {
	defer useASCIIGlyphs(false)
	for _, ascii := range []bool{false, true} {
		useASCIIGlyphs(ascii)
		for _, w := range []int{20, 30, 40, 50, 60, 80} {
			for _, h := range []int{6, 7, 8, 9, 10, 12, 20} {
				d := bigDiffModel(60, "日本語 … x", 6, 1)
				d.Update(winSize(w, h))
				raw := d.render()
				name := fmt.Sprintf("ascii=%v %dx%d", ascii, w, h)
				W := max(w, 20)
				framedDiff := diffFramed(W, d.treeWidth(W)) && d.frameRoom(d.dview.keys(d)) >= panelLeastH
				if got := d.diffRoom(W, d.frameRoom(d.dview.keys(d))); framedDiff != (got == d.frameRoom(d.dview.keys(d))-2) {
					t.Errorf("%s: diffRoom %d does not follow the frame (framed %v)", name, got, framedDiff)
				}
				found := false
				for _, l := range strings.Split(ansi.Strip(raw), "\n") {
					if strings.HasPrefix(l, gl().Round.TopLeft) {
						found = true
					}
				}
				if found != framedDiff {
					t.Errorf("%s: a frame on the screen %v, expected %v:\n%s", name, found, framedDiff, ansi.Strip(raw))
				}
				for i, l := range strings.Split(raw, "\n") {
					if n := cellWidth(l); n > W {
						t.Errorf("%s: line %d takes %d cells: %q", name, i, n, ansi.Strip(l))
					}
				}
			}
		}
	}
}
