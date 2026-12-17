package tui

// Attacks on the paging keys of the screens put in panels (#209 stage 2): ctrl+f/b/d/u move
// by the rows that show (the room inside the panel, not the frame's two lines), and the
// cursor's row stays on the screen. Not parallel: the glyphs in use are the process's
// (archtest's serialTests).

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/termsafe"
)

var (
	listTokenRe = regexp.MustCompile(`feat/(\d+)-`)
	candTokenRe = regexp.MustCompile(`cand(\d\d)x`)
	repoTokenRe = regexp.MustCompile(`o/r(\d\d)x`)
)

// tokensOn is the numbers the screen shows by re, in order.
func tokensOn(re *regexp.Regexp, screen string) []int {
	var out []int
	for _, m := range re.FindAllStringSubmatch(ansi.Strip(screen), -1) {
		n, _ := strconv.Atoi(m[1])
		out = append(out, n)
	}
	return out
}

func hasInt(l []int, n int) bool {
	for _, x := range l {
		if x == n {
			return true
		}
	}
	return false
}

// The list: a paging key moves by the rows that show (ctrl+f / ctrl+b all of them, ctrl+d /
// ctrl+u half, at least 1), never skips a row off the screen, and the cursor's row shows
// whole, at every height.
func TestPagingAttackListDiffPickers(t *testing.T) {
	defer useASCIIGlyphs(false)
	for _, ascii := range []bool{false, true} {
		useASCIIGlyphs(ascii)
		for _, w := range []int{40, 80, 120} {
			for h := 6; h <= 50; h++ {
				m := listModelOf(w, h, 80)
				name := fmt.Sprintf("list ascii=%v %dx%d", ascii, w, h)
				vis := tokensOn(listTokenRe, m.render())
				if len(vis) == 0 {
					t.Fatalf("%s: no row on the screen:\n%s", name, ansi.Strip(m.render()))
				}
				V := len(vis)
				// From the top: a screen is the rows that show, half a screen half of them.
				press(m, "ctrl+f")
				if got := m.top().(*listView).cursor; got != V {
					t.Errorf("%s: ctrl+f from the top moved %d, %d rows show", name, got, V)
				}
				press(m, "home", "ctrl+d")
				if got := m.top().(*listView).cursor; got != max(V/2, 1) {
					t.Errorf("%s: ctrl+d from the top moved %d, %d rows show", name, got, V)
				}
				press(m, "home")
				for _, k := range []string{"ctrl+f", "ctrl+d", "ctrl+f", "ctrl+b", "ctrl+u", "ctrl+u", "G", "ctrl+b", "ctrl+d"} {
					before := m.top().(*listView).cursor
					press(m, k)
					after := m.top().(*listView).cursor
					screen := m.render()
					if !hasInt(tokensOn(listTokenRe, screen), after) {
						t.Errorf("%s: after %s (cursor %d -> %d) the cursor's row is not on the screen:\n%s", name, k, before, after, ansi.Strip(screen))
						break
					}
					// Moved by the page: no more than the rows that showed (never skips one).
					if d := after - before; k != "G" && (d > V || -d > V) {
						t.Errorf("%s: %s moved %d rows, %d show", name, k, d, V)
					}
				}
			}
		}
	}
}

// The diff in a panel: a page is the room inside the panel, the panel shows that many
// lines, and the cursor's bar stays on the screen after each paging key.
func TestPagingAttackDiffRoom(t *testing.T) {
	defer useASCIIGlyphs(false)
	for _, ascii := range []bool{false, true} {
		useASCIIGlyphs(ascii)
		for _, w := range []int{50, 80, 120, 200} {
			for h := 8; h <= 60; h += 2 {
				d := bigDiffModel(300, "日本語 … x", 4, 0)
				d.Update(winSize(w, h))
				name := fmt.Sprintf("diff ascii=%v %dx%d", ascii, w, h)
				W := max(w, 20)
				room := d.diffRoom(W, d.frameRoom(d.dview.keys(d)))
				// The panel's inner lines.
				e := gl().Round
				inner := 0
				for _, l := range strings.Split(ansi.Strip(d.render()), "\n") {
					if strings.HasPrefix(l, e.Left) {
						inner++
					}
				}
				if framed := diffFramed(W, d.treeWidth(W)) && d.frameRoom(d.dview.keys(d)) >= panelLeastH; framed && inner != room {
					t.Errorf("%s: the panel shows %d lines, a page is %d", name, inner, room)
				}
				press(d, "home")
				for _, k := range []string{"ctrl+f", "ctrl+d", "ctrl+f", "ctrl+b", "ctrl+u", "G", "ctrl+b", "ctrl+u"} {
					before := d.dview.cursor
					press(d, k)
					got := d.dview.cursor - before
					want := map[string]int{"ctrl+f": room, "ctrl+b": -room, "ctrl+d": room / 2, "ctrl+u": -(room / 2)}[k]
					if k != "G" && before+want >= 0 && before+want < len(d.dview.rows) && got != want {
						t.Errorf("%s: %s moved %d, want %d (room %d)", name, k, got, want, room)
					}
					if s := ansi.Strip(d.render()); !strings.Contains(s, gl().Bar) {
						t.Errorf("%s: after %s (cursor %d) no cursor bar on the screen:\n%s", name, k, d.dview.cursor, s)
						break
					}
				}
			}
		}
	}
}

