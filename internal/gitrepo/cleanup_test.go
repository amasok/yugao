//go:build unix

package gitrepo

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/testsupport/testenv"
)

// cleanFixture is a repository on main with a worktree on feat/a, one commit ahead of main:
// what is there once that commit was merged on GitHub (head).
type cleanFixture struct {
	work, tree, head string
	repo             *Repo
}

func newCleanFixture(t *testing.T) *cleanFixture {
	t.Helper()
	isolate(t)
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	f := &cleanFixture{work: filepath.Join(root, "work")}
	gitIn(t, root, "init", "-q", f.work)
	writeFile(t, filepath.Join(f.work, ".gitignore"), ".worktrees/\n*.env\nbuild/\n")
	writeFile(t, filepath.Join(f.work, "a.txt"), "a\n")
	gitIn(t, f.work, "add", ".")
	commit(t, f.work, "first")
	f.tree = filepath.Join(f.work, ".worktrees", "feat-a")
	gitIn(t, f.work, "worktree", "add", "-q", "-b", "feat/a", f.tree)
	writeFile(t, filepath.Join(f.tree, "b.txt"), "b\n")
	gitIn(t, f.tree, "add", ".")
	f.head = commit(t, f.tree, "second")
	if f.repo, err = Open(context.Background(), osEnv, f.work); err != nil {
		t.Fatal(err)
	}
	return f
}

func (f *cleanFixture) ask() review.RemoveAsk {
	return review.RemoveAsk{Path: f.tree, Branch: "feat/a", Head: f.head, Keep: []string{"main"}}
}

func there(p string) bool {
	_, err := os.Lstat(p)
	return err == nil
}

func (f *cleanFixture) branchThere(t *testing.T, b string) bool {
	t.Helper()
	return gitIn(t, f.work, "for-each-ref", "refs/heads/"+b) != ""
}

