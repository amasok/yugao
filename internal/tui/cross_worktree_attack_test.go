package tui

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/env"
	"github.com/amasok/yugao/internal/testsupport/gitfixture"
	"github.com/amasok/yugao/internal/testsupport/testenv"
	"github.com/amasok/yugao/internal/wire"
)

// The screen to choose a worktree of a bare repository (openspec/changes/archive/2026-12-14-ghq-anywhere
// design-tui.md 3 章), through wire with real bare repositories of forms 1, 2 and 3.

type bareView struct {
	b   *gitfixture.Bare
	env env.Env
	cs  *wire.CrossServices
	// enters records the worktrees EnterWorktree was asked to open.
	enters []string
}

// newBareView is a registered bare repository of form (the place of form 3's worktrees
// set), the view's folder being a folder next to it.
func newBareView(t *testing.T, form int) *bareView {
	t.Helper()
	v := &bareView{b: gitfixture.NewBare(t, form), env: testenv.New(t)}
	folder := filepath.Dir(v.b.Dir)
	var err error
	if v.cs, err = wire.OpenCross(context.Background(), folder, wire.WithEnv(v.env)); err != nil {
		t.Fatal(err)
	}
	if err := v.cs.Cross.Register(context.Background(), me, []app.RegisteredRepo{{Key: v.b.Dir, Name: filepath.Base(v.b.Dir), Path: v.b.Dir}}); err != nil {
		t.Fatal(err)
	}
	if form == gitfixture.FormNameGit {
		if err := v.cs.Cross.SetRepoWorktrees(context.Background(), me, v.b.Dir, []string{v.b.WorktreeDir}); err != nil {
			t.Fatal(err)
		}
	}
	return v
}

// withStore makes the bare repository's store with one change, of gone/x, whose worktree
// is removed afterwards (so enter on its row has to choose a worktree).
func (v *bareView) withStore(t *testing.T) {
	t.Helper()
	g := v.b.AddWorktree("gone", "gone/x", true)
	g.Write("a.go", "x\n")
	g.Commit("a")
	s, err := wire.Open(context.Background(), g.Dir, wire.WithEnv(v.env))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if _, err := s.Review.StartReview(context.Background(), agent, app.StartInput{Head: "gone/x", Title: "bare の変更"}); err != nil {
		t.Fatal(err)
	}
	v.b.Git("worktree", "remove", "--force", g.Dir)
}

// withFeatStore makes the store with one change of feat/x, which has its worktree.
func (v *bareView) withFeatStore(t *testing.T) {
	t.Helper()
	v.b.Feature.Write("a.go", "x\n")
	v.b.Feature.Commit("a")
	s, err := wire.Open(context.Background(), v.b.Feature.Dir, wire.WithEnv(v.env))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if _, err := s.Review.StartReview(context.Background(), agent, app.StartInput{Head: "feat/x", Title: "feat の変更"}); err != nil {
		t.Fatal(err)
	}
}

func (v *bareView) storeDir() string { return filepath.Join(v.b.Common, "yugao") }

func (v *bareView) options() CrossOptions {
	cs := v.cs
	return CrossOptions{Cross: cs.Cross, Folder: cs.Folder, ConfigFile: cs.ConfigFile(), Version: wire.StoreVersion(),
		Stamp: cs.Stamp, Poll: 100 * time.Millisecond, Auto: -1, Worktrees: cs.Worktrees,
		Enter: func(ctx context.Context, name string, migrate bool, from int) (Options, func() error, error) {
			return Options{}, nil, errors.New("the bare repository must be gone into by a worktree")
		},
		EnterWorktree: func(ctx context.Context, name, wt string, how WorktreeEnter) (Options, func() error, error) {
			v.enters = append(v.enters, wt)
			w := wire.WorktreeOpen{Migrate: how.Migrate, From: how.From, Create: how.Create, Mine: how.Mine, Head: how.Head, Base: how.Base}
			s, err := cs.OpenWorktree(ctx, name, wt, w, wire.WithEnv(v.env))
			if err != nil {
				return Options{}, nil, errors.New(cs.EnterError(name, how.Migrate, err))
			}
			return Options{Review: s.Review, Query: s.Query, DataVersion: s.DataVersion, Sync: s.Sync, Poll: -1, SyncPoll: -1}, s.Close, nil
		}}
}

