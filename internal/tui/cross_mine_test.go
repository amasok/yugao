package tui

import (
	"context"
	"database/sql"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/env"
	"github.com/amasok/yugao/internal/github"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/testsupport/fakegithub"
	"github.com/amasok/yugao/internal/testsupport/gitfixture"
	"github.com/amasok/yugao/internal/testsupport/testenv"
	"github.com/amasok/yugao/internal/wire"
)

// Normal tests for the cross-repo view's 「自分の PR (まだ yugao にない)」 section and its
// confirmation (openspec/changes/archive/2026-12-10-cross-organize design.md 4 章, design-read.md 8 章).

func mineModel(opt CrossOptions) *CrossModel {
	now := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)
	opt.Now = func() time.Time { return now }
	opt.Poll, opt.Auto, opt.PlannedPoll = -1, -1, -1
	c := newCrossAll(context.Background(), opt)
	c.width, c.height = 120, 40
	c.regOK = true
	c.reg.Repos = []app.RegisteredRepo{
		{Name: "api", GitHub: "acme/api"},
		{Name: "web", GitHub: "acme/web"},
		{Name: "infra", GitHub: "acme/infra"},
	}
	c.repos["api"] = readmodel.CrossRepo{Name: "api", Status: readmodel.CrossOK, ReadAt: now, Linked: map[int]bool{7: true}}
	c.repos["web"] = readmodel.CrossRepo{Name: "web", Status: readmodel.CrossNoData, Reason: "データなし", ReadAt: now}
	c.repos["infra"] = readmodel.CrossRepo{Name: "infra", Status: readmodel.CrossOlder, Reason: "古い", ReadAt: now}
	c.others = &readmodel.Others{
		ReadAt: now.Add(-2 * time.Minute),
		Viewer: "me",
		PRs: []readmodel.OtherPR{{Repo: "api", Number: 52, Title: "Add rate limiter", Author: "alice", Ask: "direct",
			UpdatedAt: now.Add(-time.Hour)}},
		Mine: []readmodel.MinePR{
			{Repo: "api", Number: 7, Title: "Already in yugao", Head: "linked", Base: "main", UpdatedAt: now.Add(-time.Hour)},
			{Repo: "api", Number: 9, Title: "First import", Head: "import", Base: "main", UpdatedAt: now.Add(-48 * time.Hour)},
			{Repo: "web", Number: 41, Title: "Fix sync retry", Head: "fix-sync", Base: "develop", Draft: true, UpdatedAt: now.Add(-72 * time.Hour)},
			{Repo: "infra", Number: 3, Title: "Old store", Head: "old", Base: "main", UpdatedAt: now},
		},
		MineFork: map[string]int{"api": 1},
	}
	c.clamp()
	return c
}

func TestCrossMineSectionRowsHeaderAndOrder(t *testing.T) {
	t.Parallel()
	c := mineModel(CrossOptions{})
	s := crossScreen(c)
	for _, want := range []string{
		"▾ 自分の PR (まだ yugao にない) 2  (GitHub から 2 分前)",
		"#9", "First import", "import → main",
		"#41", "Fix sync retry", "fix-sync → develop", "下書き",
		"自分の PR 2",
		"確かめられない自分の PR 1 件",
		"fork からの PR 1 件は出していません",
	} {
		if !strings.Contains(s, want) {
			t.Errorf("no %q:\n%s", want, s)
		}
	}
	// A pull request a change is linked to is not shown; nor one of a store that cannot say.
	if strings.Contains(s, "Already in yugao") || strings.Contains(s, "Old store") {
		t.Errorf("a linked or unconfirmable pull request is shown:\n%s", s)
	}
	// The section is after the repositories' states and before the planned branches and the
	// others' pull requests.
	i := func(w string) int { return strings.Index(s, w) }
	if !(i("▾ リポジトリの状態") < i("▾ 自分の PR") && i("▾ 自分の PR") < i("▾ ほかの人の PR")) {
		t.Errorf("order:\n%s", s)
	}
}

func TestCrossMineSectionNotShownBeforeOthersRead(t *testing.T) {
	t.Parallel()
	c := mineModel(CrossOptions{})
	c.others = nil
	c.clamp()
	if s := crossScreen(c); strings.Contains(s, "自分の PR") {
		t.Errorf("shown without a reading:\n%s", s)
	}
}

func TestCrossMineOverlapsPlannedByBranch(t *testing.T) {
	t.Parallel()
	c := mineModel(CrossOptions{})
	p := readmodel.StatusPlannedOf([]readmodel.PlannedRepo{{Name: "web", Rows: []readmodel.PlannedRow{
		{Branch: "fix-sync", Worktree: ".worktrees/fix-sync"}, {Branch: "other", Worktree: ".worktrees/other"}}}})
	c.planned = &p
	c.reg.Worktrees = ".worktrees"
	c.clamp()
	s := crossScreen(c)
	if !strings.Contains(s, "worktree .worktrees/fix-sync") {
		t.Errorf("the worktree is not on the pull request's row:\n%s", s)
	}
	if !strings.Contains(s, "自分の PR 2 ・ PR 予定 1") || !strings.Contains(s, "▾ PR 予定 1") {
		t.Errorf("header or section count mismatch:\n%s", s)
	}
	if strings.Contains(s, "  fix-sync        .worktrees/fix-sync") || !strings.Contains(s, ".worktrees/other") {
		t.Errorf("the planned branch with a pull request is still planned (or the other is gone):\n%s", s)
	}
}

func TestCrossMineFiltersAndFold(t *testing.T) {
	t.Parallel()
	c := mineModel(CrossOptions{})
	// u on a row of mine: the viewer's rows only (the others' pull requests are gone).
	moveTo(t, c, "n\x00api\x009")
	crossPress(c, "u")
	s := crossScreen(c)
	if c.fAuthor != readmodel.AuthorMe || !strings.Contains(s, "作者 自分") || strings.Contains(s, "Add rate limiter") || !strings.Contains(s, "First import") {
		t.Errorf("u:\n%s", s)
	}
	crossPress(c, "esc")
	// r: the row's repository.
	moveTo(t, c, "n\x00web\x0041")
	crossPress(c, "r")
	s = crossScreen(c)
	if c.fRepo != "web" || strings.Contains(s, "First import") || !strings.Contains(s, "Fix sync retry") {
		t.Errorf("r:\n%s", s)
	}
	crossPress(c, "esc")
	// /@me and the viewer's login are the same; another login hides them.
	typeFilter(c, "@me")
	if s = crossScreen(c); !strings.Contains(s, "First import") || strings.Contains(s, "Add rate limiter") {
		t.Errorf("/@me:\n%s", s)
	}
	crossPress(c, "esc")
	typeFilter(c, "@alice")
	if s = crossScreen(c); strings.Contains(s, "First import") || !strings.Contains(s, "Add rate limiter") {
		t.Errorf("/@alice:\n%s", s)
	}
	crossPress(c, "esc")
	// A heading folds and opens.
	moveTo(t, c, sectionKey(secMine))
	crossPress(c, "enter")
	if s = crossScreen(c); !strings.Contains(s, "▸ 自分の PR (まだ yugao にない) 2") || strings.Contains(s, "First import") {
		t.Errorf("folded:\n%s", s)
	}
	crossPress(c, "enter")
	if s = crossScreen(c); !strings.Contains(s, "First import") {
		t.Errorf("opened:\n%s", s)
	}
}

