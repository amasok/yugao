package gitrepo

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/domain/outbox"
	"github.com/amasok/yugao/internal/testsupport/gitfixture"
)

const ffURL = "https://github.com/octo/hello.git"

var ffAllowed = []string{ffURL, "git@github.com:octo/hello.git"}

// ffFixture is a local repository work (main checked out, feat/x at local), GitHub's
// repository (a bare one, which ffURL leads to) whose feat/x is at remote, one commit
// ahead adding added.txt.
type ffFixture struct {
	root, work, gh string
	local, remote  string
	repo           *Repo
}

func newFF(t *testing.T) *ffFixture {
	t.Helper()
	isolate(t)
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	f := &ffFixture{root: root, work: filepath.Join(root, "work"), gh: filepath.Join(root, "gh.git")}
	other := filepath.Join(root, "other")
	// The same state for every test: built once and copied (Issue #149). The clone's
	// origin (and its reflogs) name the build's folder, and are rewritten for the copy.
	meta, copied := gitfixture.PreparedDir(t, "gitrepo.newFF", root, []string{"other/.git/config", "other/.git/logs/"}, func() string {
		gitIn(t, root, "init", "-q", f.work)
		gitIn(t, root, "init", "-q", "--bare", f.gh)
		writeFile(t, filepath.Join(f.work, "a.txt"), "a\n")
		gitIn(t, f.work, "add", "a.txt")
		commit(t, f.work, "first")
		gitIn(t, f.work, "branch", "feat/x")
		local := gitIn(t, f.work, "rev-parse", "feat/x")
		gitIn(t, f.work, "push", "-q", f.gh, "feat/x")
		gitIn(t, root, "clone", "-q", "-b", "feat/x", f.gh, other)
		writeFile(t, filepath.Join(other, "added.txt"), "suggested\n")
		gitIn(t, other, "add", "added.txt")
		remote := commit(t, other, "Apply suggestions from code review")
		gitIn(t, other, "push", "-q", "origin", "feat/x")
		return local + " " + remote
	})
	if copied {
		gitIn(t, f.work, "update-index", "-q", "--refresh")
		gitIn(t, other, "update-index", "-q", "--refresh")
	}
	if _, err := fmt.Sscan(meta, &f.local, &f.remote); err != nil {
		t.Fatal(err)
	}
	// For this repository only, so that tests running at once each have their own (#149).
	RedirectRepoForTests(t, f.work, ffURL, f.gh)
	f.repo, err = Open(context.Background(), osEnv, f.work)
	if err != nil {
		t.Fatal(err)
	}
	return f
}

func writeFile(t *testing.T, p, s string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(s), 0o644); err != nil {
		t.Fatal(err)
	}
}

// req is the request the screen would make now.
func (f *ffFixture) req(t *testing.T) outbox.FFRequest {
	t.Helper()
	ctx := context.Background()
	found, err := f.repo.BranchWorktree(ctx, "feat/x")
	wt := found
	if err != nil {
		wt = outbox.FFWorktree{}
	}
	runs, err := f.repo.FastForwardRuns(ctx, wt)
	if err != nil {
		t.Fatal(err)
	}
	return outbox.FFRequest{ChangeID: "ch_1", Branch: "feat/x", URL: ffURL, Allowed: ffAllowed,
		RemoteOID: f.remote, LocalOID: f.local, Runs: runs, CheckedOut: found.CheckedOut, Worktree: found.Path}
}

func reason(err error) outbox.FFReason {
	var s *outbox.FFStop
	if errors.As(err, &s) {
		return s.Reason
	}
	return ""
}

func (f *ffFixture) branch(t *testing.T) string {
	t.Helper()
	return gitIn(t, f.work, "rev-parse", "refs/heads/feat/x")
}

func (f *ffFixture) noIncoming(t *testing.T) {
	t.Helper()
	if out := gitIn(t, f.work, "for-each-ref", IncomingRefs); out != "" {
		t.Errorf("incoming refs left: %s", out)
	}
}

func TestFastForwardNotCheckedOut(t *testing.T) {
	t.Parallel()
	f := newFF(t)
	if err := f.repo.FastForward(context.Background(), f.req(t)); err != nil {
		t.Fatal(err)
	}
	if got := f.branch(t); got != f.remote {
		t.Errorf("feat/x = %s, want %s", got, f.remote)
	}
	if _, err := os.Stat(filepath.Join(f.work, "added.txt")); err == nil {
		t.Error("the main work tree (on main) was changed")
	}
	f.noIncoming(t)
}