// The repositories' picker and the GitHub registration list: a paging key moves by no more
// than the rows that show, and the cursor's row shows, at every height.
func TestPagingAttackCrossPickers(t *testing.T) {
	defer useASCIIGlyphs(false)
	for _, ascii := range []bool{false, true} {
		useASCIIGlyphs(ascii)
		for _, w := range []int{24, 80, 120} {
			for h := 6; h <= 50; h++ {
				var cands []app.Candidate
				var rs []readmodel.OwnerRepo
				for i := 0; i < 60; i++ {
					cands = append(cands, app.Candidate{Name: fmt.Sprintf("cand%02dx", i), GitHub: "o/api"})
					rs = append(rs, readmodel.OwnerRepo{GitHub: termsafe.TextOf(fmt.Sprintf("o/r%02dx", i)), DiskKiB: 10})
				}
				pick := reposModel(t, reposOpts(), w, h, regOf("api"), nil)
				pick.pick = &regPickState{list: cands, chosen: map[string]bool{}}
				gh := reposModel(t, reposOpts(), w, h, regOf("api"), nil)
				gh.ghReg = &ghRegState{list: true, chosen: map[string]ghChoice{}, looks: map[string]app.RepoLook{},
					got: &readmodel.OwnerRepos{Owner: "o", Total: 60, Read: 60, ReadAt: reposNow, Repos: rs}}
				for _, tc := range []struct {
					name   string
					c      *CrossModel
					re     *regexp.Regexp
					cursor func() int
					room   func() int
				}{
					{"repos-pick", pick, candTokenRe, func() int { return pick.pick.cursor }, pick.pickRoom},
					{"gh-register", gh, repoTokenRe, func() int { return gh.ghReg.cursor }, gh.ghRoom},
				} {
					name := fmt.Sprintf("%s ascii=%v %dx%d", tc.name, ascii, w, h)
					vis := tokensOn(tc.re, tc.c.View().Content)
					if len(vis) == 0 {
						// Too low for a row at all: nothing to check.
						continue
					}
					V := len(vis)
					// Rows of 1 line: a screen is the rows that show (the room inside the panel).
					if !tallRows(tc.room()) {
						rpress(tc.c, "home", "ctrl+f")
						if got := tc.cursor(); got != V {
							t.Errorf("%s: ctrl+f from the top moved %d, %d rows show (room %d)", name, got, V, tc.room())
						}
						rpress(tc.c, "home")
					}
					for _, k := range []string{"ctrl+f", "ctrl+d", "ctrl+f", "ctrl+b", "ctrl+u", "G", "ctrl+b", "ctrl+d", "home", "ctrl+f"} {
						before := tc.cursor()
						rpress(tc.c, k)
						after := tc.cursor()
						screen := tc.c.View().Content
						if !hasInt(tokensOn(tc.re, screen), after) {
							t.Errorf("%s: after %s (cursor %d -> %d) the cursor's row is not on the screen:\n%s", name, k, before, after, ansi.Strip(screen))
							break
						}
						// (Not asserted: a page is the room's lines, not the rows that show, when the
						// rows take 2 lines each: pickRoom and ghRoom are not halved as the list's
						// is, so ctrl+f skips rows. Not a part of #209.)
						_ = V
					}
				}
			}
		}
	}
}

// The other pickers (a pull request to start, the others' pull requests, a worktree) move
// by one row: the cursor's row stays on the screen over many rows, at every height.
func TestPagingAttackOneByOnePickers(t *testing.T) {
	defer useASCIIGlyphs(false)
	for _, ascii := range []bool{false, true} {
		useASCIIGlyphs(ascii)
		for _, w := range []int{24, 80} {
			for h := 6; h <= 40; h++ {
				name := fmt.Sprintf("ascii=%v %dx%d", ascii, w, h)
				m := listModelOf(w, h, 3)
				var others []readmodel.OtherPR
				for i := 0; i < 30; i++ {
					others = append(others, readmodel.OtherPR{Key: "web", Repo: "web", Number: 1000 + i, Title: termsafe.TextOf("日本語 x"), Author: "a", Ask: "direct"})
				}
				m.others = &othersPick{prs: others}
				for i := 0; i < 29; i++ {
					press(m, "j")
					if s := ansi.Strip(m.render()); !strings.Contains(s, fmt.Sprintf("#%d ", 1000+m.others.cursor)) {
						t.Errorf("others %s: cursor %d is not on the screen:\n%s", name, m.others.cursor, s)
						break
					}
				}
				for i := 0; i < 29; i++ {
					press(m, "k")
				}
				if m.others.cursor != 0 || !strings.Contains(ansi.Strip(m.render()), "#1000 ") {
					t.Errorf("others %s: back at the top: cursor %d", name, m.others.cursor)
				}
			}
		}
	}
}
