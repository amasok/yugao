package tui

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/termsafe"
)

// Screen 2, one repository's pull requests and changes (openspec/changes/archive/2026-12-15-cross-repo-first
// design.md 3 章).

// enterLog records what the view asked to go into; going in fails, so the view stays.
type enterLog struct {
	mu    sync.Mutex
	calls []string // "name change migrate"
}

func (l *enterLog) enter(_ context.Context, name string, migrate bool, _ int) (Options, func() error, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	m := ""
	if migrate {
		m = " migrate"
	}
	l.calls = append(l.calls, name+m)
	return Options{}, nil, errors.New("not in the test")
}

func (l *enterLog) got() []string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return append([]string(nil), l.calls...)
}

// runAll runs cmd and gives the view what it brings back, a batch's each (one level of
// batches deep is enough here: no timers fire in these views).
func runAll(c *CrossModel, cmd tea.Cmd) {
	if cmd == nil {
		return
	}
	msg := cmd()
	if b, ok := msg.(tea.BatchMsg); ok {
		for _, x := range b {
			runAll(c, x)
		}
		return
	}
	if msg == nil {
		return
	}
	_, next := c.Update(msg)
	if _, ok := msg.(enteredMsg); ok {
		return // what a failed way in reads again is not followed
	}
	runAll(c, next)
}

// press2 presses keys, running what each brings back.
func press2(c *CrossModel, keys ...string) {
	for _, k := range keys {
		_, cmd := c.Update(keyMsg(k))
		runAll(c, cmd)
	}
}

// toRow puts the cursor on the row whose key starts with prefix.
func toRow(t *testing.T, c *CrossModel, prefix string) {
	t.Helper()
	items, _ := c.layout(max(c.width, 20))
	for i, it := range items {
		if strings.HasPrefix(it.key(), prefix) {
			c.cursor, c.selKey, c.picked = i, it.key(), true
			return
		}
	}
	t.Fatalf("no row %q in:\n%s", prefix, crossScreen(c))
}

// hasRow reports whether a row's key starts with prefix.
func hasRow(c *CrossModel, prefix string) bool {
	items, _ := c.layout(max(c.width, 20))
	for _, it := range items {
		if strings.HasPrefix(it.key(), prefix) {
			return true
		}
	}
	return false
}

func otherPR(repo string, n int, title, ask string) readmodel.OtherPR {
	return readmodel.OtherPR{Repo: repo, Number: n, Title: termsafe.TextOf(title), Author: "bob", Ask: ask, UpdatedAt: reposNow}
}

// screen2 is screen 2 of api, of api and web registered, as given.
func screen2(t *testing.T, opt CrossOptions, w, h int, read map[string]readmodel.CrossRepo) *CrossModel {
	t.Helper()
	c := reposModel(t, opt, w, h, regOf("api", "web"), read)
	c.toPage(pageRepo, "api")
	return c
}

