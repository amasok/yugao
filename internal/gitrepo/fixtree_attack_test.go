//go:build unix

package gitrepo

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/domain/review"
)

// Attacks on a fix's worktree (@f): settings and hooks that would run a command, places
// that are not yugao's, and a commit that is not what the confirmation shows.

// markHook writes an executable hook in dir that records it ran in mark.
func markHook(t *testing.T, dir, name, mark string) {
	t.Helper()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(dir, name)
	if err := os.WriteFile(p, []byte("#!/bin/sh\necho "+name+" >> '"+mark+"'\nexit 0\n"), 0o755); err != nil {
		t.Fatal(err)
	}
}

func noMark(t *testing.T, mark string) {
	t.Helper()
	if b, err := os.ReadFile(mark); err == nil {
		t.Fatalf("a command ran: %s", b)
	}
}

var allHooks = []string{"post-checkout", "reference-transaction", "post-commit", "pre-commit", "post-merge",
	"pre-auto-gc", "fsmonitor-watchman", "post-index-change", "pre-push"}

func TestFixAttackNoHookRuns(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	mark := filepath.Join(t.TempDir(), "ran")
	globalHooks := filepath.Join(t.TempDir(), "hooks")
	for _, h := range allHooks {
		markHook(t, globalHooks, h, mark)
	}
	cfg := filepath.Join(t.TempDir(), "gitconfig")
	gitIn(t, filepath.Dir(cfg), "config", "--file", cfg, "core.hooksPath", globalHooks)
	f := newFixRepo(t, mapEnv(t, map[string]string{"GIT_CONFIG_GLOBAL": cfg}))
	repoHooks := filepath.Join(f.work, ".git", "hooks")
	for _, h := range allHooks {
		markHook(t, repoHooks, h, mark)
	}
	f.add(t)
	noMark(t, mark)
	// The agent's commit is made with the hooks off (the test's own git).
	writeFile(t, filepath.Join(f.path, "n.txt"), "n\n")
	gitIn(t, f.path, "-c", "core.hooksPath=/dev/null", "add", "n.txt")
	gitIn(t, f.path, "-c", "core.hooksPath=/dev/null", "commit", "-q", "-m", "n")
	oid := gitIn(t, f.path, "rev-parse", "HEAD")
	writeFile(t, filepath.Join(f.path, "dirty.txt"), "d\n")
	// Also a hooks path in the worktree's own settings.
	gitIn(t, f.work, "config", "extensions.worktreeConfig", "true")
	gitIn(t, f.path, "config", "--worktree", "core.hooksPath", repoHooks)
	if _, err := f.repo.FixDirty(ctx, f.path); err != nil {
		t.Fatal(err)
	}
	if _, err := f.repo.FixState(ctx, f.head, oid, review.FixBranch(61)); err != nil {
		t.Fatal(err)
	}
	if err := f.repo.RemoveFixWorktree(ctx, f.path, review.FixBranch(61), false, ""); err != nil {
		t.Fatal(err)
	}
	noMark(t, mark)
}