// Everything of 3.2 that keeps a worktree, seen both by the screen's check and right before
// removing: nothing of the worktree goes.
func TestRemoveWorktreeKeeps(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		do   func(t *testing.T, f *cleanFixture, a *review.RemoveAsk)
		want review.CleanupReason
	}{
		"changed": {func(t *testing.T, f *cleanFixture, a *review.RemoveAsk) {
			writeFile(t, filepath.Join(f.tree, "a.txt"), "x\n")
		}, review.KeptDirty},
		"untracked": {func(t *testing.T, f *cleanFixture, a *review.RemoveAsk) {
			writeFile(t, filepath.Join(f.tree, "notes.md"), "x\n")
		}, review.KeptDirty},
		"untracked hidden by the settings": {func(t *testing.T, f *cleanFixture, a *review.RemoveAsk) {
			gitIn(t, f.work, "config", "status.showUntrackedFiles", "no")
			writeFile(t, filepath.Join(f.tree, "notes.md"), "x\n")
		}, review.KeptDirty},
		"staged": {func(t *testing.T, f *cleanFixture, a *review.RemoveAsk) {
			writeFile(t, filepath.Join(f.tree, "c.txt"), "x\n")
			gitIn(t, f.tree, "add", "c.txt")
		}, review.KeptDirty},
		"changed, and git told not to look": {func(t *testing.T, f *cleanFixture, a *review.RemoveAsk) {
			gitIn(t, f.tree, "update-index", "--assume-unchanged", "a.txt")
			writeFile(t, filepath.Join(f.tree, "a.txt"), "x\n")
		}, review.KeptDirty},
		"changed, and skipped": {func(t *testing.T, f *cleanFixture, a *review.RemoveAsk) {
			gitIn(t, f.tree, "update-index", "--skip-worktree", "a.txt")
			writeFile(t, filepath.Join(f.tree, "a.txt"), "x\n")
		}, review.KeptDirty},
		"merging": {func(t *testing.T, f *cleanFixture, a *review.RemoveAsk) {
			g := gitIn(t, f.tree, "rev-parse", "--absolute-git-dir")
			writeFile(t, filepath.Join(g, "MERGE_HEAD"), f.head+"\n")
		}, review.KeptDirty},
		"a commit the merge has not": {func(t *testing.T, f *cleanFixture, a *review.RemoveAsk) { commit(t, f.tree, "third") }, review.KeptUnpushed},
		"another branch": {func(t *testing.T, f *cleanFixture, a *review.RemoveAsk) {
			gitIn(t, f.tree, "switch", "-q", "-c", "other")
		}, review.KeptUnpushed},
		"detached":      {func(t *testing.T, f *cleanFixture, a *review.RemoveAsk) { gitIn(t, f.tree, "switch", "-q", "--detach") }, review.KeptUnpushed},
		"head not here": {func(t *testing.T, f *cleanFixture, a *review.RemoveAsk) { a.Head = strings.Repeat("1", 40) }, review.KeptUnpushed},
		"ignored files": {func(t *testing.T, f *cleanFixture, a *review.RemoveAsk) {
			writeFile(t, filepath.Join(f.tree, "x.env"), "K=1\n")
		}, review.KeptIgnored},
		"locked": {func(t *testing.T, f *cleanFixture, a *review.RemoveAsk) { gitIn(t, f.work, "worktree", "lock", f.tree) }, review.KeptLocked},
		"a submodule": {func(t *testing.T, f *cleanFixture, a *review.RemoveAsk) {
			gitIn(t, f.tree, "update-index", "--add", "--cacheinfo", "160000,"+f.head+",sub")
		}, review.KeptLocked},
		"the main work tree": {func(t *testing.T, f *cleanFixture, a *review.RemoveAsk) {
			a.Path, a.Branch, a.Keep = f.work, "main", nil
		}, review.KeptOutside},
		"on the base": {func(t *testing.T, f *cleanFixture, a *review.RemoveAsk) { a.Keep = []string{"feat/a"} }, review.KeptOutside},
		"a link to it": {func(t *testing.T, f *cleanFixture, a *review.RemoveAsk) {
			l := filepath.Join(filepath.Dir(f.tree), "link")
			if err := os.Symlink(f.tree, l); err != nil {
				t.Fatal(err)
			}
			a.Path = l
		}, review.KeptOutside},
		"moved away, a link in its place": {func(t *testing.T, f *cleanFixture, a *review.RemoveAsk) {
			if err := os.Rename(f.tree, f.tree+"-real"); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink(f.tree+"-real", f.tree); err != nil {
				t.Fatal(err)
			}
		}, review.KeptOutside},
		"a folder that is no worktree": {func(t *testing.T, f *cleanFixture, a *review.RemoveAsk) {
			a.Path = filepath.Join(f.work, ".worktrees", "mine")
			writeFile(t, filepath.Join(a.Path, "x"), "x")
		}, review.KeptOutside},
		"another repository's worktree": {func(t *testing.T, f *cleanFixture, a *review.RemoveAsk) {
			other := filepath.Join(filepath.Dir(f.work), "other")
			gitIn(t, filepath.Dir(f.work), "clone", "-q", f.work, other)
			a.Path = filepath.Join(f.work, ".worktrees", "theirs")
			gitIn(t, other, "worktree", "add", "-q", "-b", "feat/a", a.Path, f.head)
		}, review.KeptOutside},
		"core.fsmonitor": {func(t *testing.T, f *cleanFixture, a *review.RemoveAsk) {
			gitIn(t, f.work, "config", "core.fsmonitor", "/bin/false")
		}, review.KeptSettings},
		"a filter": {func(t *testing.T, f *cleanFixture, a *review.RemoveAsk) {
			gitIn(t, f.work, "config", "filter.x.clean", "/bin/false")
		}, review.KeptSettings},
		"a filter of the worktree's own settings": {func(t *testing.T, f *cleanFixture, a *review.RemoveAsk) {
			gitIn(t, f.work, "config", "extensions.worktreeConfig", "true")
			gitIn(t, f.tree, "config", "--worktree", "filter.x.clean", "/bin/false")
		}, review.KeptSettings},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f := newCleanFixture(t)
			a := f.ask()
			c.do(t, f, &a)
			before, err := os.ReadDir(a.Path)
			if err != nil {
				t.Fatal(err)
			}
			got, err := f.repo.CheckRemovable(context.Background(), a.Path, a.Branch, a.Head, a.Keep...)
			if err != nil {
				t.Fatal(err)
			}
			if c.want == review.KeptIgnored {
				if got.Reason != "" || got.Ignored.Count != 1 || !slices.Equal(got.Ignored.Names, []string{"x.env"}) {
					t.Errorf("check = %+v", got)
				}
			} else if got.Reason != c.want {
				t.Errorf("check = %q, want %q", got.Reason, c.want)
			}
			got, err = f.repo.RemoveWorktree(context.Background(), a)
			if err != nil || got.Reason != c.want {
				t.Errorf("remove = %+v %v, want %q", got, err, c.want)
			}
			after, err := os.ReadDir(a.Path)
			if err != nil || len(after) != len(before) {
				t.Errorf("%d entries left of %d: %v", len(after), len(before), err)
			}
			if !there(f.work) || !there(filepath.Join(f.work, "a.txt")) {
				t.Error("the main work tree was touched")
			}
		})
	}
}