func TestCrossRepoSections(t *testing.T) {
	t.Parallel()
	mine := xrow("api", "c1", "user")
	mine.Mark = readmodel.MarkUser
	api := okRepo("api", mine)
	api.More = 3
	c := screen2(t, reposOpts(), 100, 30, map[string]readmodel.CrossRepo{
		"api": api,
		"web": okRepo("web", xrow("web", "c2", "user")),
	})
	c.Update(othersMsg{others: readmodel.Others{ReadAt: reposNow, PRs: []readmodel.OtherPR{
		otherPR("api", 41, "Fix parser", "direct"), otherPR("web", 50, "Web thing", "direct")}}})
	s := crossScreen(c)
	head := strings.SplitN(s, "\n", 2)[0]
	for _, want := range []string{"yugao › api (acme/api)", "あなたの番 1", "依頼 1", "GitHub たった今"} {
		if !strings.Contains(head, want) {
			t.Errorf("heading %q: no %q", head, want)
		}
	}
	for _, want := range []string{"▾ 自分の変更 1", "feat/c1", "#41", "Fix parser", "すべての変更 (閉じたものも・N・O) を開く", "ほか 3 件", "x 登録を外す  esc リポジトリ"} {
		if !strings.Contains(s, want) {
			t.Errorf("no %q:\n%s", want, s)
		}
	}
	for _, bad := range []string{"feat/c2", "#50", "リポジトリの状態", "絞り込み:", "ほか 3 件 (enter"} {
		if strings.Contains(s, bad) {
			t.Errorf("%q on screen 2:\n%s", bad, s)
		}
	}
	// No column of the names: the change's line starts with its mark.
	for _, l := range strings.Split(s, "\n") {
		if strings.Contains(l, "feat/c1") && !strings.HasPrefix(strings.TrimLeft(l, " ▶"), "● あなたの番") {
			t.Errorf("change line %q", l)
		}
	}
	// The cursor starts on the first change; the last row is the list's.
	if k := cursorKey(t, c); k != "c\x00api\x00c1" {
		t.Errorf("first cursor %q", k)
	}
	press2(c, "G")
	if k := cursorKey(t, c); k != "A\x00api" {
		t.Errorf("G: cursor %q", k)
	}
	// At width 80 too.
	c.width, c.height = 80, 24
	if s := crossScreen(c); !strings.Contains(s, "すべての変更") || strings.Contains(s, "feat/c2") {
		t.Errorf("width 80:\n%s", s)
	}
}

// Other people's pull requests under review that GitHub's list does not have: at the end
// of theirs, not in the list when the list was read whole, not read otherwise.
func TestCrossRepoTheirsNotListed(t *testing.T) {
	t.Parallel()
	api := okRepo("api")
	api.Theirs = map[int]string{29: "ch_theirs29", 41: "ch_theirs41"}
	api.TheirsOpen = []readmodel.TheirsRow{
		{Number: 29, ChangeID: "ch_theirs29", Title: "Old refactor", Turn: "user"},
		{Number: 41, ChangeID: "ch_theirs41", Title: "Fix parser", Turn: "agent"},
	}
	api.TheirsFetch = map[int]bool{29: true}
	api.TheirsAwaiting = map[int]int{29: 2}
	log := &enterLog{}
	opt := reposOpts()
	opt.Enter = log.enter
	c := screen2(t, opt, 120, 30, map[string]readmodel.CrossRepo{"api": api})

	// Before GitHub is read: not read.
	s := crossScreen(c)
	for _, want := range []string{"#29", "Old refactor", "▸ レビュー中", "返事あり 2", "新しい push", "(GitHub を読めていません)"} {
		if !strings.Contains(s, want) {
			t.Errorf("before GitHub: no %q:\n%s", want, s)
		}
	}

	// Read whole: #41 is on its GitHub row, #29 is not in the list.
	full := readmodel.Others{ReadAt: reposNow, PRs: []readmodel.OtherPR{otherPR("api", 41, "Fix parser", "direct")}}
	c.Update(othersMsg{others: full})
	s = crossScreen(c)
	if !strings.Contains(s, "(GitHub の一覧にありません)") || strings.Contains(s, "読めていません") {
		t.Errorf("read whole:\n%s", s)
	}
	if strings.Count(s, "#41") != 1 || !hasRow(c, "o\x00api\x0041") || hasRow(c, "t\x00api\x0041") {
		t.Errorf("#41 twice or not on its GitHub row:\n%s", s)
	}

	// The repository's list beyond its bound, unreadable, or requests beyond those read:
	// not read.
	for name, o := range map[string]readmodel.Others{
		"more":       {ReadAt: reposNow, PRs: full.PRs, Notes: []readmodel.RepoNote{{Repo: "api", Kind: readmodel.NoteMore, Text: "x"}}},
		"unreadable": {ReadAt: reposNow, Notes: []readmodel.RepoNote{{Repo: "api", Kind: readmodel.NoteUnreadable, Text: "x"}}},
		"directMore": {ReadAt: reposNow, PRs: full.PRs, DirectMore: 2},
		"notRead":    {ReadAt: reposNow, PRs: full.PRs, ReadRepos: map[string]bool{"acme/web": true}},
	} {
		c.Update(othersMsg{others: o})
		if s := crossScreen(c); !strings.Contains(s, "(GitHub を読めていません)") || strings.Contains(s, "一覧にありません") {
			t.Errorf("%s:\n%s", name, s)
		}
	}
	c.Update(othersMsg{err: errors.New("401")})
	if s := crossScreen(c); !strings.Contains(s, "(GitHub を読めていません)") {
		t.Errorf("GitHub failing:\n%s", s)
	}

	// enter opens its change; u refuses it.
	c.Update(othersMsg{others: full})
	toRow(t, c, "t\x00api\x0029")
	press2(c, "u")
	if c.fAuthor != "" || !c.isErr {
		t.Errorf("u on it: fAuthor %q status %q", c.fAuthor, c.status)
	}
	press2(c, "enter")
	if got := log.got(); len(got) != 1 || got[0] != "api" {
		t.Errorf("enter: %v", got)
	}
	// The summary does not show it.
	c.toPage(pageAll, "")
	if s := crossScreen(c); strings.Contains(s, "Old refactor") {
		t.Errorf("summary shows it:\n%s", s)
	}
}

