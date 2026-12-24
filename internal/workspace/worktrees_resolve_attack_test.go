//go:build !windows

package workspace

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/amasok/yugao/internal/env"
	"github.com/amasok/yugao/internal/testsupport/gitfixture"
	"github.com/amasok/yugao/internal/xdg"
)

// #99 の 2: the worktrees are still found when a folder above the repository is a link
// (macOS's /var -> /private/var), and not through a link made below it.

// aliasOf makes a link to the folder above dir and returns dir's path through it.
func aliasOf(t *testing.T, dir string) string {
	t.Helper()
	real, err := filepath.EvalSymlinks(dir)
	if err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(t.TempDir(), "up")
	if err := os.Symlink(filepath.Dir(real), link); err != nil {
		t.Fatal(err)
	}
	return filepath.Join(link, filepath.Base(real))
}

func TestWorktreesAttackLinkAboveBareForms(t *testing.T) {
	t.Parallel()
	for _, form := range []int{gitfixture.FormDotGit, gitfixture.FormDotBare} {
		b := gitfixture.NewBare(t, form)
		via := aliasOf(t, b.Dir)
		for _, place := range []string{"", "."} {
			w, err := repoWorktrees(via, pl(place), os.Getenv("HOME"), xdg.ConfigDir(env.OS()))
			if got := listOf(t, w, err); got != "feat=feat/x,main=main" {
				t.Errorf("form %d place %q through a link above: %q", form, place, got)
			}
			if w.Head != "main" {
				t.Errorf("form %d head %q", form, w.Head)
			}
		}
	}
}

func TestWorktreesAttackLinkAboveNameGit(t *testing.T) {
	t.Parallel()
	b := gitfixture.NewBare(t, gitfixture.FormNameGit)
	via := aliasOf(t, b.Dir)
	w, err := repoWorktrees(via, pl(b.WorktreeDir), os.Getenv("HOME"), xdg.ConfigDir(env.OS()))
	if len(w.List) != 2 {
		t.Errorf("form 3 through a link above: %+v, %v", w, err)
	}
}

func TestWorktreesAttackLinkAboveDeepPlace(t *testing.T) {
	t.Parallel()
	x := newWT(t)
	if err := os.MkdirAll(filepath.Join(x.wts, "a", "b"), 0o755); err != nil {
		t.Fatal(err)
	}
	x.r.Git("worktree", "add", "-q", "-b", "deep", filepath.Join(".worktrees", "a", "b", "w"))
	for _, dir := range []string{x.r.Dir, aliasOf(t, x.r.Dir)} {
		w, err := repoWorktrees(dir, pl(".worktrees/a/b"), os.Getenv("HOME"), xdg.ConfigDir(env.OS()))
		if err != nil {
			t.Fatal(err)
		}
		if got := branches(w); got != ".worktrees/a/b/w=deep" {
			t.Errorf("%s: %q", dir, got)
		}
	}
	// A place two deep that does not exist is no worktree, no error.
	if w, err := repoWorktrees(x.r.Dir, pl(".worktrees/a/none"), os.Getenv("HOME"), xdg.ConfigDir(env.OS())); err != nil || len(w.List) != 0 {
		t.Errorf("missing deep place: %+v, %v", w, err)
	}
}

// The middle of a deep place made a link to a folder with a worktree of the repository's.
func TestWorktreesAttackDeepPlaceMiddleSwapped(t *testing.T) {
	t.Parallel()
	x := newWT(t)
	mid := filepath.Join(x.wts, "a")
	if err := os.MkdirAll(filepath.Join(mid, "b"), 0o755); err != nil {
		t.Fatal(err)
	}
	decoy := filepath.Join(t.TempDir(), "decoy")
	x.r.Git("worktree", "add", "-q", "-b", "evil", filepath.Join(decoy, "b", "w"))
	swapOnResolve(t, x.f.p, mid, decoy)
	w, err := x.f.Worktrees("repo", ".worktrees/a/b")
	if err == nil && len(w.List) != 0 {
		t.Fatalf("a worktree through a middle folder made a link was taken: %s", branches(w))
	}
}

// .git of a bare form 1 (a folder .git beside) swapped for a link at the moment the real
// paths are found is refused for form 1 too.
func TestWorktreesAttackBareCommonSwapped(t *testing.T) {
	t.Parallel()
	b := gitfixture.NewBare(t, gitfixture.FormDotGit)
	other := gitfixture.NewBare(t, gitfixture.FormDotGit)
	pr := osProbe()
	swapOnResolve(t, pr, b.Common, other.Common)
	w, err := pr.findWorktrees(b.Dir, pl(""), os.Getenv("HOME"), xdg.ConfigDir(env.OS()), "")
	if err == nil && len(w.List) != 0 {
		t.Fatalf("a .git made a link was followed: %+v", w)
	}
}

// Nothing the hook swaps in is looked at: the paths stat'ed and lstat'ed never leave the
// repository's folders.
func TestWorktreesAttackSwappedPathsNotStatted(t *testing.T) {
	t.Parallel()
	x := newWT(t)
	x.add(t, "a", "alpha")
	other := gitfixture.New(t)
	forbidden := filepath.Join(other.Dir)
	swapOnResolve(t, x.f.p, x.git, filepath.Join(other.Dir, ".git"))
	var seen []string
	x.f.p.stat = func(p string) (os.FileInfo, error) { seen = append(seen, p); return os.Stat(p) }
	x.f.p.lstat = func(p string) (os.FileInfo, error) { seen = append(seen, p); return os.Lstat(p) }
	x.f.Worktrees("repo", ".worktrees")
	for _, p := range seen {
		if len(p) >= len(forbidden) && p[:len(forbidden)] == forbidden {
			t.Errorf("looked at %s in another repository", p)
		}
	}
}
