package gitrepo

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/domain/outbox"
)

// The sandboxed agent's settings and hooks (design.md 10 章, 早送り): written to the
// repository before the fast-forward, none of them runs, and the fast-forward is done.
func TestAttackFastForwardSettingsAndHooksDoNotRun(t *testing.T) {
	for _, linked := range []bool{false, true} {
		name := "main work tree"
		if linked {
			name = "linked work tree"
		}
		t.Run(name, func(t *testing.T) {
			f := newFF(t)
			wt := f.work
			if linked {
				wt = filepath.Join(f.root, "wt")
				gitIn(t, f.work, "worktree", "add", "-q", wt, "feat/x")
			} else {
				gitIn(t, f.work, "switch", "-q", "feat/x")
			}
			marker := filepath.Join(f.root, "ran")
			touch := "touch " + marker + " #"
			gitIn(t, f.work, "config", "core.fsmonitor", touch)
			gitIn(t, f.work, "config", "remote.origin.url", ffURL)
			gitIn(t, f.work, "config", "remote.origin.uploadpack", touch)
			gitIn(t, f.work, "config", "credential.helper", "!"+touch)
			gitIn(t, f.work, "config", "core.alternateRefsCommand", touch)
			gitIn(t, f.work, "config", "core.gitProxy", touch)
			gitIn(t, f.work, "config", "url.ssh://evil/x.insteadOf", "/")
			gitIn(t, f.work, "config", "core.sshCommand", touch) // shown with ⚠, pinned; no ssh is used
			for _, h := range []string{"post-merge", "post-checkout", "reference-transaction", "pre-auto-gc", "pre-merge-commit"} {
				hook(t, filepath.Join(f.work, ".git"), h, "touch "+marker)
			}
			if err := f.repo.FastForward(context.Background(), f.req(t)); err != nil {
				t.Fatal(err)
			}
			if _, err := os.Stat(marker); err == nil {
				t.Error("a command of the repository ran")
			}
			if got := gitIn(t, wt, "rev-parse", "HEAD"); got != f.remote {
				t.Errorf("HEAD = %s, want the commit the screen showed", got)
			}
		})
	}
}

// The checks above mean something: the same hooks do run for git's own merge.
func TestAttackFastForwardHooksRunForGit(t *testing.T) {
	f := newFF(t)
	gitIn(t, f.work, "switch", "-q", "feat/x")
	marker := filepath.Join(f.root, "ran")
	hook(t, filepath.Join(f.work, ".git"), "post-merge", "touch "+marker)
	gitIn(t, f.work, "fetch", "-q", f.gh, "feat/x")
	gitIn(t, f.work, "merge", "-q", "--ff-only", "FETCH_HEAD")
	if _, err := os.Stat(marker); err != nil {
		t.Fatal("post-merge did not run for git's merge: the test proves nothing")
	}
}

// A filter or lfs setting in the repository: the checked-out work tree does not move and
// the command does not run.
func TestAttackFastForwardRepositoryFilter(t *testing.T) {
	for name, set := range map[string][][2]string{
		"filter": {{"filter.x.smudge", "touch MARKER; cat"}, {"filter.x.clean", "touch MARKER; cat"}},
		"lfs":    {{"lfs.customtransfer.x.path", "touch MARKER"}},
		"hook":   {{"hook.x.command", "touch MARKER"}, {"hook.x.event", "post-merge"}},
	} {
		t.Run(name, func(t *testing.T) {
			f := newFF(t)
			gitIn(t, f.work, "switch", "-q", "feat/x")
			marker := filepath.Join(f.root, "ran")
			for _, kv := range set {
				v := kv[1]
				if v == "touch MARKER; cat" || v == "touch MARKER" {
					v = "touch " + marker + (map[bool]string{true: "; cat", false: ""})[kv[1] == "touch MARKER; cat"]
				}
				gitIn(t, f.work, "config", kv[0], v)
			}
			writeFile(t, filepath.Join(f.work, ".gitattributes"), "* filter=x\n")
			err := f.repo.FastForward(context.Background(), f.req(t))
			if reason(err) != outbox.FFSettings {
				t.Fatalf("err = %v", err)
			}
			if f.branch(t) != f.local {
				t.Error("the branch moved")
			}
			if _, err := os.Stat(filepath.Join(f.work, "added.txt")); err == nil {
				t.Error("the work tree moved")
			}
			if _, err := os.Stat(marker); err == nil {
				t.Error("the command ran")
			}
		})
	}
}