func TestFastForwardMainWorktree(t *testing.T) {
	t.Parallel()
	f := newFF(t)
	gitIn(t, f.work, "switch", "-q", "feat/x")
	if err := f.repo.FastForward(context.Background(), f.req(t)); err != nil {
		t.Fatal(err)
	}
	if got := gitIn(t, f.work, "rev-parse", "HEAD"); got != f.remote {
		t.Errorf("HEAD = %s", got)
	}
	if b, err := os.ReadFile(filepath.Join(f.work, "added.txt")); err != nil || string(b) != "suggested\n" {
		t.Errorf("added.txt = %q, %v", b, err)
	}
	if st := gitIn(t, f.work, "status", "--porcelain"); st != "" {
		t.Errorf("status = %q", st)
	}
	f.noIncoming(t)
}

func TestFastForwardLinkedWorktree(t *testing.T) {
	t.Parallel()
	f := newFF(t)
	wt := filepath.Join(f.root, "wt")
	gitIn(t, f.work, "worktree", "add", "-q", wt, "feat/x")
	got, err := f.repo.BranchWorktree(context.Background(), "feat/x")
	if err != nil || !got.CheckedOut || got.Path != wt || got.Main {
		t.Fatalf("BranchWorktree = %+v, %v", got, err)
	}
	if err := f.repo.FastForward(context.Background(), f.req(t)); err != nil {
		t.Fatal(err)
	}
	if b, err := os.ReadFile(filepath.Join(wt, "added.txt")); err != nil || string(b) != "suggested\n" {
		t.Errorf("added.txt = %q, %v", b, err)
	}
	if got := gitIn(t, wt, "rev-parse", "HEAD"); got != f.remote {
		t.Errorf("HEAD = %s", got)
	}
}

func TestFastForwardStops(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	t.Run("diverged", func(t *testing.T) {
		f := newFF(t)
		gitIn(t, f.work, "switch", "-q", "feat/x")
		f.local = commit(t, f.work, "local fix")
		if err := f.repo.FastForward(ctx, f.req(t)); reason(err) != outbox.FFDiverged {
			t.Fatalf("err = %v", err)
		}
		if f.branch(t) != f.local {
			t.Error("the branch moved")
		}
		f.noIncoming(t)
	})
	t.Run("dirty", func(t *testing.T) {
		f := newFF(t)
		gitIn(t, f.work, "switch", "-q", "feat/x")
		writeFile(t, filepath.Join(f.work, "a.txt"), "changed\n")
		wt, _ := f.repo.BranchWorktree(ctx, "feat/x")
		r := f.req(t)
		if err := f.repo.WorktreeState(ctx, wt, r.Runs); reason(err) != outbox.FFDirty {
			t.Errorf("WorktreeState = %v", err)
		}
		if err := f.repo.FastForward(ctx, r); reason(err) != outbox.FFDirty {
			t.Fatalf("err = %v", err)
		}
		if f.branch(t) != f.local {
			t.Error("the branch moved")
		}
	})
	t.Run("in progress", func(t *testing.T) {
		f := newFF(t)
		gitIn(t, f.work, "switch", "-q", "feat/x")
		writeFile(t, filepath.Join(f.work, ".git", "rebase-merge", "x"), "")
		if err := f.repo.FastForward(ctx, f.req(t)); reason(err) != outbox.FFInProgress {
			t.Fatalf("err = %v", err)
		}
	})
	t.Run("remote moved", func(t *testing.T) {
		f := newFF(t)
		r := f.req(t) // the screen showed f.remote
		other := filepath.Join(f.root, "other")
		commit(t, other, "more")
		gitIn(t, other, "push", "-q", "origin", "feat/x")
		if err := f.repo.FastForward(ctx, r); reason(err) != outbox.FFRemoteMoved {
			t.Fatalf("err = %v", err)
		}
		if f.branch(t) != f.local {
			t.Error("the branch moved")
		}
	})
	t.Run("local moved", func(t *testing.T) {
		f := newFF(t)
		gitIn(t, f.work, "switch", "-q", "feat/x")
		r := f.req(t)
		commit(t, f.work, "after the screen")
		if err := f.repo.FastForward(ctx, r); reason(err) != outbox.FFLocalMoved {
			t.Fatalf("err = %v", err)
		}
	})
	t.Run("settings changed", func(t *testing.T) {
		f := newFF(t)
		r := f.req(t)
		gitIn(t, f.work, "config", "core.sshCommand", "ssh -i other")
		if err := f.repo.FastForward(ctx, r); reason(err) != outbox.FFRunsChanged {
			t.Fatalf("err = %v", err)
		}
		if f.branch(t) != f.local {
			t.Error("the branch moved")
		}
	})
	// The stop by an insteadOf outside the repository sets the process's environment:
	// TestFastForwardStopsInsteadOfOutsideTheRepository (processenv_test.go).
}