// The text filter looks at the rows of theirs too; the author's leaves them out.
func TestCrossRepoTheirsFiltered(t *testing.T) {
	t.Parallel()
	api := okRepo("api")
	api.Theirs = map[int]string{29: "ch_theirs29"}
	api.TheirsOpen = []readmodel.TheirsRow{{Number: 29, ChangeID: "ch_theirs29", Title: "Old refactor", Turn: "user"}}
	c := screen2(t, reposOpts(), 100, 30, map[string]readmodel.CrossRepo{"api": api})
	c.filter = "nothing"
	c.refilter()
	if hasRow(c, "t\x00") {
		t.Error("filtered out row shown")
	}
	c.filter = "refac"
	c.refilter()
	if !hasRow(c, "t\x00") {
		t.Errorf("matching row hidden:\n%s", crossScreen(c))
	}
	if s := crossScreen(c); !strings.Contains(s, `文字 "refac"`) || strings.Contains(s, "リポジトリ api") {
		t.Errorf("filter line:\n%s", s)
	}
	press2(c, "esc")
	if c.filter != "" || c.page != pageRepo {
		t.Errorf("esc: filter %q page %v", c.filter, c.page)
	}
	press2(c, "esc")
	if c.page != pageRepos {
		t.Errorf("second esc: page %v", c.page)
	}
}

// The state row: one per state, its enter as the summary's row was.
func TestCrossRepoStateRow(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name, want string
		cr         readmodel.CrossRepo
	}{
		{"nodata", "データなし ─ enter で yugao のデータを作って開く", readmodel.CrossRepo{Name: "api", Status: readmodel.CrossNoData, Reason: "データなし"}},
		{"missing", "手元にありません ─ enter で取ってくる", readmodel.CrossRepo{Name: "api", Status: readmodel.CrossMissing}},
		{"older", "版が違います (古い yugao のデータ) ─ enter で移す", readmodel.CrossRepo{Name: "api", Status: readmodel.CrossOlder, Version: 1}},
		{"newer", "版が違います (新しい yugao のデータ)", readmodel.CrossRepo{Name: "api", Status: readmodel.CrossNewer, Reason: "版が違います (新しい yugao のデータ)"}},
		{"unreadable", "読めません: 権限", readmodel.CrossRepo{Name: "api", Status: readmodel.CrossUnreadable, Reason: "読めません: 権限"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			c := screen2(t, reposOpts(), 100, 30, map[string]readmodel.CrossRepo{"api": tc.cr})
			c.Update(othersMsg{others: readmodel.Others{ReadAt: reposNow, PRs: []readmodel.OtherPR{otherPR("api", 41, "Fix parser", "direct")}}})
			s := crossScreen(c)
			if !strings.Contains(s, tc.want) {
				t.Errorf("no %q:\n%s", tc.want, s)
			}
			// GitHub's rows are shown whatever the store; no row of the list.
			if !strings.Contains(s, "#41") || hasRow(c, "A\x00") {
				t.Errorf("rows:\n%s", s)
			}
			if k := cursorKey(t, c); k != "S\x00api" {
				t.Errorf("first cursor %q", k)
			}
		})
	}
	if s := crossScreen(screen2(t, reposOpts(), 100, 30, nil)); strings.Contains(s, "データなし") || strings.Contains(s, "読んでいます") {
		t.Errorf("an ok store has a state row:\n%s", s)
	}
}