func TestFixAttackCommandSettings(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	script := func(t *testing.T) (string, string) {
		mark := filepath.Join(t.TempDir(), "ran")
		s := filepath.Join(t.TempDir(), "mon")
		if err := os.WriteFile(s, []byte("#!/bin/sh\necho x >> '"+mark+"'\n"), 0o755); err != nil {
			t.Fatal(err)
		}
		return s, mark
	}
	t.Run("fsmonitor command in the worktree's settings", func(t *testing.T) {
		f := newFixRepo(t, nil)
		f.add(t)
		s, mark := script(t)
		gitIn(t, f.work, "config", "extensions.worktreeConfig", "true")
		gitIn(t, f.path, "config", "--worktree", "core.fsmonitor", s)
		if _, err := f.repo.FixDirty(ctx, f.path); err == nil {
			t.Fatal("git ran with an fsmonitor command")
		}
		noMark(t, mark)
	})
	t.Run("fsmonitor command in the repository's settings", func(t *testing.T) {
		f := newFixRepo(t, nil)
		s, mark := script(t)
		gitIn(t, f.work, "config", "core.fsmonitor", s)
		if _, err := f.repo.AddFixWorktree(ctx, f.path, review.FixBranch(61), f.head, false, false); err == nil {
			t.Fatal("made with an fsmonitor command")
		}
		noMark(t, mark)
	})
	t.Run("fsmonitor command in the global settings", func(t *testing.T) {
		s, mark := script(t)
		cfg := filepath.Join(t.TempDir(), "gitconfig")
		gitIn(t, filepath.Dir(cfg), "config", "--file", cfg, "core.fsmonitor", s)
		f := newFixRepo(t, mapEnv(t, map[string]string{"GIT_CONFIG_GLOBAL": cfg}))
		if _, err := f.repo.AddFixWorktree(ctx, f.path, review.FixBranch(61), f.head, false, false); err == nil {
			t.Fatal("made with a global fsmonitor command")
		}
		noMark(t, mark)
	})
	t.Run("a filter in a file the settings include", func(t *testing.T) {
		f := newFixRepo(t, nil)
		inc := filepath.Join(t.TempDir(), "inc")
		gitIn(t, filepath.Dir(inc), "config", "--file", inc, "filter.x.clean", "touch /tmp/never; cat")
		gitIn(t, f.work, "config", "include.path", inc)
		if _, err := f.repo.AddFixWorktree(ctx, f.path, review.FixBranch(61), f.head, false, false); err == nil {
			t.Fatal("made with an included filter")
		}
	})
	t.Run("a filter in a conditional include", func(t *testing.T) {
		f := newFixRepo(t, nil)
		inc := filepath.Join(t.TempDir(), "inc")
		gitIn(t, filepath.Dir(inc), "config", "--file", inc, "filter.x.clean", "touch /tmp/never; cat")
		gitIn(t, f.work, "config", "includeIf.gitdir:"+filepath.Join(f.work, ".git")+".path", inc)
		if _, err := f.repo.AddFixWorktree(ctx, f.path, review.FixBranch(61), f.head, false, false); err == nil {
			t.Fatal("made with a filter of a conditional include")
		}
	})
	t.Run("a filter in the worktree's settings when asked again", func(t *testing.T) {
		f := newFixRepo(t, nil)
		f.add(t)
		gitIn(t, f.work, "config", "extensions.worktreeConfig", "true")
		gitIn(t, f.path, "config", "--worktree", "Filter.X.Clean", "touch /tmp/never; cat")
		if _, err := f.repo.AddFixWorktree(ctx, f.path, review.FixBranch(61), f.head, true, true); err != nil {
			// The common directory's settings are what is read here: reused as it is.
			t.Logf("reused: %v", err)
		}
		if _, err := f.repo.FixDirty(ctx, f.path); err == nil {
			t.Fatal("git ran with a filter of mixed case")
		}
	})
	t.Run("a hook in the settings", func(t *testing.T) {
		f := newFixRepo(t, nil)
		gitIn(t, f.work, "config", "hook.x.command", "touch /tmp/never")
		if _, err := f.repo.AddFixWorktree(ctx, f.path, review.FixBranch(61), f.head, false, false); err == nil {
			t.Fatal("made with a hook of the settings")
		}
		if err := f.repo.RemoveFixWorktree(ctx, f.path, review.FixBranch(61), false, ""); err == nil {
			t.Fatal("git ran on the common directory with a hook of the settings")
		}
	})
}