// Within (the base after a merge, #258): the branch goes to the commit wanted, which GitHub's
// branch has gone past, and no further; to a commit GitHub's branch has not, it does not.
func TestFastForwardWithin(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	for _, open := range []bool{false, true} {
		f := newFF(t)
		if open {
			gitIn(t, f.work, "switch", "-q", "feat/x")
			hook := filepath.Join(f.work, ".git", "hooks", "post-merge")
			writeFile(t, hook, "#!/bin/sh\ntouch '"+filepath.Join(f.root, "hooked")+"'\n")
			if err := os.Chmod(hook, 0o755); err != nil {
				t.Fatal(err)
			}
		}
		other := filepath.Join(f.root, "other")
		past := commit(t, other, "after the merge")
		gitIn(t, other, "push", "-q", "origin", "feat/x")
		r := f.req(t)
		r.Within = true
		if err := f.repo.FastForward(ctx, r); err != nil {
			t.Fatalf("open=%v: %v", open, err)
		}
		if got := f.branch(t); got != f.remote || got == past {
			t.Errorf("open=%v: the branch is at %s, want the commit wanted", open, got)
		}
		if _, err := os.Stat(filepath.Join(f.root, "hooked")); err == nil {
			t.Error("the repository's hook ran")
		}
		if _, err := os.Stat(filepath.Join(f.work, "added.txt")); open != (err == nil) {
			t.Errorf("open=%v: added.txt: %v", open, err)
		}
		f.noIncoming(t)
	}

	f := newFF(t)
	elsewhere := commit(t, filepath.Join(f.root, "other"), "never pushed")
	for name, oid := range map[string]string{"never pushed": elsewhere, "none": strings.Repeat("d", 40)} {
		r := f.req(t)
		r.Within, r.RemoteOID = true, oid
		if err := f.repo.FastForward(ctx, r); reason(err) != outbox.FFRemoteMoved {
			t.Errorf("%s: %v", name, err)
		}
	}
	gitIn(t, f.work, "switch", "-q", "feat/x")
	writeFile(t, filepath.Join(f.work, "a.txt"), "changed\n")
	r := f.req(t)
	r.Within = true
	if err := f.repo.FastForward(ctx, r); reason(err) != outbox.FFDirty {
		t.Errorf("dirty: %v", err)
	}
	gitIn(t, f.work, "commit", "-qam", "here only")
	f.local = f.branch(t)
	r = f.req(t)
	r.Within = true
	if err := f.repo.FastForward(ctx, r); reason(err) != outbox.FFDiverged {
		t.Errorf("diverged: %v", err)
	}
	if f.branch(t) != f.local {
		t.Error("the branch moved")
	}
}

// The settings in the repository: one of one value is pinned and marked, one of many is
// not used, a filter stops the work tree.
func TestFastForwardRunsUses(t *testing.T) {
	t.Parallel()
	f := newFF(t)
	gitIn(t, f.work, "config", "core.sshCommand", "ssh -i ~/.ssh/work")
	gitIn(t, f.work, "config", "credential.helper", "store")
	gitIn(t, f.work, "config", "filter.x.smudge", "cat")
	runs := f.req(t).Runs
	uses := outbox.FFUses(runs)
	want := map[string]outbox.FFUse{"core.sshcommand": outbox.FFPinned, "credential.helper": outbox.FFUnused, "filter.x.smudge": outbox.FFStopsWorktree}
	for i, r := range runs {
		if w, ok := want[r.Name]; ok {
			if !r.InRepo || uses[i] != w {
				t.Errorf("%s: in repo %v, use %s, want %s", r.Name, r.InRepo, uses[i], w)
			}
			delete(want, r.Name)
		}
	}
	if len(want) != 0 {
		t.Errorf("not listed: %v", want)
	}
	if pins := outbox.FFPins(runs); len(pins) != 1 || pins[0] != "core.sshcommand=ssh -i ~/.ssh/work" {
		t.Errorf("pins = %q", pins)
	}
}

func TestCleanFastForward(t *testing.T) {
	t.Parallel()
	f := newFF(t)
	gitIn(t, f.work, "update-ref", IncomingRefs+"ch_old", f.local)
	if err := f.repo.CleanFastForward(context.Background()); err != nil {
		t.Fatal(err)
	}
	f.noIncoming(t)
}
