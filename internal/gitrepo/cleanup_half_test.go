//go:build unix

package gitrepo

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/testsupport/await"
)

// A worktree is removed whole or not at all, as far as yugao can (#258).

// The run stopped while git removes the files (the TUI quit): git is not killed, and the
// worktree goes whole.
func TestRemoveNotStoppedInTheMiddle(t *testing.T) {
	t.Parallel()
	f := newCleanFixture(t)
	for i := range 3000 {
		writeFile(t, filepath.Join(f.tree, "many", fmt.Sprint(i%30), fmt.Sprint(i)), "x")
	}
	gitIn(t, f.tree, "add", ".")
	f.head = commit(t, f.tree, "many")
	ctx, stop := context.WithCancel(context.Background())
	defer stop()
	middle := make(chan bool, 1)
	f.repo.beforeRemove = func() {
		go func() {
			await.Poll(func() bool {
				return !there(filepath.Join(f.tree, "many", "0", "0")) || !there(filepath.Join(f.tree, "b.txt"))
			})
			stop()
			middle <- there(f.tree)
		}()
	}
	if c, err := f.repo.RemoveWorktree(ctx, f.ask()); err != nil || c.Reason != "" || there(f.tree) {
		t.Fatalf("%+v %v, there %v", c, err, there(f.tree))
	}
	if !<-middle {
		t.Log("the files were all gone before the stop: not tried in the middle this time")
	}
}

// Stopped before it began: nothing is removed.
func TestRemoveStoppedBefore(t *testing.T) {
	t.Parallel()
	f := newCleanFixture(t)
	ctx, stop := context.WithCancel(context.Background())
	f.repo.beforeRemove = stop
	if c, err := f.repo.RemoveWorktree(ctx, f.ask()); err == nil || c.Half || !there(filepath.Join(f.tree, "b.txt")) {
		t.Fatalf("%+v %v", c, err)
	}
}

// A folder git cannot look into, or cannot empty, keeps the worktree whole: git status
// passes over it and says clean.
func TestRemoveKeepsClosedFolders(t *testing.T) {
	t.Parallel()
	if os.Getuid() == 0 {
		t.Skip("root reads everything")
	}
	for name, tc := range map[string]struct {
		dir  string
		mode os.FileMode
	}{
		"not tracked, not to be read": {"data", 0},
		"ignored, not to be read":     {"ignored-dir", 0},
		"ignored, not to be written":  {"ignored-dir", 0o500},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f := newCleanFixture(t)
			writeFile(t, filepath.Join(f.work, ".git", "info", "exclude"), "ignored-dir/\n")
			d := filepath.Join(f.tree, tc.dir)
			writeFile(t, filepath.Join(d, "db"), "x")
			if err := os.Chmod(d, tc.mode); err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = os.Chmod(d, 0o755) })
			c, err := f.repo.CheckRemovable(context.Background(), f.tree, "feat/a", f.head)
			if err != nil || c.Reason != review.KeptDirty || !c.NoAccess || len(c.Names) != 1 || c.Names[0] != tc.dir {
				t.Errorf("check %+v %v", c, err)
			}
			if c, err := f.repo.RemoveWorktree(context.Background(), f.ask()); err != nil || c.Reason != review.KeptDirty ||
				!there(filepath.Join(f.tree, "b.txt")) || !there(filepath.Join(f.tree, ".git")) {
				t.Errorf("remove %+v %v", c, err)
			}
		})
	}
}

// git failed in the middle all the same: said so, not as a worktree that was kept.
func TestRemoveHalf(t *testing.T) {
	t.Parallel()
	if os.Getuid() == 0 {
		t.Skip("root removes everything")
	}
	f := newCleanFixture(t)
	d := filepath.Join(f.tree, "sub")
	writeFile(t, filepath.Join(d, "c.txt"), "x")
	gitIn(t, f.tree, "add", ".")
	f.head = commit(t, f.tree, "sub")
	f.repo.beforeRemove = func() { _ = os.Chmod(d, 0o500) }
	t.Cleanup(func() { _ = os.Chmod(d, 0o755) })
	if c, err := f.repo.RemoveWorktree(context.Background(), f.ask()); err == nil || !c.Half || c.Reason != "" {
		t.Errorf("%+v %v", c, err)
	}
}
