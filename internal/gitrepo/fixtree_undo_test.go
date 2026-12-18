//go:build unix

package gitrepo

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/amasok/yugao/internal/domain/review"
)

// Attacks on the undo after a refused place (#200).
func TestFixWorktreeUndoAttack(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	b := review.FixBranch(61)
	exists := func(p string) bool {
		_, err := os.Lstat(p)
		return err == nil
	}

	// git's record names another place: the worktree is not removed, nor the branch.
	t.Run("record names another place", func(t *testing.T) {
		t.Parallel()
		f := newFixRepo(t, nil)
		other := filepath.Join(filepath.Dir(f.work), "other-wt")
		writeFile(t, filepath.Join(other, "keep.txt"), "keep\n")
		adm := filepath.Join(f.work, ".git", "worktrees", filepath.Base(f.path))
		refuseAdded(f, func(r *Repo, path string) {
			writeFile(t, filepath.Join(adm, "gitdir"), filepath.Join(other, ".git")+"\n")
		})
		if _, err := f.repo.AddFixWorktree(ctx, f.path, b, f.head, false, false); !errors.Is(err, errRefused) {
			t.Fatalf("err %v", err)
		}
		if !exists(filepath.Join(other, "keep.txt")) {
			t.Fatal("another folder went")
		}
		if !exists(filepath.Join(f.path, "a.txt")) {
			t.Fatal("the worktree went though git's record was of another place")
		}
		if oid, err := f.repo.BranchOID(ctx, b); err != nil || oid != f.head {
			t.Fatalf("branch %q %v", oid, err)
		}
	})

	// The record is a link to another git directory: nothing goes.
	t.Run("record is a link", func(t *testing.T) {
		t.Parallel()
		f := newFixRepo(t, nil)
		adm := filepath.Join(f.work, ".git", "worktrees", filepath.Base(f.path))
		moved := adm + "-moved"
		refuseAdded(f, func(r *Repo, path string) {
			if err := os.Rename(adm, moved); err != nil {
				t.Error(err)
			}
			if err := os.Symlink(moved, adm); err != nil {
				t.Error(err)
			}
		})
		if _, err := f.repo.AddFixWorktree(ctx, f.path, b, f.head, false, false); !errors.Is(err, errRefused) {
			t.Fatalf("err %v", err)
		}
		if !exists(filepath.Join(f.path, "a.txt")) || !exists(filepath.Join(moved, "gitdir")) {
			t.Fatal("something went through a link")
		}
	})

	// The place is now another plain folder that is not the worktree: it stays.
	t.Run("place now another folder", func(t *testing.T) {
		t.Parallel()
		f := newFixRepo(t, nil)
		moved := filepath.Join(filepath.Dir(f.work), "moved-away")
		refuseAdded(f, func(r *Repo, path string) {
			if err := os.Rename(path, moved); err != nil {
				t.Error(err)
			}
			writeFile(t, filepath.Join(path, "keep.txt"), "keep\n")
		})
		if _, err := f.repo.AddFixWorktree(ctx, f.path, b, f.head, false, false); !errors.Is(err, errRefused) {
			t.Fatalf("err %v", err)
		}
		if !exists(filepath.Join(f.path, "keep.txt")) {
			t.Fatal("the user's folder went")
		}
	})

	// A branch there before at another commit, asked again: used, and kept on failure;
	// then the place can be used again.
	t.Run("again on an older branch", func(t *testing.T) {
		t.Parallel()
		f := newFixRepo(t, nil)
		old := f.head
		newer := commit(t, f.work, "newer")
		gitIn(t, f.work, "branch", b, old)
		refuseAdded(f, nil)
		if _, err := f.repo.AddFixWorktree(ctx, f.path, b, newer, false, true); !errors.Is(err, errRefused) {
			t.Fatalf("err %v", err)
		}
		if oid, err := f.repo.BranchOID(ctx, b); err != nil || oid != old {
			t.Fatalf("branch %q %v", oid, err)
		}
		if exists(f.path) {
			t.Fatal("worktree stayed")
		}
		f.repo.checkAdded = nil
		made, err := f.repo.AddFixWorktree(ctx, f.path, b, newer, false, true)
		if err != nil || made {
			t.Fatalf("again: %v %v", made, err)
		}
	})

	// Twice in a row refused, then fine: no stale record is left in between.
	t.Run("refused twice then made", func(t *testing.T) {
		t.Parallel()
		f := newFixRepo(t, nil)
		refuseAdded(f, nil)
		for i := 0; i < 2; i++ {
			if _, err := f.repo.AddFixWorktree(ctx, f.path, b, f.head, false, false); !errors.Is(err, errRefused) {
				t.Fatalf("round %d: %v", i, err)
			}
		}
		f.repo.checkAdded = nil
		made, err := f.repo.AddFixWorktree(ctx, f.path, b, f.head, false, false)
		if err != nil || !made {
			t.Fatalf("made %v %v", made, err)
		}
	})

	// The user's worktree.useRelativePaths (git 2.48) would write relative paths that
	// checkFixPlace refuses: the fix's worktree is made with absolute ones.
	t.Run("relative paths set by the user", func(t *testing.T) {
		t.Parallel()
		f := newFixRepo(t, nil)
		gitIn(t, f.work, "config", "worktree.useRelativePaths", "true")
		made, err := f.repo.AddFixWorktree(ctx, f.path, b, f.head, false, false)
		if err != nil || !made {
			t.Fatalf("made %v %v", made, err)
		}
	})
}