func TestCrossMineEnterAsksAndNDoesNothing(t *testing.T) {
	t.Parallel()
	c := mineModel(CrossOptions{})
	moveTo(t, c, "n\x00api\x009")
	crossPress(c, "enter")
	if c.mineAsk == nil || c.mineAsk.create || c.mineAsk.expect != "acme/api" {
		t.Fatalf("mineAsk = %+v", c.mineAsk)
	}
	s := crossScreen(c)
	for _, want := range []string{"api の PR #9「First import」のレビューを始めますか", "head  import", "base  main",
		"GitHub で PR を読み直してから始め、取り込みます。GitHub には書きません。", "y で始めて api の画面に入る ・ n やめる"} {
		if !strings.Contains(s, want) {
			t.Errorf("no %q:\n%s", want, s)
		}
	}
	if strings.Contains(s, "データを作ります") {
		t.Errorf("a store is made for a repository that has one:\n%s", s)
	}
	cmd := c.key(keyMsg("n"))
	if cmd != nil || c.mineAsk != nil || c.opening != "" || c.waitIn != nil || c.status != "やめました" {
		t.Errorf("n: cmd=%v ask=%v opening=%q wait=%v status=%q", cmd != nil, c.mineAsk, c.opening, c.waitIn, c.status)
	}
	// A repository with no store: its making is said.
	moveTo(t, c, "n\x00web\x0041")
	crossPress(c, "enter")
	if c.mineAsk == nil || !c.mineAsk.create {
		t.Fatalf("mineAsk = %+v", c.mineAsk)
	}
	if s = crossScreen(c); !strings.Contains(s, "web に yugao のデータを作ります (.git/yugao)") || !strings.Contains(s, "base  develop") {
		t.Errorf("no data confirmation:\n%s", s)
	}
}

func TestCrossMineEnterRefusals(t *testing.T) {
	t.Parallel()
	c := mineModel(CrossOptions{})
	// A store of an older version cannot be started in: migrate first.
	c.others.Mine = append(c.others.Mine, readmodel.MinePR{Repo: "api", Number: 12, Title: "x", Head: "h", Base: "main", UpdatedAt: c.opt.Now()})
	c.repos["api"] = readmodel.CrossRepo{Name: "api", Status: readmodel.CrossOlder, Reason: "古い"}
	c.clamp()
	items, _ := c.layout(120)
	for i, it := range items {
		if it.kind == itemMine && it.repo == "api" {
			c.cursor, c.selKey = i, it.key()
		}
	}
	// The older store makes the row not shown at all (cannot be confirmed): no row to enter.
	if s := crossScreen(c); strings.Contains(s, "#12") {
		t.Fatalf("a pull request of an older store is shown:\n%s", s)
	}
	// A repository not read yet.
	c = mineModel(CrossOptions{})
	delete(c.repos, "web")
	c.others.Mine = nil
	c.clamp()
	c.askMine(crossItem{kind: itemMine, repo: "web", mine: &readmodel.MinePR{Repo: "web", Number: 41}})
	if c.mineAsk != nil || !strings.Contains(c.status, "web を読んでいます") {
		t.Errorf("unread: ask=%v status=%q", c.mineAsk, c.status)
	}
	// Not a GitHub repository in the registration.
	c = mineModel(CrossOptions{})
	c.reg.Repos[0].GitHub = ""
	c.askMine(crossItem{kind: itemMine, repo: "api", mine: &readmodel.MinePR{Repo: "api", Number: 9}})
	if c.mineAsk != nil || !c.isErr || !strings.Contains(c.status, "GitHub のリポジトリが分かりません") {
		t.Errorf("no github: ask=%v status=%q", c.mineAsk, c.status)
	}
	// Older store.
	c = mineModel(CrossOptions{})
	c.askMine(crossItem{kind: itemMine, repo: "infra", mine: &readmodel.MinePR{Repo: "infra", Number: 3}})
	if c.mineAsk != nil || !c.isErr || !strings.Contains(c.status, "先に enter で移してください") {
		t.Errorf("older: ask=%v status=%q", c.mineAsk, c.status)
	}
}

// enter while the sync runs: going in waits for it, and no key works meanwhile.
func TestCrossMineEnterWhileSyncing(t *testing.T) {
	t.Parallel()
	c := mineModel(CrossOptions{})
	c.syncBusy = true
	moveTo(t, c, "n\x00api\x009")
	crossPress(c, "enter")
	if c.mineAsk == nil {
		t.Fatalf("no confirmation:\n%s", crossScreen(c))
	}
	if cmd := c.key(keyMsg("y")); cmd != nil {
		t.Fatalf("went in at once while syncing")
	}
	if c.waitIn == nil || c.waitIn.mine != 9 || c.waitIn.head != "import" || c.waitIn.base != "main" || c.waitIn.expect != "acme/api" || !strings.Contains(c.opening, "api を開いています") {
		t.Fatalf("waitIn = %+v opening = %q", c.waitIn, c.opening)
	}
	// Another enter (and any key) does nothing while going in.
	if cmd := c.key(keyMsg("enter")); cmd != nil || c.mineAsk != nil {
		t.Errorf("enter while going in: cmd=%v ask=%v", cmd != nil, c.mineAsk)
	}
	// The sync ended: it goes in (no way in here: it is told).
	_, cmd := c.Update(crossSyncMsg{gen: c.gen})
	if cmd != nil {
		cmd()
	}
	if c.waitIn != nil || c.opening != "" || !strings.Contains(c.status, "入れません") {
		t.Errorf("after the sync: waitIn=%v opening=%q status=%q", c.waitIn, c.opening, c.status)
	}
}

