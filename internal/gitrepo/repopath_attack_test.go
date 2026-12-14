//go:build unix

package gitrepo

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/amasok/yugao/internal/repopath"
	"github.com/amasok/yugao/internal/testsupport/gitfixture"
)

// OwnTree is handed a Top that was resolved earlier and does not resolve it again
// (Issue #154 段 c): a folder on its way made a link since must not make another
// repository's .git the repository's own.

func ownTreeTyped(t *testing.T, dir string, top repopath.Top, cd repopath.Common) bool {
	t.Helper()
	return OwnTree(context.Background(), osEnv, dir, top, cd)
}

func TestAttackOwnTreeZeroTypes(t *testing.T) {
	t.Parallel()
	needGit(t)
	r := gitfixture.New(t)
	top, err := repopath.ResolveTop(r.Dir)
	if err != nil {
		t.Fatal(err)
	}
	cd, err := repopath.FoundCommon(r.CommonDir())
	if err != nil {
		t.Fatal(err)
	}
	if ownTreeTyped(t, r.Dir, repopath.Top{}, cd) {
		t.Error("zero Top accepted")
	}
	if ownTreeTyped(t, r.Dir, top, repopath.Common{}) {
		t.Error("zero Common accepted")
	}
	if !ownTreeTyped(t, r.Dir, top, cd) {
		t.Error("the honest pair is refused")
	}
}

// The folder holding a linked worktree is made a link to a folder holding another linked
// worktree of the same repository (same name): the resolved top's path now reaches that
// one, whose gitfile's record names its own real path, not this path.
func TestAttackOwnTreeUpperFolderLinkedToSiblingWorktree(t *testing.T) {
	t.Parallel()
	needGit(t)
	r := gitfixture.New(t)
	common := r.CommonDir()
	wt1, _ := linked(t, r)
	wt2, _ := linked(t, r)
	// Both are named "wt" in their own temp folders.
	top, err := repopath.ResolveTop(wt1)
	if err != nil {
		t.Fatal(err)
	}
	cd, err := repopath.ResolveCommon(common)
	if err != nil {
		t.Fatal(err)
	}
	if !ownTreeTyped(t, wt1, top, cd) {
		t.Fatal("the honest worktree is refused")
	}
	up1, up2 := filepath.Dir(wt1), filepath.Dir(wt2)
	if err := os.Rename(up1, up1+".orig"); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(up2, up1); err != nil {
		t.Fatal(err)
	}
	if ownTreeTyped(t, wt2, top, cd) {
		t.Error("another worktree's .git reached through a link taken as the own")
	}
	if ownTreeTyped(t, wt1, top, cd) {
		t.Error("through the link, from the old path")
	}
}

// The same with another repository's plain work tree behind the link.
func TestAttackOwnTreeUpperFolderLinkedToForeignRepo(t *testing.T) {
	t.Parallel()
	needGit(t)
	r := gitfixture.New(t)
	wt, _ := linked(t, r)
	foreign := gitfixture.New(t)
	top, err := repopath.ResolveTop(wt)
	if err != nil {
		t.Fatal(err)
	}
	cd, err := repopath.ResolveCommon(r.CommonDir())
	if err != nil {
		t.Fatal(err)
	}
	up := filepath.Dir(wt)
	if err := os.Rename(up, up+".orig"); err != nil {
		t.Fatal(err)
	}
	// up/wt is now the foreign repository's work tree.
	fup := filepath.Join(realTempDir2(t), "x")
	if err := os.Mkdir(fup, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(foreign.Dir, filepath.Join(fup, "wt")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(fup, up); err != nil {
		t.Fatal(err)
	}
	if ownTreeTyped(t, foreign.Dir, top, cd) {
		t.Error("a foreign work tree reached through a link taken as the own")
	}
}

func realTempDir2(t *testing.T) string {
	t.Helper()
	return real(t, t.TempDir())
}
