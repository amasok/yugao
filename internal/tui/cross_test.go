package tui

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/charmbracelet/x/exp/teatest/v2"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/env"
	"github.com/amasok/yugao/internal/testsupport/gitfixture"
	"github.com/amasok/yugao/internal/testsupport/testenv"
	"github.com/amasok/yugao/internal/wire"
)

// The cross-repo view (openspec/changes/archive/2026-12-05-cross-repo-view design.md 8 章, 11 章 の「入る・
// 戻る」), on a folder of repositories made by gitfixture.

// crossProbe keeps what the cross-repo view last drew.
type crossProbe struct {
	c      *CrossModel
	screen *atomic.Value
	work   *work // the commands that have not ended, for settle
}

func (p crossProbe) Init() tea.Cmd { return p.work.keep(p.c.Init()) }

func (p crossProbe) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	if p.work.answered(msg) {
		return p, nil
	}
	_, cmd := p.c.Update(msg)
	return p, p.work.keep(cmd)
}

func (p crossProbe) View() tea.View {
	v := p.c.View()
	p.screen.Store(ansi.Strip(v.Content))
	return v
}

// crossFolder is a folder with the fixture's repository ("repo", a review on feat/x) and
// a second repository without data ("web").
type crossFolder struct {
	f      *fixture
	folder string
	cs     *wire.CrossServices
}

func newCrossFolder(t *testing.T) *crossFolder {
	t.Helper()
	return newCrossFolderWith(t, nil)
}

// newCrossFolderWith is newCrossFolder with the variables of the cross view and of the
// way into a repository changed by change (testenv.Vars of the test).
func newCrossFolderWith(t *testing.T, change func(vars map[string]string)) *crossFolder {
	t.Helper()
	f := newFixture(t)
	if change != nil {
		vars := testenv.Vars(t)
		change(vars)
		f.env = env.Map(vars)
	}
	folder := filepath.Dir(f.repo.Dir)
	web := filepath.Join(folder, "web")
	if err := os.Mkdir(web, 0o755); err != nil {
		t.Fatal(err)
	}
	w := gitfixture.At(t, web)
	w.Git("init", "-q", "-b", "main")
	w.Write("README", "web\n")
	w.Commit("init")
	// The fixture's environment: its own XDG folders, as the tests in parallel need.
	cs, err := openCross(context.Background(), folder, f.env)
	if err != nil {
		t.Fatal(err)
	}
	return &crossFolder{f: f, folder: folder, cs: cs}
}

// enter is the way into a repository as cmd/yugao builds it.
func (cf *crossFolder) enter(ctx context.Context, name string, migrate bool, from int) (Options, func() error, error) {
	fail := func(err error) (Options, func() error, error) {
		return Options{}, nil, errors.New(cf.cs.EnterError(name, migrate, err))
	}
	dir, common, err := cf.cs.Repo(name)
	if err != nil {
		return fail(err)
	}
	opts := []wire.Option{wire.WithCommonDir(common), wire.WithoutMigrate()}
	if migrate {
		opts = []wire.Option{wire.WithCommonDir(common), wire.WithMigrateFrom(from)}
	}
	s, err := wire.Open(ctx, dir, append([]wire.Option{wire.WithEnv(cf.f.env)}, opts...)...)
	if err != nil {
		return fail(err)
	}
	return Options{Review: s.Review, Query: s.Query, DataVersion: s.DataVersion, Sync: s.Sync, Poll: -1, SyncPoll: -1},
		s.Close, nil
}

func (cf *crossFolder) options() CrossOptions {
	return CrossOptions{Cross: cf.cs.Cross, Folder: cf.cs.Folder, ConfigFile: cf.cs.ConfigFile(), Version: wire.StoreVersion(),
		Enter: cf.enter, Stamp: cf.cs.Stamp, Poll: 100 * time.Millisecond, Auto: -1}
}

// crossRun is the cross-repo view running in teatest.
type crossRun struct {
	run
	c *CrossModel
}

func startCross(t *testing.T, opt CrossOptions) *crossRun {
	t.Helper()
	clk := newAheadClock(opt.Now)
	opt.Now = clk.Now
	return startOn(t, newCrossAll(context.Background(), opt), clk)
}