func TestCrossMineEnglishAnd80x24(t *testing.T) {
	t.Parallel()
	c := mineModel(CrossOptions{Lang: i18n.En})
	c.width, c.height = 80, 24
	c.others.Mine[1].Title = "long \x1b]52;c;aGk=\x07 title with 日本語 and more words that do not fit in the line at all, really"
	c.clamp()
	raw := c.View().Content
	if strings.Contains(raw, "\x1b]") || strings.Contains(raw, "\x07") {
		t.Errorf("a control string reached the screen: %q", raw)
	}
	s := ansi.Strip(raw)
	if !strings.Contains(s, "▾ My PRs (not in yugao yet) 2") {
		t.Errorf("English heading:\n%s", s)
	}
	for _, l := range strings.Split(s, "\n") {
		if w := ansi.StringWidth(l); w > 80 {
			t.Errorf("line of %d cells: %q", w, l)
		}
	}
	moveTo(t, c, "n\x00api\x009")
	crossPress(c, "enter")
	s = crossScreen(c)
	if !strings.Contains(s, "start the review of PR #9") || !strings.Contains(s, "y start and go into api") {
		t.Errorf("English confirmation:\n%s", s)
	}
	if n := len(strings.Split(s, "\n")); n > 24 {
		t.Errorf("the confirmation is %d lines:\n%s", n, s)
	}
	for _, l := range strings.Split(s, "\n") {
		if w := ansi.StringWidth(l); w > 80 {
			t.Errorf("line of %d cells: %q", w, l)
		}
	}
}

func TestCrossMineJapanese80x24WithWorktree(t *testing.T) {
	t.Parallel()
	c := mineModel(CrossOptions{})
	c.width, c.height = 80, 24
	p := readmodel.StatusPlannedOf([]readmodel.PlannedRepo{{Name: "web", Rows: []readmodel.PlannedRow{
		{Branch: "fix-sync", Worktree: ".worktrees/fix-sync"}}}})
	c.planned = &p
	c.reg.Worktrees = ".worktrees"
	c.clamp()
	s := crossScreen(c)
	lines := strings.Split(s, "\n")
	if len(lines) != 24 {
		t.Errorf("got %d lines, want 24:\n%s", len(lines), s)
	}
	for _, l := range lines {
		if w := ansi.StringWidth(l); w > 80 {
			t.Errorf("line of %d cells: %q", w, l)
		}
	}
	moveTo(t, c, "n\x00web\x0041")
	crossPress(c, "enter")
	s = crossScreen(c)
	if n := len(strings.Split(s, "\n")); n != 24 {
		t.Errorf("confirmation has %d lines, want 24:\n%s", n, s)
	}
	for _, l := range strings.Split(s, "\n") {
		if w := ansi.StringWidth(l); w > 80 {
			t.Errorf("confirmation line of %d cells: %q", w, l)
		}
	}
}

type mineEnv struct {
	folder string
	repo   *gitfixture.Repo
	fake   *fakegithub.Server
	others *fakegithub.Others
	pulls  *fakegithub.Pulls
	cs     *wire.CrossServices
	env    env.Env // the test's own (XDG folders and home): every wire.Open of the test
}

func newMineEnv(t *testing.T, repoName, owner, name string, withStore bool) *mineEnv {
	t.Helper()
	e := testenv.New(t)
	r := gitfixture.New(t)
	r.Write("a.go", "1\n2\n3\n")
	r.Commit("base")
	r.Git("remote", "add", "origin", "https://github.com/"+owner+"/"+name+".git")
	folder := filepath.Dir(r.Dir)
	repoDir := r.Dir
	if repoName != "repo" {
		repoDir = filepath.Join(folder, repoName)
		if err := os.Rename(r.Dir, repoDir); err != nil {
			t.Fatal(err)
		}
		r = gitfixture.At(t, repoDir)
	}
	if withStore {
		r.Feature("feat/x", "a.go", "1\ntwo\n3\n")
		s, err := wire.Open(context.Background(), repoDir, wire.WithEnv(e))
		if err != nil {
			t.Fatal(err)
		}
		if _, err := s.Review.StartReview(context.Background(), agent, app.StartInput{Head: "feat/x", Title: "既存の変更"}); err != nil {
			s.Close()
			t.Fatal(err)
		}
		s.Close()
	}
	fake := fakegithub.New(t)
	others := fake.ServeOthers("me")
	pulls := fake.ServePulls(owner, name)
	env := &mineEnv{folder: folder, repo: r, fake: fake, others: others, pulls: pulls, env: e}
	cs, err := wire.OpenCross(context.Background(), folder, wire.WithGitHubClient(env.client), wire.WithEnv(e))
	if err != nil {
		t.Fatal(err)
	}
	env.cs = cs
	return env
}

func (e *mineEnv) client(context.Context) (*github.Client, error) {
	return github.New("gho_test", github.WithEndpoint(e.fake.URL+"/graphql"), github.WithHTTPClient(e.fake.Client()))
}

func (e *mineEnv) register(t *testing.T, name, gh string) {
	t.Helper()
	p := filepath.Join(e.folder, name)
	if err := e.cs.Cross.Register(context.Background(), me, []app.RegisteredRepo{{Key: p, Name: name, GitHub: gh, Path: p}}); err != nil {
		t.Fatal(err)
	}
}

// mineOptions are the cross-repo view's options on e, every wire on e's environment.
func (e *mineEnv) mineOptions() CrossOptions {
	enter := func(ctx context.Context, name string, migrate bool, from int) (Options, func() error, error) {
		dir, common, err := e.cs.Repo(name)
		if err != nil {
			return Options{}, nil, errors.New(e.cs.EnterError(name, migrate, err))
		}
		opts := []wire.Option{wire.WithCommonDir(common), wire.WithoutMigrate(), wire.WithGitHubClient(e.client), wire.WithWriteGap(time.Millisecond)}
		if migrate {
			opts = []wire.Option{wire.WithCommonDir(common), wire.WithMigrateFrom(from), wire.WithGitHubClient(e.client), wire.WithWriteGap(time.Millisecond)}
		}
		s, err := wire.Open(ctx, dir, append([]wire.Option{wire.WithEnv(e.env)}, opts...)...)
		if err != nil {
			return Options{}, nil, errors.New(e.cs.EnterError(name, migrate, err))
		}
		return Options{Review: s.Review, Query: s.Query, DataVersion: s.DataVersion, Sync: s.Sync, Poll: -1, SyncPoll: -1}, s.Close, nil
	}
	startMine := func(ctx context.Context, name string, number int, head, base string) (Options, func() error, error) {
		s, err := e.cs.OpenMine(ctx, name, number, head, base, wire.WithGitHubClient(e.client), wire.WithWriteGap(time.Millisecond), wire.WithEnv(e.env))
		if err != nil {
			return Options{}, nil, errors.New(e.cs.MineError(name, err))
		}
		return Options{Review: s.Review, Query: s.Query, DataVersion: s.DataVersion, Sync: s.Sync, Poll: -1, SyncPoll: -1}, s.Close, nil
	}
	return CrossOptions{
		Cross: e.cs.Cross, Folder: e.folder, ConfigFile: e.cs.ConfigFile(), Version: wire.StoreVersion(),
		Enter: enter, StartMine: startMine, Stamp: e.cs.Stamp, Poll: -1, Auto: -1, PlannedPoll: -1,
	}
}

