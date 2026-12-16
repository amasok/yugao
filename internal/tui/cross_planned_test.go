package tui

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/testsupport/gitfixture"
	"github.com/amasok/yugao/internal/wire"
)

// The cross-repo view's 「PR 予定」 (openspec/changes/cross-planned design.md 4 章, 8 章の
// 4・6): real worktrees made by git worktree add, the place set with p.

// startPlanned is the start of a planned branch as cmd/yugao builds it.
func (cf *crossFolder) startPlanned(ctx context.Context, name, dir, branch string, create bool) (Options, func() error, error) {
	s, err := cf.cs.OpenPlanned(ctx, name, dir, branch, create)
	if err != nil {
		return Options{}, nil, errors.New(cf.cs.PlannedError(name, err))
	}
	return Options{Review: s.Review, Query: s.Query, DataVersion: s.DataVersion, Sync: s.Sync, Poll: -1, SyncPoll: -1},
		s.Close, nil
}

// plannedFolder is newCrossFolder with both repositories registered, a worktree with a
// commit of its own in each (repo's add-cache, web's feat/search) and the view's options.
func plannedFolder(t *testing.T) (*crossFolder, CrossOptions) {
	t.Helper()
	cf := newCrossFolder(t)
	cf.register(t, "repo", "web")
	for _, w := range []struct{ repo, branch, dir string }{
		{cf.f.repo.Dir, "add-cache", "add-cache"},
		{filepath.Join(cf.folder, "web"), "feat/search", "search"},
	} {
		gitfixture.At(t, w.repo).Git("worktree", "add", "-q", "-b", w.branch, filepath.Join(".worktrees", w.dir), "main")
		g := gitfixture.At(t, filepath.Join(w.repo, ".worktrees", w.dir))
		g.Write("new.txt", "new\n")
		g.Commit("add new")
	}
	opt := cf.options()
	opt.StartPlanned = cf.startPlanned
	return cf, opt
}

// cursorTo moves the cursor with keys (processed in order, so that the enter sent after
// them is on the same row) and waits until its row has want. It first waits until nothing
// on the view is being read: enter on a planned branch whose repository has not been read
// yet only says it is being read (askPlanned), and the planned rows can show before the
// repository's reading comes back on a busy machine (#149). The dashboard shows no mark
// of a reading, so the view itself is asked (waitRead).
func (r *crossRun) cursorTo(want string, keys ...string) {
	r.t.Helper()
	r.waitRead()
	r.key(keys...)
	r.waitUntil("the cursor on "+want, screenWait, func(s string) bool {
		for _, l := range strings.Split(s, "\n") {
			if strings.HasPrefix(l, "▶") && strings.Contains(l, want) {
				return true
			}
		}
		return false
	})
}

// waitRead waits until the registration and every registered repository have been read at
// least once (a reading again may run: what the view shows of it is the last one).
func (r *crossRun) waitRead() {
	r.t.Helper()
	r.waitModel("every repository read", func(c *CrossModel) bool {
		if !c.regOK {
			return false
		}
		for _, x := range c.reg.Repos {
			if _, ok := c.repos[x.RepoKey()]; !ok {
				return false
			}
		}
		return true
	})
}

