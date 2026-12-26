package tui

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/termsafe"
)

// newCrossAll is the view on R's screen 1, whose rows and notes the tests of the
// registration, its notes and the ways in read (the summary they started on once is gone,
// tui-redesign stage 12).
func newCrossAll(ctx context.Context, opt CrossOptions) *CrossModel {
	c := NewCross(ctx, opt)
	c.page = pageRepos
	return c
}

var reposNow = time.Date(2026, 12, 15, 0, 0, 0, 0, time.UTC)

// reposOpts are the options of a view whose timers never fire and that reads nothing by
// itself: the tests give it what it would read.
func reposOpts() CrossOptions {
	return CrossOptions{Now: func() time.Time { return reposNow }, Auto: -1, Poll: -1, PlannedPoll: -1}
}

// reposModel is screen 1 (R's management of the repositories) of repos (name:
// owner/name), each read as given, at w x h.
func reposModel(t *testing.T, opt CrossOptions, w, h int, repos []app.RegisteredRepo, read map[string]readmodel.CrossRepo) *CrossModel {
	t.Helper()
	return readModel(t, opt, w, h, repos, read, true)
}

// startModel is the view as it opens (the dashboard) on repos, each read as given.
func startModel(t *testing.T, opt CrossOptions, w, h int, repos []app.RegisteredRepo, read map[string]readmodel.CrossRepo) *CrossModel {
	t.Helper()
	return readModel(t, opt, w, h, repos, read, false)
}

// readModel is the view on repos, each read as given, on screen 1 from the start (onRepos)
// or on the dashboard it opens on.
func readModel(t *testing.T, opt CrossOptions, w, h int, repos []app.RegisteredRepo, read map[string]readmodel.CrossRepo, onRepos bool) *CrossModel {
	t.Helper()
	c := NewCross(context.Background(), opt)
	if onRepos {
		c.toPage(pageRepos)
	}
	c.width, c.height = w, h
	giveView(c, regRead{reg: app.Registration{Repos: repos}})
	for _, r := range repos {
		cr, ok := read[r.Name]
		if !ok {
			cr = readmodel.CrossRepo{Name: r.Name, Status: readmodel.CrossOK, ReadAt: reposNow}
		}
		givePeek(c, peekOf{name: r.RepoKey(), repo: cr})
	}
	return c
}

func regOf(names ...string) []app.RegisteredRepo {
	var out []app.RegisteredRepo
	for _, n := range names {
		out = append(out, app.RegisteredRepo{Name: n, GitHub: "acme/" + n})
	}
	return out
}

func okRepo(name string, rows ...readmodel.CrossRow) readmodel.CrossRepo {
	return readmodel.CrossRepo{Name: name, Status: readmodel.CrossOK, ReadAt: reposNow, Rows: rows}
}

func xrow(repo, id, turn string) readmodel.CrossRow {
	return readmodel.CrossRow{Repo: repo, ChangeID: id, Head: termsafe.TextOf("feat/" + id), Base: "main", Turn: turn, State: "open", Updated: reposNow}
}

// rowOrder is the repositories of screen 1's rows, top to bottom.
func rowOrder(t *testing.T, c *CrossModel) []string {
	t.Helper()
	items, _ := c.layout(max(c.width, 20))
	var out []string
	for _, it := range items {
		if it.kind == itemRepo {
			out = append(out, it.repo)
		}
	}
	return out
}

func rpress(c *CrossModel, keys ...string) {
	for _, k := range keys {
		c.Update(keyMsg(k))
	}
}

func TestCrossReposOpensOnScreen1InOrder(t *testing.T) {
	t.Parallel()
	failed := xrow("api", "c1", "user")
	failed.Mark = readmodel.MarkFailed
	failed.Approval = "publish_pr"
	user := xrow("web", "c2", "user")
	user.Mark = readmodel.MarkUser
	agent := xrow("cli", "c3", "agent")
	agent.Mark = readmodel.MarkAgent
	c := reposModel(t, reposOpts(), 100, 30, regOf("docs", "cli", "web", "api", "zz", "old"), map[string]readmodel.CrossRepo{
		"api": okRepo("api", failed),
		"web": okRepo("web", user),
		"cli": okRepo("cli", agent),
		"old": {Name: "old", Status: readmodel.CrossNoData, Reason: "データなし", ReadAt: reposNow},
	})
	if c.page != pageRepos {
		t.Fatalf("page = %v, want screen 1", c.page)
	}
	got := strings.Join(rowOrder(t, c), ",")
	if want := "api,web,cli,old,docs,zz"; got != want {
		t.Errorf("order = %s, want %s", got, want)
	}
	s := crossScreen(c)
	for _, want := range []string{"リポジトリの管理 (登録 6)", "あなたの番 1", "✗ 失敗 1", "● 1", "◆ 1", "データなし", "変更なし", "acme/api", "enter 開く  / 名前で絞る"} {
		if !strings.Contains(s, want) {
			t.Errorf("no %q:\n%s", want, s)
		}
	}
	if k := cursorKey(t, c); k != "R\x00api" {
		t.Errorf("first cursor = %q", k)
	}
}

