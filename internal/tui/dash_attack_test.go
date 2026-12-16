package tui

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/termsafe"
)

// fits checks the screen: no line wider than w, no more than h lines.
func dashFits(t *testing.T, c *CrossModel, w, h int, what string) {
	t.Helper()
	raw := c.View().Content
	for i, l := range strings.Split(raw, "\n") {
		if n := ansi.StringWidth(l); n > w {
			t.Errorf("%s: line %d is %d wide (> %d): %q", what, i, n, w, ansi.Strip(l))
		}
	}
	if n := strings.Count(raw, "\n") + 1; n > h {
		t.Errorf("%s: %d lines (> %d)", what, n, h)
	}
}

// A dashboard full of rows (long titles, wide characters, many repositories) fits 80x24,
// 100x30 and 160x44 in every section, with the preview shown and hidden, and the cursor
// at the first, the last and a middle row.
func TestDashAttackSizes(t *testing.T) {
	t.Parallel()
	long := strings.Repeat("とても長い題 very long title ", 12)
	for _, sz := range [][2]int{{80, 24}, {100, 30}, {160, 44}} {
		w, h := sz[0], sz[1]
		t.Run(fmt.Sprintf("%dx%d", w, h), func(t *testing.T) {
			t.Parallel()
			var rows []readmodel.CrossRow
			for i := 0; i < 40; i++ {
				r := xrow("api", fmt.Sprintf("chg_%027d", i), []string{"user", "agent", "?"}[i%3])
				r.Title = termsafe.TextOf(fmt.Sprintf("%d %s", i, long))
				r.PRNumber, r.State, r.Checks = 1000+i, []string{"published", "open"}[i%2], "FAILURE"
				if r.State == "open" {
					r.PRNumber = 0
				}
				r.ThreadStates = readmodel.ThreadStateCounts{New: 99, Unreplied: 99, Waiting: 99, Fixed: 9, Resolved: 99, Others: 99}
				r.Drafts, r.Proposals = 12345, 6789
				rows = append(rows, r)
			}
			api := okRepo("api", rows...)
			names := []string{"api", "とても長いリポジトリの名前をつけたもの", "web"}
			c := reposModel(t, reposOpts(), w, h, regOf(names...), map[string]readmodel.CrossRepo{"api": api})
			var prs []readmodel.OtherPR
			for i := 0; i < 30; i++ {
				prs = append(prs, readmodel.OtherPR{Key: "web", Repo: "web", Number: 100000 + i, Title: termsafe.TextOf(long),
					Author: termsafe.TextOf("あまりにも長い作者の名前をしている人"), Ask: "direct", UpdatedAt: reposNow.Add(-time.Duration(i) * time.Hour)})
			}
			c.Update(othersMsg{gen: c.gen, others: readmodel.Others{ReadAt: reposNow, Viewer: "me", PRs: prs}})
			rpress(c, "d")
			for _, sec := range []string{"1", "2", "3"} {
				rpress(c, sec)
				for _, prev := range []bool{false, true} {
					c.dash.preview, c.dash.previewSet = prev, true
					for _, nav := range []string{"home", "G", "j", "ctrl+d"} {
						rpress(c, nav)
						dashFits(t, c, w, h, fmt.Sprintf("section %s preview %v after %s", sec, prev, nav))
					}
				}
			}
			rpress(c, "?")
			dashFits(t, c, w, h, "help")
		})
	}
}

// An empty store and no GitHub reading: every section is empty, the keys do not panic.
func TestDashAttackEmpty(t *testing.T) {
	t.Parallel()
	c := reposModel(t, reposOpts(), 80, 24, regOf("api"), nil)
	rpress(c, "d")
	for _, k := range []string{"j", "k", "enter", "1", "2", "3", "h", "l", "s", "p", "]", "u", "[", "r", "G", "home", "ctrl+d", "ctrl+u", "ctrl+r", "g"} {
		rpress(c, k)
		if c.page != pageDash {
			t.Fatalf("after %q the page is %v", k, c.page)
		}
	}
	dashFits(t, c, 80, 24, "empty")
}