func selectedLine(s string) string {
	for _, l := range strings.Split(s, "\n") {
		if strings.HasPrefix(l, "▶") {
			return l
		}
	}
	return ""
}

func (r *crossRun) stepTo(want string) {
	r.t.Helper()
	for i := 0; i < 30; i++ {
		cur := selectedLine(r.screen())
		if strings.Contains(cur, want) {
			return
		}
		r.key("j")
		r.waitUntil("cursor moves past "+cur, screenWait, func(s string) bool {
			return selectedLine(s) != cur || strings.Contains(selectedLine(s), want)
		})
	}
	r.t.Fatalf("cursor did not reach %q:\n%s", want, r.screen())
}

func noGitHubMutations(t *testing.T, fake *fakegithub.Server) {
	t.Helper()
	for _, q := range fake.Queries() {
		if strings.HasPrefix(strings.TrimSpace(q.Query), "mutation") {
			t.Errorf("mutation reached GitHub: %s", q.Operation)
		}
	}
}

func countFindPullRequests(fake *fakegithub.Server, from int) int {
	n := 0
	for _, q := range fake.Queries()[from:] {
		if q.Operation == "FindPullRequests" {
			n++
		}
	}
	return n
}

func TestCrossMineEndToEndStartsExistingRepoAndReturns(t *testing.T) {
	t.Parallel()
	e := newMineEnv(t, "repo", "octo", "hello", true)
	e.repo.Feature("feat/y", "b.go", "b\n")
	e.register(t, "repo", "octo/hello")
	now := time.Now().UTC()
	e.others.Repo("octo", "hello", fakegithub.OtherPR{
		Number: 2, Title: "Start from cross", Head: "feat/y", Base: "main", Author: "me", UpdatedAt: now,
	})
	pr := e.pulls.Add(fakegithub.PR{Number: 2, Head: "feat/y", Base: "main", Title: "Start from cross"})
	e.pulls.EditReview(pr.Number, func(d *fakegithub.ReviewData) {
		d.HeadOID = e.repo.OID("feat/y")
		d.BaseOID = e.repo.OID("main")
	})

	r := startCross(t, e.mineOptions())
	r.waitFor("feat/x → main")
	r.key("g")
	r.waitFor("▾ 自分の PR (まだ yugao にない) 1")
	r.waitFor("Start from cross")

	r.stepTo("#2")
	r.key("enter")
	r.waitFor("hello の PR #2「Start from cross」のレビューを始めますか")
	if strings.Contains(r.screen(), "データを作ります") {
		t.Errorf("unexpected store creation notice:\n%s", r.screen())
	}

	// n cancels: nothing created, no FindPullRequests query sent.
	before := len(e.fake.Queries())
	r.key("n")
	r.waitFor("やめました")
	if countFindPullRequests(e.fake, before) != 0 {
		t.Error("FindPullRequests was called after n")
	}
	db := filepath.Join(e.repo.Dir, ".git", "yugao", "yugao.db")
	if by := createdBy(t, db, "feat/y"); !strings.HasPrefix(by, "none") {
		t.Fatalf("created_by after n = %s", by)
	}

	// enter then y starts as user:tui, opens overview, and esc back hides it from 自分の PR.
	r.stepTo("#2")
	r.key("enter")
	r.waitFor("hello の PR #2「Start from cross」のレビューを始めますか")
	r.key("y")
	r.waitFor("PR #2 から始めました")
	r.waitFor("feat/y → main")
	r.waitFor("GitHub ─ 取り込んだ")
	if by := createdBy(t, db, "feat/y"); by != string(actor.UserTUI) {
		t.Errorf("created_by = %s, want %s", by, actor.UserTUI)
	}
	noGitHubMutations(t, e.fake)

	r.key("esc")
	r.waitFor("yugao ─ レビュー")
	r.key("esc")
	r.waitFor("yugao ─ 横断")
	r.waitUntil("PR #2 moved to 自分の変更", screenWait, func(s string) bool {
		return strings.Contains(s, "feat/y → main") && !strings.Contains(s, "▾ 自分の PR (まだ yugao にない)")
	})
}

