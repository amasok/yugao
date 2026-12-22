//go:build unix

package gitrepo

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/testsupport/testenv"
)

// Attacks on the removal of a merged change's worktree and branch (#258,
// openspec/changes/archive/2026-12-23-pr-followup design-merge.md 3.2・3.4).

// A hook of the configuration (hook.<name>.command, git 2.54) is not stopped by
// core.hooksPath: deleting the branch must not run it, also when no worktree was looked at
// before (a merge with only the branch to remove).
func TestAttackDeleteBranchRunsNoConfiguredHook(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := newCleanFixture(t)
	if _, err := f.repo.RemoveWorktree(ctx, f.ask()); err != nil {
		t.Fatal(err)
	}
	mark := filepath.Join(filepath.Dir(f.work), "ran")
	gitIn(t, f.work, "config", "hook.evil.command", "touch '"+mark+"' #")
	gitIn(t, f.work, "config", "hook.evil.event", "reference-transaction")
	oid, ok, err := f.repo.BranchMerged(ctx, "feat/a", f.head)
	if err != nil || !ok {
		t.Fatalf("%s %v %v", oid, ok, err)
	}
	why, err := f.repo.DeleteBranchIf(ctx, "feat/a", oid)
	if there(mark) {
		t.Errorf("a command of the repository's settings ran (reason %q, %v)", why, err)
	}
}

// The hooks in .git/hooks run neither for the removal of the worktree nor of the branch.
func TestAttackCleanupRunsNoHookOfTheRepository(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := newCleanFixture(t)
	mark := filepath.Join(filepath.Dir(f.work), "ran")
	hooks := filepath.Join(f.work, ".git", "hooks")
	if err := os.MkdirAll(hooks, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, h := range []string{"reference-transaction", "post-checkout", "post-index-change"} {
		testenv.WriteScript(t, filepath.Join(hooks, h), "#!/bin/sh\necho "+h+" >>'"+mark+"'\n")
	}
	if c, err := f.repo.RemoveWorktree(ctx, f.ask()); err != nil || c.Reason != "" {
		t.Fatalf("%+v %v", c, err)
	}
	if why, err := f.repo.DeleteBranchIf(ctx, "feat/a", f.head); err != nil || why != "" {
		t.Fatalf("%q %v", why, err)
	}
	if b, err := os.ReadFile(mark); err == nil {
		t.Errorf("hooks ran: %s", b)
	}
}

// Every operation under way keeps the worktree, though git status shows nothing.
func TestAttackRemoveWorktreeInProgress(t *testing.T) {
	t.Parallel()
	for _, name := range []string{"rebase-merge", "rebase-apply", "CHERRY_PICK_HEAD", "REVERT_HEAD", "BISECT_LOG"} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f := newCleanFixture(t)
			g := gitIn(t, f.tree, "rev-parse", "--absolute-git-dir")
			writeFile(t, filepath.Join(g, name), f.head+"\n")
			c, err := f.repo.RemoveWorktree(context.Background(), f.ask())
			if err != nil || c.Reason != review.KeptDirty || !there(f.tree) {
				t.Errorf("%+v %v", c, err)
			}
		})
	}
}

// A branch a detached worktree is rebasing or bisecting is not deleted.
func TestAttackDeleteBranchUnderWayElsewhere(t *testing.T) {
	t.Parallel()
	for name, file := range map[string]string{"rebase": "rebase-merge/head-name", "bisect": "BISECT_START"} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f := newCleanFixture(t)
			gitIn(t, f.tree, "switch", "-q", "--detach")
			g := gitIn(t, f.tree, "rev-parse", "--absolute-git-dir")
			p := filepath.Join(g, filepath.FromSlash(file))
			if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
				t.Fatal(err)
			}
			writeFile(t, p, "refs/heads/feat/a\n")
			why, err := f.repo.DeleteBranchIf(context.Background(), "feat/a", f.head)
			if err != nil || why != review.KeptBusy || !f.branchThere(t, "feat/a") {
				t.Errorf("%q %v", why, err)
			}
		})
	}
}

// The repository's own HEAD names the branch though no work tree has it (a bare one).
func TestAttackDeleteBranchOfTheDefaultHEAD(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := newCleanFixture(t)
	if _, err := f.repo.RemoveWorktree(ctx, f.ask()); err != nil {
		t.Fatal(err)
	}
	gitIn(t, f.work, "config", "core.bare", "true")
	gitIn(t, f.work, "symbolic-ref", "HEAD", "refs/heads/feat/a")
	why, err := f.repo.DeleteBranchIf(ctx, "feat/a", f.head)
	if err != nil || why == "" || !f.branchThere(t, "feat/a") {
		t.Errorf("%q %v", why, err)
	}
}