func TestCrossRepoStateRowEnter(t *testing.T) {
	t.Parallel()
	// No data: the confirmation; n makes nothing, y makes the store.
	made := 0
	opt := reposOpts()
	opt.Create = func(context.Context, string) (Options, func() error, error) {
		made++
		return Options{}, nil, errors.New("not in the test")
	}
	c := screen2(t, opt, 100, 30, map[string]readmodel.CrossRepo{"api": {Name: "api", Status: readmodel.CrossNoData}})
	press2(c, "enter")
	if c.confirm == nil || !strings.Contains(c.confirm.text, "api") {
		t.Fatalf("nodata: no confirmation (%q)", c.status)
	}
	press2(c, "n")
	if made != 0 || c.page != pageRepo {
		t.Errorf("n: made %d page %v", made, c.page)
	}
	press2(c, "enter", "y")
	if made != 1 {
		t.Errorf("y: made %d", made)
	}

	// Missing: the fetch (with no way to, why).
	c = screen2(t, reposOpts(), 100, 30, map[string]readmodel.CrossRepo{"api": {Name: "api", Status: readmodel.CrossMissing}})
	press2(c, "enter")
	if c.status == "" {
		t.Error("missing: nothing said")
	}

	// Newer: refused.
	c = screen2(t, reposOpts(), 100, 30, map[string]readmodel.CrossRepo{"api": {Name: "api", Status: readmodel.CrossNewer}})
	press2(c, "enter")
	if !c.isErr || !strings.Contains(c.status, "新しい yugao") {
		t.Errorf("newer: %q", c.status)
	}

	// Older: read again, the confirmation, migrated, and back on screen 2.
	log := &enterLog{}
	opt = reposOpts()
	opt.Enter = log.enter
	older := readmodel.CrossRepo{Name: "api", Status: readmodel.CrossOlder, Version: 1}
	opt.Cross = peekOnly{repo: older}
	c = screen2(t, opt, 100, 30, map[string]readmodel.CrossRepo{"api": older})
	press2(c, "enter")
	if c.mig == nil || c.mig.req == nil || !c.mig.req.stay {
		t.Fatalf("older: mig %+v", c.mig)
	}
	press2(c, "y")
	if got := log.got(); len(got) != 1 || got[0] != "api migrate" {
		t.Errorf("migrate: %v", got)
	}
	if c.page != pageRepo || c.inner != nil {
		t.Errorf("after migrating: page %v inner %v", c.page, c.inner != nil)
	}
}

// A migration that went in only to migrate closes the store again and stays on screen 2.
func TestCrossRepoMigratedStays(t *testing.T) {
	t.Parallel()
	c := screen2(t, reposOpts(), 100, 30, nil)
	closed := 0
	c.gen++
	c.Update(enteredMsg{gen: c.gen, req: enterReq{name: "api", migrate: true, stay: true}, close: func() error { closed++; return nil }})
	if closed != 1 || c.inner != nil || c.page != pageRepo || !strings.Contains(c.status, "api を移しました") {
		t.Errorf("closed %d inner %v page %v status %q", closed, c.inner != nil, c.page, c.status)
	}
}