func TestCrossMineEndToEndCreatesStoreOnNonDefaultBase(t *testing.T) {
	t.Parallel()
	e := newMineEnv(t, "web", "octo", "web", false)
	e.repo.Git("checkout", "-q", "-b", "develop", "main")
	e.repo.Git("checkout", "-q", "main")
	e.repo.Write("main-only.txt", "ahead\n")
	e.repo.Commit("main ahead")
	e.repo.Git("checkout", "-q", "-b", "fix-sync", "develop")
	e.repo.Write("fix.go", "package fix\n")
	e.repo.Commit("fix sync")
	e.register(t, "web", "octo/web")

	now := time.Now().UTC()
	e.others.Repo("octo", "web", fakegithub.OtherPR{
		Number: 41, Title: "Fix sync retry", Head: "fix-sync", Base: "develop", Author: "me", UpdatedAt: now,
	})
	pr := e.pulls.Add(fakegithub.PR{Number: 41, Head: "fix-sync", Base: "develop", Title: "Fix sync retry"})
	e.pulls.EditReview(pr.Number, func(d *fakegithub.ReviewData) {
		d.HeadOID = e.repo.OID("fix-sync")
		d.BaseOID = e.repo.OID("develop")
	})

	r := startCross(t, e.mineOptions())
	r.waitFor("データなし")
	r.key("g")
	r.waitFor("▾ 自分の PR (まだ yugao にない) 1")
	r.waitFor("fix-sync → develop")

	r.stepTo("#41")
	r.key("enter")
	r.waitFor("web に yugao のデータを作ります (.git/yugao)")
	r.waitFor("base  develop")

	// n creates no store.
	r.key("n")
	r.waitFor("やめました")
	yugaoDir := filepath.Join(e.repo.Dir, ".git", "yugao")
	if _, err := os.Lstat(yugaoDir); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf(".git/yugao created after n: %v", err)
	}

	// y checks develop, creates store, starts PR #41 on develop.
	r.stepTo("#41")
	r.key("enter")
	r.waitFor("web に yugao のデータを作ります (.git/yugao)")
	r.key("y")
	r.waitFor("PR #41 から始めました")
	r.waitFor("fix-sync → develop")
	r.waitFor("GitHub ─ 取り込んだ")

	db := filepath.Join(yugaoDir, "yugao.db")
	if by := createdBy(t, db, "fix-sync"); by != string(actor.UserTUI) {
		t.Errorf("created_by = %s, want %s", by, actor.UserTUI)
	}
	d, err := sql.Open("sqlite", "file:"+db+"?mode=ro")
	if err != nil {
		t.Fatal(err)
	}
	var base string
	if err := d.QueryRow("SELECT base_branch FROM changes WHERE pr_number = 41").Scan(&base); err != nil {
		t.Fatal(err)
	}
	d.Close()
	if base != "develop" {
		t.Errorf("base_branch = %q, want develop", base)
	}
	noGitHubMutations(t, e.fake)

	r.key("esc")
	r.waitFor("yugao ─ レビュー")
	r.key("esc")
	r.waitFor("yugao ─ 横断")
	r.waitUntil("PR #41 no longer unlinked", screenWait, func(s string) bool {
		return strings.Contains(s, "fix-sync → develop") && !strings.Contains(s, "▾ 自分の PR (まだ yugao にない)")
	})
}

func TestCrossMineEndToEndAfterConfirmOutcomes(t *testing.T) {
	t.Parallel()
	t.Run("linked meanwhile", func(t *testing.T) {
		e := newMineEnv(t, "repo", "octo", "hello", true)
		e.repo.Feature("feat/y", "b.go", "b\n")
		e.register(t, "repo", "octo/hello")
		e.others.Repo("octo", "hello", fakegithub.OtherPR{
			Number: 2, Title: "Linked later", Head: "feat/y", Base: "main", Author: "me", UpdatedAt: time.Now().UTC(),
		})
		pr := e.pulls.Add(fakegithub.PR{Number: 2, Head: "feat/y", Base: "main", Title: "Linked later"})
		e.pulls.EditReview(pr.Number, func(d *fakegithub.ReviewData) { d.HeadOID = e.repo.OID("feat/y") })

		c := newCrossAll(context.Background(), e.mineOptions())
		t.Cleanup(c.Close)
		pump(c, c.loadReg(), 5*time.Second)
		pump(c, c.readOthers(true), 5*time.Second)
		moveTo(t, c, "n\x00"+e.repo.Dir+"\x002")
		crossPress(c, "enter")
		if c.mineAsk == nil {
			t.Fatalf("no confirmation:\n%s", crossScreen(c))
		}

		// Another process links PR #2 after confirmation opened.
		s, err := wire.Open(context.Background(), e.repo.Dir, wire.WithGitHubClient(e.client), wire.WithWriteGap(time.Millisecond), wire.WithEnv(e.env))
		if err != nil {
			t.Fatal(err)
		}
		linked, _, err := s.Sync.StartFromPR(context.Background(), actor.UserTUI, review.OpenPR{
			NodeID: pr.ID, Number: 2, URL: pr.URL, Title: pr.Title, Head: "feat/y", Base: "main", ByViewer: true,
		})
		s.Close()
		if err != nil {
			t.Fatal(err)
		}

		crossPress(c, "y")
		if c.inner == nil || c.inner.changeID != string(linked.ID) || !strings.Contains(crossScreen(c), "もう yugao の変更に結ばれています") {
			t.Errorf("inner=%v screen:\n%s", c.inner, crossScreen(c))
		}
	})

	t.Run("closed meanwhile", func(t *testing.T) {
		e := newMineEnv(t, "repo", "octo", "hello", true)
		e.repo.Feature("feat/y", "b.go", "b\n")
		e.register(t, "repo", "octo/hello")
		e.others.Repo("octo", "hello", fakegithub.OtherPR{
			Number: 2, Title: "Closed later", Head: "feat/y", Base: "main", Author: "me", UpdatedAt: time.Now().UTC(),
		})
		e.pulls.Add(fakegithub.PR{Number: 2, Head: "feat/y", Base: "main", Title: "Closed later"})

		c := newCrossAll(context.Background(), e.mineOptions())
		t.Cleanup(c.Close)
		pump(c, c.loadReg(), 5*time.Second)
		pump(c, c.readOthers(true), 5*time.Second)
		moveTo(t, c, "n\x00"+e.repo.Dir+"\x002")
		crossPress(c, "enter")
		e.pulls.SetState(2, "CLOSED")
		crossPress(c, "y")
		if !strings.Contains(crossScreen(c), "PR #2 は開いていません") {
			t.Errorf("screen:\n%s", crossScreen(c))
		}
		if by := createdBy(t, filepath.Join(e.repo.Dir, ".git", "yugao", "yugao.db"), "feat/y"); !strings.HasPrefix(by, "none") {
			t.Errorf("created_by = %s", by)
		}
	})

	t.Run("head replaced meanwhile", func(t *testing.T) {
		e := newMineEnv(t, "repo", "octo", "hello", true)
		e.repo.Feature("feat/y", "b.go", "b\n")
		e.register(t, "repo", "octo/hello")
		e.others.Repo("octo", "hello", fakegithub.OtherPR{
			Number: 2, Title: "Replaced later", Head: "feat/y", Base: "main", Author: "me", UpdatedAt: time.Now().UTC(),
		})
		e.pulls.Add(fakegithub.PR{Number: 2, Head: "feat/y", Base: "main", Title: "Replaced later"})

		c := newCrossAll(context.Background(), e.mineOptions())
		t.Cleanup(c.Close)
		pump(c, c.loadReg(), 5*time.Second)
		pump(c, c.readOthers(true), 5*time.Second)
		moveTo(t, c, "n\x00"+e.repo.Dir+"\x002")
		crossPress(c, "enter")
		e.pulls.SetState(2, "CLOSED")
		e.pulls.Add(fakegithub.PR{Number: 9, Head: "feat/y", Base: "main", Title: "New PR"})
		crossPress(c, "y")
		if !strings.Contains(crossScreen(c), "PR #2 が変わりました。N で選び直してください") {
			t.Errorf("screen:\n%s", crossScreen(c))
		}
		if by := createdBy(t, filepath.Join(e.repo.Dir, ".git", "yugao", "yugao.db"), "feat/y"); !strings.HasPrefix(by, "none") {
			t.Errorf("created_by = %s", by)
		}
	})

	t.Run("no local branch", func(t *testing.T) {
		e := newMineEnv(t, "repo", "octo", "hello", true)
		e.register(t, "repo", "octo/hello")
		e.others.Repo("octo", "hello", fakegithub.OtherPR{
			Number: 5, Title: "Remote only", Head: "remote-only", Base: "main", Author: "me", UpdatedAt: time.Now().UTC(),
		})
		e.pulls.Add(fakegithub.PR{Number: 5, Head: "remote-only", Base: "main", Title: "Remote only"})

		c := newCrossAll(context.Background(), e.mineOptions())
		t.Cleanup(c.Close)
		pump(c, c.loadReg(), 5*time.Second)
		pump(c, c.readOthers(true), 5*time.Second)
		moveTo(t, c, "n\x00"+e.repo.Dir+"\x005")
		crossPress(c, "enter", "y")
		if !strings.Contains(crossScreen(c), "手元に remote-only のブランチがありません") {
			t.Errorf("screen:\n%s", crossScreen(c))
		}
		if by := createdBy(t, filepath.Join(e.repo.Dir, ".git", "yugao", "yugao.db"), "remote-only"); !strings.HasPrefix(by, "none") {
			t.Errorf("created_by = %s", by)
		}
	})

	t.Run("no local branch and no store", func(t *testing.T) {
		e := newMineEnv(t, "web", "octo", "web", false)
		e.register(t, "web", "octo/web")
		e.others.Repo("octo", "web", fakegithub.OtherPR{
			Number: 5, Title: "Remote only", Head: "remote-only", Base: "main", Author: "me", UpdatedAt: time.Now().UTC(),
		})
		e.pulls.Add(fakegithub.PR{Number: 5, Head: "remote-only", Base: "main", Title: "Remote only"})

		c := newCrossAll(context.Background(), e.mineOptions())
		t.Cleanup(c.Close)
		pump(c, c.loadReg(), 5*time.Second)
		pump(c, c.readOthers(true), 5*time.Second)
		moveTo(t, c, "n\x00"+e.repo.Dir+"\x005")
		crossPress(c, "enter", "y")
		if !strings.Contains(crossScreen(c), "手元に remote-only のブランチがありません") {
			t.Errorf("screen:\n%s", crossScreen(c))
		}
		if _, err := os.Lstat(filepath.Join(e.repo.Dir, ".git", "yugao")); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("store created when branch is missing: %v", err)
		}
	})

	t.Run("wrong remote vs registration", func(t *testing.T) {
		e := newMineEnv(t, "repo", "octo", "hello", true)
		e.repo.Feature("feat/y", "b.go", "b\n")
		e.register(t, "repo", "other/wrong")
		e.others.Repo("other", "wrong", fakegithub.OtherPR{
			Number: 2, Title: "Other repo", Head: "feat/y", Base: "main", Author: "me", UpdatedAt: time.Now().UTC(),
		})
		e.pulls.Add(fakegithub.PR{Number: 2, Head: "feat/y", Base: "main", Title: "Other repo"})

		c := newCrossAll(context.Background(), e.mineOptions())
		t.Cleanup(c.Close)
		pump(c, c.loadReg(), 5*time.Second)
		pump(c, c.readOthers(true), 5*time.Second)
		before := len(e.fake.Queries())
		moveTo(t, c, "n\x00"+e.repo.Dir+"\x002")
		crossPress(c, "enter", "y")
		if !strings.Contains(crossScreen(c), "このリポジトリは登録の other/wrong と違うので始めません") {
			t.Errorf("screen:\n%s", crossScreen(c))
		}
		if countFindPullRequests(e.fake, before) != 0 {
			t.Error("FindPullRequests was called on mismatched repository")
		}
	})
}

