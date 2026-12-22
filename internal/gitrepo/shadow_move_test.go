//go:build unix

package gitrepo

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/domain/outbox"
)

// Whenever in the run the work tree is moved to another branch, the fast-forward does not
// leave its HEAD, index and files apart, nor says it moved a work tree that is not on the
// branch.
func TestFastForwardHeadMovesMeanwhile(t *testing.T) {
	t.Parallel()
	for at := 0; ; at++ {
		f := newFF(t)
		gitIn(t, f.work, "switch", "-q", "feat/x")
		r := f.req(t)
		seen, merged := 0, false
		var switched error
		f.repo.beforeGit = func(args []string) {
			if seen == at {
				merged = slices.Contains(args, "merge")
				switched = exec.Command("git", "-C", f.work, "checkout", "-q", "-b", "other").Run()
			}
			seen++
		}
		err := f.repo.FastForward(context.Background(), r)
		if seen <= at {
			return
		}
		if merged && switched == nil {
			t.Error("the work tree went to another branch while the files moved")
		}
		if st := gitIn(t, f.work, "status", "--porcelain"); st != "" {
			t.Errorf("before git %d: %v; status: %s", at, err, st)
		}
		on := gitIn(t, f.work, "symbolic-ref", "--short", "HEAD")
		if err != nil && f.branch(t) != f.local {
			t.Errorf("before git %d: %v, but the branch moved", at, err)
		}
		// Moved with the work tree on the branch, or the branch was left after the move.
		if err == nil && (f.branch(t) != f.remote || !there(filepath.Join(f.work, "added.txt"))) {
			t.Errorf("before git %d: moved, on %s, feat/x at %s", at, on, f.branch(t))
		}
		if there(filepath.Join(f.work, ".git", "HEAD.lock")) {
			t.Errorf("before git %d: HEAD.lock is left", at)
		}
	}
}

// A lock on HEAD, another git's or one left behind, stops the fast-forward, is named, and
// stays.
func TestFastForwardHeadLocked(t *testing.T) {
	t.Parallel()
	f := newFF(t)
	gitIn(t, f.work, "switch", "-q", "feat/x")
	r := f.req(t)
	lock := filepath.Join(f.work, ".git", "HEAD.lock")
	writeFile(t, lock, "")
	err := f.repo.FastForward(context.Background(), r)
	if reason(err) != outbox.FFInProgress || !strings.Contains(err.Error(), "HEAD.lock") {
		t.Fatalf("err = %v", err)
	}
	if !there(lock) || f.branch(t) != f.local || there(filepath.Join(f.work, "added.txt")) {
		t.Error("something changed")
	}
}

// git stopped for the time it takes leaves no lock, and what it had written is named.
func TestFastForwardMergeTimesOut(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := newFF(t)
	gitIn(t, f.work, "switch", "-q", "feat/x")
	other := filepath.Join(f.root, "other")
	writeFile(t, filepath.Join(other, "z.slow"), "z\n")
	gitIn(t, other, "add", ".")
	f.remote = commit(t, other, "more")
	gitIn(t, other, "push", "-q", "origin", "feat/x")
	global := filepath.Join(f.root, "gitconfig")
	writeFile(t, global, "[filter \"slow\"]\n\tsmudge = sleep 60\n\trequired = true\n")
	writeFile(t, filepath.Join(f.work, ".git", "info", "attributes"), "*.slow filter=slow\n")
	r, err := Open(ctx, mapEnv(t, map[string]string{"GIT_CONFIG_GLOBAL": global, "PATH": os.Getenv("PATH")}), f.work)
	if err != nil {
		t.Fatal(err)
	}
	r.moveTimeout = 2 * time.Second
	f.repo = r
	err = r.FastForward(ctx, f.req(t))
	if reason(err) != outbox.FFHalfMoved || !strings.Contains(err.Error(), "added.txt") {
		t.Errorf("err = %v", err)
	}
	for _, l := range []string{"index.lock", "HEAD.lock", "refs/heads/feat/x.lock"} {
		if there(filepath.Join(f.work, ".git", filepath.FromSlash(l))) {
			t.Errorf("%s is left", l)
		}
	}
	if f.branch(t) != f.local {
		t.Error("the branch moved")
	}
}

// A move is not begun with too little of the caller's time left to end it.
func TestFastForwardNotBegunLate(t *testing.T) {
	t.Parallel()
	f := newFF(t)
	gitIn(t, f.work, "switch", "-q", "feat/x")
	r := f.req(t)
	ctx, cancel := context.WithTimeout(context.Background(), ffLocalTimeout-time.Second)
	defer cancel()
	merged := false
	f.repo.beforeGit = func(args []string) { merged = merged || slices.Contains(args, "merge") }
	if err := f.repo.FastForward(ctx, r); reason(err) != outbox.FFFailed || merged || f.branch(t) != f.local {
		t.Errorf("err = %v, merged %v", err, merged)
	}
}