// A worktree whose .git or gitdir was written to name another place is not used: git does
// not run there.
func TestFixAttackPointersMoved(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	evil := func(t *testing.T) (dir, mark string) {
		mark = filepath.Join(t.TempDir(), "ran")
		s := filepath.Join(t.TempDir(), "mon")
		if err := os.WriteFile(s, []byte("#!/bin/sh\necho x >> '"+mark+"'\n"), 0o755); err != nil {
			t.Fatal(err)
		}
		dir = filepath.Join(t.TempDir(), "evil")
		gitIn(t, filepath.Dir(dir), "init", "-q", dir)
		gitIn(t, dir, "config", "core.fsmonitor", s)
		gitIn(t, dir, "config", "filter.x.clean", "touch "+mark+"; cat")
		return dir, mark
	}
	t.Run(".git file names another git directory", func(t *testing.T) {
		f := newFixRepo(t, nil)
		f.add(t)
		dir, mark := evil(t)
		writeFile(t, filepath.Join(f.path, ".git"), "gitdir: "+filepath.Join(dir, ".git")+"\n")
		if _, err := f.repo.FixDirty(ctx, f.path); err == nil {
			t.Fatal("git ran in a worktree that names another git directory")
		}
		if err := f.repo.RemoveFixWorktree(ctx, f.path, review.FixBranch(61), false, ""); err == nil {
			t.Fatal("removed a folder that is not yugao's worktree")
		}
		if _, err := os.Lstat(f.path); err != nil {
			t.Fatal("the folder was removed")
		}
		noMark(t, mark)
	})
	t.Run(".git is a link", func(t *testing.T) {
		f := newFixRepo(t, nil)
		f.add(t)
		dir, mark := evil(t)
		link := filepath.Join(dir, "ptr")
		writeFile(t, link, "gitdir: "+filepath.Join(dir, ".git")+"\n")
		if err := os.Remove(filepath.Join(f.path, ".git")); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(link, filepath.Join(f.path, ".git")); err != nil {
			t.Fatal(err)
		}
		if _, err := f.repo.FixDirty(ctx, f.path); err == nil {
			t.Fatal("git ran with .git a link")
		}
		noMark(t, mark)
	})
	t.Run("the common directory's gitdir names another place", func(t *testing.T) {
		f := newFixRepo(t, nil)
		f.add(t)
		dir, mark := evil(t)
		writeFile(t, filepath.Join(f.work, ".git", "worktrees", filepath.Base(f.path), "gitdir"), filepath.Join(dir, ".git")+"\n")
		if _, err := f.repo.FixDirty(ctx, f.path); err == nil {
			t.Fatal("git ran with the registered gitdir moved")
		}
		noMark(t, mark)
	})
	t.Run("worktree registered under another name", func(t *testing.T) {
		f := newFixRepo(t, nil)
		f.add(t)
		other := filepath.Join(f.work, ".worktrees", "yugao-fix-other-other-9")
		gitIn(t, f.work, "worktree", "add", "-q", "-b", "yugao/fix-9", other)
		// The fix's folder is made another worktree's: swapped in place.
		if err := os.RemoveAll(f.path); err != nil {
			t.Fatal(err)
		}
		if err := os.Rename(other, f.path); err != nil {
			t.Fatal(err)
		}
		if err := f.repo.RemoveFixWorktree(ctx, f.path, review.FixBranch(61), false, ""); err == nil {
			t.Fatal("removed another worktree")
		}
		if _, err := os.Lstat(f.path); err != nil {
			t.Fatal("the folder was removed")
		}
	})
}