func TestCrossMineEndToEndOldPRWhen60Open(t *testing.T) {
	t.Parallel()
	e := newMineEnv(t, "repo", "octo", "hello", true)
	e.repo.Feature("old-pr", "old.go", "old\n")
	e.register(t, "repo", "octo/hello")

	baseTime := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	othersPRs := []fakegithub.OtherPR{{
		Number: 1, Title: "Oldest mine PR", Head: "old-pr", Base: "main", Author: "me", UpdatedAt: baseTime,
	}}
	old := e.pulls.Add(fakegithub.PR{Number: 1, Head: "old-pr", Base: "main", Title: "Oldest mine PR"})
	e.pulls.EditReview(old.Number, func(d *fakegithub.ReviewData) { d.HeadOID = e.repo.OID("old-pr") })
	for i := 2; i <= 61; i++ {
		othersPRs = append(othersPRs, fakegithub.OtherPR{
			Number: i, Title: "Other newer", Head: "h", Base: "main", Author: "alice", UpdatedAt: baseTime.Add(time.Duration(i) * time.Minute),
		})
		e.pulls.Add(fakegithub.PR{Number: i, Head: "h", Base: "main", Title: "Other newer", AuthorID: "U_alice", AuthorLogin: "alice"})
	}
	e.others.Repo("octo", "hello", othersPRs...)

	c := newCrossAll(context.Background(), e.mineOptions())
	t.Cleanup(c.Close)
	pump(c, c.loadReg(), 5*time.Second)
	pump(c, c.readOthers(true), 5*time.Second)
	moveTo(t, c, "n\x00"+e.repo.Dir+"\x001")
	crossPress(c, "enter", "y")
	if c.inner == nil || c.inner.changeID == "" || !strings.Contains(crossScreen(c), "PR #1 から始めました") {
		t.Errorf("failed to start old PR:\n%s", crossScreen(c))
	}
	if by := createdBy(t, filepath.Join(e.repo.Dir, ".git", "yugao", "yugao.db"), "old-pr"); by != string(actor.UserTUI) {
		t.Errorf("created_by = %s", by)
	}
	noGitHubMutations(t, e.fake)
}

