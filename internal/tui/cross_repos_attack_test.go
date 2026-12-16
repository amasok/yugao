package tui

import (
	tea "charm.land/bubbletea/v2"
	"context"
	"errors"
	"strings"
	"sync"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/termsafe"
)

func userRow(repo, id string) readmodel.CrossRow {
	r := xrow(repo, id, "user")
	r.Mark = readmodel.MarkUser
	return r
}

// goingOpts are options whose way into a repository fails, so that a try is seen on
// c.opening (the keys' commands are not run by rpress).
func goingOpts() CrossOptions {
	opt := reposOpts()
	opt.Enter = func(context.Context, string, bool, int) (Options, func() error, error) {
		return Options{}, nil, context.Canceled
	}
	return opt
}

func joined(t *testing.T, c *CrossModel) string { t.Helper(); return strings.Join(rowOrder(t, c), ",") }

// ctrl+r reads the registration and the stores again, and the rows are sorted by what that
// reading brought, not by what was known when the key was pressed.
func TestCrossReposAttackCtrlRSortsAfterFreshReads(t *testing.T) {
	t.Parallel()
	c := reposModel(t, reposOpts(), 100, 30, regOf("api", "web", "zz"), nil)
	rpress(c, "ctrl+r")
	// The reading that ctrl+r started comes back: the registration, then the stores.
	c.Update(regMsg{gen: c.gen, reg: app.Registration{Repos: regOf("api", "web", "zz")}})
	c.Update(peekMsg{gen: c.gen, name: "zz", repo: okRepo("zz", userRow("zz", "c1"))})
	for _, n := range []string{"api", "web"} {
		c.Update(peekMsg{gen: c.gen, name: n, repo: okRepo(n)})
	}
	if got := joined(t, c); got != "zz,api,web" {
		t.Errorf("rows after ctrl+r's reading = %s, want zz,api,web", got)
	}
}

// g reads GitHub and syncs; once both are back the rows are sorted again.
func TestCrossReposAttackGSortsAfterReading(t *testing.T) {
	t.Parallel()
	c := reposModel(t, reposOpts(), 100, 30, regOf("api", "web", "zz"), nil)
	c.Update(othersMsg{gen: c.gen, others: readmodel.Others{ReadAt: reposNow}})
	if got := joined(t, c); got != "api,web,zz" {
		t.Fatalf("setup: %s", got)
	}
	rpress(c, "g")
	c.Update(peekMsg{gen: c.gen, name: "zz", repo: okRepo("zz", userRow("zz", "c1"))})
	c.Update(othersMsg{gen: c.gen, manual: true, others: readmodel.Others{ReadAt: reposNow,
		PRs: []readmodel.OtherPR{{Repo: "web", Number: 1, Title: "t", Author: "bob", Ask: "direct", UpdatedAt: reposNow}}}})
	c.Update(crossSyncMsg{gen: c.gen, manual: true})
	if got := joined(t, c); got != "web,zz,api" {
		t.Errorf("rows after g = %s, want web,zz,api", got)
	}
}

// After everything settled, the automatic readings (peeks, GitHub) change the counts but
// never the order.
func TestCrossReposAttackAutoReadingsDoNotMoveRows(t *testing.T) {
	t.Parallel()
	c := reposModel(t, reposOpts(), 100, 30, regOf("api", "web", "zz"), nil)
	c.Update(othersMsg{gen: c.gen, others: readmodel.Others{ReadAt: reposNow}})
	rpress(c, "j")
	before := joined(t, c)
	for i := 0; i < 3; i++ {
		c.Update(peekMsg{gen: c.gen, name: "zz", repo: okRepo("zz", userRow("zz", "c1"))})
		c.Update(othersMsg{gen: c.gen, others: readmodel.Others{ReadAt: reposNow,
			PRs: []readmodel.OtherPR{{Repo: "web", Number: 1, Title: "t", Author: "bob", Ask: "direct", UpdatedAt: reposNow}}}})
		c.Update(crossSyncMsg{gen: c.gen})
		c.Update(crossAutoMsg{})
		c.Update(crossTickMsg{})
	}
	if got := joined(t, c); got != before {
		t.Errorf("rows moved: %s -> %s", before, got)
	}
	if k := cursorKey(t, c); k != "R\x00web" {
		t.Errorf("cursor %q", k)
	}
}