// waitModel waits until ok holds of the view (under its lock), or fails.
func (r *crossRun) waitModel(what string, ok func(*CrossModel) bool) {
	r.t.Helper()
	deadline := time.Now().Add(screenWait)
	for time.Now().Before(deadline) {
		r.c.mu.Lock()
		done := ok(r.c)
		r.c.mu.Unlock()
		if done {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	r.t.Fatalf("the view did not come to %s in %v:\n%s", what, screenWait, r.screen())
}

// toPlanned opens the dashboard's section 3 and puts the cursor on the planned branch row
// that has want, once nothing is being read (enter on a planned branch whose repository
// has not been read only says it is being read).
func (r *crossRun) toPlanned(want string) {
	r.t.Helper()
	r.waitFor("yugao ─ ダッシュボード")
	r.key("3")
	r.waitFor(want)
	r.stepTo(want)
	r.cursorTo(want)
}

// plannedRowOf reports whether a row of the dashboard on screen s is a planned branch (the
// "PR 予定" in its column) whose line has branch ("" for any).
func plannedRowOf(s, branch string) bool {
	for _, l := range strings.Split(s, "\n") {
		if strings.Contains(l, "PR 予定") && strings.Contains(l, branch) && !strings.Contains(l, "PR 予定の場所") {
			return true
		}
	}
	return false
}

func createdBy(t *testing.T, db, head string) string {
	t.Helper()
	d, err := sql.Open("sqlite", "file:"+db+"?mode=ro")
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	var by string
	if err := d.QueryRow("SELECT created_by FROM changes WHERE head_branch = ? AND role = 'mine'", head).Scan(&by); err != nil {
		return "none: " + err.Error()
	}
	return by
}

// p sets the place; the section shows the worktrees without a change; enter y starts the
// review as user:tui and opens it; the store-less repository's store is made only after
// the confirmation said so; p y takes the place away again.
func TestCrossPlannedSetStartAndTakeAway(t *testing.T) {
	t.Parallel()
	cf, opt := plannedFolder(t)
	// The place p sets is taken away again even when the test stops on the way (#97).
	t.Cleanup(func() { _ = cf.cs.Cross.SetWorktrees(context.Background(), me, "") })
	r := startCross(t, opt)
	r.waitFor("● 1")
	if strings.Contains(r.screen(), "PR 予定") && !strings.Contains(r.screen(), "p・P PR 予定の場所") {
		t.Fatalf("the section shows without a place:\n%s", r.screen())
	}

	// P: the default place of every repository (design-tui.md 4 章).
	r.key("P")
	r.waitFor("PR 予定の場所: worktree を置くフォルダ")
	r.key("enter")
	r.waitFor("PR 予定の場所を .worktrees にしました")
	b, err := os.ReadFile(cf.cs.ConfigFile())
	if err != nil || !strings.Contains(string(b), "worktrees = '.worktrees'") || !strings.Contains(string(b), "web") {
		t.Fatalf("repos.toml = %s, %v", b, err)
	}

	// Start add-cache in repo (a store there), from its row of the dashboard's section 3.
	r.key("esc", "3")
	r.waitFor("add-cache")
	r.waitFor("search")
	r.stepTo("add-cache")
	r.key("enter")
	r.waitFor("repo の add-cache のレビューを始めますか")
	if strings.Contains(r.screen(), "データを作ります") {
		t.Error("repo has a store, but making one is shown")
	}
	r.key("y")
	r.waitFor("add-cache のレビューを始めました")
	if by := createdBy(t, cf.dbPath(), "add-cache"); by != "user:tui" {
		t.Errorf("created_by = %s", by)
	}
	// esc on the overview gone into from the dashboard goes straight back to it.
	r.key("esc")
	r.waitFor("yugao ─ ダッシュボード")
	r.waitUntil("add-cache no longer planned", screenWait, func(s string) bool {
		return strings.Contains(s, "feat/search") && !plannedRowOf(s, "add-cache")
	})

	// Start feat/search in web (no store): made once the user said y.
	webDB := filepath.Join(cf.folder, "web", ".git", "yugao", "yugao.db")
	r.stepTo("feat/search")
	r.key("enter")
	r.waitFor("web に yugao のデータを作ります")
	r.key("n")
	r.waitFor("やめました")
	if _, err := os.Lstat(filepath.Join(cf.folder, "web", ".git", "yugao")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("web/.git/yugao after n: %v", err)
	}
	r.stepTo("feat/search")
	r.key("enter")
	r.waitFor("web に yugao のデータを作ります")
	r.key("y")
	r.waitFor("feat/search のレビューを始めました")
	if by := createdBy(t, webDB, "feat/search"); by != "user:tui" {
		t.Errorf("web created_by = %s", by)
	}
	r.key("esc")
	r.waitFor("yugao ─ ダッシュボード")
	r.waitUntil("no planned row left", screenWait, func(s string) bool { return !plannedRowOf(s, "") })

	// R then P y: the place taken away, the registration kept.
	r.key("R")
	r.waitFor("yugao ─ リポジトリの管理")
	r.key("P")
	r.waitFor("PR 予定を出さないようにしますか")
	r.key("y")
	r.waitFor("PR 予定を出さないようにしました")
	b, err = os.ReadFile(cf.cs.ConfigFile())
	if err != nil || strings.Contains(string(b), "worktrees") || !strings.Contains(string(b), "repo") || !strings.Contains(string(b), "web") {
		t.Fatalf("repos.toml = %s, %v", b, err)
	}
}

// The worktree's branch changed after the confirmation: nothing started, the section read
// again.
func TestCrossPlannedBranchChanged(t *testing.T) {
	t.Parallel()
	cf, opt := plannedFolder(t)
	if err := cf.cs.Cross.SetWorktrees(context.Background(), me, ".worktrees"); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = cf.cs.Cross.SetWorktrees(context.Background(), me, "") })
	r := startDash(t, opt)
	r.toPlanned("add-cache")
	r.key("enter")
	r.waitFor("repo の add-cache のレビューを始めますか")
	gitfixture.At(t, filepath.Join(cf.f.repo.Dir, ".worktrees", "add-cache")).Git("checkout", "-q", "-b", "renamed")
	r.key("y")
	r.waitFor("ブランチが変わりました")
	r.waitFor("renamed")
	r.waitFor("yugao ─ ダッシュボード")
	if by := createdBy(t, cf.dbPath(), "add-cache"); !strings.HasPrefix(by, "none") {
		t.Errorf("a change was made: %s", by)
	}
}

// p with a broken folders.toml: refused, the file left as it was.
func TestCrossPlannedPlaceRefusedOnBrokenRegistration(t *testing.T) {
	t.Parallel()
	cf, opt := plannedFolder(t)
	broken := "[[folder]\nthis is not toml"
	// folders.toml is the package's tests' own (one settings folder for them all): put
	// back as it was.
	orig, err := os.ReadFile(cf.cs.ConfigFile())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.WriteFile(cf.cs.ConfigFile(), orig, 0o600) })
	if err := os.WriteFile(cf.cs.ConfigFile(), []byte(broken), 0o600); err != nil {
		t.Fatal(err)
	}
	r := startCross(t, opt)
	r.waitUntil("the refusal", screenWait, func(s string) bool { return strings.Contains(s, "repos.toml") })
	r.key("P")
	time.Sleep(200 * time.Millisecond)
	if strings.Contains(r.screen(), "PR 予定の場所: worktree") {
		t.Fatalf("the entry opened:\n%s", r.screen())
	}
	if b, _ := os.ReadFile(cf.cs.ConfigFile()); string(b) != broken {
		t.Errorf("repos.toml = %q", b)
	}
	_ = wire.StoreVersion
}