type rtFunc func(*http.Request) (*http.Response, error)

func (f rtFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

// esc on the entered list while startMine is in flight waits for it before returning.
func TestCrossMineEndToEndEscWaitsForStartMine(t *testing.T) {
	t.Parallel()
	e := newMineEnv(t, "repo", "octo", "hello", true)
	e.repo.Feature("feat/y", "b.go", "b\n")
	e.register(t, "repo", "octo/hello")
	e.others.Repo("octo", "hello", fakegithub.OtherPR{
		Number: 2, Title: "Inflight PR", Head: "feat/y", Base: "main", Author: "me", UpdatedAt: time.Now().UTC(),
	})
	pr := e.pulls.Add(fakegithub.PR{Number: 2, Head: "feat/y", Base: "main", Title: "Inflight PR"})
	e.pulls.EditReview(pr.Number, func(d *fakegithub.ReviewData) { d.HeadOID = e.repo.OID("feat/y") })

	entered := make(chan struct{})
	release := make(chan struct{})
	baseClient := e.fake.Client()
	gateClient := &http.Client{Transport: rtFunc(func(req *http.Request) (*http.Response, error) {
		body, _ := io.ReadAll(req.Body)
		req.Body = io.NopCloser(strings.NewReader(string(body)))
		if strings.Contains(string(body), "FindPullRequests") {
			select {
			case <-entered:
			default:
				close(entered)
			}
			<-release
		}
		return baseClient.Transport.RoundTrip(req)
	})}
	e.cs, _ = wire.OpenCross(context.Background(), e.folder, wire.WithGitHubClient(e.client), wire.WithEnv(e.env))
	opt := e.mineOptions()
	gateFn := func(context.Context) (*github.Client, error) {
		return github.New("gho_test", github.WithEndpoint(e.fake.URL+"/graphql"), github.WithHTTPClient(gateClient))
	}
	opt.Enter = func(ctx context.Context, name string, migrate bool, from int) (Options, func() error, error) {
		dir, common, err := e.cs.Repo(name)
		if err != nil {
			return Options{}, nil, err
		}
		s, err := wire.Open(ctx, dir, wire.WithCommonDir(common), wire.WithoutMigrate(), wire.WithGitHubClient(gateFn), wire.WithWriteGap(time.Millisecond), wire.WithEnv(e.env))
		if err != nil {
			return Options{}, nil, err
		}
		return Options{Review: s.Review, Query: s.Query, DataVersion: s.DataVersion, Sync: s.Sync, Poll: -1, SyncPoll: -1}, s.Close, nil
	}

	c := newCrossAll(context.Background(), opt)
	t.Cleanup(c.Close)
	pump(c, c.loadReg(), 5*time.Second)
	pump(c, c.readOthers(true), 5*time.Second)
	moveTo(t, c, "n\x00"+e.repo.Dir+"\x002")
	crossPress(c, "enter")
	_, cmd := c.Update(keyMsg("y"))
	_, inCmd := c.Update(cmd())
	if c.inner == nil || c.inner.inflight == 0 {
		t.Fatalf("expected inflight startMine in inner screen: inner=%v", c.inner)
	}
	// Run the inner batch commands concurrently so startMine blocks on FindPullRequests.
	im := inCmd().(innerMsg)
	batch := im.msg.(tea.BatchMsg)
	startDone := make(chan tea.Msg, len(batch))
	for _, sc := range batch {
		sc := sc
		go func() {
			if sc != nil {
				startDone <- c.wrap(im.gen, sc)()
			} else {
				startDone <- nil
			}
		}()
	}
	<-entered
	crossPress(c, "esc")
	if c.inner == nil || !c.leaving {
		t.Fatalf("esc left while startMine was running: inner=%v leaving=%v", c.inner != nil, c.leaving)
	}
	close(release)
	for range len(batch) {
		if m := <-startDone; m != nil {
			_, next := c.Update(m)
			pump(c, next, 5*time.Second)
		}
	}
	if c.inner != nil {
		t.Errorf("did not return after startMine finished")
	}
}

func TestCrossMineMultipleClonesUnionAndFilterWithNotes(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)

	// 1. Two clones sharing the same owner/name (c.repos leaves GitHub empty as Cross.Peek does):
	//    one linked to #7, the other unlinked -> union hides #7 and keeps #9.
	makeTwo := func(second readmodel.CrossRepo) *CrossModel {
		c := newCrossAll(context.Background(), CrossOptions{
			Now: func() time.Time { return now }, Poll: -1, Auto: -1, PlannedPoll: -1,
		})

		c.width, c.height = 120, 40
		c.regOK = true
		c.reg.Repos = []app.RegisteredRepo{
			{Name: "api1", GitHub: "acme/api"},
			{Name: "api2", GitHub: "ACME/API"},
			{Name: "infra", GitHub: "acme/infra"},
		}
		c.repos["api1"] = readmodel.CrossRepo{Name: "api1", Status: readmodel.CrossOK, ReadAt: now, Linked: map[int]bool{7: true}}
		c.repos["api2"] = second
		c.repos["infra"] = readmodel.CrossRepo{Name: "infra", Status: readmodel.CrossOlder, Reason: "古い", ReadAt: now}
		c.others = &readmodel.Others{
			ReadAt: now.Add(-2 * time.Minute),
			Viewer: "me",
			Mine: []readmodel.MinePR{
				{Repo: "api1", Number: 7, Title: "Linked in clone1", Head: "h7", Base: "main", UpdatedAt: now},
				{Repo: "api2", Number: 9, Title: "Open in clone2", Head: "h9", Base: "main", UpdatedAt: now.Add(-time.Hour)},
				{Repo: "infra", Number: 11, Title: "Older store PR", Head: "h11", Base: "main", UpdatedAt: now.Add(-2 * time.Hour)},
			},
			MineFork: map[string]int{"api1": 2},
		}
		c.clamp()
		return c
	}

	c := makeTwo(readmodel.CrossRepo{Name: "api2", Status: readmodel.CrossOK, ReadAt: now})
	s := crossScreen(c)
	if strings.Contains(s, "Linked in clone1") || !strings.Contains(s, "Open in clone2") || !strings.Contains(s, "自分の PR 1") {
		t.Errorf("OK+OK union:\n%s", s)
	}

	// Second clone with no data still uses first clone's Linked union.
	c = makeTwo(readmodel.CrossRepo{Name: "api2", Status: readmodel.CrossNoData, Reason: "データなし", ReadAt: now})
	s = crossScreen(c)
	if strings.Contains(s, "Linked in clone1") || !strings.Contains(s, "Open in clone2") || !strings.Contains(s, "自分の PR 1") {
		t.Errorf("OK+NoData union:\n%s", s)
	}

	// Second clone older -> neither PR of acme/api can be confirmed; unconfirmed notes appear for both clones.
	c = makeTwo(readmodel.CrossRepo{Name: "api2", Status: readmodel.CrossOlder, Reason: "古い", ReadAt: now})
	s = crossScreen(c)
	if strings.Contains(s, "Linked in clone1") || strings.Contains(s, "Open in clone2") ||
		!strings.Contains(s, "api1  確かめられない自分の PR 1 件") || !strings.Contains(s, "api2  確かめられない自分の PR 1 件") {
		t.Errorf("OK+Older union:\n%s", s)
	}

	// 2. While filtering, when 0 MinePR rows match, mineSection is hidden even if notes
	//    (MineFork / unconfirmed) exist for the filtered repository.
	c = mineModel(CrossOptions{})
	// Remove unlinked MinePRs for api and infra; keep MineFork["api"]=1 and unconfirmed note for infra.
	c.others.Mine = []readmodel.MinePR{
		{Repo: "api", Number: 7, Title: "Already in yugao", Head: "linked", Base: "main", UpdatedAt: now},
		{Repo: "web", Number: 41, Title: "Fix sync retry", Head: "fix-sync", Base: "develop", UpdatedAt: now},
		{Repo: "infra", Number: 3, Title: "Old store", Head: "old", Base: "main", UpdatedAt: now},
	}
	c.clamp()
	// Filter r by api (has MineFork note, 0 unlinked MinePR rows).
	c.fRepo = "api"
	s = crossScreen(c)
	if strings.Contains(s, "▾ 自分の PR") || strings.Contains(s, "▸ 自分の PR") || strings.Contains(s, "0 /") || strings.Contains(s, "fork からの PR") {
		t.Errorf("filtered by api with only MineFork note must hide mine section:\n%s", s)
	}
	// Filter r by infra (has unconfirmed note, 0 MinePR rows shown).
	c.fRepo = "infra"
	s = crossScreen(c)
	if strings.Contains(s, "▾ 自分の PR") || strings.Contains(s, "▸ 自分の PR") || strings.Contains(s, "0 /") || strings.Contains(s, "確かめられない自分の PR") {
		t.Errorf("filtered by infra with only unconfirmed note must hide mine section:\n%s", s)
	}
	// Filter text matching nothing across all sections when notes exist must show tFilterNone.
	c.fRepo = ""
	typeFilter(c, "nomatch-anywhere")
	s = crossScreen(c)
	if strings.Contains(s, "▾ 自分の PR") || strings.Contains(s, "▸ 自分の PR") || !strings.Contains(s, "絞り込みに合う行はありません") {
		t.Errorf("no-match filter with MineFork/unconfirmed notes must show tFilterNone:\n%s", s)
	}
}

