package tui

import (
	"context"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/termsafe"
)

// Attack tests of screen 2 (openspec/changes/archive/2026-12-15-cross-repo-first design.md 3 章).

// countCross counts what the view asks of the repositories and of GitHub.
type countCross struct {
	CrossRepos
	n atomic.Int64
}

func (c *countCross) Peek(context.Context, string) readmodel.CrossRepo {
	c.n.Add(1)
	return readmodel.CrossRepo{Status: readmodel.CrossOK}
}
func (c *countCross) Others(context.Context) (readmodel.Others, error) {
	c.n.Add(1)
	return readmodel.Others{}, nil
}
func (c *countCross) OthersTryOrg(context.Context) (readmodel.Others, error) {
	c.n.Add(1)
	return readmodel.Others{}, nil
}
func (c *countCross) Planned(context.Context) (readmodel.StatusPlanned, error) {
	c.n.Add(1)
	return readmodel.StatusPlanned{}, nil
}
func (c *countCross) SyncOwn(context.Context, actor.Actor, bool) (readmodel.CrossSync, error) {
	c.n.Add(1)
	return readmodel.CrossSync{}, nil
}
func (c *countCross) SyncNotes() []readmodel.CrossSyncNote { return nil }
func (c *countCross) SyncProgress() (int, int)             { return 0, 0 }

// Going to screen 2 and moving about it asks nothing of the repositories or GitHub.
func TestCrossRepoAttackNoExtraQueries(t *testing.T) {
	t.Parallel()
	cc := &countCross{}
	opt := reposOpts()
	opt.Cross = cc
	c := reposModel(t, opt, 100, 30, regOf("api", "web"), map[string]readmodel.CrossRepo{
		"api": okRepo("api", xrow("api", "c1", "user"), xrow("api", "c2", "user")),
	})
	c.Update(othersMsg{others: readmodel.Others{ReadAt: reposNow, PRs: []readmodel.OtherPR{otherPR("api", 41, "Fix parser", "direct")}}})
	toRow(t, c, "R\x00api")
	press2(c, "enter")
	if c.page != pageRepo {
		t.Fatalf("enter on screen 1: page %v", c.page)
	}
	press2(c, "j", "k", "G", "g"[:0]+"j", "z", "Z", "z", "/", "x", "esc", "esc"[:0]+"?", "q", "r", "a", "P")
	if c.page != pageRepo {
		t.Fatalf("page %v", c.page)
	}
	press2(c, "esc")
	if c.page != pageRepos {
		t.Fatalf("esc: page %v", c.page)
	}
	if n := cc.n.Load(); n != 0 {
		t.Errorf("%d queries from moving about screen 2 and back", n)
	}
}

// Under a filter the headings count this repository's rows only: "n / all of its own".
func TestCrossRepoAttackFilterCountsOwnRepoOnly(t *testing.T) {
	t.Parallel()
	c := screen2(t, reposOpts(), 100, 30, map[string]readmodel.CrossRepo{
		"api": okRepo("api", xrow("api", "c1", "user"), xrow("api", "c2", "user")),
		"web": okRepo("web", xrow("web", "c3", "user"), xrow("web", "c4", "user"), xrow("web", "c5", "user")),
	})
	press2(c, "/", "c", "1", "enter")
	s := crossScreen(c)
	if !strings.Contains(s, "自分の変更 1 / 2") {
		t.Errorf("heading counts:\n%s", s)
	}
	for _, bad := range []string{"/ 5", "/ 3", "feat/c2", "feat/c3"} {
		if strings.Contains(s, bad) {
			t.Errorf("%q:\n%s", bad, s)
		}
	}
	// A text that matches nothing here but matches the other repository: nothing shown,
	// not the other repository's rows.
	press2(c, "esc", "/", "c", "4", "enter")
	s = crossScreen(c)
	if strings.Contains(s, "feat/c4") || strings.Contains(s, "自分の変更") {
		t.Errorf("other repository's text:\n%s", s)
	}
	if !strings.Contains(s, "一致") && !strings.Contains(s, "ありません") && !strings.Contains(s, "なし") {
		t.Errorf("no word that nothing matched:\n%s", s)
	}
}