// Another person's pull request of a repository of older data is refused before going in.
func TestCrossRepoOlderOtherRefused(t *testing.T) {
	t.Parallel()
	log := &enterLog{}
	opt := reposOpts()
	opt.Enter = log.enter
	c := screen2(t, opt, 100, 30, map[string]readmodel.CrossRepo{"api": {Name: "api", Status: readmodel.CrossOlder, Version: 1}})
	c.Update(othersMsg{others: readmodel.Others{ReadAt: reposNow, PRs: []readmodel.OtherPR{otherPR("api", 41, "Fix parser", "direct")}}})
	toRow(t, c, "o\x00api\x0041")
	press2(c, "enter")
	if c.confirm != nil || !c.isErr || !strings.Contains(c.status, "先に enter で移してください") || len(log.got()) != 0 {
		t.Errorf("confirm %v status %q enter %v", c.confirm != nil, c.status, log.got())
	}
}

// The last row goes into the repository's list.
func TestCrossRepoAllRow(t *testing.T) {
	t.Parallel()
	log := &enterLog{}
	opt := reposOpts()
	opt.Enter = log.enter
	c := screen2(t, opt, 100, 30, nil)
	toRow(t, c, "A\x00api")
	press2(c, "enter")
	if got := log.got(); len(got) != 1 || got[0] != "api" {
		t.Errorf("enter: %v", got)
	}
}

// A bare repository: no state row; the last row and another's pull request choose the
// worktree first; esc on that screen is screen 2.
func TestCrossRepoBare(t *testing.T) {
	t.Parallel()
	opt := reposOpts()
	asked := 0
	opt.Worktrees = func(context.Context, string) (readmodel.RepoWorktrees, error) {
		asked++
		return readmodel.RepoWorktrees{Name: "api", Store: readmodel.CrossRepo{Status: readmodel.CrossOK}, Rows: []readmodel.WorktreeRow{
			{Dir: "a", Branch: "a", Open: "a"}, {Dir: "b", Branch: "b", Open: "b"}}}, nil
	}
	bare := readmodel.CrossRepo{Name: "api", Status: readmodel.CrossNoData, Bare: true, Worktrees: 2}
	c := screen2(t, opt, 100, 30, map[string]readmodel.CrossRepo{"api": bare})
	if hasRow(c, "S\x00") {
		t.Errorf("bare has a state row:\n%s", crossScreen(c))
	}
	bare.Status = readmodel.CrossOK
	c.Update(peekMsg{name: "api", repo: bare})
	toRow(t, c, "A\x00api")
	press2(c, "enter")
	if c.wtPick == nil || asked != 1 {
		t.Fatalf("all row: wtPick %v asked %d", c.wtPick != nil, asked)
	}
	press2(c, "esc")
	if c.wtPick != nil || c.page != pageRepo || c.pageKey != "api" {
		t.Errorf("esc: wtPick %v page %v", c.wtPick != nil, c.page)
	}
	c.Update(othersMsg{others: readmodel.Others{ReadAt: reposNow, PRs: []readmodel.OtherPR{otherPR("api", 41, "Fix parser", "direct")}}})
	toRow(t, c, "o\x00api\x0041")
	press2(c, "enter")
	if c.confirm == nil {
		t.Fatal("other: no confirmation")
	}
	press2(c, "y")
	if c.wtPick == nil || asked != 2 {
		t.Errorf("other: wtPick %v asked %d", c.wtPick != nil, asked)
	}
}