// The gits of a fetch have the user's settings, with what they include from outside the
// repository, and nothing of a file in it that they include.
func TestFetchUsesTheUsersSettingsOnly(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := newFF(t)
	mark := filepath.Join(f.root, "ran")
	asked := func(name string) string { return filepath.Join(f.root, "asked-"+name) }
	helper := func(name string) string { return "[credential]\n\thelper = \"!echo >'" + asked(name) + "' #\"\n" }
	inside := filepath.Join(f.work, "dot.cfg")
	hook := "[hook \"x\"]\n\tevent = reference-transaction\n\tcommand = \"echo hook >>'" + mark + "' #\"\n"
	writeFile(t, inside, helper("inside")+"[core]\n\talternateRefsCommand = \"echo refs >>'"+mark+"' #\"\n")
	writeFile(t, filepath.Join(f.root, "plain.cfg"), helper("plain"))
	writeFile(t, filepath.Join(f.root, "cond.cfg"), helper("cond"))
	writeFile(t, filepath.Join(f.root, "never.cfg"), helper("never"))
	global := filepath.Join(f.root, "gitconfig")
	writeFile(t, global, helper("own")+"[include]\n\tpath = plain.cfg\n\tpath = "+inside+
		"\n[includeIf \"gitdir:"+f.work+"/\"]\n\tpath = cond.cfg\n[includeIf \"gitdir:/nowhere/\"]\n\tpath = never.cfg\n")
	r, err := Open(ctx, mapEnv(t, map[string]string{"GIT_CONFIG_GLOBAL": global, "PATH": os.Getenv("PATH")}), f.work)
	if err != nil {
		t.Fatal(err)
	}
	run, done, err := r.newFFRun()
	if err != nil {
		t.Fatal(err)
	}
	if err := run.prepare(ctx, ffURL, ffAllowed, nil); err != nil {
		t.Fatal(err)
	}
	user := filepath.Join(run.root, "user-config")
	if fi, err := os.Stat(user); err != nil || fi.Mode().Perm() != 0o600 {
		t.Errorf("the settings written: %v %v", fi, err)
	}
	_, _ = run.git(ctx, ffLocalTimeout, run.tmp, "", false, strings.NewReader("protocol=https\nhost=example.com\n\n"), "credential", "fill")
	for name, want := range map[string]bool{"own": true, "plain": true, "cond": true, "inside": false, "never": false} {
		if there(asked(name)) != want {
			t.Errorf("the credential helper %q ran: %v", name, !want)
		}
	}
	done()
	if there(user) {
		t.Error("the settings written are left")
	}

	f.repo = r
	req := f.req(t)
	r.beforeGit = func(args []string) {
		if slices.Contains(args, "fetch") {
			b, _ := os.ReadFile(inside)
			writeFile(t, inside, string(b)+hook)
		}
	}
	_ = r.FastForward(ctx, req) // it may stop: the settings changed
	if b, err := os.ReadFile(mark); err == nil {
		t.Errorf("a command of the repository's ran: %s", b)
	}
}

// A file in another linked worktree that the user's settings include is the repository's.
func TestSettingsOfAnotherWorktreeAreTheRepositorys(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := newFF(t)
	wt := filepath.Join(f.root, "wt")
	gitIn(t, f.work, "worktree", "add", "-q", wt, "feat/x")
	inside := filepath.Join(wt, "dot.cfg")
	writeFile(t, inside, "[filter \"x\"]\n\tclean = cat\n")
	global := filepath.Join(f.root, "gitconfig")
	writeFile(t, global, "[include]\n\tpath = "+inside+"\n")
	r, err := Open(ctx, mapEnv(t, map[string]string{"GIT_CONFIG_GLOBAL": global}), f.work)
	if err != nil {
		t.Fatal(err)
	}
	s, err := r.readSettings(ctx, r.common, "")
	if err != nil || s.repoStop() != "filter.x.clean" {
		t.Errorf("repoStop = %q, %v", s.repoStop(), err)
	}
	runs, err := r.FastForwardRuns(ctx, outbox.FFWorktree{})
	if err != nil || !slices.ContainsFunc(runs, func(x outbox.PushRun) bool { return x.Name == "filter.x.clean" && x.InRepo }) {
		t.Errorf("runs = %+v, %v", runs, err)
	}
}

// A hook of the configuration (hook.<name>.command, git 2.54) written meanwhile does not
// run when yugao writes refs.
func TestAttackConfiguredHooksWrittenMeanwhile(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	hooks := func(mark string) string {
		return "[hook \"x\"]\n\tevent = reference-transaction\n\tcommand = \"echo ran >>'" + mark + "' #\"\n"
	}
	add := func(t *testing.T, f *ffFixture, mark string) {
		p := filepath.Join(f.work, ".git", "config")
		b, err := os.ReadFile(p)
		if err != nil {
			t.Fatal(err)
		}
		writeFile(t, p, string(b)+hooks(mark))
	}
	probe := newFF(t)
	add(t, probe, filepath.Join(probe.root, "ran"))
	gitIn(t, probe.work, "update-ref", "refs/heads/probe", probe.local)
	if !there(filepath.Join(probe.root, "ran")) {
		t.Skip("this git runs no hook of the configuration: nothing to check")
	}
	for at := 0; ; at++ {
		f := newFF(t)
		mark, seen := filepath.Join(f.root, "ran"), 0
		f.repo.beforeGit = func([]string) {
			if seen == at {
				add(t, f, mark)
			}
			seen++
		}
		_ = f.repo.FastForward(ctx, f.req(t))
		_ = f.repo.KeepPRRefs(ctx, 1, []string{f.local})
		_ = f.repo.KeepPRRefs(ctx, 1, nil)
		if there(mark) {
			t.Errorf("written before git %d: the hook ran", at)
		}
		if seen <= at {
			return
		}
	}
}