// Coming back to screen 1 from the dashboard sorts again, the cursor staying with the
// repository.
func TestCrossReposAttackBackFromDashboardSorts(t *testing.T) {
	t.Parallel()
	c := reposModel(t, reposOpts(), 100, 30, regOf("api", "web", "zz"), nil)
	rpress(c, "j", "esc") // web, then the dashboard
	if c.page != pageDash {
		t.Fatalf("esc: page %v", c.page)
	}
	c.Update(peekMsg{gen: c.gen, name: "zz", repo: okRepo("zz", userRow("zz", "c1"))})
	rpress(c, "R")
	if got := joined(t, c); got != "zz,api,web" {
		t.Errorf("rows = %s", got)
	}
	if k := cursorKey(t, c); k != "R\x00web" {
		t.Errorf("cursor %q", k)
	}
}

// The / text of screen 1 and of the summary are kept apart, in both directions.
func TestCrossReposAttackFiltersDoNotMix(t *testing.T) {
	t.Parallel()
	c := reposModel(t, reposOpts(), 100, 30, regOf("api", "web"), map[string]readmodel.CrossRepo{
		"api": okRepo("api", xrow("api", "c1", "user")),
		"web": okRepo("web", xrow("web", "c2", "user")),
	})
	rpress(c, "/", "w", "e", "enter")
	if c.filter != "we" || c.filtering {
		t.Fatalf("filter %q filtering %v", c.filter, c.filtering)
	}
	c.toPage(pageAll, "") // the summary is not opened by a key any more
	if c.filter != "" || c.filtering {
		t.Fatalf("summary inherited screen 1's filter %q (filtering %v)", c.filter, c.filtering)
	}
	rpress(c, "/", "a", "p", "i")
	if c.filter != "api" {
		t.Fatalf("summary filter %q", c.filter)
	}
	// Typing is on: leaving it with esc clears the text only, still on the summary.
	rpress(c, "esc")
	if c.page != pageAll || c.filter != "" {
		t.Fatalf("esc while typing: page %v filter %q", c.page, c.filter)
	}
	rpress(c, "/", "a", "p", "i", "enter", "esc")
	if c.page != pageAll || c.filter != "" {
		t.Fatalf("esc with a filter: page %v filter %q", c.page, c.filter)
	}
	rpress(c, "/", "a", "p", "i", "enter")
	rpress(c, "ctrl+c")
	rpress(c, "esc", "esc")
	if c.page != pageRepos {
		t.Fatalf("page %v", c.page)
	}
	if c.filter != "we" {
		t.Errorf("screen 1's filter was lost: %q", c.filter)
	}
	c.toPage(pageAll, "")
	if c.filter != "" {
		t.Errorf("the summary's cleared filter came back: %q", c.filter)
	}
}

// v does nothing on screen 1 (the summary is gone), and a filter's text is not lost by it.
func TestCrossReposAttackVOpensNothing(t *testing.T) {
	t.Parallel()
	c := reposModel(t, reposOpts(), 100, 30, regOf("api", "web"), nil)
	rpress(c, "v")
	if c.page != pageRepos {
		t.Errorf("v: page %v", c.page)
	}
}

// The filter typed on screen 2 is not carried to another repository's screen 2, nor
// to screen 1.
func TestCrossReposAttackScreen2StateIsPerRepository(t *testing.T) {
	t.Parallel()
	c := reposModel(t, reposOpts(), 100, 30, regOf("api", "web"), map[string]readmodel.CrossRepo{
		"api": okRepo("api", xrow("api", "c1", "user"), xrow("api", "c2", "user")),
		"web": okRepo("web", xrow("web", "c3", "user")),
	})
	c.toPage(pageRepo, "api") // screen 2 is not opened by a key any more
	rpress(c, "/", "c", "2", "enter")
	if c.filter != "c2" {
		t.Fatalf("filter %q", c.filter)
	}
	rpress(c, "esc") // clears the filter first
	if c.page != pageRepo || c.filter != "" || c.fRepo != "api" {
		t.Fatalf("esc: page %v filter %q fRepo %q", c.page, c.filter, c.fRepo)
	}
	rpress(c, "/", "c", "2", "enter", "ctrl+c")
	rpress(c, "esc", "esc")
	if c.page != pageRepos || c.filter != "" {
		t.Fatalf("screen 1: page %v filter %q", c.page, c.filter)
	}
	c.toPage(pageRepo, "web")
	if c.page != pageRepo || c.fRepo != "web" || c.filter != "" {
		t.Errorf("web's screen 2: page %v fRepo %q filter %q", c.page, c.fRepo, c.filter)
	}
}