// Control characters of a title, an author, a branch and a repository's name never reach
// the screen, in the table nor in the preview.
func TestDashAttackControlChars(t *testing.T) {
	t.Parallel()
	evil := "x\x1b]0;pwn\x07\x1b[2J\u009b31m‮⁦y\r\n\x00z"
	for _, w := range []int{80, 160} {
		c := reposModel(t, reposOpts(), w, 30, nil, nil)
		c.Update(regMsg{reg: app.Registration{Repos: []app.RegisteredRepo{{Name: evil, GitHub: "acme/api"}, {Name: "web", GitHub: "acme/web"}}}})
		r := xrow(evil, "chg_01J0000000000000000000AAAA", "user")
		r.Title, r.Head = termsafe.TextOf(evil), termsafe.TextOf(evil)
		r.State, r.PRNumber = "published", 4
		cr := okRepo(evil, r)
		c.Update(peekMsg{name: "acme/api", repo: cr})
		c.Update(othersMsg{gen: c.gen, others: readmodel.Others{ReadAt: reposNow, Viewer: evil, PRs: []readmodel.OtherPR{
			{Key: "web", Repo: evil, Number: 9, Title: termsafe.TextOf(evil), Author: termsafe.TextOf(evil), UpdatedAt: reposNow}}}})
		rpress(c, "d")
		rpress(c, "p")
		for _, sec := range []string{"1", "2", "3"} {
			rpress(c, sec)
			raw := c.View().Content
			stripped := ansi.Strip(raw)
			for _, bad := range []string{"\x1b]", "\x07", "\u009b", "‮", "⁦", "\x00", "\r"} {
				if strings.Contains(stripped, bad) {
					for _, l := range strings.Split(stripped, "\n") {
						if strings.Contains(l, bad) {
							t.Errorf("width %d section %s: %q reached the screen: %q", w, sec, bad, l)
						}
					}
				}
			}
			if strings.Contains(raw, "\x1b[2J") || strings.Contains(raw, "pwn\x07") {
				t.Errorf("width %d section %s: an escape of the data is in the output", w, sec)
			}
		}
	}
}

// The 2-second readings (peekMsg of a repository, othersMsg) do not move the cursor's row
// nor the order once the cursor was moved: rows that went are skipped, rows that came go
// at the end, the cursor stays on its row (the first when its row went).
func TestDashAttackReadingsKeepCursorAndOrder(t *testing.T) {
	t.Parallel()
	mk := func(n int, upd time.Duration) readmodel.OtherPR {
		return readmodel.OtherPR{Key: "web", Repo: "web", Number: n, Title: termsafe.TextOf(fmt.Sprintf("pr%d", n)), Author: "bob", Ask: "direct",
			UpdatedAt: reposNow.Add(upd)}
	}
	c := dashModel(t, 120, 30)
	read := func(prs ...readmodel.OtherPR) {
		c.Update(othersMsg{gen: c.gen, others: readmodel.Others{ReadAt: reposNow, Viewer: "me", PRs: prs}})
	}
	read(mk(1, -1*time.Hour), mk(2, -2*time.Hour), mk(3, -3*time.Hour))
	rpress(c, "ctrl+r") // sorted: 1, 2, 3 (plus api's #52 under review)
	order := func() string { return strings.Join(dashOrder(c), ",") }
	rpress(c, "j")
	sel := c.dash.sel[c.dash.sec]
	selNo := func() int {
		for _, r := range c.dashRows() {
			if r.ID() == c.dash.sel[c.dash.sec] {
				return r.Number
			}
		}
		return -1
	}
	n0 := selNo()
	before := order()

	// The row below the cursor is newer now, and a new one came: nothing moves, the new at the end.
	read(mk(1, -1*time.Hour), mk(2, 5*time.Hour), mk(3, -3*time.Hour), mk(4, 9*time.Hour))
	if got := order(); !strings.HasPrefix(got, before) {
		t.Errorf("rows moved: %s, was %s", got, before)
	}
	if c.dash.sel[c.dash.sec] != sel || selNo() != n0 {
		t.Errorf("the cursor moved from #%d to #%d", n0, selNo())
	}
	// The row under the cursor goes: the cursor is on a row that is there (the first).
	var rest []readmodel.OtherPR
	for _, p := range []readmodel.OtherPR{mk(1, -1*time.Hour), mk(2, 5*time.Hour), mk(3, -3*time.Hour), mk(4, 9*time.Hour)} {
		if p.Number != n0 {
			rest = append(rest, p)
		}
	}
	read(rest...)
	rows := c.dashRows()
	if len(rows) == 0 {
		t.Fatal("no rows")
	}
	if cur := c.dash.cursor(rows); cur < 0 || cur >= len(rows) {
		t.Errorf("cursor %d out of %d rows", cur, len(rows))
	}
	dashFits(t, c, 120, 30, "after the row went")
	// All the rows go: an empty section, no panic.
	read()
	c.Update(peekMsg{name: "acme/api", repo: okRepo("api")})
	_ = c.View()
	dashFits(t, c, 120, 30, "empty after readings")
	// And they come back.
	read(mk(1, 0), mk(2, 0))
	_ = c.View()
}

