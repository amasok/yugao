package app

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/domain/outbox"
	"github.com/amasok/yugao/internal/github"
	"github.com/amasok/yugao/internal/i18n"
)

// GitHub's answers that are not "no": the screen does not open, and the error is the
// real one, not ErrBaseNotOnGitHub (which would say the base is wrong when it is unread).
func TestPrepareBaseAttackGitHubErrors(t *testing.T) {
	t.Parallel()
	notFound := &github.APIError{Status: http.StatusOK, Message: "gone", Type: "NOT_FOUND", Refused: true}
	for _, tc := range []struct {
		name string
		set  func(f *pubFix, err error)
		err  error
	}{
		{"commit NOT_FOUND", func(f *pubFix, err error) { githubAhead(f, false); f.remote.commitErr = err }, notFound},
		{"commit 502", func(f *pubFix, err error) { githubAhead(f, false); f.remote.commitErr = err }, &github.APIError{Status: 502, Message: "bad gateway"}},
		{"branch read", func(f *pubFix, err error) { f.remote.setBranchErr("main", err) }, outbox.ErrOffline},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			f := newPubFix(t)
			tc.set(f, tc.err)
			_, err := f.publish.Prepare(context.Background(), pubUser, f.change, false)
			if err == nil || errors.Is(err, ErrBaseNotOnGitHub) || !errors.Is(err, tc.err) {
				t.Fatalf("prepare = %v, want %v", err, tc.err)
			}
		})
	}
}

// GitHub has no base branch (deleted, renamed): the base commit decides. One GitHub has
// opens; one it has not is refused.
func TestPrepareBaseAttackNoBaseBranchOnGitHub(t *testing.T) {
	t.Parallel()
	f := newPubFix(t)
	f.remote.setBranch("main", "")
	if _, err := f.publish.Prepare(context.Background(), pubUser, f.change, false); err != nil {
		t.Fatalf("prepare (GitHub has the commit) = %v", err)
	}
	f.remote.mu.Lock()
	f.remote.commits = nil
	f.remote.mu.Unlock()
	if _, err := f.publish.Prepare(context.Background(), pubUser, f.change, false); !errors.Is(err, ErrBaseNotOnGitHub) {
		t.Fatalf("prepare (GitHub has no commit) = %v", err)
	}
}

// GitHub's base is a commit unrelated to the local base (force-pushed away), and the old
// base is still a commit GitHub has: allowed. When GitHub has dropped it too: held at send.
func TestSendBaseAttackGitHubMovedAway(t *testing.T) {
	t.Parallel()
	f := newPubFix(t)
	f.approve(t)
	f.remote.setBranch("main", strings.Repeat("9", 40)) // not in the repository
	// GitHub still has the old base commit: sent.
	if r := f.send(t); r.Sent != 2 {
		t.Fatalf("send (base still on GitHub) = %+v", r)
	}

	g := newPubFix(t)
	g.approve(t)
	g.remote.setBranch("main", strings.Repeat("9", 40))
	g.remote.mu.Lock()
	g.remote.commits = nil
	g.remote.mu.Unlock()
	r := g.send(t)
	if r.Sent != 0 || !strings.Contains(r.Stopped, i18n.Message(i18n.Default(), ErrBaseNotOnGitHub)) {
		t.Fatalf("send (base gone from GitHub) = %+v", r)
	}
	if got := g.states(t); got != "held,pending" {
		t.Errorf("ops = %s", got)
	}
	if g.remote.writes() != 0 {
		t.Error("something was sent")
	}
}

// Held for the base, then GitHub gets the base (merged): the screen opens again, is approved
// again, and the push goes.
func TestSendBaseAttackHeldThenApprovedAgain(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := newPubFix(t)
	in := pubApproveInput(f.prepare(t))
	in.BaseOID = localBaseAhead(f)
	if _, err := f.publish.Approve(ctx, pubUser, in); err != nil {
		t.Fatal(err)
	}
	if r := f.send(t); r.Sent != 0 {
		t.Fatalf("send = %+v", r)
	}
	if _, err := f.publish.Prepare(ctx, pubUser, f.change, true); !errors.Is(err, ErrBaseNotOnGitHub) {
		t.Fatalf("prepare while the base is off GitHub = %v", err)
	}
	// GitHub gets the commit (merged there).
	f.remote.addCommit(in.BaseOID)
	f.remote.setBranch("main", in.BaseOID)
	p, err := f.publish.Prepare(ctx, pubUser, f.change, true)
	if err != nil {
		t.Fatalf("prepare again = %v", err)
	}
	if _, err := f.publish.Approve(ctx, pubUser, pubApproveInput(p)); err != nil {
		t.Fatal(err)
	}
	if r := f.send(t); r.Sent != 2 {
		t.Fatalf("send again = %+v", r)
	}
	if !f.remotePushed("feat/x") {
		t.Error("not pushed")
	}
}

// The create is not checked against GitHub's base (only the push sends objects): with the
// push done, GitHub's base unreadable does not stop the create from being tried again.
func TestSendBaseAttackCreateNotChecked(t *testing.T) {
	t.Parallel()
	f := newPubFix(t)
	f.approve(t)
	f.createNotMade()
	if r := f.send(t); r.Sent != 1 {
		t.Fatalf("first send = %+v", r)
	}
	f.remote.setBranchErr("main", outbox.ErrOffline)
	f.remote.mu.Lock()
	f.remote.commitErr = outbox.ErrOffline
	before := f.remote.calls["CommitExists"]
	f.remote.mu.Unlock()
	f.clock.add(5 * time.Minute)
	r, err := f.publish.Send(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	f.remote.mu.Lock()
	after := f.remote.calls["CommitExists"]
	f.remote.mu.Unlock()
	if after != before {
		t.Errorf("CommitExists asked %d more times for a create", after-before)
	}
	if strings.Contains(r.Stopped, "main") {
		t.Errorf("send = %+v", r)
	}
}