// Folding: 5 idle repositories are not folded, 6 are (3 and a line); the cursor's row is
// always shown.
func TestCrossReposAttackFoldBoundary(t *testing.T) {
	t.Parallel()
	for n, wantRows := range map[int]int{5: 5, 6: 3} {
		var names []string
		for i := 0; i < n; i++ {
			names = append(names, "r"+string(rune('a'+i)))
		}
		c := reposModel(t, reposOpts(), 100, 30, regOf(names...), nil)
		if got := len(rowOrder(t, c)); got != wantRows {
			t.Errorf("%d idle: %d rows, want %d", n, got, wantRows)
		}
	}
	// The fold line is not a repository: x, p and enter on it do not act on one.
	c := reposModel(t, goingOpts(), 100, 30, regOf("a1", "a2", "a3", "a4", "a5", "a6", "a7"), nil)
	rpress(c, "G")
	if k := cursorKey(t, c); k != "F" {
		t.Fatalf("G: cursor %q", k)
	}
	rpress(c, "x", "p")
	if c.confirm != nil || c.page != pageRepos {
		t.Errorf("x/p on the fold line acted: confirm %v", c.confirm != nil)
	}
	rpress(c, "enter")
	if got := len(rowOrder(t, c)); got != 7 {
		t.Fatalf("unfolded: %d rows", got)
	}
	if k := cursorKey(t, c); !strings.HasPrefix(k, "R\x00") {
		t.Errorf("cursor after unfolding: %q", k)
	}
	rpress(c, "enter")
	if c.page != pageRepos || c.opening == "" {
		t.Errorf("second enter did not go into the repository: page %v opening %q", c.page, c.opening)
	}
	if k := cursorKey(t, c); !strings.Contains(c.opening, k[2:]) {
		t.Errorf("went into %q, the cursor was on %q", c.opening, k)
	}
}

// A repository that had something to do and has nothing after the sorting, with the cursor
// on it, is shown even beyond the 3 of the fold.
func TestCrossReposAttackFoldKeepsCursorRow(t *testing.T) {
	t.Parallel()
	names := []string{"a1", "a2", "a3", "a4", "a5", "a6", "zz"}
	c := reposModel(t, reposOpts(), 100, 30, regOf(names...), map[string]readmodel.CrossRepo{
		"zz": okRepo("zz", userRow("zz", "c1")),
	})
	if got := joined(t, c); got != "zz,a1,a2,a3" {
		t.Fatalf("setup: %s", got)
	}
	rpress(c, "k") // the user has chosen the row
	// zz's work is done; the cursor stays on it while the rows are sorted again.
	c.Update(peekMsg{gen: c.gen, name: "zz", repo: okRepo("zz")})
	rpress(c, "ctrl+r")
	c.Update(regMsg{gen: c.gen, reg: app.Registration{Repos: regOf(names...)}})
	for _, n := range names {
		c.Update(peekMsg{gen: c.gen, name: n, repo: okRepo(n)})
	}
	got := rowOrder(t, c)
	found := false
	for _, k := range got {
		found = found || k == "zz"
	}
	if !found {
		t.Errorf("the cursor's repository is folded away: %v", got)
	}
	if k := cursorKey(t, c); k != "R\x00zz" {
		t.Errorf("cursor %q", k)
	}
}

// A repository with something to do is never folded, and a filter looks at the folded.
func TestCrossReposAttackFilterFindsFolded(t *testing.T) {
	t.Parallel()
	c := reposModel(t, goingOpts(), 100, 30, regOf("a1", "a2", "a3", "a4", "a5", "a6", "a7"), nil)
	rpress(c, "/", "A", "7")
	if got := joined(t, c); got != "a7" {
		t.Errorf("upper-case filter: %s", got)
	}
	rpress(c, "enter", "enter")
	if c.page != pageRepos || !strings.Contains(c.opening, "a7") {
		t.Errorf("page %v opening %q, want going into a7", c.page, c.opening)
	}
	// owner/name is looked at too.
	c = reposModel(t, reposOpts(), 100, 30, regOf("a1", "a2", "a3", "a4", "a5", "a6", "a7"), nil)
	rpress(c, "/", "a", "c", "m", "e", "/", "a", "5")
	if got := joined(t, c); got != "a5" {
		t.Errorf("owner/name filter: %s", got)
	}
	rpress(c, "z", "z", "z")
	if got := joined(t, c); got != "" {
		t.Errorf("no match: %s", got)
	}
	rpress(c, "enter", "x")
	if c.confirm != nil {
		t.Errorf("x on an empty list asked")
	}
}