func execStore(t *testing.T, db, q string) {
	t.Helper()
	d, err := sql.Open("sqlite", "file:"+db+"?_pragma=busy_timeout(5000)")
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	if _, err := d.Exec(q); err != nil {
		t.Fatal(err)
	}
}

func setStoreVersion(t *testing.T, db string, v int) {
	t.Helper()
	execStore(t, db, fmt.Sprintf("PRAGMA user_version = %d", v))
}

func storeVersion(t *testing.T, db string) int {
	t.Helper()
	d, err := sql.Open("sqlite", "file:"+db+"?mode=ro")
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	var v int
	if err := d.QueryRow("PRAGMA user_version").Scan(&v); err != nil {
		t.Fatal(err)
	}
	return v
}

// firstRowEnter waits until the view has read the bare repository, then presses home and
// enter (enter before that only says it is being read).
func (r *crossRun) firstRowEnter(key string) {
	r.t.Helper()
	deadline := time.Now().Add(screenWait)
	for time.Now().Before(deadline) {
		r.c.mu.Lock()
		cr, ok := r.c.repos[key]
		r.c.mu.Unlock()
		if ok && cr.Bare {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	r.key("home", "enter")
}

// backToView is esc from the repository's list: R's screen 1 it was gone into from.
func (r *crossRun) backToView() {
	r.t.Helper()
	r.key("esc")
	r.waitFor("yugao ─ リポジトリの管理")
}

// inRepo waits for the repository's screen (its crumb), not the view.
func (r *crossRun) inRepo(folder string) {
	r.t.Helper()
	r.waitFor(filepath.Base(folder) + " ›")
}

var bareForms = map[string]int{"P_.git": gitfixture.FormDotGit, "P_.bare": gitfixture.FormDotBare, "name.git": gitfixture.FormNameGit}

// Every form with a store: enter on the row shows the worktrees, the cursor on the one of
// G/HEAD (main); enter goes in (the change is there); esc comes back to the view; esc on
// the screen to choose goes back too, and nothing was opened.
func TestBareWorktreePickEveryForm(t *testing.T) {
	t.Parallel()
	for name, form := range bareForms {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			v := newBareView(t, form)
			v.withStore(t)
			r := startCross(t, v.options())
			r.waitFor("● 1") // screen 1's count of the store's turns
			r.firstRowEnter(v.b.Dir)
			r.waitFor("worktree を選ぶ")
			r.waitFor("既定のブランチ")
			screen := r.screen()
			for _, want := range []string{"main", "feat/x", "bare・データあり"} {
				if !strings.Contains(screen, want) {
					t.Errorf("the screen lacks %q:\n%s", want, screen)
				}
			}
			// esc: back to the view, nothing opened.
			r.key("esc")
			r.waitFor("yugao ─ リポジトリの管理")
			if len(v.enters) != 0 {
				t.Errorf("opened %v", v.enters)
			}
			// enter again, then enter on the first cursor (G/HEAD's worktree, main).
			r.key("enter")
			r.waitFor("worktree を選ぶ")
			r.key("enter")
			r.inRepo(v.cs.Folder)
			r.waitFor("gone/x → main")
			if len(v.enters) != 1 || filepath.Base(v.enters[0]) != "main" {
				t.Errorf("opened %v, want the main worktree", v.enters)
			}
			r.backToView()
		})
	}
}