// The author's filters leave out the rows under review GitHub's list does not have (their
// author is not known); /@login too.
func TestCrossRepoAttackTheirsAuthorFilters(t *testing.T) {
	t.Parallel()
	api := okRepo("api")
	api.TheirsOpen = []readmodel.TheirsRow{{Number: 29, ChangeID: "ch_theirs29", Title: termsafe.TextOf("Old refactor"), Turn: "user"}}
	c := screen2(t, reposOpts(), 100, 30, map[string]readmodel.CrossRepo{"api": api})
	if !hasRow(c, "t\x00api\x0029") {
		t.Fatalf("no row:\n%s", crossScreen(c))
	}
	press2(c, "/", "@", "b", "o", "b", "enter")
	if hasRow(c, "t\x00") {
		t.Errorf("/@bob shows the row:\n%s", crossScreen(c))
	}
	press2(c, "esc")
	if !hasRow(c, "t\x00api\x0029") {
		t.Errorf("esc did not bring it back:\n%s", crossScreen(c))
	}
	c.fAuthor = readmodel.AuthorMe
	c.refilter()
	if hasRow(c, "t\x00") {
		t.Errorf("author me shows another's row:\n%s", crossScreen(c))
	}
}

// A title with control characters and a newline is one safe line.
func TestCrossRepoAttackTheirsTitleControl(t *testing.T) {
	t.Parallel()
	api := okRepo("api")
	api.TheirsOpen = []readmodel.TheirsRow{{Number: 29, ChangeID: "ch_theirs29",
		Title: termsafe.TextOf("evil\x1b]0;pwn\x07\x1b[2J\nsecond\rline"), Turn: "user"}}
	for _, w := range []int{80, 100} {
		c := screen2(t, reposOpts(), w, 24, map[string]readmodel.CrossRepo{"api": api})
		raw := c.View().Content
		if strings.Contains(raw, "\x07") || strings.Contains(raw, "\x1b]") || strings.Contains(raw, "\x1b[2J") || strings.Contains(raw, "\r") {
			t.Errorf("w %d: control sequence kept: %q", w, raw)
		}
		n := 0
		for _, l := range strings.Split(ansi.Strip(raw), "\n") {
			if strings.Contains(l, "#29") {
				n++
			}
		}
		if n != 1 {
			t.Errorf("w %d: %d lines for the row:\n%s", w, n, ansi.Strip(raw))
		}
	}
}

// TeamMore and a repository with no entry in ReadRepos, and one with: the words.
func TestCrossRepoAttackTheirsReadWords(t *testing.T) {
	t.Parallel()
	api := okRepo("api")
	api.TheirsOpen = []readmodel.TheirsRow{{Number: 29, ChangeID: "ch_theirs29", Title: termsafe.TextOf("Old"), Turn: "user"}}
	c := screen2(t, reposOpts(), 100, 30, map[string]readmodel.CrossRepo{"api": api})
	c.Update(othersMsg{others: readmodel.Others{ReadAt: reposNow, TeamMore: 1}})
	if s := crossScreen(c); !strings.Contains(s, "(GitHub を読めていません)") || strings.Contains(s, "一覧にありません") {
		t.Errorf("TeamMore:\n%s", s)
	}
	c.Update(othersMsg{others: readmodel.Others{ReadAt: reposNow, ReadRepos: map[string]bool{"acme/api": true}}})
	if s := crossScreen(c); !strings.Contains(s, "(GitHub の一覧にありません)") {
		t.Errorf("read:\n%s", s)
	}
	// Another repository's note does not make this one unread.
	c.Update(othersMsg{others: readmodel.Others{ReadAt: reposNow, Notes: []readmodel.RepoNote{{Repo: "web", Kind: readmodel.NoteUnreadable, Text: "x"}}}})
	if s := crossScreen(c); !strings.Contains(s, "(GitHub の一覧にありません)") {
		t.Errorf("web's note:\n%s", s)
	}
}