// The readings every 2 seconds change the counts only; ctrl+r sorts again, the cursor
// staying on its repository.
func TestCrossReposSortOnlyWhenAsked(t *testing.T) {
	t.Parallel()
	c := reposModel(t, reposOpts(), 100, 30, regOf("api", "web", "zz"), nil)
	if c.sortPending {
		t.Fatal("still waiting to sort after every store was read")
	}
	rpress(c, "j") // on web
	if k := cursorKey(t, c); k != "R\x00web" {
		t.Fatalf("cursor = %q", k)
	}
	u := xrow("zz", "c1", "user")
	u.Mark = readmodel.MarkUser
	givePeek(c, peekOf{name: "zz", repo: okRepo("zz", u)})
	if got := strings.Join(rowOrder(t, c), ","); got != "api,web,zz" {
		t.Errorf("a reading moved the rows: %s", got)
	}
	if !strings.Contains(crossScreen(c), "● 1") {
		t.Errorf("the count did not change:\n%s", crossScreen(c))
	}
	rpress(c, "ctrl+r")
	if got := strings.Join(rowOrder(t, c), ","); got != "api,web,zz" {
		t.Errorf("ctrl+r sorted before reading again: %s", got)
	}
	giveView(c, regRead{reg: app.Registration{Repos: regOf("api", "web", "zz")}})
	for _, n := range []string{"api", "web"} {
		givePeek(c, peekOf{name: n, repo: okRepo(n)})
	}
	if got := strings.Join(rowOrder(t, c), ","); got != "api,web,zz" {
		t.Errorf("sorted before every store was read again: %s", got)
	}
	givePeek(c, peekOf{name: "zz", repo: okRepo("zz", u)})
	if got := strings.Join(rowOrder(t, c), ","); got != "zz,api,web" {
		t.Errorf("ctrl+r did not sort: %s", got)
	}
	if k := cursorKey(t, c); k != "R\x00web" {
		t.Errorf("cursor left its repository: %q", k)
	}
}

// R's management of the repositories (tui-redesign stage 7b): v no longer opens the
// summary, esc goes back to the dashboard and R there comes back with the cursor where it
// was; enter goes into the row's repository (no screen 2).
func TestCrossReposEnterVAndEsc(t *testing.T) {
	t.Parallel()
	opt := reposOpts()
	opt.Enter = func(context.Context, string, bool, int) (Options, func() error, error) {
		return Options{}, nil, context.Canceled
	}
	c := reposModel(t, opt, 100, 30, regOf("api", "web"), map[string]readmodel.CrossRepo{
		"api": okRepo("api", xrow("api", "c1", "user")),
		"web": okRepo("web", xrow("web", "c2", "user")),
	})
	rpress(c, "j")
	want := cursorKey(t, c)
	rpress(c, "v")
	if c.page != pageRepos {
		t.Fatalf("v: page %v (the summary is gone)", c.page)
	}
	rpress(c, "esc")
	if c.page != pageDash {
		t.Fatalf("esc: page %v, want the dashboard", c.page)
	}
	rpress(c, "R")
	if c.page != pageRepos {
		t.Fatalf("R: page %v", c.page)
	}
	if k := cursorKey(t, c); k != want {
		t.Errorf("cursor %q, want %q", k, want)
	}
	rpress(c, "enter")
	if c.page != pageRepos || !strings.Contains(c.way.line, want[2:]) {
		t.Errorf("enter: page %v opening %q, want going into %s", c.page, c.way.line, want[2:])
	}
}

func TestCrossReposUnregisterAsks(t *testing.T) {
	t.Parallel()
	c := reposModel(t, reposOpts(), 100, 30, regOf("api", "web"), nil)
	rpress(c, "j", "x")
	if c.confirm == nil || !strings.Contains(c.confirm.text, "web の登録を外しますか") {
		t.Fatalf("x: %+v", c.confirm)
	}
}