// What is inside the worktree and is someone's work stays, approved or not: a worktree
// nested in an ignored folder, and a repository there with nothing but its history.
func TestAttackRemoveWorktreeNested(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	for name, do := range map[string]func(t *testing.T, f *cleanFixture) string{
		"a worktree inside": func(t *testing.T, f *cleanFixture) string {
			p := filepath.Join(f.tree, ".worktrees", "inner")
			gitIn(t, f.work, "worktree", "add", "-q", "-b", "inner", p)
			writeFile(t, filepath.Join(p, "mine.txt"), "x\n")
			return filepath.Join(p, "mine.txt")
		},
		"a repository with only its history": func(t *testing.T, f *cleanFixture) string {
			p := filepath.Join(f.tree, "build", "lib")
			gitIn(t, f.tree, "init", "-q", p)
			commit(t, p, "only here")
			return filepath.Join(p, ".git")
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f := newCleanFixture(t)
			keep := do(t, f)
			c, err := f.repo.CheckRemovable(ctx, f.tree, "feat/a", f.head, "main")
			if err != nil {
				t.Fatal(err)
			}
			a := f.ask()
			a.IgnoredCount, a.IgnoredDigest = c.Ignored.Count, c.Ignored.Digest
			got, err := f.repo.RemoveWorktree(ctx, a)
			if err != nil || got.Reason == "" || !there(keep) {
				t.Errorf("check %+v, remove %+v %v, kept %v", c, got, err, there(keep))
			}
		})
	}
}

// An ignored file that is a link out of the worktree goes as a link: what it names stays.
func TestAttackRemoveWorktreeFollowsNoLink(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := newCleanFixture(t)
	outside := filepath.Join(filepath.Dir(f.work), "outside")
	writeFile(t, filepath.Join(outside, "secret"), "x")
	if err := os.Symlink(outside, filepath.Join(f.tree, "d.env")); err != nil {
		t.Fatal(err)
	}
	c, err := f.repo.CheckRemovable(ctx, f.tree, "feat/a", f.head, "main")
	if err != nil || c.Reason != "" || c.Ignored.Count != 1 {
		t.Fatalf("%+v %v", c, err)
	}
	a := f.ask()
	a.IgnoredCount, a.IgnoredDigest = c.Ignored.Count, c.Ignored.Digest
	if c, err := f.repo.RemoveWorktree(ctx, a); err != nil || c.Reason != "" || there(f.tree) {
		t.Fatalf("%+v %v", c, err)
	}
	if !there(filepath.Join(outside, "secret")) {
		t.Error("removed what the link named")
	}
}

// The worktree locked, or made dirty, between the last look and git's removal: git itself
// refuses, and nothing goes.
func TestAttackRemoveWorktreeChangedAtTheLastMoment(t *testing.T) {
	t.Parallel()
	for name, do := range map[string]func(t *testing.T, f *cleanFixture){
		"locked": func(t *testing.T, f *cleanFixture) { gitIn(t, f.work, "worktree", "lock", f.tree) },
		"changed": func(t *testing.T, f *cleanFixture) {
			writeFile(t, filepath.Join(f.tree, "a.txt"), "late\n")
		},
		"staged": func(t *testing.T, f *cleanFixture) {
			writeFile(t, filepath.Join(f.tree, "late.txt"), "late\n")
			gitIn(t, f.tree, "add", "late.txt")
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f := newCleanFixture(t)
			f.repo.beforeRemove = func() { do(t, f) }
			c, _ := f.repo.RemoveWorktree(context.Background(), f.ask())
			if !there(filepath.Join(f.tree, "b.txt")) || !there(filepath.Join(f.tree, "a.txt")) {
				t.Errorf("files gone: %+v", c)
			}
		})
	}
}

// A sparse checkout's files that are not there are no change: the worktree goes. One put
// back by hand and changed keeps it.
func TestAttackRemoveWorktreeSparse(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := newCleanFixture(t)
	gitIn(t, f.tree, "update-index", "--skip-worktree", "a.txt")
	if err := os.Remove(filepath.Join(f.tree, "a.txt")); err != nil {
		t.Fatal(err)
	}
	c, err := f.repo.CheckRemovable(ctx, f.tree, "feat/a", f.head, "main")
	if err != nil || c.Reason != "" {
		t.Fatalf("absent: %+v %v", c, err)
	}
	writeFile(t, filepath.Join(f.tree, "a.txt"), "mine\n")
	if c, err = f.repo.RemoveWorktree(ctx, f.ask()); err != nil || c.Reason != review.KeptDirty || !there(f.tree) {
		t.Errorf("put back: %+v %v", c, err)
	}
}
