package gitrepo

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/amasok/yugao/internal/testsupport/gitfixture"
)

// WorktreeOf gives the work tree a branch is checked out in, only when it points back at
// the repository (openspec/changes/review-response design.md 5.2).
func TestWorktreeOf(t *testing.T) {
	r := gitfixture.New(t)
	r.Write("a", "1\n")
	r.Commit("base")
	r.Git("branch", "feat/x")
	r.Git("branch", "feat/y")
	wtParent, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	wt := filepath.Join(wtParent, "x")
	r.Git("worktree", "add", "-q", wt, "feat/x")
	repo, err := Open(ctx, r.Dir)
	if err != nil {
		t.Fatal(err)
	}
	if p, ok, err := repo.WorktreeOf(ctx, "feat/x"); err != nil || !ok || p != wt {
		t.Errorf("feat/x: %q %v %v", p, ok, err)
	}
	if p, ok, err := repo.WorktreeOf(ctx, "main"); err != nil || !ok || p != r.Dir {
		t.Errorf("main: %q %v %v", p, ok, err)
	}
	if p, ok, err := repo.WorktreeOf(ctx, "feat/y"); err != nil || ok {
		t.Errorf("feat/y (not checked out): %q %v %v", p, ok, err)
	}
	if _, _, err := repo.WorktreeOf(ctx, "-bad"); err == nil {
		t.Error("a bad branch name was taken")
	}

	// A sandbox points the work tree's .git at another folder (and the admin folder's
	// gitdir at it): the folder does not point back, it is not shown.
	other := filepath.Join(wtParent, "elsewhere")
	if err := os.MkdirAll(other, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(other, ".git"), []byte("gitdir: "+filepath.Join(other, "admin")+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	admin := filepath.Join(r.CommonDir(), "worktrees", "x", "gitdir")
	if err := os.WriteFile(admin, []byte(filepath.Join(other, ".git")+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if p, ok, _ := repo.WorktreeOf(ctx, "feat/x"); ok {
		t.Errorf("a work tree that does not point back: %q", p)
	}
}