// GitHub unreadable: the reason on the right of the heading and no count of asks; a
// repository whose pull requests could not be read: 依頼 ?, told apart from 0.
func TestCrossReposGitHubUnknown(t *testing.T) {
	t.Parallel()
	c := reposModel(t, reposOpts(), 100, 30, regOf("api", "web"), nil)
	giveView(c, othersRead{err: errors.New("401 Bad credentials")})
	s := crossScreen(c)
	head := strings.SplitN(s, "\n", 2)[0]
	if !strings.Contains(head, "GitHub から読めません: 401") {
		t.Errorf("heading %q", head)
	}
	if strings.Contains(s, "依頼") {
		t.Errorf("asks shown without GitHub:\n%s", s)
	}
	giveView(c, othersRead{others: readmodel.Others{ReadAt: reposNow,
		PRs:   []readmodel.OtherPR{{Repo: "web", Number: 1, Title: "t", Author: "bob", Ask: "direct", UpdatedAt: reposNow}},
		Notes: []readmodel.RepoNote{{Repo: "api", Kind: readmodel.NoteUnreadable, Text: "x"}}}})
	s = crossScreen(c)
	for _, want := range []string{"依頼 ?", "依頼 1 (あなた 1)"} {
		if !strings.Contains(s, want) {
			t.Errorf("no %q:\n%s", want, s)
		}
	}
	if head := strings.SplitN(s, "\n", 2)[0]; !strings.Contains(head, "依頼 1") || strings.Contains(head, "読めません") {
		t.Errorf("heading %q", head)
	}
}

// While g's reading runs, the readings of the stores do not move the rows; they are
// sorted once it ended.
func TestCrossReposGSortsOnceItEnded(t *testing.T) {
	t.Parallel()
	c := reposModel(t, reposOpts(), 100, 30, regOf("api", "web", "zz"), nil)
	// As g leaves it: GitHub and the sync being read.
	c.sortPending, c.othBusy, c.syncBusy = true, true, true
	u := xrow("zz", "c1", "user")
	u.Mark = readmodel.MarkUser
	givePeek(c, peekOf{name: "zz", repo: okRepo("zz", u)})
	if got := strings.Join(rowOrder(t, c), ","); got != "api,web,zz" {
		t.Errorf("a store's reading moved the rows during g: %s", got)
	}
	giveView(c, othersRead{others: readmodel.Others{ReadAt: reposNow}, manual: true})
	if got := strings.Join(rowOrder(t, c), ","); got != "api,web,zz" {
		t.Errorf("sorted before the sync ended: %s", got)
	}
	giveView(c, ownSynced{manual: true})
	if got := strings.Join(rowOrder(t, c), ","); got != "zz,api,web" {
		t.Errorf("not sorted after g ended: %s", got)
	}
}

// GitHub read once and then not: the reason on the heading, the old asks gone.
func TestCrossReposGitHubFailsAfterRead(t *testing.T) {
	t.Parallel()
	c := reposModel(t, reposOpts(), 100, 30, regOf("api"), nil)
	giveView(c, othersRead{others: readmodel.Others{ReadAt: reposNow,
		PRs: []readmodel.OtherPR{{Repo: "api", Number: 1, Title: "t", Author: "bob", Ask: "direct", UpdatedAt: reposNow}}}})
	if !strings.Contains(crossScreen(c), "依頼 1 (あなた 1)") {
		t.Fatalf("no asks:\n%s", crossScreen(c))
	}
	giveView(c, othersRead{err: errors.New("401 Bad credentials")})
	s := crossScreen(c)
	if head := strings.SplitN(s, "\n", 2)[0]; !strings.Contains(head, "GitHub から読めません: 401") || strings.Contains(head, "依頼") {
		t.Errorf("heading %q", head)
	}
	if strings.Contains(s, "依頼 1") {
		t.Errorf("old asks still shown:\n%s", s)
	}
}

func TestCrossReposNoneRegistered(t *testing.T) {
	t.Parallel()
	c := reposModel(t, reposOpts(), 80, 24, nil, nil)
	s := crossScreen(c)
	if !strings.Contains(s, "まだ登録したリポジトリがありません") || !strings.Contains(s, "a 登録") {
		t.Errorf("no registration:\n%s", s)
	}
}