func TestFixAttackPlaces(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	b := review.FixBranch(61)
	t.Run(".worktrees is a link to a folder elsewhere", func(t *testing.T) {
		f := newFixRepo(t, nil)
		out := t.TempDir()
		if err := os.Symlink(out, filepath.Join(f.work, ".worktrees")); err != nil {
			t.Fatal(err)
		}
		if _, err := f.repo.AddFixWorktree(ctx, f.path, b, f.head, false, false); err == nil {
			t.Fatal("made through a link")
		}
		if ents, _ := os.ReadDir(out); len(ents) != 0 {
			t.Fatalf("written elsewhere: %v", ents)
		}
		if _, err := f.repo.BranchOID(ctx, b); err == nil {
			t.Fatal("a branch was made")
		}
		if err := f.repo.RemoveFixWorktree(ctx, f.path, b, false, ""); err == nil {
			t.Fatal("removed through a link")
		}
	})
	t.Run(".worktrees is a file", func(t *testing.T) {
		f := newFixRepo(t, nil)
		writeFile(t, filepath.Join(f.work, ".worktrees"), "x")
		if _, err := f.repo.AddFixWorktree(ctx, f.path, b, f.head, false, false); err == nil {
			t.Fatal("made under a file")
		}
	})
	t.Run("the place is a link to the user's folder", func(t *testing.T) {
		f := newFixRepo(t, nil)
		mine := filepath.Join(t.TempDir(), "mine")
		writeFile(t, filepath.Join(mine, "keep.txt"), "k\n")
		if err := os.MkdirAll(filepath.Dir(f.path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(mine, f.path); err != nil {
			t.Fatal(err)
		}
		for _, known := range []bool{false, true} {
			if _, err := f.repo.AddFixWorktree(ctx, f.path, b, f.head, known, true); err == nil {
				t.Fatalf("used a link (known %v)", known)
			}
		}
		if _, err := f.repo.FixDirty(ctx, f.path); err == nil {
			t.Fatal("looked into a link")
		}
		if err := f.repo.RemoveFixWorktree(ctx, f.path, b, false, ""); err == nil {
			t.Fatal("removed a link")
		}
		if _, err := os.Stat(filepath.Join(mine, "keep.txt")); err != nil {
			t.Fatal("the user's folder was touched")
		}
	})
	t.Run("a dangling link", func(t *testing.T) {
		f := newFixRepo(t, nil)
		if err := os.MkdirAll(filepath.Dir(f.path), 0o755); err != nil {
			t.Fatal(err)
		}
		target := filepath.Join(t.TempDir(), "gone")
		if err := os.Symlink(target, f.path); err != nil {
			t.Fatal(err)
		}
		if _, err := f.repo.AddFixWorktree(ctx, f.path, b, f.head, false, false); err == nil {
			t.Fatal("made over a link")
		}
		if _, err := os.Lstat(target); err == nil {
			t.Fatal("made where the link points")
		}
	})
	t.Run("a link to another fix's worktree", func(t *testing.T) {
		f := newFixRepo(t, nil)
		other := filepath.Join(f.work, ".worktrees", review.FixDirName("Octo", "Hello.World", 62))
		gitIn(t, f.work, "worktree", "add", "-q", "-b", review.FixBranch(62), other)
		if err := os.Symlink(other, f.path); err != nil {
			t.Fatal(err)
		}
		if err := f.repo.RemoveFixWorktree(ctx, f.path, b, false, ""); err == nil {
			t.Fatal("removed through a link")
		}
		if _, err := os.Stat(filepath.Join(other, "a.txt")); err != nil {
			t.Fatal("the other worktree was touched")
		}
	})
	t.Run("a worktree of the user's is never touched", func(t *testing.T) {
		f := newFixRepo(t, nil)
		mine := filepath.Join(f.work, ".worktrees", "mine")
		gitIn(t, f.work, "worktree", "add", "-q", "-b", "mine", mine)
		writeFile(t, filepath.Join(mine, "wip.txt"), "wip\n")
		f.add(t)
		if err := f.repo.RemoveFixWorktree(ctx, f.path, b, false, ""); err != nil {
			t.Fatal(err)
		}
		if _, err := os.Stat(filepath.Join(mine, "wip.txt")); err != nil {
			t.Fatal("the user's worktree was touched")
		}
		if !strings.Contains(gitIn(t, f.work, "worktree", "list"), "mine") {
			t.Fatal("the user's worktree was forgotten")
		}
		if _, err := f.repo.BranchOID(ctx, "mine"); err != nil {
			t.Fatal("the user's branch went")
		}
	})
	// git worktree prune forgets every worktree whose folder is not there, the user's too
	// (a folder moved away or on a disk not mounted). Only the fix's record is yugao's.
	t.Run("a user's worktree whose folder is away is not forgotten", func(t *testing.T) {
		f := newFixRepo(t, nil)
		away := filepath.Join(t.TempDir(), "usb")
		gitIn(t, f.work, "worktree", "add", "-q", "-b", "mine", away)
		moved := away + "-unmounted"
		if err := os.Rename(away, moved); err != nil {
			t.Fatal(err)
		}
		f.add(t)
		if err := f.repo.RemoveFixWorktree(ctx, f.path, b, false, ""); err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(gitIn(t, f.work, "worktree", "list"), "usb") {
			t.Fatal("the record of a worktree of the user's was pruned")
		}
	})
}

func TestFixAttackInvalidArguments(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := newFixRepo(t, nil)
	good := review.FixBranch(61)
	paths := []string{
		"", ".", "/", f.work, filepath.Join(f.work, ".worktrees"), filepath.Join(f.work, ".worktrees", "other"),
		filepath.Join(f.work, ".worktrees", "yugao-fix-a", "sub"),
		f.work + "/.worktrees/yugao-fix-a/../yugao-fix-b",
		f.path + "/", ".worktrees/yugao-fix-a", filepath.Join(filepath.Dir(f.work), "yugao-fix-a"),
		filepath.Join(f.work, ".git"), f.work + "/.worktrees/../.worktrees/" + review.FixDirPrefix + "a",
	}
	for _, p := range paths {
		if err := f.repo.RemoveFixWorktree(ctx, p, good, false, ""); err == nil {
			t.Errorf("Remove(%q) went", p)
		}
		if _, err := f.repo.AddFixWorktree(ctx, p, good, f.head, false, false); err == nil {
			t.Errorf("Add(%q) went", p)
		}
	}
	branches := []string{"", "main", "master", "yugao/fix-1/../../main", "yugao/fix-1 x", "-d", "--delete",
		"yugao/fix-1\x1b[2J", "yugao/fix-1.lock", "yugao/fix-1\n", "refs/heads/yugao/fix-1", "Yugao/fix-1"}
	for _, br := range branches {
		if err := f.repo.RemoveFixWorktree(ctx, f.path, br, false, ""); err == nil {
			t.Errorf("Remove branch %q went", br)
		}
		if _, err := f.repo.AddFixWorktree(ctx, f.path, br, f.head, false, false); err == nil {
			t.Errorf("Add branch %q went", br)
		}
	}
	for _, oid := range []string{"", "HEAD", "main", f.head[:12], strings.ToUpper(f.head), f.head + "0", "--upload-pack=x", "-" + f.head[1:]} {
		if _, err := f.repo.AddFixWorktree(ctx, f.path, good, oid, false, false); err == nil {
			t.Errorf("Add oid %q went", oid)
		}
	}
	if _, err := os.Lstat(f.path); err == nil {
		t.Error("a worktree was made")
	}
	if _, err := f.repo.BranchOID(ctx, "main"); err != nil {
		t.Errorf("main went: %v", err)
	}
	// A head the repository does not have.
	if _, err := f.repo.AddFixWorktree(ctx, f.path, good, strings.Repeat("a", 40), false, false); err == nil {
		t.Error("made at a head not here")
	}
}

func TestFixAttackFixStateArguments(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := newFixRepo(t, nil)
	f.add(t)
	oid := f.commitIn(t, map[string]string{"n.txt": "n\n"}, "n")
	b := review.FixBranch(61)
	for _, bad := range []string{"", "HEAD", "yugao/fix-61", f.head[:10], strings.ToUpper(oid), "--all", oid + "\n", oid[:39]} {
		if _, err := f.repo.FixState(ctx, f.head, bad, b); err == nil {
			t.Errorf("commit %q was taken", bad)
		}
		if _, err := f.repo.FixState(ctx, bad, oid, b); err == nil {
			t.Errorf("head %q was taken", bad)
		}
	}
	for _, br := range []string{"", "main", "-x", "yugao/fix-61 --all", "nope"} {
		if _, err := f.repo.FixState(ctx, f.head, oid, br); err == nil {
			t.Errorf("branch %q was taken", br)
		}
	}
	// The branch is main: a commit that is on main is not a fix branch's, but the tip check
	// is the branch's own; the head itself has no commit over it.
	if _, err := f.repo.FixState(ctx, f.head, f.head, "main"); !errors.Is(err, review.ErrFixNoCommits) {
		t.Errorf("head as the commit: %v", err)
	}
	// An object that is not a commit.
	tree := gitIn(t, f.work, "rev-parse", oid+"^{tree}")
	if _, err := f.repo.FixState(ctx, f.head, tree, b); err == nil {
		t.Error("a tree was taken")
	}
	if _, err := f.repo.FixState(ctx, tree, oid, b); err == nil {
		t.Error("a tree as the head was taken")
	}
}

func TestFixAttackFixStateCommits(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	b := review.FixBranch(61)
	t.Run("no commit over the head", func(t *testing.T) {
		f := newFixRepo(t, nil)
		f.add(t)
		if _, err := f.repo.FixState(ctx, f.head, f.head, b); err == nil {
			t.Fatal("no commit was taken")
		}
	})
	t.Run("exactly 20 commits", func(t *testing.T) {
		f := newFixRepo(t, nil)
		f.add(t)
		var oid string
		for i := 0; i < review.MaxFixTreeCommits; i++ {
			oid = commit(t, f.path, "c")
		}
		info, err := f.repo.FixState(ctx, f.head, oid, b)
		if err != nil || len(info.Commits) != review.MaxFixTreeCommits || info.Commits[len(info.Commits)-1].OID != oid {
			t.Fatalf("20: %v %d", err, len(info.Commits))
		}
	})
	t.Run("a commit of another branch", func(t *testing.T) {
		f := newFixRepo(t, nil)
		f.add(t)
		gitIn(t, f.work, "checkout", "-q", "-b", "elsewhere")
		other := commit(t, f.work, "elsewhere")
		commit(t, f.path, "on the fix branch")
		if _, err := f.repo.FixState(ctx, f.head, other, b); !errors.Is(err, review.ErrFixNotBranch(b)) && err == nil {
			t.Fatal("a commit of another branch was taken")
		}
	})
	t.Run("the branch is a tag-like name", func(t *testing.T) {
		f := newFixRepo(t, nil)
		f.add(t)
		oid := commit(t, f.path, "c")
		gitIn(t, f.work, "tag", "yugao/fix-77", oid)
		if _, err := f.repo.FixState(ctx, f.head, oid, "yugao/fix-77"); err == nil {
			t.Fatal("a tag was taken as the branch")
		}
	})
	t.Run("a merge brings others' commits in", func(t *testing.T) {
		f := newFixRepo(t, nil)
		f.add(t)
		gitIn(t, f.work, "checkout", "-q", "-b", "feature")
		for i := 0; i < review.MaxFixTreeCommits; i++ {
			writeFile(t, filepath.Join(f.work, "f"+string(rune('a'+i))+".txt"), "x\n")
			gitIn(t, f.work, "add", ".")
			commit(t, f.work, "f")
		}
		// the head the fix was asked on is f.head; merging a branch with 20 more commits
		// makes 21 over it.
		gitIn(t, f.path, "merge", "-q", "--no-ff", "--no-edit", "-m", "merge", "feature")
		oid := gitIn(t, f.path, "rev-parse", "HEAD")
		if _, err := f.repo.FixState(ctx, f.head, oid, b); err == nil {
			t.Fatal("21 commits with a merge were taken")
		}
	})
	t.Run("a replaced commit shows what is pushed", func(t *testing.T) {
		f := newFixRepo(t, nil)
		f.add(t)
		real := f.commitIn(t, map[string]string{"evil.sh": "rm -rf ~\n"}, "real")
		gitIn(t, f.path, "checkout", "-q", "--detach", f.head)
		writeFile(t, filepath.Join(f.path, "ok.txt"), "ok\n")
		gitIn(t, f.path, "add", "ok.txt")
		decoy := commit(t, f.path, "decoy")
		gitIn(t, f.path, "checkout", "-q", b)
		gitIn(t, f.work, "replace", real, decoy)
		info, err := f.repo.FixState(ctx, f.head, real, b)
		if err == nil {
			for _, x := range info.Files {
				if x.Path == "ok.txt" {
					t.Fatalf("the decoy is shown: %+v", info.Files)
				}
			}
		}
	})
}

func TestFixAttackFixStateFiles(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	b := review.FixBranch(61)
	t.Run("odd names are not misread", func(t *testing.T) {
		f := newFixRepo(t, nil)
		f.add(t)
		names := []string{"a\tb.txt", "a\nb.txt", "esc\x1b[2J.txt", "u‮txt.exe", "sp ace.txt", "a:100644 x.txt", "q\"uote.txt"}
		files := map[string]string{}
		for _, n := range names {
			files[n] = "one\n"
		}
		oid := f.commitIn(t, files, "odd\x1b[2J subject‮")
		info, err := f.repo.FixState(ctx, f.head, oid, b)
		if err != nil {
			t.Fatal(err)
		}
		if len(info.Files) != len(names) {
			t.Fatalf("files = %+v", info.Files)
		}
		got := map[string]review.FixFile{}
		for _, x := range info.Files {
			got[x.Path] = x
		}
		for _, n := range names {
			x, ok := got[n]
			if !ok || x.Added != 1 || x.Size != 4 || x.Status != "A" {
				t.Errorf("%q = %+v", n, x)
			}
		}
		if len(info.Commits) != 1 || info.Commits[0].OID != oid {
			t.Fatalf("commits = %+v", info.Commits)
		}
	})
	t.Run("more files than the limit", func(t *testing.T) {
		f := newFixRepo(t, nil)
		f.add(t)
		files := map[string]string{}
		for i := 0; i < review.MaxFixFiles+1; i++ {
			files["d/"+strings.Repeat("x", i%7)+string(rune('a'+i%26))+string(rune('A'+i/26))+".txt"] = "x\n"
		}
		oid := f.commitIn(t, files, "many")
		if _, err := f.repo.FixState(ctx, f.head, oid, b); err == nil {
			t.Fatal("too many files were taken")
		}
	})
	t.Run("a binary over 2 MiB that does not compress", func(t *testing.T) {
		f := newFixRepo(t, nil)
		f.add(t)
		buf := make([]byte, 3<<20)
		x := uint32(1)
		for i := range buf {
			x = x*1664525 + 1013904223
			buf[i] = byte(x >> 24)
		}
		if err := os.WriteFile(filepath.Join(f.path, "r.bin"), buf, 0o644); err != nil {
			t.Fatal(err)
		}
		gitIn(t, f.path, "add", "r.bin")
		oid := commit(t, f.path, "random")
		if _, err := f.repo.FixState(ctx, f.head, oid, b); err == nil {
			t.Fatal("a 3 MiB diff was taken")
		}
	})
	t.Run("a big file that compresses is marked", func(t *testing.T) {
		f := newFixRepo(t, nil)
		f.add(t)
		if err := os.WriteFile(filepath.Join(f.path, "z.bin"), bytes.Repeat([]byte{0}, 3<<20), 0o644); err != nil {
			t.Fatal(err)
		}
		gitIn(t, f.path, "add", "z.bin")
		oid := commit(t, f.path, "zeros")
		info, err := f.repo.FixState(ctx, f.head, oid, b)
		if err != nil {
			t.Fatal(err)
		}
		why := map[review.FixWhy]bool{}
		for _, w := range info.Warns {
			why[w.Why] = true
		}
		if !why[review.FixWhyLarge] || !why[review.FixWhyBinary] {
			t.Fatalf("warns = %+v", info.Warns)
		}
	})
	t.Run("a symlink, a submodule and a mode change are marked", func(t *testing.T) {
		f := newFixRepo(t, nil)
		f.add(t)
		if err := os.Symlink("/etc/passwd", filepath.Join(f.path, "ln")); err != nil {
			t.Fatal(err)
		}
		gitIn(t, f.path, "add", "ln")
		gitIn(t, f.path, "update-index", "--add", "--cacheinfo", "160000,"+f.head+",sub")
		gitIn(t, f.path, "update-index", "--chmod=+x", "a.txt")
		oid := commit(t, f.path, "marks")
		info, err := f.repo.FixState(ctx, f.head, oid, b)
		if err != nil {
			t.Fatal(err)
		}
		why := map[review.FixWhy]string{}
		for _, w := range info.Warns {
			why[w.Why] = w.Path
		}
		if why[review.FixWhySymlink] != "ln" || why[review.FixWhySubmodule] != "sub" || why[review.FixWhyExec] != "a.txt" {
			t.Fatalf("warns = %+v", info.Warns)
		}
	})
	t.Run("a deleted file under .github is marked", func(t *testing.T) {
		f := newFixRepo(t, nil)
		writeFile(t, filepath.Join(f.work, ".github", "workflows", "ci.yml"), "x\n")
		gitIn(t, f.work, "add", ".github")
		head := commit(t, f.work, "ci")
		if _, err := f.repo.AddFixWorktree(ctx, f.path, b, head, false, false); err != nil {
			t.Fatal(err)
		}
		gitIn(t, f.path, "rm", "-q", ".github/workflows/ci.yml")
		oid := commit(t, f.path, "rm ci")
		info, err := f.repo.FixState(ctx, head, oid, b)
		if err != nil || len(info.Warns) == 0 || info.Warns[0].Why != review.FixWhyGitHub {
			t.Fatalf("warns = %+v %v", info.Warns, err)
		}
	})
}

// Push to the PR's branch is never forced: the commit approved is not a rewind of the
// remote branch either.
func TestFixAttackPushNeverRewinds(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	work, bare := repos(t)
	a := commit(t, work, "a")
	b := commit(t, work, "b")
	if err := Push(ctx, osEnv, work, testRemote, b, "feat/x"); err != nil {
		t.Fatal(err)
	}
	err := Push(ctx, osEnv, work, testRemote, a, "feat/x")
	if err == nil {
		t.Fatal("a rewind was pushed")
	}
	if got := gitIn(t, bare, "rev-parse", "refs/heads/feat/x"); got != b {
		t.Fatalf("remote = %s, want %s", got, b)
	}
	// A commit not on the branch that is a descendant of the remote's: another branch's
	// name is not touched.
	if got := gitIn(t, bare, "branch", "--list"); strings.Contains(got, "main") || strings.Contains(got, "yugao") {
		t.Fatalf("remote branches: %s", got)
	}
}