func TestCrossMineEndToEndTwoClonesUnion(t *testing.T) {
	t.Parallel()
	e := newMineEnv(t, "api1", "octo", "hello", true)
	e.repo.Feature("feat/linked", "c.go", "c\n")
	e.repo.Feature("feat/y", "b.go", "b\n")

	// Second clone of octo/hello with its own store and no linked PRs.
	api2Dir := filepath.Join(e.folder, "api2")
	r2 := gitfixture.New(t)
	r2.Write("a.go", "1\n2\n3\n")
	r2.Commit("base")
	r2.Git("remote", "add", "origin", "https://github.com/octo/hello.git")
	if err := os.Rename(r2.Dir, api2Dir); err != nil {
		t.Fatal(err)
	}
	s2, err := wire.Open(context.Background(), api2Dir, wire.WithEnv(e.env))
	if err != nil {
		t.Fatal(err)
	}
	s2.Close()

	// Link PR #2 ONLY in api1.
	s1, err := wire.Open(context.Background(), e.repo.Dir, wire.WithGitHubClient(e.client), wire.WithEnv(e.env))
	if err != nil {
		t.Fatal(err)
	}
	pr2 := e.pulls.Add(fakegithub.PR{Number: 2, Head: "feat/linked", Base: "main", Title: "Linked in api1"})
	e.pulls.EditReview(2, func(d *fakegithub.ReviewData) { d.HeadOID = e.repo.OID("feat/linked") })
	if _, _, err := s1.Sync.StartFromPR(context.Background(), actor.UserTUI, review.OpenPR{
		NodeID: pr2.ID, Number: 2, URL: pr2.URL, Title: pr2.Title, Head: "feat/linked", Base: "main", ByViewer: true,
	}); err != nil {
		s1.Close()
		t.Fatal(err)
	}
	s1.Close()

	// Register both clones for the same GitHub owner/name (mixed case).
	if err := e.cs.Cross.Register(context.Background(), me, []app.RegisteredRepo{
		{Key: e.repo.Dir, Name: "api1", GitHub: "octo/hello", Path: e.repo.Dir},
		{Key: api2Dir, Name: "api2", GitHub: "OCTO/HELLO", Path: api2Dir},
	}); err != nil {
		t.Fatal(err)
	}
	e.others.Repo("octo", "hello",
		fakegithub.OtherPR{Number: 2, Title: "Linked in api1", Head: "feat/linked", Base: "main", Author: "me", UpdatedAt: time.Now().UTC()},
		fakegithub.OtherPR{Number: 3, Title: "Unlinked PR", Head: "feat/y", Base: "main", Author: "me", UpdatedAt: time.Now().UTC().Add(-time.Hour)},
	)

	c := newCrossAll(context.Background(), e.mineOptions())
	t.Cleanup(c.Close)
	pump(c, c.loadReg(), 5*time.Second)
	pump(c, c.readOthers(true), 5*time.Second)
	if c.repos[e.repo.Dir].GitHub != "" || c.repos[api2Dir].GitHub != "" {
		t.Fatalf("expected Cross.Peek to leave GitHub empty, got api1=%q api2=%q", c.repos[e.repo.Dir].GitHub, c.repos[api2Dir].GitHub)
	}
	s := crossScreen(c)
	if strings.Contains(s, "Linked in api1") || !strings.Contains(s, "Unlinked PR") || !strings.Contains(s, "自分の PR 1") {
		t.Errorf("real wire/peek two-clone union failed:\n%s", s)
	}
	noGitHubMutations(t, e.fake)
}