// Screen 2's keys of its own, and its help without r.
func TestCrossRepoKeys(t *testing.T) {
	t.Parallel()
	c := screen2(t, reposOpts(), 100, 30, nil)
	for _, k := range []string{"a", "P"} {
		press2(c, k)
		if !strings.Contains(c.status, "リポジトリを選ぶ画面") || c.pick != nil || c.place != nil {
			t.Errorf("%s: status %q", k, c.status)
		}
	}
	press2(c, "r")
	if !strings.Contains(c.status, "v のまとめの画面") {
		t.Errorf("r: %q", c.status)
	}
	press2(c, "?")
	s := crossScreen(c)
	if !strings.Contains(s, "PR と変更の画面") || strings.Contains(s, "r 行のリポジトリ") {
		t.Errorf("help:\n%s", s)
	}
	press2(c, "q") // leaves the help
	// x on a heading too: this repository, then screen 1.
	toRow(t, c, "h\x00")
	press2(c, "x")
	if c.confirm == nil || !strings.Contains(c.confirm.text, "api の登録を外しますか") {
		t.Fatalf("x: %+v", c.confirm)
	}
	c.confirm = nil
	c.Update(crossWriteMsg{gen: c.gen, status: "api の登録を外しました", gone: "api"})
	if c.page != pageRepos || c.status != "api の登録を外しました" {
		t.Errorf("unregistered: page %v status %q", c.page, c.status)
	}
	c.Update(regMsg{gen: c.gen, reg: app.Registration{Repos: regOf("web")}})
	if c.page != pageRepos || c.status != "api の登録を外しました" {
		t.Errorf("read again: page %v status %q", c.page, c.status)
	}
}

// Screen 2's sections fold apart from the summary's, one for every repository.
func TestCrossRepoFoldApart(t *testing.T) {
	t.Parallel()
	c := screen2(t, reposOpts(), 100, 30, map[string]readmodel.CrossRepo{
		"api": okRepo("api", xrow("api", "c1", "user")),
		"web": okRepo("web", xrow("web", "c2", "user")),
	})
	toRow(t, c, sectionKey(secChanges))
	press2(c, "enter")
	if !c.foldedRepo[secChanges] || c.folded[secChanges] {
		t.Fatalf("fold: repo %v all %v", c.foldedRepo[secChanges], c.folded[secChanges])
	}
	c.toPage(pageRepo, "web")
	if s := crossScreen(c); strings.Contains(s, "feat/c2") {
		t.Errorf("web's not folded:\n%s", s)
	}
	c.toPage(pageAll, "")
	if s := crossScreen(c); !strings.Contains(s, "feat/c2") || !strings.Contains(s, "feat/c1") {
		t.Errorf("summary folded:\n%s", s)
	}
}

// The registration gone while in the repository: going back reads it and goes to screen 1.
func TestCrossRepoGoneWhileIn(t *testing.T) {
	t.Parallel()
	c := screen2(t, reposOpts(), 100, 30, nil)
	c.gen++
	in := New(context.Background(), Options{})
	c.inner, c.innerCancel, c.innerClose = in, func() {}, nil
	// Gone meanwhile: the registration read while in is dropped.
	c.Update(regMsg{gen: c.gen, reg: app.Registration{Repos: regOf("web")}})
	if c.page != pageRepo {
		t.Fatalf("page changed while in: %v", c.page)
	}
	cmd := c.leave()
	_ = cmd
	c.Update(regMsg{gen: c.gen, reg: app.Registration{Repos: regOf("web")}})
	if c.page != pageRepos || !strings.Contains(c.status, "api の登録がなくなった") {
		t.Errorf("page %v status %q", c.page, c.status)
	}
}