// A clean worktree goes, with no hook run and no setting of a command read as one of the
// user's; its branch stays until DeleteBranchIf.
func TestRemoveWorktreeAndBranch(t *testing.T) {
	t.Parallel()
	f := newCleanFixture(t)
	ctx := context.Background()
	mark := filepath.Join(filepath.Dir(f.work), "ran")
	hooks := filepath.Join(filepath.Dir(f.work), "hooks")
	for _, h := range []string{"reference-transaction", "post-checkout", "post-index-change"} {
		p := filepath.Join(hooks, h)
		if err := os.MkdirAll(hooks, 0o755); err != nil {
			t.Fatal(err)
		}
		testenv.WriteScript(t, p, "#!/bin/sh\necho "+h+" >>'"+mark+"'\n")
	}
	gitIn(t, f.work, "config", "core.hooksPath", hooks)
	os.Remove(mark)

	c, err := f.repo.RemoveWorktree(ctx, f.ask())
	if err != nil || c.Reason != "" || c.OID != f.head {
		t.Fatalf("%+v %v", c, err)
	}
	if there(f.tree) || there(filepath.Join(f.work, ".git", "worktrees", "feat-a")) {
		t.Error("the worktree or its record is still there")
	}
	if !f.branchThere(t, "feat/a") {
		t.Fatal("the branch went with the worktree")
	}
	if c, err := f.repo.RemoveWorktree(ctx, f.ask()); err != nil || c.Reason != "" {
		t.Errorf("gone already: %+v %v", c, err)
	}
	oid, ok, err := f.repo.BranchMerged(ctx, "feat/a", f.head)
	if err != nil || !ok || oid != f.head {
		t.Fatalf("merged = %s %v %v", oid, ok, err)
	}
	if why, err := f.repo.DeleteBranchIf(ctx, "feat/a", oid); err != nil || why != "" || f.branchThere(t, "feat/a") {
		t.Fatalf("%q %v", why, err)
	}
	if why, err := f.repo.DeleteBranchIf(ctx, "feat/a", oid); err != nil || why != "" {
		t.Errorf("gone already: %q %v", why, err)
	}
	if b, err := os.ReadFile(mark); err == nil {
		t.Errorf("hooks ran: %s", b)
	}
}

// The ignored files approved are those there when approved: with one more, one renamed, or
// a repository of its own among them, the worktree stays.
func TestRemoveWorktreeIgnoredAsApproved(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := newCleanFixture(t)
	writeFile(t, filepath.Join(f.tree, "x.env"), "K=1\n")
	writeFile(t, filepath.Join(f.tree, "build", "o"), "o\n")
	c, err := f.repo.CheckRemovable(ctx, f.tree, "feat/a", f.head)
	if err != nil || c.Reason != "" || c.Ignored.Count != 2 || c.Ignored.TooMany {
		t.Fatalf("%+v %v", c, err)
	}
	a := f.ask()
	a.IgnoredCount, a.IgnoredDigest = c.Ignored.Count, c.Ignored.Digest
	writeFile(t, filepath.Join(f.tree, "production.env"), "K=2\n")
	if c, err := f.repo.RemoveWorktree(ctx, a); err != nil || c.Reason != review.KeptIgnored || !there(filepath.Join(f.tree, "production.env")) {
		t.Fatalf("one more: %+v %v", c, err)
	}
	if err := os.Rename(filepath.Join(f.tree, "x.env"), filepath.Join(f.tree, "y.env")); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(f.tree, "production.env")); err != nil {
		t.Fatal(err)
	}
	if c, err := f.repo.RemoveWorktree(ctx, a); err != nil || c.Reason != review.KeptIgnored || !there(f.tree) {
		t.Fatalf("the same number, another name: %+v %v", c, err)
	}
	if err := os.Rename(filepath.Join(f.tree, "y.env"), filepath.Join(f.tree, "x.env")); err != nil {
		t.Fatal(err)
	}
	gitIn(t, f.tree, "init", "-q", filepath.Join(f.tree, "build", "lib"))
	writeFile(t, filepath.Join(f.tree, "build", "lib", "w"), "w")
	c, err = f.repo.CheckRemovable(ctx, f.tree, "feat/a", f.head)
	if err != nil || !c.Ignored.TooMany {
		t.Fatalf("a repository inside: %+v %v", c, err)
	}
	a.IgnoredCount, a.IgnoredDigest = c.Ignored.Count, c.Ignored.Digest
	if c, err := f.repo.RemoveWorktree(ctx, a); err != nil || c.Reason != review.KeptIgnored || !there(f.tree) {
		t.Fatalf("a repository inside, approved: %+v %v", c, err)
	}
	if err := os.RemoveAll(filepath.Join(f.tree, "build", "lib")); err != nil {
		t.Fatal(err)
	}
	a.IgnoredCount = 2
	if c, err = f.repo.CheckRemovable(ctx, f.tree, "feat/a", f.head); err != nil {
		t.Fatal(err)
	}
	a.IgnoredDigest = c.Ignored.Digest
	if c, err := f.repo.RemoveWorktree(ctx, a); err != nil || c.Reason != "" || there(f.tree) {
		t.Fatalf("as approved: %+v %v", c, err)
	}
}