// A repository read again (peekMsg) with changed counts changes the values of the row and
// not its place.
func TestDashAttackPeekKeepsOrder(t *testing.T) {
	t.Parallel()
	a := xrow("api", "chg_01J000000000000000000000A1", "user")
	b := xrow("api", "chg_01J000000000000000000000B1", "user")
	a.Title, b.Title = "aaa", "bbb"
	a.Updated, b.Updated = reposNow, reposNow.Add(-time.Hour)
	c := reposModel(t, reposOpts(), 100, 30, regOf("api"), map[string]readmodel.CrossRepo{"api": okRepo("api", a, b)})
	rpress(c, "d", "3", "j")
	before := strings.Join(dashOrder(c), ",")
	sel := c.dash.sel[c.dash.sec]
	b.Updated = reposNow.Add(time.Hour) // b is the newest and has threads now
	b.ThreadStates = readmodel.ThreadStateCounts{Unreplied: 3}
	c.Update(peekMsg{name: "acme/api", repo: okRepo("api", a, b)})
	if got := strings.Join(dashOrder(c), ","); got != before {
		t.Errorf("order moved on a peek: %s, was %s", got, before)
	}
	if c.dash.sel[c.dash.sec] != sel {
		t.Errorf("cursor moved on a peek")
	}
}

// d, enter on a change, esc on its overview: back on the dashboard (not on screen 2 nor
// screen 1), the section and the dashboard's own state kept.
func TestDashAttackEscFromOverviewBackToDashboard(t *testing.T) {
	t.Parallel()
	cf := newCrossFolder(t)
	c := readyCross(t, cf)
	c.toPage(pageRepos, "")
	crossPress(c, "d")
	if c.page != pageDash {
		t.Fatalf("page %v\n%s", c.page, crossScreen(c))
	}
	// The fixture's change is open: section 3.
	crossPress(c, "3")
	if len(c.dashRows()) == 0 {
		t.Fatalf("no row in section 3:\n%s", crossScreen(c))
	}
	crossPress(c, "enter")
	if c.inner == nil || !onTop[*overviewView](c.inner) {
		t.Fatalf("not on the overview: %q\n%s", c.status, crossScreen(c))
	}
	if !c.inner.opt.BackFromOverview {
		t.Fatalf("BackFromOverview not set from the dashboard")
	}
	for _, k := range []string{"esc", "q"} {
		crossPress(c, k)
		if c.inner != nil {
			t.Fatalf("%s did not leave the overview: %T", k, c.inner.top())
		}
		if c.page != pageDash || c.dash == nil || c.dash.sec != 3 {
			t.Fatalf("after %s: page %v, dash %+v", k, c.page, c.dash)
		}
		if s := crossScreen(c); !strings.Contains(s, "ダッシュボード") {
			t.Errorf("after %s the dashboard is not shown:\n%s", k, s)
		}
		if k == "esc" {
			crossPress(c, "enter") // again, for q
			if c.inner == nil || !onTop[*overviewView](c.inner) {
				t.Fatalf("could not enter again: %q", c.status)
			}
		}
	}
	// esc on the dashboard itself stays (it is the first screen); R is screen 1.
	crossPress(c, "esc")
	if c.page != pageDash {
		t.Errorf("esc on the dashboard: page %v, want the dashboard", c.page)
	}
	crossPress(c, "R")
	if c.page != pageRepos {
		t.Errorf("R on the dashboard: page %v, want screen 1", c.page)
	}
}

// The dashboard's counts are of the store alone: opening it and moving about does not
// ask GitHub (no Others read is started by d, j, k, s, p, the sections).
func TestDashAttackOpeningReadsNothing(t *testing.T) {
	t.Parallel()
	c := dashModel(t, 120, 30)
	for _, k := range []string{"j", "k", "s", "p", "1", "2", "3", "h", "l", "]", "u", "G", "home"} {
		if _, cmd := c.Update(keyMsg(k)); cmd != nil {
			t.Errorf("key %q returned a command", k)
		}
	}
}