// A store not made yet: the choice asks first (nothing is made on n), and y makes
// G/yugao and goes in; an older store is migrated after the confirmation; a newer one does
// not go in and nothing changes.
func TestBareWorktreeStoreStates(t *testing.T) {
	t.Parallel()
	t.Run("none: n makes nothing, y makes G/yugao", func(t *testing.T) {
		t.Parallel()
		v := newBareView(t, gitfixture.FormDotGit)
		r := startCross(t, v.options())
		r.waitFor(filepath.Base(v.b.Dir))
		r.firstRowEnter(v.b.Dir)
		r.waitFor("worktree を選ぶ")
		r.waitFor("bare・データなし")
		r.key("enter")
		r.waitFor("データを作って開きますか")
		r.key("n")
		r.waitFor("yugao ─ リポジトリの管理")
		if _, err := os.Lstat(v.storeDir()); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("G/yugao was made by n: %v", err)
		}
		if len(v.enters) != 0 {
			t.Errorf("opened %v", v.enters)
		}
		r.key("enter")
		r.waitFor("worktree を選ぶ")
		r.key("enter")
		r.waitFor("データを作って開きますか")
		r.key("y")
		r.inRepo(v.cs.Folder)
		if _, err := os.Lstat(filepath.Join(v.storeDir(), "yugao.db")); err != nil {
			t.Errorf("no store after y: %v", err)
		}
	})
	t.Run("newer: does not go in", func(t *testing.T) {
		t.Parallel()
		v := newBareView(t, gitfixture.FormDotBare)
		v.withStore(t)
		setStoreVersion(t, filepath.Join(v.storeDir(), "yugao.db"), wire.StoreVersion()+1)
		r := startCross(t, v.options())
		r.waitFor(filepath.Base(v.b.Dir))
		r.firstRowEnter(v.b.Dir)
		r.waitFor("worktree を選ぶ")
		r.waitFor("bare・新しい版のデータ")
		r.key("enter")
		r.waitFor("新しい yugao のデータです")
		if len(v.enters) != 0 {
			t.Errorf("opened %v", v.enters)
		}
		if got := storeVersion(t, filepath.Join(v.storeDir(), "yugao.db")); got != wire.StoreVersion()+1 {
			t.Errorf("version = %d", got)
		}
	})
	t.Run("older: migrates only after y", func(t *testing.T) {
		t.Parallel()
		knowsLastMigration(t)
		v := newBareView(t, gitfixture.FormNameGit)
		v.withStore(t)
		db := filepath.Join(v.storeDir(), "yugao.db")
		setStoreVersion(t, db, wire.StoreVersion()-1)
		execStore(t, db, undoLastMigration)
		r := startCross(t, v.options())
		r.waitFor(filepath.Base(v.b.Dir))
		r.firstRowEnter(v.b.Dir)
		r.waitFor("worktree を選ぶ")
		r.waitFor("bare・古い版のデータ")
		r.key("enter")
		r.waitFor("今の版")
		// name.git is itself the git directory: the copy is left in G/yugao/backups.
		r.waitFor(" " + filepath.Base(v.b.Common) + "/yugao/backups/ に残します")
		if got := storeVersion(t, db); got != wire.StoreVersion()-1 {
			t.Fatalf("version before y = %d", got)
		}
		r.key("y")
		r.inRepo(v.cs.Folder)
		if got := storeVersion(t, db); got != wire.StoreVersion() {
			t.Errorf("version after y = %d, want %d", got, wire.StoreVersion())
		}
	})
}

// A change whose branch has a worktree goes into that worktree without the screen.
func TestBareWorktreeChangeGoesIntoItsBranchWorktree(t *testing.T) {
	t.Parallel()
	for name, form := range bareForms {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			v := newBareView(t, form)
			v.withFeatStore(t)
			r := startDash(t, v.options())
			r.waitFor("yugao ─ ダッシュボード")
			r.key("3") // the dashboard's local changes: the change's row
			r.waitFor("feat の変更")
			r.waitUntil("the bare repository read", screenWait, func(string) bool {
				r.c.mu.Lock()
				defer r.c.mu.Unlock()
				cr, ok := r.c.repos[v.b.Dir]
				return ok && cr.Bare
			})
			r.key("enter")
			r.inRepo(v.cs.Folder)
			if strings.Contains(r.screen(), "worktree を選ぶ") {
				t.Error("the screen to choose was shown")
			}
			if len(v.enters) != 1 || filepath.Base(v.enters[0]) != "feat" {
				t.Errorf("opened %v, want feat", v.enters)
			}
		})
	}
}

