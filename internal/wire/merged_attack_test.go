//go:build unix

package wire

import (
	"database/sql"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/amasok/yugao/internal/readmodel"
)

// Attacks on X and the dashboard after a merge (#258) through the real git and store.

// keptTree is a merge whose worktree and branch were kept for a file not tracked, with the
// file removed again: X would now remove them.
func keptTree(t *testing.T) (*treeFixture, *Services) {
	t.Helper()
	f := cleanableTree(t, true)
	s := f.openIn(t, f.repo.Dir)
	f.merge(t, s)
	f.tree.Write("notes.md", "x\n")
	run(t, s)
	if f.left(t) != "worktree branch" {
		t.Fatalf("left %q", f.left(t))
	}
	if err := os.Remove(filepath.Join(f.tree.Dir, "notes.md")); err != nil {
		t.Fatal(err)
	}
	return f, s
}

// What changed between the question and y keeps the worktree and the branch.
func TestAttackRetryChangedAfterTheQuestion(t *testing.T) {
	t.Parallel()
	for name, change := range map[string]func(t *testing.T, f *treeFixture){
		"another TUI opened it": func(_ *testing.T, f *treeFixture) { f.busy = true },
		"a file not tracked":    func(_ *testing.T, f *treeFixture) { f.tree.Write("new.md", "x\n") },
		"a change":              func(_ *testing.T, f *treeFixture) { f.tree.Write("a.go", "changed\n") },
		"a commit": func(_ *testing.T, f *treeFixture) {
			f.tree.Write("b.go", "new\n")
			f.tree.Commit("more")
		},
		"locked":         func(_ *testing.T, f *treeFixture) { f.repo.Git("worktree", "lock", f.tree.Dir) },
		"another branch": func(_ *testing.T, f *treeFixture) { f.tree.Git("checkout", "-q", "-b", "other") },
		"detached":       func(_ *testing.T, f *treeFixture) { f.tree.Git("checkout", "-q", "--detach") },
		"a command in the settings": func(_ *testing.T, f *treeFixture) {
			f.repo.Git("config", "core.fsmonitor", "/bin/false")
		},
		"a symbolic link in its place": func(t *testing.T, f *treeFixture) {
			moved := f.tree.Dir + "-moved"
			if err := os.Rename(f.tree.Dir, moved); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink(moved, f.tree.Dir); err != nil {
				t.Fatal(err)
			}
		},
		"taken out of the registration": func(t *testing.T, f *treeFixture) {
			cs := f.openHere(t, f.repo.Dir, f.s)
			if err := cs.Here.SetRepoWorktrees(ctx, user, cs.HereKey(), []string{"elsewhere"}); err != nil {
				t.Fatal(err)
			}
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f, s := keptTree(t)
			plan, err := s.Cleanup.PrepareRetry(ctx, user, f.change)
			if err != nil {
				t.Fatal(err)
			}
			change(t, f)
			r, err := s.Cleanup.RetryCleanup(ctx, user, plan)
			if f.left(t) != "worktree branch" {
				t.Errorf("removed: %+v, %v, left %q", r, err, f.left(t))
			}
		})
	}
}

// Two yugao press y at once.
func TestAttackRetryAtOnce(t *testing.T) {
	t.Parallel()
	f, s := keptTree(t)
	other := f.openIn(t, f.repo.Dir)
	plan, err := s.Cleanup.PrepareRetry(ctx, user, f.change)
	if err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	res := make([]readmodel.CleanupResult, 2)
	errs := make([]error, 2)
	for i, x := range []*Services{s, other} {
		wg.Go(func() { res[i], errs[i] = x.Cleanup.RetryCleanup(ctx, user, plan) })
	}
	wg.Wait()
	// The loser may find nothing left; neither leaves a step failed.
	for _, r := range res {
		for _, c := range r.Changes {
			for _, st := range c.Steps {
				if st.State != "done" {
					t.Errorf("step %+v (%v)", st, errs)
				}
			}
		}
	}
	if f.left(t) != "" {
		// What the loser waited for goes with one more X.
		if plan, err = s.Cleanup.PrepareRetry(ctx, user, f.change); err != nil {
			t.Fatalf("left %q and no X: %v", f.left(t), err)
		}
		if _, err = s.Cleanup.RetryCleanup(ctx, user, plan); err != nil || f.left(t) != "" {
			t.Fatalf("left %q: %v", f.left(t), err)
		}
	}
}