// Under review, not in GitHub's list, in a bare repository: the worktree is chosen.
func TestCrossRepoAttackBareTheirsRow(t *testing.T) {
	t.Parallel()
	opt := reposOpts()
	asked := 0
	opt.Worktrees = func(context.Context, string) (readmodel.RepoWorktrees, error) {
		asked++
		return readmodel.RepoWorktrees{Name: "api", Store: readmodel.CrossRepo{Status: readmodel.CrossOK}, Rows: []readmodel.WorktreeRow{
			{Dir: "a", Branch: "a", Open: "a"}, {Dir: "b", Branch: "b", Open: "b"}}}, nil
	}
	log := &enterLog{}
	opt.Enter = log.enter
	api := okRepo("api")
	api.Bare, api.Worktrees = true, 2
	api.TheirsOpen = []readmodel.TheirsRow{{Number: 29, ChangeID: "ch_theirs29", Title: termsafe.TextOf("Old"), Turn: "user"}}
	c := screen2(t, opt, 100, 30, map[string]readmodel.CrossRepo{"api": api})
	toRow(t, c, "t\x00api\x0029")
	press2(c, "enter")
	if c.wtPick == nil || asked != 1 || len(log.got()) != 0 {
		t.Fatalf("wtPick %v asked %d entered %v", c.wtPick != nil, asked, log.got())
	}
	press2(c, "esc")
	if c.wtPick != nil || c.page != pageRepo {
		t.Errorf("esc: wtPick %v page %v", c.wtPick != nil, c.page)
	}
}

// The registration gone while a bare repository's worktrees are being chosen: esc does not
// go back to a screen 2 of a repository no longer there.
func TestCrossRepoAttackGoneWhileChoosingWorktree(t *testing.T) {
	t.Parallel()
	opt := reposOpts()
	opt.Worktrees = func(context.Context, string) (readmodel.RepoWorktrees, error) {
		return readmodel.RepoWorktrees{Name: "api", Store: readmodel.CrossRepo{Status: readmodel.CrossOK}, Rows: []readmodel.WorktreeRow{
			{Dir: "a", Branch: "a", Open: "a"}, {Dir: "b", Branch: "b", Open: "b"}}}, nil
	}
	api := okRepo("api")
	api.Bare, api.Worktrees = true, 2
	c := screen2(t, opt, 100, 30, map[string]readmodel.CrossRepo{"api": api})
	toRow(t, c, "A\x00api")
	press2(c, "enter")
	if c.wtPick == nil {
		t.Fatal("no worktree screen")
	}
	c.Update(regMsg{gen: c.gen, reg: app.Registration{Repos: regOf("web")}})
	press2(c, "esc")
	if c.page == pageRepo && c.pageKey == "api" {
		t.Errorf("back on a screen 2 of an unregistered repository:\n%s", crossScreen(c))
	}
	_ = crossScreen(c) // draws
}

// The registration gone while a filter and a confirmation are on screen 2.
func TestCrossRepoAttackGoneWithFilterAndConfirm(t *testing.T) {
	t.Parallel()
	c := screen2(t, reposOpts(), 100, 30, map[string]readmodel.CrossRepo{
		"api": okRepo("api", xrow("api", "c1", "user")),
	})
	press2(c, "/", "c", "1", "enter")
	press2(c, "x")
	if c.confirm == nil {
		t.Fatal("no confirmation")
	}
	c.Update(regMsg{gen: c.gen, reg: app.Registration{Repos: regOf("web")}})
	if c.page != pageRepos || c.fRepo != "" || !strings.Contains(c.status, "api の登録がなくなった") {
		t.Errorf("page %v fRepo %q status %q", c.page, c.fRepo, c.status)
	}
	if s := crossScreen(c); !strings.Contains(s, "web") {
		t.Errorf("screen 1:\n%s", s)
	}
	// Registered again later: screen 1 stays, and screen 2 of it starts clean.
	c.Update(regMsg{gen: c.gen, reg: app.Registration{Repos: regOf("api", "web")}})
	if c.page != pageRepos {
		t.Errorf("registered again: page %v", c.page)
	}
}