// Back from the repository's list gone into from the last row: screen 2, its cursor on
// that row.
func TestCrossRepoBackFromList(t *testing.T) {
	t.Parallel()
	c := screen2(t, reposOpts(), 100, 30, nil)
	toRow(t, c, "A\x00api")
	c.gen++
	c.inner, c.innerCancel, c.innerClose = New(context.Background(), Options{}), func() {}, nil
	c.leave()
	c.Update(regMsg{gen: c.gen, reg: app.Registration{Repos: regOf("api", "web")}})
	if c.page != pageRepo || c.pageKey != "api" || cursorKey(t, c) != "A\x00api" {
		t.Errorf("page %v key %q cursor %q", c.page, c.pageKey, cursorKey(t, c))
	}
}

// u and /@login on screen 2's own rows: one's own changes are "you", another's pull
// request its login; the other repositories' rows stay out.
func TestCrossRepoAuthorFilter(t *testing.T) {
	t.Parallel()
	mine := xrow("api", "c1", "user")
	mine.Mark = readmodel.MarkUser
	c := screen2(t, reposOpts(), 100, 30, map[string]readmodel.CrossRepo{"api": okRepo("api", mine)})
	alice := otherPR("api", 41, "Fix parser", "direct")
	alice.Author = "alice"
	c.Update(othersMsg{others: readmodel.Others{ReadAt: reposNow, Viewer: "me", PRs: []readmodel.OtherPR{
		alice, otherPR("api", 42, "Other", "direct"), otherPR("web", 50, "Web", "direct")}}})
	toRow(t, c, "o\x00api\x0041")
	press2(c, "u")
	if c.fAuthor != "alice" || !hasRow(c, "o\x00api\x0041") || hasRow(c, "o\x00api\x0042") || hasRow(c, "c\x00") {
		t.Errorf("u on alice's:\n%s", crossScreen(c))
	}
	press2(c, "u")
	toRow(t, c, "c\x00api\x00c1")
	press2(c, "u")
	if c.fAuthor != readmodel.AuthorMe || !hasRow(c, "c\x00api\x00c1") || hasRow(c, "o\x00") {
		t.Errorf("u on one's own:\n%s", crossScreen(c))
	}
	press2(c, "esc")
	c.filter = "@ali"
	c.refilter()
	if !hasRow(c, "o\x00api\x0041") || hasRow(c, "o\x00api\x0042") || hasRow(c, "o\x00web") {
		t.Errorf("/@ali:\n%s", crossScreen(c))
	}
}

// A bare repository of older data on screen 2: what it is above the sections, the last
// row, and another person's pull request going on to the worktree (its store migrated
// there), not refused.
func TestCrossRepoBareOlder(t *testing.T) {
	t.Parallel()
	opt := reposOpts()
	opt.Worktrees = func(context.Context, string) (readmodel.RepoWorktrees, error) {
		return readmodel.RepoWorktrees{Name: "api", Store: readmodel.CrossRepo{Status: readmodel.CrossOlder, Version: 1}, Rows: []readmodel.WorktreeRow{
			{Dir: "a", Branch: "a", Open: "a"}}}, nil
	}
	older := readmodel.CrossRepo{Name: "api", Status: readmodel.CrossOlder, Version: 1, Reason: "版が違います (古い yugao のデータ)", Bare: true, Worktrees: 1}
	c := screen2(t, opt, 100, 30, map[string]readmodel.CrossRepo{"api": older})
	c.Update(othersMsg{others: readmodel.Others{ReadAt: reposNow, PRs: []readmodel.OtherPR{otherPR("api", 41, "Fix parser", "direct")}}})
	s := crossScreen(c)
	if !strings.Contains(s, "古い yugao のデータ") || !hasRow(c, "A\x00api") || hasRow(c, "S\x00") {
		t.Errorf("bare older:\n%s", s)
	}
	toRow(t, c, "o\x00api\x0041")
	press2(c, "enter")
	if c.confirm == nil {
		t.Fatalf("refused: %q", c.status)
	}
	press2(c, "y")
	if c.mig == nil || c.mig.req == nil || c.mig.req.pr != 41 {
		t.Errorf("no migration for the PR: %+v status %q", c.mig, c.status)
	}
}