// Width 80 drops the owner/name column of the rows of 1 line; 100 shows it. A row of 2
// lines has it on its second line (#206).
func TestCrossReposWidth(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		w, h int
		gh   bool
	}{{80, 10, false}, {100, 10, true}, {80, 24, true}, {100, 30, true}} {
		c := reposModel(t, reposOpts(), tc.w, tc.h, regOf("api"), nil)
		s := crossScreen(c)
		if got := strings.Contains(s, "acme/api"); got != tc.gh {
			t.Errorf("width %d: owner/name shown %v:\n%s", tc.w, got, s)
		}
		for i, l := range strings.Split(s, "\n") {
			if n := len([]rune(l)); n > tc.w*2 {
				t.Errorf("width %d: line %d too long", tc.w, i)
			}
		}
		if n := strings.Count(s, "\n") + 1; n != tc.h {
			t.Errorf("width %d: %d lines", tc.w, n)
		}
	}
}

// More than 5 repositories with nothing to do: the first 3 and a line; enter on it shows
// them; / looks at the folded too.
func TestCrossReposFold(t *testing.T) {
	t.Parallel()
	names := []string{"a1", "a2", "a3", "a4", "a5", "a6", "a7"}
	c := reposModel(t, reposOpts(), 100, 30, regOf(names...), nil)
	if got := strings.Join(rowOrder(t, c), ","); got != "a1,a2,a3" {
		t.Errorf("folded rows: %s", got)
	}
	if !strings.Contains(crossScreen(c), "… (4 件は、やることがありません)") {
		t.Errorf("no fold line:\n%s", crossScreen(c))
	}
	rpress(c, "/", "a", "6", "enter")
	if got := strings.Join(rowOrder(t, c), ","); got != "a6" {
		t.Errorf("/ a6: %s", got)
	}
	rpress(c, "esc")
	rpress(c, "G", "enter")
	if got := len(rowOrder(t, c)); got != 7 {
		t.Errorf("unfolded: %d rows", got)
	}
}

// Started in a registered bare repository: the dashboard of it alone, no worktree to
// choose first; esc keeps it. Not registered: every repository's dashboard, its worktrees
// offered as before.
func TestCrossReposStartRepo(t *testing.T) {
	t.Parallel()
	opt := reposOpts()
	opt.StartRepo = "infra"
	c := startModel(t, opt, 100, 30, regOf("api", "infra"), map[string]readmodel.CrossRepo{
		"infra": {Name: "infra", Status: readmodel.CrossOK, ReadAt: reposNow, Bare: true, Worktrees: 2},
	})
	if c.page != pageDash || c.dash.oneRepo() != "infra" || c.wtPick != nil {
		t.Fatalf("page %v dash of %q wtPick %v", c.page, c.dash.oneRepo(), c.wtPick != nil)
	}
	rpress(c, "esc")
	if c.page != pageDash || c.dash.oneRepo() != "infra" {
		t.Errorf("esc: page %v dash of %q", c.page, c.dash.oneRepo())
	}

	opt.StartRepo = "/somewhere/infra.git"
	c = startModel(t, opt, 100, 30, regOf("api"), nil)
	if c.page != pageDash || c.dash.oneRepo() != "" {
		t.Errorf("unregistered start: page %v dash of %q", c.page, c.dash.oneRepo())
	}
}

// The registration of the dashboard's one repository gone: every repository's, and why.
func TestCrossReposScreen2Gone(t *testing.T) {
	t.Parallel()
	opt := reposOpts()
	opt.StartRepo = "api"
	c := startModel(t, opt, 100, 30, regOf("api", "web"), nil)
	if !c.onDashOf("api") {
		t.Fatal("not on the dashboard of api")
	}
	giveView(c, regRead{reg: app.Registration{Repos: regOf("web")}})
	if c.page != pageDash || c.dash.oneRepo() != "" || !strings.Contains(c.status, "api の登録がなくなった") {
		t.Errorf("page %v dash of %q status %q", c.page, c.dash.oneRepo(), c.status)
	}
}

// The first cursor is on the first repository of the launched folder's owner.
func TestCrossReposStartCursorOwner(t *testing.T) {
	t.Parallel()
	opt := reposOpts()
	opt.Folder = "/home/u/ghq/github.com/beta"
	repos := []app.RegisteredRepo{{Name: "a", GitHub: "acme/a"}, {Name: "b", GitHub: "beta/b"}}
	c := reposModel(t, opt, 100, 30, repos, nil)
	if k := cursorKey(t, c); k != "R\x00b" {
		t.Errorf("cursor %q", k)
	}
}
