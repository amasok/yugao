package wire

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/approvalkey"
	"github.com/amasok/yugao/internal/xdg"
)

// An approval that was done is not sent again when its states are written back to pending
// in the store (a sandboxed agent can write it): no second push, no second create.
func TestAttackReplayOfDoneApproval(t *testing.T) {
	t.Parallel()
	f := newPubFixture(t)
	f.approve(t)
	if r := f.send(t); r.PRNumber != 1 {
		t.Fatalf("send = %+v", r)
	}
	// The branch is deleted at the remote and the pull request closed: replaying would
	// push and create again.
	f.repo.Git("--git-dir", f.bare, "update-ref", "-d", "refs/heads/feat/x")
	f.pulls.SetState(1, "CLOSED")
	if _, err := f.rawDB(t).ExecContext(ctx, `UPDATE outbox SET state = 'pending', verify = 0, attempts = 0`); err != nil {
		t.Fatal(err)
	}
	f.send(t)
	if _, ok := f.remoteOID("feat/x"); ok {
		t.Error("the branch was pushed again")
	}
	if creates(f) != 1 {
		t.Errorf("creates = %d", creates(f))
	}
	// Only the push written back.
	if _, err := f.rawDB(t).ExecContext(ctx, `UPDATE outbox SET state = 'pending' WHERE kind = 'push_branch'`); err != nil {
		t.Fatal(err)
	}
	f.send(t)
	if _, ok := f.remoteOID("feat/x"); ok {
		t.Error("the branch was pushed again (only the push written back)")
	}
}

// A discarded approval, then a new one: the old one stays unsent whatever is written, and
// the new one is sent once.
func TestAttackDiscardedThenNewApproval(t *testing.T) {
	t.Parallel()
	f := newPubFixture(t)
	f.approve(t)
	f.pulls.SetViewer("U_other", "other")
	f.send(t)
	f.pulls.SetViewer("U_me", "me")
	if err := f.s.Publish.Discard(ctx, user, f.change); err != nil {
		t.Fatal(err)
	}
	f.approve(t)
	// The old approval's rows are put back to pending too.
	if _, err := f.rawDB(t).ExecContext(ctx, `UPDATE outbox SET state = 'pending' WHERE state = 'discarded'`); err != nil {
		t.Fatal(err)
	}
	f.send(t)
	if creates(f) != 1 || len(f.pulls.List()) != 1 {
		t.Errorf("creates %d, pulls %d", creates(f), len(f.pulls.List()))
	}
}

// The list of revoked approvals is as strict as the key: a link in its place stops sending
// (nothing is sent on a list that cannot be read).
func TestAttackRevokedFileUnreadable(t *testing.T) {
	t.Parallel()
	for _, kind := range []string{"link", "wide", "folder"} {
		t.Run(kind, func(t *testing.T) {
			setVar(t, "XDG_CONFIG_HOME", t.TempDir())
			f := newPubFixture(t)
			f.approve(t)
			p := filepath.Join(xdg.ConfigDir(tenv(t)), approvalkey.RevokedFile)
			switch kind {
			case "link":
				target := filepath.Join(t.TempDir(), "empty")
				os.WriteFile(target, nil, 0o600)
				if err := os.Symlink(target, p); err != nil {
					t.Fatal(err)
				}
			case "wide":
				os.WriteFile(p, nil, 0o644)
				os.Chmod(p, 0o644)
			case "folder":
				os.Mkdir(p, 0o700)
			}
			r, _ := f.s.Publish.Send(ctx)
			f.noSend(t)
			if r.Sent != 0 {
				t.Errorf("send = %+v", r)
			}
		})
	}
}

// The revoked list holds only ids, once per line: it is private to the user.
func TestAttackRevokedFileContent(t *testing.T) {
	t.Parallel()
	setVar(t, "XDG_CONFIG_HOME", t.TempDir())
	f := newPubFixture(t)
	f.approve(t)
	f.send(t)
	b, err := os.ReadFile(filepath.Join(xdg.ConfigDir(tenv(t)), approvalkey.RevokedFile))
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(string(b)), "\n")
	if len(lines) != 1 || !strings.HasPrefix(lines[0], "apv_") {
		t.Errorf("revoked = %q", b)
	}
	fi, _ := os.Stat(filepath.Join(xdg.ConfigDir(tenv(t)), approvalkey.RevokedFile))
	if fi.Mode().Perm() != 0o600 {
		t.Errorf("mode = %v", fi.Mode())
	}
}

// Opening the confirmation screen reads no setting of the repository: a setting that
// rewrites the remote's URL (and would run a command, were the remote reached by ssh) is
// in the screen's list, and does not change where ls-remote goes.
func TestAttackLsRemoteIgnoresRepositorySettings(t *testing.T) {
	t.Parallel()
	f := newPubFixture(t)
	// The branch is at the remote; an insteadOf in the repository would send ls-remote
	// to a place where it is not.
	f.repo.Git("push", "-q", f.bare, "feat/x")
	f.repo.Git("config", "url./nonexistent/.insteadOf", filepath.Dir(f.bare)+"/")
	p, err := f.s.Publish.Prepare(ctx, user, f.change, false)
	if err != nil {
		t.Fatal(err)
	}
	if !p.RemoteHas {
		t.Error("ls-remote read the repository's settings")
	}
	found := false
	for _, r := range p.PushRuns {
		found = found || strings.Contains(r.Name, "insteadof")
	}
	if !found {
		t.Error("the setting is not on the screen")
	}
}
