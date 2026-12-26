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
	c.reg.ok = true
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

func TestCrossMineSectionNotShownBeforeOthersRead(t *testing.T) {
	t.Parallel()
	c := mineModel(CrossOptions{})
	c.others = nil
	c.clamp()
	if s := crossScreen(c); strings.Contains(s, "自分の PR") {
		t.Errorf("shown without a reading:\n%s", s)
	}
}

func TestCrossMineEnterAsksAndNDoesNothing(t *testing.T) {
	t.Parallel()
	c := mineModel(CrossOptions{})
	// A repository with no store is asked about: its making is said.
	moveTo(t, c, "n\x00web\x0041")
	crossPress(c, "enter")
	if c.mineAsk == nil || !c.mineAsk.create || c.mineAsk.expect != "acme/web" {
		t.Fatalf("mineAsk = %+v", c.mineAsk)
	}
	s := crossScreen(c)
	for _, want := range []string{"web の PR #41「Fix sync retry」のレビューを始めますか", "head  fix-sync", "base  develop",
		"web に yugao のデータを作ります (.git/yugao)",
		"GitHub で PR を読み直してから始め、取り込みます。GitHub には書きません。", "y で始めて web の画面に入る ・ n やめる"} {
		if !strings.Contains(s, want) {
			t.Errorf("no %q:\n%s", want, s)
		}
	}
	cmd := c.key(keyMsg("n"))
	if cmd != nil || c.mineAsk != nil || c.way.line != "" || c.way.wait != nil || c.status != "やめました" {
		t.Errorf("n: cmd=%v ask=%v opening=%q wait=%v status=%q", cmd != nil, c.mineAsk, c.way.line, c.way.wait, c.status)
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
	if cmd := c.key(keyMsg("enter")); cmd != nil {
		t.Fatalf("went in at once while syncing")
	}
	if c.way.wait == nil || c.way.wait.mine != 9 || !c.way.wait.auto || c.way.wait.head != "import" || c.way.wait.base != "main" || c.way.wait.expect != "acme/api" || !strings.Contains(c.way.line, "api を開いています") {
		t.Fatalf("waitIn = %+v opening = %q", c.way.wait, c.way.line)
	}
	// Another enter (and any key) does nothing while going in.
	if cmd := c.key(keyMsg("enter")); cmd != nil || c.mineAsk != nil {
		t.Errorf("enter while going in: cmd=%v ask=%v", cmd != nil, c.mineAsk)
	}
	// The sync ended: it goes in (no way in here: it is told).
	_, cmd := giveView(c, ownSynced{})
	if cmd != nil {
		cmd()
	}
	if c.way.wait != nil || c.way.line != "" || !strings.Contains(c.status, "入れません") {
		t.Errorf("after the sync: waitIn=%v opening=%q status=%q", c.way.wait, c.way.line, c.status)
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
	cs, err := openCross(context.Background(), folder, e, wire.WithGitHubClient(env.client))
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

// selectedLine is the lines of the row under the cursor (marked by the bar ▌; a row of 2
// lines has both, #206), joined.
func selectedLine(s string) string {
	var out []string
	for _, l := range strings.Split(s, "\n") {
		if l = unframed(l); strings.HasPrefix(l, "▌") {
			out = append(out, l)
		}
	}
	return strings.Join(out, "\n")
}

// dashCursor is the ID of the dashboard's row under the cursor ("" for none) and whether
// its head or title has want, read of the view (under its lock).
func dashCursor(c *CrossModel, want string) (id string, has bool) {
	rows := c.dashRows()
	if len(rows) == 0 {
		return "", false
	}
	row := rows[c.dash.cursor(rows)]
	return row.ID(), strings.Contains(string(row.Head), want) || strings.Contains(string(row.Title), want)
}

// stepTo waits till the dashboard's rows are held (no longer sorted as the stores come
// in), then moves its cursor down with j until its row has want, so that an enter sent
// next is on that row. It follows the view itself, not the screen: a line under
// the cursor that changes for another reason (the preview read beside it) is not a move,
// and a j more would pass the row (#220).
func (r *crossRun) stepTo(want string) {
	r.t.Helper()
	// Till the rows are no longer sorted as the stores come in, the row under the cursor
	// can change with no key; once held, only a key moves it (live again only on ctrl+r).
	r.waitModel("the rows held", func(c *CrossModel) bool { return !c.dash.live })
	for i := 0; i < 30; i++ {
		var id string
		var has bool
		r.waitModel("the dashboard's cursor read", func(c *CrossModel) bool {
			id, has = dashCursor(c, want)
			return true
		})
		if has {
			return
		}
		r.key("j")
		r.waitModel("the cursor moved past "+id, func(c *CrossModel) bool {
			now, _ := dashCursor(c, want)
			return now != id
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

// countFindPullRequests are the searches of the pull requests to start from or to link.
func countFindPullRequests(fake *fakegithub.Server, from int) int {
	n := 0
	for _, q := range fake.Queries()[from:] {
		if q.Operation == "FindPullRequests" || q.Operation == "OpenPullsOfHead" {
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

	r := startDash(t, e.mineOptions())
	r.waitFor("yugao ─ ダッシュボード")
	r.key("g")
	r.key("2") // section 2: my pull requests
	r.waitFor("Start from cross")

	// enter starts it as user:tui without a question (it is sure to be the branch's), opens
	// the overview, and esc back hides it from 自分の PR.
	db := filepath.Join(e.repo.Dir, ".git", "yugao", "yugao.db")
	r.key("enter")
	r.waitFor("PR #2 から始めました")
	r.waitFor("feat/y → main")
	r.waitFor("GitHub ─ 取り込んだ")
	if by := createdBy(t, db, "feat/y"); by != string(actor.UserTUI) {
		t.Errorf("created_by = %s, want %s", by, actor.UserTUI)
	}
	noGitHubMutations(t, e.fake)

	// esc on the overview gone into from the dashboard goes straight back to it.
	r.key("esc")
	r.waitFor("yugao ─ ダッシュボード")
}

// One that is not sure to be the branch's (another commit here) is asked about in the
// repository's screen, with why: n starts nothing, y starts it.
func TestCrossMineEndToEndAsksWhenNotSure(t *testing.T) {
	t.Parallel()
	e := newMineEnv(t, "repo", "octo", "hello", true)
	e.repo.Feature("feat/y", "b.go", "b\n")
	e.register(t, "repo", "octo/hello")
	e.others.Repo("octo", "hello", fakegithub.OtherPR{
		Number: 2, Title: "Pushed elsewhere", Head: "feat/y", Base: "main", Author: "me", UpdatedAt: time.Now().UTC(),
	})
	pr := e.pulls.Add(fakegithub.PR{Number: 2, Head: "feat/y", Base: "main", Title: "Pushed elsewhere"})
	e.pulls.EditReview(pr.Number, func(d *fakegithub.ReviewData) { d.HeadOID = e.repo.OID("main") })
	db := filepath.Join(e.repo.Dir, ".git", "yugao", "yugao.db")

	opt, clk := e.mineOptions(), newAheadClock(nil)
	enter := opt.Enter
	opt.Now = clk.Now
	opt.Enter = func(ctx context.Context, name string, migrate bool, from int) (Options, func() error, error) {
		o, done, err := enter(ctx, name, migrate, from)
		o.Now = clk.Now
		return o, done, err
	}
	r := startOn(t, NewCross(context.Background(), opt), clk)
	r.waitFor("yugao ─ ダッシュボード")
	r.key("g")
	r.key("2")
	r.waitFor("Pushed elsewhere")
	const asked = "PR #2 は、手元と GitHub のコミットが違うので自動ではつなぎません"
	r.key("enter")
	r.waitFor(asked)
	r.key("n")
	r.waitFor("やめました")
	if by := createdBy(t, db, "feat/y"); !strings.HasPrefix(by, "none") {
		t.Fatalf("created_by after n = %s", by)
	}
	r.key("esc")
	r.waitFor("yugao ─ ダッシュボード")
	r.key("enter")
	r.waitFor(asked)
	r.yAgain()
	r.waitFor("feat/y → main")
	r.waitFor("PR #2 から始めました")
	if by := createdBy(t, db, "feat/y"); by != string(actor.UserTUI) {
		t.Errorf("created_by = %s", by)
	}
	noGitHubMutations(t, e.fake)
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

	r := startDash(t, e.mineOptions())
	r.waitFor("yugao ─ ダッシュボード")
	r.key("g")
	r.key("2") // section 2: my pull requests
	r.waitFor("Fix sync retry")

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
	r.waitFor("yugao ─ ダッシュボード")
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

		// Another process links PR #2 after the view read it.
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

		crossPress(c, "enter")
		if c.inner == nil || c.inner.changeID != string(linked.ID) || !strings.Contains(crossScreen(c), "もう yugao の変更とつながっています") {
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
		e.pulls.SetState(2, "CLOSED")
		crossPress(c, "enter")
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
		e.pulls.SetState(2, "CLOSED")
		e.pulls.Add(fakegithub.PR{Number: 9, Head: "feat/y", Base: "main", Title: "New PR"})
		e.pulls.EditReview(9, func(d *fakegithub.ReviewData) { d.HeadOID = e.repo.OID("feat/y") })
		crossPress(c, "enter")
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
		e.pulls.EditReview(5, func(d *fakegithub.ReviewData) { d.HeadOID = strings.Repeat("a", 40) })

		c := newCrossAll(context.Background(), e.mineOptions())
		t.Cleanup(c.Close)
		pump(c, c.loadReg(), 5*time.Second)
		pump(c, c.readOthers(true), 5*time.Second)
		moveTo(t, c, "n\x00"+e.repo.Dir+"\x005")
		crossPress(c, "enter")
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
		crossPress(c, "enter")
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
	crossPress(c, "enter")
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
		if strings.Contains(string(body), "OpenPullsOfHead") {
			select {
			case <-entered:
			default:
				close(entered)
			}
			<-release
		}
		return baseClient.Transport.RoundTrip(req)
	})}
	e.cs, _ = openCross(context.Background(), e.folder, e.env, wire.WithGitHubClient(e.client))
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
	_, cmd := c.Update(keyMsg("enter"))
	_, inCmd := c.Update(cmd())
	if c.inner == nil || c.inner.inflight == 0 {
		t.Fatalf("expected inflight startMine in inner screen: inner=%v", c.inner)
	}
	// Run the inner batch commands concurrently so startMine blocks on OpenPullsOfHead.
	gen := c.gen
	batch := readOf(inCmd().(innerMsg)).(tea.BatchMsg)
	startDone := make(chan tea.Msg, len(batch))
	for _, sc := range batch {
		sc := sc
		go func() {
			if sc != nil {
				startDone <- c.wrap(gen, sc)()
			} else {
				startDone <- nil
			}
		}()
	}
	<-entered
	crossPress(c, "esc")
	if c.inner == nil || !c.into.leaving {
		t.Fatalf("esc left while startMine was running: inner=%v leaving=%v", c.inner != nil, c.into.leaving)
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
	crossPress(c, "esc", "2") // the dashboard's section 2
	s := crossScreen(c)
	// Each pull request is one row of the dashboard, though both clones are the same GitHub
	// repository: PR 2, linked in api1, is not a second row of api2's.
	if strings.Count(s, "Linked in api1") != 1 || strings.Count(s, "Unlinked PR") != 1 || !strings.Contains(s, "自分の PR 2") {
		t.Errorf("real wire/peek two-clone union failed:\n%s", s)
	}
	noGitHubMutations(t, e.fake)
}