// startDash is startCross on the dashboard, the first screen as it opens.
func startDash(t *testing.T, opt CrossOptions) *crossRun {
	t.Helper()
	clk := newAheadClock(opt.Now)
	opt.Now = clk.Now
	return startOn(t, NewCross(context.Background(), opt), clk)
}

// startOn runs c, whose clock is clk.
func startOn(t *testing.T, c *CrossModel, clk *aheadClock) *crossRun {
	t.Helper()
	p := crossProbe{c: c, screen: &atomic.Value{}, work: newWork()}
	p.screen.Store("")
	tm := teatest.NewTestModel(t, p, teatest.WithInitialTermSize(140, 40))
	p.work.runs(tm)
	r := &crossRun{run: run{t: t, tm: tm, clk: clk, p: probe{screen: p.screen, raw: &atomic.Value{}, work: p.work}}, c: c}
	t.Cleanup(func() {
		_ = tm.Quit()
		c.Close()
	})
	return r
}

// empty → a → choose both → the list → enter into the change's overview → esc → the
// repository's list → esc → the view again (design.md 11 章 の「入る・戻る」).
func TestCrossRegisterEnterAndBack(t *testing.T) {
	t.Parallel()
	cf := newCrossFolder(t)
	gitBefore := listDir(t, filepath.Join(cf.folder, "web", ".git"))
	r := startCross(t, cf.options())
	r.waitFor("まだ登録したリポジトリがありません")
	r.key("a")
	r.waitFor("リポジトリを登録する")
	r.waitFor("web")
	r.key(" ", "j", " ")
	r.waitFor("選んだもの 2")
	r.key("enter")
	r.waitFor("yugao ─ リポジトリの管理")
	r.waitFor("データなし")
	// Nothing was made in the repository without data.
	if after := listDir(t, filepath.Join(cf.folder, "web", ".git")); after != gitBefore {
		t.Errorf(".git changed:\n%s\n%s", gitBefore, after)
	}
	b, err := os.ReadFile(cf.cs.ConfigFile())
	if err != nil || !strings.Contains(string(b), "repo") || !strings.Contains(string(b), "web") || !strings.Contains(string(b), "path = ") {
		t.Fatalf("repos.toml = %s, %v", b, err)
	}
	if fi, err := os.Stat(cf.cs.ConfigFile()); err != nil || fi.Mode().Perm() != 0o600 {
		t.Errorf("repos.toml mode = %v, %v", fi, err)
	}

	// The repository's row: into its list.
	r.waitFor("● 1")
	r.key("home", "enter")
	r.waitFor("yugao ─ レビュー")
	r.waitFor("feat/x → main")
	r.waitFor(filepath.Base(cf.folder) + " ›")
	r.key("esc")
	r.waitFor("yugao ─ リポジトリの管理")

	// The row without data does not go in.
	r.key("end")
	r.waitUntil("the web row", screenWait, func(s string) bool { return strings.Contains(s, "▌ web") })
	r.key("enter")
	r.waitFor("web にはまだ yugao のレビューがありません")
	if _, err := os.Lstat(filepath.Join(cf.folder, "web", ".git", "yugao")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("web/.git/yugao: %v", err)
	}

	// Another process's write shows within seconds (the stamps).
	cf.f.repo.Feature("feat/y", "b.go", "b\n")
	if _, err := cf.f.other.Review.StartReview(context.Background(), agent, app.StartInput{Head: "feat/y", Title: "ほかの変更"}); err != nil {
		t.Fatal(err)
	}
	r.waitFor("● 2") // screen 1's count of the repository's turns
}

// setVersion writes the store's user_version (a store of an older or newer yugao).
func (cf *crossFolder) setVersion(t *testing.T, v int) {
	t.Helper()
	db, err := sql.Open("sqlite", "file:"+cf.dbPath()+"?_pragma=busy_timeout(5000)")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec(fmt.Sprintf("PRAGMA user_version = %d", v)); err != nil {
		t.Fatal(err)
	}
}

