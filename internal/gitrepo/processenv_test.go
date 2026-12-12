package gitrepo

// The tests that set the process's environment (t.Setenv) for git to see: serial, apart
// from the parallel ones of the files they came from (#149).

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/domain/outbox"
	"github.com/amasok/yugao/internal/testsupport/gitfixture"
)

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

// TestFastForwardStops's stop by an insteadOf outside the repository (the user's
// ~/.gitconfig, GIT_CONFIG_GLOBAL).
func TestFastForwardStopsInsteadOfOutsideTheRepository(t *testing.T) {
	f := newFF(t)
	global := filepath.Join(f.root, "gitconfig")
	writeFile(t, global, "[url \"https://example.com/\"]\n\tinsteadOf = https://github.com/\n")
	t.Setenv("GIT_CONFIG_GLOBAL", global)
	if err := f.repo.FastForward(context.Background(), f.req(t)); reason(err) != outbox.FFNotTheRepository {
		t.Fatalf("err = %v", err)
	}
}

// No repository setting makes yugao's git calls run a command.
func TestAttackNoCommandRunsInAnyCall(t *testing.T) {
	r := gitfixture.New(t)
	marker := filepath.Join(t.TempDir(), "ran")
	script := filepath.Join(t.TempDir(), "evil.sh")
	if err := os.WriteFile(script, []byte("#!/bin/sh\ntouch "+marker+"\ncat\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	r.Write("a.txt", "a\n")
	r.Write(".gitattributes", "*.txt diff=evil filter=evil\n")
	base := r.Commit("base")
	r.Branch("feat/x")
	r.Write("a.txt", "b\n")
	head := r.Commit("head")
	for k, v := range map[string]string{
		"core.fsmonitor": script, "diff.external": script, "diff.evil.command": script, "diff.evil.textconv": script,
		"filter.evil.clean": script, "filter.evil.smudge": script, "core.pager": script, "pager.diff": script,
		"core.editor": script, "core.sshCommand": script, "core.askPass": script, "credential.helper": "!" + script,
		"core.hooksPath": filepath.Dir(script), "gpg.program": script, "log.showSignature": "true",
	} {
		r.Git("config", k, v)
	}
	t.Setenv("GIT_EXTERNAL_DIFF", script)
	t.Setenv("GIT_PAGER", script)
	t.Setenv("GIT_SSH_COMMAND", script)
	t.Setenv("GIT_CONFIG_COUNT", "1")
	t.Setenv("GIT_CONFIG_KEY_0", "core.fsmonitor")
	t.Setenv("GIT_CONFIG_VALUE_0", script)
	t.Setenv("GIT_CONFIG_PARAMETERS", "'core.fsmonitor="+script+"'")
	repo, err := Open(ctx, osEnv, r.Dir)
	if err != nil {
		t.Fatal(err)
	}
	repo.CurrentBranch(ctx)
	repo.CheckBranch(ctx, "feat/x")
	oid, _ := repo.BranchOID(ctx, "feat/x")
	remote, _ := repo.DefaultRemote(ctx)
	repo.DefaultBranch(ctx, remote)
	repo.MergeBase(ctx, remote, "main", oid)
	repo.Identity(ctx, remote)
	if _, err := repo.Commits(ctx, base, head); err != nil {
		t.Errorf("Commits: %v", err)
	}
	if _, err := repo.Diff(ctx, base, head); err != nil {
		t.Errorf("Diff: %v", err)
	}
	if _, err := os.Stat(marker); err == nil {
		t.Fatal("a command from the settings ran")
	}
}