// A filter set outside the repository (~/.gitconfig's LFS) does not stop the move.
func TestFastForwardFilterOutsideTheRepository(t *testing.T) {
	f := newFF(t)
	gitIn(t, f.work, "switch", "-q", "feat/x")
	global := filepath.Join(f.root, "gitconfig")
	writeFile(t, global, "[filter \"lfs\"]\n\tsmudge = cat\n\tclean = cat\n")
	t.Setenv("GIT_CONFIG_GLOBAL", global)
	if err := f.repo.FastForward(context.Background(), f.req(t)); err != nil {
		t.Fatal(err)
	}
	if got := f.branch(t); got != f.remote {
		t.Errorf("feat/x = %s", got)
	}
}

// An insteadOf in the repository that sends github.com elsewhere is not used.
func TestAttackFastForwardRepositoryInsteadOf(t *testing.T) {
	f := newFF(t)
	elsewhere := filepath.Join(f.root, "elsewhere.git")
	gitIn(t, f.root, "init", "-q", "--bare", elsewhere)
	gitIn(t, f.work, "config", "url."+elsewhere+".insteadOf", "https://github.com/")
	gitIn(t, f.work, "config", "url.https://example.com/.insteadOf", "https://github.com/")
	if err := f.repo.FastForward(context.Background(), f.req(t)); err != nil {
		t.Fatal(err)
	}
	if got := f.branch(t); got != f.remote {
		t.Errorf("feat/x = %s", got)
	}
}

// core.worktree pointing at another folder: nothing is written there.
func TestAttackFastForwardCoreWorktree(t *testing.T) {
	f := newFF(t)
	gitIn(t, f.work, "switch", "-q", "feat/x")
	other := filepath.Join(f.root, "elsewhere")
	if err := os.Mkdir(other, 0o755); err != nil {
		t.Fatal(err)
	}
	gitIn(t, f.work, "config", "core.worktree", other)
	r := f.req(t) // core.worktree is not among the settings shown
	err := f.repo.FastForward(context.Background(), r)
	if es, _ := os.ReadDir(other); len(es) != 0 {
		t.Errorf("written to the other folder: %v", es)
	}
	// Either the work tree git lists for the main one is the other folder (which does not
	// check out: nothing moves) or it is the real one, moved with --work-tree.
	switch reason(err) {
	case outbox.FFUnsafeWorktree:
		if f.branch(t) != f.local {
			t.Error("the branch moved")
		}
	case "":
		if err != nil {
			t.Fatal(err)
		}
		if _, err := os.Stat(filepath.Join(f.work, "added.txt")); err != nil {
			t.Errorf("the real work tree did not move: %v", err)
		}
	default:
		t.Fatalf("err = %v", err)
	}
}