// exec runs one statement on the store.
func (cf *crossFolder) exec(t *testing.T, q string) {
	t.Helper()
	db, err := sql.Open("sqlite", "file:"+cf.dbPath()+"?_pragma=busy_timeout(5000)")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec(q); err != nil {
		t.Fatal(err)
	}
}

func (cf *crossFolder) dbPath() string {
	return filepath.Join(cf.f.repo.Dir, ".git", "yugao", "yugao.db")
}

func (cf *crossFolder) version(t *testing.T) int {
	t.Helper()
	db, err := sql.Open("sqlite", "file:"+cf.dbPath()+"?mode=ro")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var v int
	if err := db.QueryRow("PRAGMA user_version").Scan(&v); err != nil {
		t.Fatal(err)
	}
	return v
}

func (cf *crossFolder) register(t *testing.T, names ...string) {
	t.Helper()
	var repos []app.RegisteredRepo
	for _, n := range names {
		p := filepath.Join(cf.folder, n)
		repos = append(repos, app.RegisteredRepo{Key: p, Name: n, Path: p})
	}
	if err := cf.cs.Cross.Register(context.Background(), me, repos); err != nil {
		t.Fatal(err)
	}
}

func sumFile(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	s := sha256.Sum256(b)
	return hex.EncodeToString(s[:])
}

// undoLastMigration takes out of a store what the last migration (undoneMigration: 35, the
// suggestions to withdraw drafts, withdraw-accepted) added, so that one set to the version
// before migrates again.
const undoLastMigration = `DROP TABLE withdraw_suggestions;`

// undoneMigration is the migration undoLastMigration knows.
const undoneMigration = 35

// knowsLastMigration stops a test that makes an older store when a migration was added
// since undoLastMigration was written (change-refs design.md 9.2): it would fail later
// with an error of SQL that does not say where to look.
func knowsLastMigration(t *testing.T) {
	t.Helper()
	if v := wire.StoreVersion(); v != undoneMigration {
		t.Fatalf("the store's migrations are %d, undoLastMigration knows %d: write undoLastMigration and undoneMigration again", v, undoneMigration)
	}
}

// The row of an older store: enter shows the confirmation; n changes nothing; y copies
// it to backups/, migrates it and opens the repository's list (design.md 8.5).
func TestCrossMigratesAfterConfirming(t *testing.T) {
	t.Parallel()
	knowsLastMigration(t)
	cf := newCrossFolder(t)
	want := wire.StoreVersion()
	cf.setVersion(t, want-1)
	cf.exec(t, undoLastMigration)
	// The copies taken while the fixture's store was made are not the test's.
	if err := os.RemoveAll(filepath.Join(cf.f.repo.Dir, ".git", "yugao", "backups")); err != nil {
		t.Fatal(err)
	}
	cf.register(t, "repo")
	r := startCross(t, cf.options())
	r.waitFor("版が違います (古い yugao のデータ)")
	before := sumFile(t, cf.dbPath())
	r.key("enter")
	r.waitFor(fmt.Sprintf("今の版 %d → この yugao の版 %d", want-1, want))
	r.waitFor("repo/.git/yugao/backups/")
	r.key("n")
	r.waitFor("やめました")
	if sumFile(t, cf.dbPath()) != before || cf.version(t) != want-1 {
		t.Fatal("n changed the store")
	}
	if _, err := os.Lstat(filepath.Join(cf.f.repo.Dir, ".git", "yugao", "backups")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("backups/: %v", err)
	}
	r.key("enter")
	r.waitFor("今の版")
	r.yAgain() // (it came after a reading: no y is taken for a second)
	r.waitFor("yugao ─ レビュー")
	if v := cf.version(t); v != want {
		t.Errorf("user_version = %d, want %d", v, want)
	}
	if es, err := os.ReadDir(filepath.Join(cf.f.repo.Dir, ".git", "yugao", "backups")); err != nil || len(es) != 1 {
		t.Errorf("backups/ = %v, %v", es, err)
	}
	r.key("esc")
	r.waitFor("yugao ─ リポジトリの管理")
}