// One worktree: straight in, without the screen. None: a note, nothing is opened.
func TestBareWorktreeOneAndNone(t *testing.T) {
	t.Parallel()
	t.Run("one", func(t *testing.T) {
		t.Parallel()
		v := newBareView(t, gitfixture.FormDotGit)
		v.withStore(t)
		v.b.Git("worktree", "remove", "--force", v.b.Main.Dir)
		r := startCross(t, v.options())
		r.waitFor(filepath.Base(v.b.Dir))
		r.firstRowEnter(v.b.Dir)
		r.inRepo(v.cs.Folder)
		if strings.Contains(r.screen(), "worktree を選ぶ") {
			t.Error("the screen to choose was shown for one worktree")
		}
		if len(v.enters) != 1 || filepath.Base(v.enters[0]) != "feat" {
			t.Errorf("opened %v", v.enters)
		}
	})
	t.Run("none", func(t *testing.T) {
		t.Parallel()
		v := newBareView(t, gitfixture.FormDotBare)
		v.b.Git("worktree", "remove", "--force", v.b.Main.Dir)
		v.b.Git("worktree", "remove", "--force", v.b.Feature.Dir)
		r := startCross(t, v.options())
		r.waitFor(filepath.Base(v.b.Dir))
		r.firstRowEnter(v.b.Dir)
		r.waitFor("worktree がありません")
		if len(v.enters) != 0 {
			t.Errorf("opened %v", v.enters)
		}
		if _, err := os.Lstat(v.storeDir()); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("G/yugao made: %v", err)
		}
	})
	t.Run("form 3 without a place", func(t *testing.T) {
		t.Parallel()
		v := newBareView(t, gitfixture.FormNameGit)
		if err := v.cs.Cross.SetRepoWorktrees(context.Background(), me, v.b.Dir, []string{""}); err != nil {
			t.Fatal(err)
		}
		r := startCross(t, v.options())
		r.waitFor(filepath.Base(v.b.Dir))
		r.firstRowEnter(v.b.Dir)
		r.waitUntil("a note", screenWait, func(s string) bool {
			return strings.Contains(s, "場所") || strings.Contains(s, "worktree がありません")
		})
		if len(v.enters) != 0 {
			t.Errorf("opened %v", v.enters)
		}
	})
}

// The cursor starts on the worktree opened before in this process, over the G/HEAD's.
func TestBareWorktreeCursorRemembersLast(t *testing.T) {
	t.Parallel()
	v := newBareView(t, gitfixture.FormDotGit)
	v.withStore(t)
	r := startCross(t, v.options())
	r.waitFor(filepath.Base(v.b.Dir))
	r.firstRowEnter(v.b.Dir)
	r.waitFor("worktree を選ぶ")
	r.key("k", "enter") // feat (the cursor starts on main, G/HEAD's)
	r.inRepo(v.cs.Folder)
	r.backToView()
	r.key("enter")
	r.waitFor("worktree を選ぶ")
	r.key("enter")
	r.inRepo(v.cs.Folder)
	if len(v.enters) != 2 || v.enters[0] != v.enters[1] || filepath.Base(v.enters[1]) != "feat" {
		t.Errorf("opened %v, want feat twice", v.enters)
	}
}

// After the list was read (the screen shown) the worktree's gitfile is made to point at
// another repository: the way in looks again and does not go in; no store is made.
func TestBareWorktreeGitfileChangedAfterListing(t *testing.T) {
	t.Parallel()
	v := newBareView(t, gitfixture.FormDotGit)
	other := gitfixture.New(t)
	r := startCross(t, v.options())
	r.waitFor(filepath.Base(v.b.Dir))
	r.firstRowEnter(v.b.Dir)
	r.waitFor("worktree を選ぶ")
	r.waitFor("bare・データなし")
	if err := os.WriteFile(filepath.Join(v.b.Main.Dir, ".git"), []byte("gitdir: "+filepath.Join(other.Dir, ".git")+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	r.key("enter") // the confirmation to make the store
	r.waitUntil("the confirmation or the refusal", screenWait, func(s string) bool {
		return strings.Contains(s, "データを作って開きますか") || strings.Contains(s, "ありません") || strings.Contains(s, "開けません")
	})
	if strings.Contains(r.screen(), "データを作って開きますか") {
		r.key("y")
		r.waitUntil("not in", slow(3*time.Second), func(s string) bool { return !strings.Contains(s, "データを作って開きますか") })
	}
	time.Sleep(300 * time.Millisecond)
	if strings.Contains(r.screen(), "yugao ─ レビュー") {
		t.Errorf("went into a worktree that points at another repository:\n%s", r.screen())
	}
	for _, d := range []string{v.storeDir(), filepath.Join(other.Dir, ".git", "yugao")} {
		if _, err := os.Lstat(d); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("a store was made in %s: %v", d, err)
		}
	}
}