// Control characters of a registration's name and of other people's PR titles never
// reach the screen.
func TestCrossReposAttackControlCharacters(t *testing.T) {
	t.Parallel()
	evil := "x\x1b]0;pwned\x07\x1b[2Jy\r‮"
	repos := []app.RegisteredRepo{{Name: "api" + evil, GitHub: "acme/api" + evil}, {Name: "web", GitHub: "acme/web"}}
	c := reposModel(t, reposOpts(), 100, 30, repos, nil)
	c.Update(othersMsg{gen: c.gen, others: readmodel.Others{ReadAt: reposNow, PRs: []readmodel.OtherPR{
		{Repo: repos[1].RepoKey(), Number: 1, Title: termsafe.TextOf("t" + evil), Author: termsafe.TextOf("bob" + evil), Ask: "direct", UpdatedAt: reposNow},
	}}})
	check := func(where string) {
		t.Helper()
		s := crossScreen(c)
		for _, r := range s {
			if r == '\n' {
				continue
			}
			if r < 0x20 || r == 0x7f || (r >= 0x80 && r < 0xa0) || r == 0x202e {
				t.Errorf("%s: control %U in:\n%q", where, r, s)
				return
			}
		}
		if strings.Contains(c.View().Content, "pwned\x07") || strings.Contains(c.View().Content, "\x1b]0;") {
			t.Errorf("%s: raw OSC reached the view", where)
		}
	}
	check("screen 1")
	rpress(c, "esc")
	check("dashboard")
	rpress(c, "R")
	c.toPage(pageAll, "")
	check("summary")
	c.toPage(pageRepo, repos[1].RepoKey())
	check("screen 2")
	rpress(c, "esc", "/", "a", "p", "i")
	check("filtering")
	rpress(c, "enter", "?")
	check("help")
}

// Width 80 and 100: no line wider than the screen, as many lines as the height, with many
// repositories, wide characters and long names.
func TestCrossReposAttackRender(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct{ w, h int }{{80, 24}, {100, 30}, {40, 10}} {
		repos := []app.RegisteredRepo{
			{Name: "とても長いリポジトリの名前とても長いリポジトリの名前", GitHub: "とても長い組織/とても長い名前とても長い名前とても長い名前"},
			{Name: strings.Repeat("n", 80), GitHub: "o/" + strings.Repeat("m", 80)},
		}
		for i := 0; i < 20; i++ {
			repos = append(repos, app.RegisteredRepo{Name: "repo" + string(rune('a'+i)), GitHub: "acme/repo" + string(rune('a'+i))})
		}
		read := map[string]readmodel.CrossRepo{
			repos[0].Name: okRepo(repos[0].Name, userRow(repos[0].Name, "c1")),
		}
		c := reposModel(t, reposOpts(), tc.w, tc.h, repos, read)
		c.Update(othersMsg{gen: c.gen, others: readmodel.Others{ReadAt: reposNow}})
		for _, step := range []string{"", "j", "G", "enter", "?", "x", "esc"} {
			if step != "" {
				rpress(c, step)
			}
			s := crossScreen(c)
			lines := strings.Split(s, "\n")
			if len(lines) != tc.h {
				t.Errorf("%dx%d after %q: %d lines", tc.w, tc.h, step, len(lines))
			}
			for i, l := range lines {
				if w := ansi.StringWidth(l); w > tc.w {
					t.Errorf("%dx%d after %q: line %d is %d wide: %q", tc.w, tc.h, step, i, w, l)
				}
			}
			if c.page != pageRepos {
				break
			}
		}
	}
}