// The row of a newer store does not go in, nor asks to migrate.
func TestCrossNewerStoreDoesNotGoIn(t *testing.T) {
	t.Parallel()
	cf := newCrossFolder(t)
	cf.setVersion(t, wire.StoreVersion()+1)
	cf.register(t, "repo")
	r := startCross(t, cf.options())
	r.waitFor("版が違います (新しい yugao のデータ)")
	before := sumFile(t, cf.dbPath())
	r.key("enter")
	r.waitFor("新しい yugao で開いてください")
	if strings.Contains(r.screen(), "今の版") {
		t.Error("the confirmation opened")
	}
	if sumFile(t, cf.dbPath()) != before {
		t.Error("the store changed")
	}
}

// A store whose version changed after it was read is not gone into, nor migrated
// (WithoutMigrate, design.md 8.4).
func TestCrossDoesNotGoIntoAStoreThatChanged(t *testing.T) {
	t.Parallel()
	cf := newCrossFolder(t)
	cf.register(t, "repo")
	r := startCross(t, cf.options())
	r.waitFor("yugao ─ リポジトリの管理")
	r.waitFor("● 1")
	want := wire.StoreVersion()
	cf.setVersion(t, want-1)
	r.key("home", "enter")
	r.waitFor("repo を開けませんでした: 版が違います (古い yugao のデータ)")
	if v := cf.version(t); v != want-1 {
		t.Errorf("user_version = %d", v)
	}
	r.waitFor("enter で移して開けます")
}

// esc on the list waits for a write running (StartFromPR, LinkPR, a close, …) as for a
// sync: the screen is not closed under it (design.md 8.4).
func TestCrossEscWaitsForAWrite(t *testing.T) {
	t.Parallel()
	cf := newCrossFolder(t)
	c := readyCross(t, cf)
	crossPress(c, "home", "enter") // R's row of the repository: its list
	if c.inner == nil {
		t.Fatal("did not go in")
	}
	release := make(chan struct{})
	write := c.inner.write("書きました", func(context.Context) error { <-release; return nil }, nil)
	crossPress(c, "esc")
	if c.inner == nil || !c.leaving {
		t.Fatalf("esc went back with a write running (inner %v, leaving %v)", c.inner != nil, c.leaving)
	}
	if !strings.Contains(crossScreen(c), "書き込みが終わるのを待っています") {
		t.Errorf("no word about waiting:\n%s", crossScreen(c))
	}
	close(release)
	_, cmd := c.Update(innerMsg{gen: c.gen, msg: write()})
	if c.inner != nil {
		t.Error("did not go back once the write ended")
	}
	pump(c, cmd, 2*time.Second)
	if !strings.Contains(crossScreen(c), "yugao ─ リポジトリの管理") {
		t.Errorf("not the view:\n%s", crossScreen(c))
	}
}

// Going in that fails reads every repository again: the readings stopped for it are not
// left as 読んでいます….
func TestCrossFailedEnterReadsAgain(t *testing.T) {
	t.Parallel()
	cf := newCrossFolder(t)
	cf.register(t, "repo", "web")
	c := newCrossAll(context.Background(), cf.options())
	c.opt.Poll = -1
	t.Cleanup(c.Close)
	pump(c, c.loadReg(), 5*time.Second)
	// web's reading was stopped by going into repo, whose store is gone meanwhile.
	webKey := filepath.Join(cf.folder, "web")
	delete(c.repos, webKey)
	if err := os.RemoveAll(filepath.Join(cf.f.repo.Dir, ".git", "yugao")); err != nil {
		t.Fatal(err)
	}
	_, cmd := c.Update(keyMsg("home"))
	pump(c, cmd, time.Second)
	_, cmd = c.Update(keyMsg("enter"))
	pump(c, cmd, 5*time.Second)
	if c.inner != nil {
		t.Fatal("went into a repository without a store")
	}
	if _, ok := c.repos[webKey]; !ok {
		t.Errorf("web was not read again:\n%s", crossScreen(c))
	}
}

func listDir(t *testing.T, dir string) string {
	t.Helper()
	var out []string
	filepath.WalkDir(dir, func(p string, d os.DirEntry, err error) error {
		if err == nil {
			out = append(out, strings.TrimPrefix(p, dir))
		}
		return nil
	})
	return strings.Join(out, "\n")
}