// A credential helper in the repository does not run through a filter of the user's
// (git-lfs asks `git credential fill` when GitHub's LFS wants a login).
func TestAttackFastForwardCredentialHelperThroughFilter(t *testing.T) {
	f := newFF(t)
	gitIn(t, f.work, "switch", "-q", "feat/x")
	marker := filepath.Join(f.root, "ran")
	global := filepath.Join(f.root, "gitconfig")
	smudged := filepath.Join(f.root, "smudged")
	smudge := filepath.Join(f.root, "smudge.sh")
	if err := os.WriteFile(smudge, []byte("#!/bin/sh\nprintf 'protocol=https\\nhost=example.com\\n\\n' | git credential fill >"+smudged+" 2>&1\nexec cat\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	writeFile(t, global, "[filter \"t\"]\n\tsmudge = "+smudge+"\n\tclean = cat\n[credential]\n\thelper = cache --timeout=1\n")
	t.Setenv("GIT_CONFIG_GLOBAL", global)
	writeFile(t, filepath.Join(f.work, ".git", "info", "attributes"), "*.txt filter=t\n")
	gitIn(t, f.work, "config", "credential.helper", "!touch "+marker+" #")
	gitIn(t, f.work, "config", "credential.https://example.com.helper", "!touch "+marker+" #")
	r := f.req(t)
	if err := f.repo.FastForward(context.Background(), r); err != nil {
		t.Fatal(err)
	}
	if b, err := os.ReadFile(smudged); err != nil {
		t.Errorf("the filter did not run: the test proves nothing (%v)", err)
	} else {
		t.Logf("git credential fill said: %s", b)
	}
	if _, err := os.Stat(marker); err == nil {
		t.Error("the repository's credential helper ran")
	}
	if b, err := os.ReadFile(filepath.Join(f.work, "added.txt")); err != nil || string(b) != "suggested\n" {
		t.Errorf("added.txt = %q, %v", b, err)
	}
	// The helpers outside the repository stay.
	args := credentialArgs(r.Runs)
	if !strings.Contains(strings.Join(args, " "), "credential.helper=cache --timeout=1") {
		t.Errorf("args = %q", args)
	}
}

// A branch being rebased (stopped on a conflict: HEAD detached, git lists no branch) is not
// moved under the rebase.
func TestFastForwardBranchBeingRebased(t *testing.T) {
	f := newFF(t)
	gitIn(t, f.work, "switch", "-q", "-c", "other", "main")
	writeFile(t, filepath.Join(f.work, "a.txt"), "other\n")
	gitIn(t, f.work, "commit", "-q", "-am", "other")
	gitIn(t, f.work, "switch", "-q", "feat/x")
	writeFile(t, filepath.Join(f.work, "a.txt"), "mine\n")
	gitIn(t, f.work, "commit", "-q", "-am", "mine")
	f.local = gitIn(t, f.work, "rev-parse", "HEAD")
	c := exec.Command("git", "-C", f.work, "-c", "user.name=t", "-c", "user.email=t@example.com", "rebase", "other")
	if out, err := c.CombinedOutput(); err == nil {
		t.Fatalf("the rebase did not stop: %s", out)
	}
	if _, err := f.repo.BranchWorktree(context.Background(), "feat/x"); reason(err) != outbox.FFInProgress {
		t.Errorf("BranchWorktree = %v", err)
	}
	if err := f.repo.FastForward(context.Background(), f.req(t)); reason(err) != outbox.FFInProgress {
		t.Fatalf("err = %v", err)
	}
	if f.branch(t) != f.local {
		t.Error("the branch moved under the rebase")
	}
}

// A branch checked out after the screen (which showed none): the screen opens again.
func TestFastForwardCheckedOutAfterTheScreen(t *testing.T) {
	f := newFF(t)
	r := f.req(t)
	gitIn(t, f.work, "switch", "-q", "feat/x")
	if err := f.repo.FastForward(context.Background(), r); reason(err) != outbox.FFRunsChanged {
		t.Fatalf("err = %v", err)
	}
	if f.branch(t) != f.local {
		t.Error("the branch moved")
	}
}

// .git/worktrees/<id>/gitdir pointed at a folder outside: the work tree is not touched,
// nothing is written there, and the user is told.
func TestAttackFastForwardWorktreeGitdir(t *testing.T) {
	f := newFF(t)
	wt := filepath.Join(f.root, "wt")
	gitIn(t, f.work, "worktree", "add", "-q", wt, "feat/x")
	outside := filepath.Join(f.root, "outside")
	if err := os.Mkdir(outside, 0o755); err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(f.work, ".git", "worktrees", "wt", "gitdir"), filepath.Join(outside, ".git")+"\n")
	wtInfo, err := f.repo.BranchWorktree(context.Background(), "feat/x")
	if reason(err) != outbox.FFUnsafeWorktree || !wtInfo.CheckedOut {
		t.Fatalf("BranchWorktree = %+v, %v", wtInfo, err)
	}
	err = f.repo.FastForward(context.Background(), f.req(t))
	if reason(err) != outbox.FFUnsafeWorktree {
		t.Fatalf("err = %v", err)
	}
	if es, _ := os.ReadDir(outside); len(es) != 0 {
		t.Errorf("written outside: %v", es)
	}
	if _, err := os.Stat(filepath.Join(wt, "added.txt")); err == nil {
		t.Error("the work tree moved")
	}
	if f.branch(t) != f.local {
		t.Error("the branch moved")
	}
}

// A worktree's .git file naming a git directory outside the repository's worktrees.
func TestAttackFastForwardDotGitFile(t *testing.T) {
	f := newFF(t)
	wt := filepath.Join(f.root, "wt")
	gitIn(t, f.work, "worktree", "add", "-q", wt, "feat/x")
	fake := filepath.Join(f.root, "fakegit")
	gitIn(t, f.root, "init", "-q", "--bare", fake)
	writeFile(t, filepath.Join(wt, ".git"), "gitdir: "+fake+"\n")
	if _, err := f.repo.checkWorktree(wt); reason(err) != outbox.FFUnsafeWorktree {
		t.Fatalf("checkWorktree = %v", err)
	}
}

// An ignored local file at a path the commits add (.env), or in the way of a folder they
// add (build for build/x): nothing moves, the file stays.
func TestAttackFastForwardIgnoredFiles(t *testing.T) {
	for name, c := range map[string]struct{ local, added string }{
		".env":    {".env", ".env"},
		"build/x": {"build", "build/x"},
	} {
		t.Run(name, func(t *testing.T) {
			f := newFF(t)
			other := filepath.Join(f.root, "other")
			writeFile(t, filepath.Join(other, c.added), "from GitHub\n")
			gitIn(t, other, "add", c.added)
			f.remote = commit(t, other, "add "+c.added)
			gitIn(t, other, "push", "-q", "origin", "feat/x")
			gitIn(t, f.work, "switch", "-q", "feat/x")
			writeFile(t, filepath.Join(f.work, ".git", "info", "exclude"), c.local+"\n")
			writeFile(t, filepath.Join(f.work, c.local), "SECRET\n")
			err := f.repo.FastForward(context.Background(), f.req(t))
			if reason(err) != outbox.FFPathExists {
				t.Fatalf("err = %v", err)
			}
			if b, err := os.ReadFile(filepath.Join(f.work, c.local)); err != nil || string(b) != "SECRET\n" {
				t.Errorf("%s = %q, %v", c.local, b, err)
			}
			if f.branch(t) != f.local {
				t.Error("the branch moved")
			}
		})
	}
}

// A hook.* setting in the repository stops the fast-forward even for a branch not
// checked out: newer git runs it on any ref written, past core.hooksPath.
func TestAttackFastForwardConfigHookNotCheckedOut(t *testing.T) {
	f := newFF(t)
	gitIn(t, f.work, "config", "hook.x.command", "touch "+filepath.Join(f.root, "ran"))
	gitIn(t, f.work, "config", "hook.x.event", "reference-transaction")
	if err := f.repo.FastForward(context.Background(), f.req(t)); reason(err) != outbox.FFSettings {
		t.Fatalf("err = %v", err)
	}
	if f.branch(t) != f.local {
		t.Error("the branch moved")
	}
}

// A symbolic link in the store's folders: nothing is written.
func TestAttackFastForwardStoreLink(t *testing.T) {
	f := newFF(t)
	pack := filepath.Join(f.work, ".git", "objects", "pack")
	elsewhere := filepath.Join(f.root, "packs")
	if err := os.Rename(pack, elsewhere); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(elsewhere, pack); err != nil {
		t.Fatal(err)
	}
	if err := f.repo.FastForward(context.Background(), f.req(t)); reason(err) != outbox.FFUnsafeWorktree {
		t.Fatalf("err = %v", err)
	}
}