// An empty registration and keys that need a row do not panic or act.
func TestCrossReposAttackEmpty(t *testing.T) {
	t.Parallel()
	c := reposModel(t, reposOpts(), 80, 24, nil, nil)
	rpress(c, "enter", "x", "p", "j", "k", "G", "home", "ctrl+d", "ctrl+u", "ctrl+f", "ctrl+b", "z", "r", "u", "/", "a", "enter", "esc", "?", "esc")
	if c.page != pageRepos || c.opening != "" || c.confirm != nil {
		t.Errorf("page %v opening %q", c.page, c.opening)
	}
	// Back on the dashboard with nothing registered: it says how to register, and its keys
	// act on nothing.
	rpress(c, "esc")
	if c.page != pageDash {
		t.Fatalf("esc: page %v", c.page)
	}
	if s := crossScreen(c); !strings.Contains(s, "R のリポジトリの管理で a を押して登録") {
		t.Errorf("no word on how to register:\n%s", s)
	}
	rpress(c, "enter", "j", "k", "G", "home", "ctrl+d", "ctrl+u", "1", "2", "3", "h", "l", "s", "p", "a", "z", "?", "esc")
	if c.page != pageDash || c.opening != "" || c.inner != nil {
		t.Errorf("page %v opening %q", c.page, c.opening)
	}
}

// Overlays over screen 2 take esc first; screen 2 stays.
func TestCrossReposAttackEscUnderOverlays(t *testing.T) {
	t.Parallel()
	c := reposModel(t, reposOpts(), 100, 30, regOf("api", "web"), nil)
	c.toPage(pageRepo, "api")
	c.confirm = &confirmState{text: "ok? y/n", yes: func() tea.Cmd { return nil }}
	rpress(c, "esc")
	if c.confirm != nil || c.page != pageRepo || c.fRepo != "api" {
		t.Errorf("esc over confirm: confirm %v page %v fRepo %q", c.confirm != nil, c.page, c.fRepo)
	}
	rpress(c, "?")
	rpress(c, "esc")
	if c.help || c.page != pageRepo {
		t.Errorf("esc over help: help %v page %v", c.help, c.page)
	}
	rpress(c, "a")
	if c.ghReg == nil && c.pick == nil {
		t.Skip("the registration screen did not open without a Cross")
	}
	rpress(c, "esc")
	if c.page != pageRepo {
		t.Errorf("esc over the registration: page %v", c.page)
	}
	// The same on screen 1 and on the summary.
	rpress(c, "esc")
	if c.page != pageRepos {
		t.Fatalf("page %v", c.page)
	}
	c.confirm = &confirmState{text: "ok? y/n", yes: func() tea.Cmd { return nil }}
	rpress(c, "esc")
	if c.confirm != nil || c.page != pageRepos {
		t.Errorf("screen 1: confirm %v page %v", c.confirm != nil, c.page)
	}
	c.toPage(pageAll, "")
	c.confirm = &confirmState{text: "ok? y/n", yes: func() tea.Cmd { return nil }}
	rpress(c, "esc")
	if c.confirm != nil || c.page != pageAll {
		t.Errorf("summary: confirm %v page %v", c.confirm != nil, c.page)
	}
	// Screen 1's esc goes to the dashboard only once nothing is over it; the dashboard's
	// help takes esc first and stays on it.
	c.toPage(pageRepos, "")
	rpress(c, "esc")
	if c.page != pageDash {
		t.Fatalf("esc on screen 1: page %v", c.page)
	}
	rpress(c, "?")
	rpress(c, "esc")
	if c.help || c.page != pageDash {
		t.Errorf("esc over the dashboard's help: help %v page %v", c.help, c.page)
	}
	c.toPage(pageRepos, "")
	rpress(c, "/", "a")
	rpress(c, "esc")
	if c.page != pageRepos {
		t.Errorf("esc while typing a filter left screen 1: page %v", c.page)
	}
}

// The summary after r (repository filter) esc: the filter goes first, a second esc leaves.
func TestCrossReposAttackSummaryEscOrder(t *testing.T) {
	t.Parallel()
	c := reposModel(t, reposOpts(), 100, 30, regOf("api", "web"), map[string]readmodel.CrossRepo{
		"api": okRepo("api", xrow("api", "c1", "user")),
		"web": okRepo("web", xrow("web", "c2", "user")),
	})
	c.toPage(pageAll, "")
	rpress(c, "r")
	if c.fRepo == "" {
		t.Fatalf("r did not set a repository filter on this row")
	}
	rpress(c, "esc")
	if c.page != pageAll || c.fRepo != "" {
		t.Errorf("esc with r filter: page %v fRepo %q", c.page, c.fRepo)
	}
	rpress(c, "esc")
	if c.page != pageRepos {
		t.Errorf("page %v", c.page)
	}
}