// What changes between the last look and the removal: git refuses a worktree with a new
// untracked file, a place swapped is seen, and a branch that moved stays.
func TestRemoveRaces(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	t.Run("an untracked file", func(t *testing.T) {
		t.Parallel()
		f := newCleanFixture(t)
		gitIn(t, f.work, "config", "status.showUntrackedFiles", "no")
		f.repo.beforeRemove = func() { writeFile(t, filepath.Join(f.tree, "late.md"), "x\n") }
		c, err := f.repo.RemoveWorktree(ctx, f.ask())
		if err != nil || c.Reason != review.KeptDirty || !there(filepath.Join(f.tree, "late.md")) || !there(filepath.Join(f.tree, "b.txt")) {
			t.Fatalf("%+v %v", c, err)
		}
	})
	t.Run("another folder in its place", func(t *testing.T) {
		t.Parallel()
		f := newCleanFixture(t)
		mine := filepath.Join(filepath.Dir(f.work), "mine")
		writeFile(t, filepath.Join(mine, "keep"), "x")
		f.repo.beforeRemove = func() {
			if err := os.Rename(f.tree, f.tree+"-away"); err != nil {
				t.Error(err)
			}
			if err := os.Symlink(mine, f.tree); err != nil {
				t.Error(err)
			}
		}
		c, err := f.repo.RemoveWorktree(ctx, f.ask())
		if err != nil || c.Reason != review.KeptOutside || !there(filepath.Join(mine, "keep")) || !there(filepath.Join(f.tree+"-away", "b.txt")) {
			t.Fatalf("%+v %v", c, err)
		}
	})
	t.Run("the branch moved", func(t *testing.T) {
		t.Parallel()
		f := newCleanFixture(t)
		if _, err := f.repo.RemoveWorktree(ctx, f.ask()); err != nil {
			t.Fatal(err)
		}
		next := gitIn(t, f.work, "commit-tree", "-p", f.head, "-m", "late", f.head+"^{tree}")
		f.repo.beforeRemove = func() { gitIn(t, f.work, "update-ref", "refs/heads/feat/a", next) }
		why, err := f.repo.DeleteBranchIf(ctx, "feat/a", f.head)
		if err != nil || why != review.KeptMoved || gitIn(t, f.work, "rev-parse", "feat/a") != next {
			t.Fatalf("%q %v", why, err)
		}
		if _, ok, err := f.repo.BranchMerged(ctx, "feat/a", f.head); err != nil || ok {
			t.Errorf("a branch with a commit the merge has not is merged: %v %v", ok, err)
		}
	})
	t.Run("the branch in use", func(t *testing.T) {
		t.Parallel()
		f := newCleanFixture(t)
		why, err := f.repo.DeleteBranchIf(ctx, "feat/a", f.head)
		if err != nil || why != review.KeptBusy || !f.branchThere(t, "feat/a") {
			t.Fatalf("%q %v", why, err)
		}
	})
}