// The worktree removed by hand: X still removes the branch kept with it.
func TestAttackRetryAfterRemovedByHand(t *testing.T) {
	t.Parallel()
	f, s := keptTree(t)
	f.repo.Git("worktree", "remove", f.tree.Dir)
	plan, err := s.Cleanup.PrepareRetry(ctx, user, f.change)
	if err != nil {
		t.Fatal(err)
	}
	if r, err := s.Cleanup.RetryCleanup(ctx, user, plan); err != nil || f.left(t) != "" {
		t.Errorf("result %+v, %v, left %q", r, err, f.left(t))
	}
}

// X from the TUI started in the very worktree that was kept (where the user went to deal
// with its files): as after the merge, the TUI is to leave it (design-merge.md 3.8), not to
// keep it for ever as one in use.
func TestAttackRetryFromTheKeptWorktree(t *testing.T) {
	t.Parallel()
	f, _ := keptTree(t)
	s := f.openIn(t, f.tree.Dir)
	plan, err := s.Cleanup.PrepareRetry(ctx, user, f.change)
	if err != nil {
		t.Fatal(err)
	}
	r, err := s.Cleanup.RetryCleanup(ctx, user, plan)
	if err != nil {
		t.Fatal(err)
	}
	if !r.Move && f.left(t) != "" {
		t.Errorf("kept and not asked to move: %+v", r)
	}
}

// onStore runs do on the repository's store, written as anyone with the folder could.
func onStore(t *testing.T, f *treeFixture, do func(*sql.DB) error) {
	t.Helper()
	db, err := sql.Open("sqlite", "file:"+filepath.Join(f.repo.Dir, ".git", "yugao", "yugao.db")+
		"?_pragma=busy_timeout(5000)&_pragma=ignore_check_constraints(1)")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := do(db); err != nil {
		t.Fatal(err)
	}
}

// What the store says of a merge may be anything: the dashboard still reads, and writes
// nothing.
func TestAttackDashboardReadOfABrokenStore(t *testing.T) {
	t.Parallel()
	for name, q := range map[string]string{
		"not JSON":         `UPDATE outbox SET payload='{{{' WHERE kind='merge_pr'`,
		"huge":             `UPDATE outbox SET payload='{"x":"' || hex(zeroblob(200000)) || '"}' WHERE kind='merge_pr'`,
		"deep":             `UPDATE outbox SET payload=replace(hex(zeroblob(20000)),'00','[[') WHERE kind='merge_pr'`,
		"a blob":           `UPDATE outbox SET payload=zeroblob(100), updated_at=zeroblob(100) WHERE kind='merge_pr'`,
		"relative":         `UPDATE outbox SET payload=json_set(payload,'$.cleanup.worktree.path','../../x') WHERE kind='merge_pr'`,
		"UNC":              `UPDATE outbox SET payload=json_set(payload,'$.cleanup.worktree.path','\\host\share\x') WHERE kind='merge_pr'`,
		"dots in a branch": `UPDATE outbox SET payload=json_set(payload,'$.branch','../../config','$.cleanup.branch','../../config') WHERE kind='merge_pr'`,
		"odd rows":         `UPDATE merge_cleanups SET updated_at=zeroblob(10), approval_id=hex(zeroblob(500))`,
		"odd change":       `UPDATE changes SET title=char(27)||']52;c;x'||char(7)||char(8238)||hex(zeroblob(100000)), updated_at='9999'`,
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f, _ := keptTree(t)
			cs := f.openHere(t, f.repo.Dir, f.s)
			onStore(t, f, func(db *sql.DB) error { _, err := db.Exec(q); return err })
			dump := func() (out string) {
				onStore(t, f, func(db *sql.DB) error {
					return db.QueryRow(`SELECT
  ifnull((SELECT group_concat(approval_id||step||state||ifnull(reason,'')||quote(updated_at)) FROM merge_cleanups), '') ||
  ifnull((SELECT group_concat(state||quote(updated_at)||length(payload)) FROM outbox), '')`).Scan(&out)
				})
				return out
			}
			was := dump()
			cr := cs.Cross.Peek(ctx, cs.HereKey())
			if cr.Status != readmodel.CrossOK {
				t.Fatalf("status %v", cr.Status)
			}
			for _, m := range cr.Merged {
				if strings.ContainsAny(m.Title.String(), "\x1b\x07") || len(m.Title.String()) > 2000 {
					t.Errorf("title %d bytes", len(m.Title.String()))
				}
			}
			if dump() != was {
				t.Error("the read wrote the store")
			}
		})
	}
}
