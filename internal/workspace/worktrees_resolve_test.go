//go:build !windows

package workspace

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/amasok/yugao/internal/testsupport/gitfixture"
)

// #99 の 2: the real paths of the repository's .git and of the worktrees' place are found
// from the folder above the repository with the names checked with Lstat joined, so that
// one made a link after the checks is not followed.

// swapOnResolve makes p a link to target for the moment pr finds the real paths, and puts
// it back when the test ends.
func swapOnResolve(t *testing.T, pr *probe, p, target string) {
	t.Helper()
	held := p + ".held"
	t.Cleanup(func() {
		if fi, err := os.Lstat(p); err == nil && fi.Mode()&os.ModeSymlink != 0 {
			os.Remove(p)
			os.Rename(held, p)
		}
	})
	pr.resolved = func() {
		if err := os.Rename(p, held); err != nil {
			t.Error(err)
			return
		}
		if err := os.Symlink(target, p); err != nil {
			t.Error(err)
		}
	}
}

func TestWorktreesGitSwappedForALinkIsNotFollowed(t *testing.T) {
	t.Parallel()
	x := newWT(t)
	x.add(t, "a", "alpha")
	other := gitfixture.New(t)
	swapOnResolve(t, x.f.p, x.git, filepath.Join(other.Dir, ".git"))
	w, err := x.f.Worktrees("repo", ".worktrees")
	if err == nil {
		t.Fatalf("a .git made a link to another repository's was followed: %+v", w)
	}
}

func TestWorktreesPlaceSwappedForALinkIsNotFollowed(t *testing.T) {
	t.Parallel()
	x := newWT(t)
	if err := os.MkdirAll(filepath.Join(x.wts, "sub"), 0o755); err != nil {
		t.Fatal(err)
	}
	// A worktree of the repository's elsewhere, under a folder the place is made a link to.
	decoy := filepath.Join(t.TempDir(), "decoy")
	x.r.Git("worktree", "add", "-q", "-b", "evil", filepath.Join(decoy, "sub", "w"))
	swapOnResolve(t, x.f.p, x.wts, decoy)
	w, err := x.f.Worktrees("repo", ".worktrees/sub")
	if err != nil {
		t.Fatal(err)
	}
	if len(w.List) != 0 {
		t.Fatalf("a worktree through a place made a link was taken: %s", branches(w))
	}
}