// Esc while typing the filter only ends the typing; on a state row the cursor stays.
func TestCrossRepoAttackEscWhileTyping(t *testing.T) {
	t.Parallel()
	opt := reposOpts()
	opt.Cross = &countCross{}
	c := screen2(t, opt, 100, 30, nil)
	press2(c, "/", "x", "esc")
	if c.page != pageRepo || c.filtering {
		t.Errorf("page %v filtering %v", c.page, c.filtering)
	}
	press2(c, "g")
	if c.page != pageRepo {
		t.Errorf("g: page %v", c.page)
	}
}

// Z folds and opens all of screen 2's sections without touching the summary's.
func TestCrossRepoAttackFoldAllApart(t *testing.T) {
	t.Parallel()
	c := screen2(t, reposOpts(), 100, 30, map[string]readmodel.CrossRepo{
		"api": okRepo("api", xrow("api", "c1", "user")),
	})
	press2(c, "Z")
	if len(c.folded) != len(foldedAtFirst()) {
		t.Errorf("the summary's folds changed: %v", c.folded)
	}
	if s := crossScreen(c); strings.Contains(s, "feat/c1") {
		t.Errorf("not folded:\n%s", s)
	}
	press2(c, "Z")
	if s := crossScreen(c); !strings.Contains(s, "feat/c1") {
		t.Errorf("not opened:\n%s", s)
	}
}

// Enter on the state row while the repository is still being read says so, and does
// nothing else.
func TestCrossRepoAttackStateRowWhileReading(t *testing.T) {
	t.Parallel()
	log := &enterLog{}
	opt := reposOpts()
	opt.Enter = log.enter
	c := screen2(t, opt, 100, 30, nil)
	delete(c.repos, "api")
	toRow(t, c, "S\x00api")
	press2(c, "enter")
	if len(log.got()) != 0 || c.confirm != nil || c.status == "" {
		t.Errorf("entered %v confirm %v status %q", log.got(), c.confirm != nil, c.status)
	}
}

// No way to make the store: enter on "no data" says what to do, makes nothing.
func TestCrossRepoAttackNoDataWithoutCreate(t *testing.T) {
	t.Parallel()
	c := screen2(t, reposOpts(), 100, 30, map[string]readmodel.CrossRepo{"api": {Name: "api", Status: readmodel.CrossNoData}})
	press2(c, "enter")
	if c.confirm != nil || !strings.Contains(c.status, "yugao review start") {
		t.Errorf("confirm %v status %q", c.confirm != nil, c.status)
	}
}

// At width 80 and 24 lines every line fits, the heading and the key line stay, and a wide
// title does not push a row out.
func TestCrossRepoAttackFits(t *testing.T) {
	t.Parallel()
	api := okRepo("api")
	for i := 1; i <= 30; i++ {
		api.Rows = append(api.Rows, xrow("api", "c"+itoa(i), "user"))
	}
	api.TheirsOpen = []readmodel.TheirsRow{{Number: 29, ChangeID: "ch_theirs29",
		Title: termsafe.TextOf(strings.Repeat("日本語のとても長い題 ", 12)), Turn: "user"}}
	api.TheirsFetch = map[int]bool{29: true}
	api.TheirsAwaiting = map[int]int{29: 2}
	api.More = 120
	for _, sz := range [][2]int{{80, 24}, {100, 30}, {40, 12}} {
		c := screen2(t, reposOpts(), sz[0], sz[1], map[string]readmodel.CrossRepo{"api": api})
		for _, k := range []string{"G", "k", "g"[:0] + "j"} {
			press2(c, k)
			lines := strings.Split(crossScreen(c), "\n")
			if len(lines) > sz[1] {
				t.Errorf("%dx%d after %s: %d lines", sz[0], sz[1], k, len(lines))
			}
			for _, l := range lines {
				if w := ansi.StringWidth(l); w > sz[0] {
					t.Errorf("%dx%d: a line of %d columns: %q", sz[0], sz[1], w, l)
				}
			}
		}
		if s := crossScreen(c); !strings.Contains(s, "すべての変更") {
			t.Errorf("%dx%d: cursor on the last row but it is not shown:\n%s", sz[0], sz[1], s)
		}
	}
}