// Screen 2's repository unregistered while a filter and a confirm are open on it; the
// summary's repository filter on a gone repository is removed.
func TestCrossReposAttackGoneWhileOpen(t *testing.T) {
	t.Parallel()
	c := reposModel(t, reposOpts(), 100, 30, regOf("api", "web"), nil)
	c.toPage(pageRepo, "api")
	rpress(c, "/", "x")
	c.Update(regMsg{gen: c.gen, reg: app.Registration{Repos: regOf("web")}})
	if c.page != pageRepos || c.filtering || c.fRepo != "" {
		t.Errorf("page %v filtering %v fRepo %q", c.page, c.filtering, c.fRepo)
	}
	if got := joined(t, c); got != "web" {
		t.Errorf("rows %s", got)
	}
	// Registered again: its screen 2 starts fresh, not with the old filter.
	c.Update(regMsg{gen: c.gen, reg: app.Registration{Repos: regOf("api", "web")}})
	c.toPage(pageRepo, "api")
	if c.filter != "" {
		t.Errorf("old filter came back: %q", c.filter)
	}
	// The registration gone while the summary is shown with its repository filter.
	c.toPage(pageAll, "")
	c.fRepo = "web"
	c.Update(regMsg{gen: c.gen, reg: app.Registration{Repos: regOf("api")}})
	if c.fRepo != "" {
		t.Errorf("fRepo %q on the summary", c.fRepo)
	}
}

// Started in a repository: a registered one opens the dashboard of it alone at once, with
// no worktree list; ctrl+r on the way does not open one. Unregistered: the dashboard of
// every repository and the worktrees; R is screen 1 and esc from it the dashboard.
func TestCrossReposAttackStartRepo(t *testing.T) {
	t.Parallel()
	opt := reposOpts()
	opt.StartRepo = "api"
	c := NewCross(context.Background(), opt)
	if c.page != pageDash || c.dash.oneRepo() != "api" {
		t.Fatalf("before the registration: page %v dash of %q", c.page, c.dash.oneRepo())
	}
	c.width, c.height = 100, 30
	_ = crossScreen(c) // must render before the registration was read
	c.Update(regMsg{gen: c.gen, reg: app.Registration{Repos: regOf("api", "web")}})
	if c.page != pageDash || c.wtPick != nil || c.dash.oneRepo() != "api" {
		t.Fatalf("page %v wtPick %v dash of %q", c.page, c.wtPick != nil, c.dash.oneRepo())
	}
	rpress(c, "esc", "R")
	if c.page != pageRepos {
		t.Fatalf("R: page %v", c.page)
	}
	rpress(c, "esc", "ctrl+r")
	c.Update(regMsg{gen: c.gen, reg: app.Registration{Repos: regOf("api", "web")}})
	if c.page != pageDash || c.dash.oneRepo() != "api" || c.wtPick != nil {
		t.Errorf("after ctrl+r: page %v dash of %q wtPick %v", c.page, c.dash.oneRepo(), c.wtPick != nil)
	}

	// Not registered, and the registration read fails first: still no crash, the
	// registration read later decides.
	opt.StartRepo = "/x/infra.git"
	c = NewCross(context.Background(), opt)
	c.width, c.height = 100, 30
	c.Update(regMsg{gen: c.gen, err: errors.New("boom")})
	_ = crossScreen(c)
	c.Update(regMsg{gen: c.gen, reg: app.Registration{Repos: regOf("web")}})
	if c.page != pageDash || c.dash.oneRepo() != "" {
		t.Errorf("unregistered start: page %v dash of %q", c.page, c.dash.oneRepo())
	}
	_ = crossScreen(c)
	rpress(c, "esc")
	if c.page != pageDash {
		t.Errorf("esc: page %v", c.page)
	}
}

// Many goroutines driving the model: no race.
func TestCrossReposAttackConcurrent(t *testing.T) {
	t.Parallel()
	c := reposModel(t, reposOpts(), 100, 30, regOf("a1", "a2", "a3", "a4", "a5", "a6", "a7"), nil)
	var wg sync.WaitGroup
	for g := 0; g < 4; g++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := 0; i < 50; i++ {
				c.Update(peekMsg{gen: c.gen, name: "a1", repo: okRepo("a1", userRow("a1", "c"))})
				c.Update(keyMsg("j"))
				c.Update(keyMsg("R"))
				c.Update(keyMsg("esc"))
				_ = c.View()
			}
		}()
	}
	wg.Wait()
}
