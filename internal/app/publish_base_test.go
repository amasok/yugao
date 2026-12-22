package app

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/domain/outbox"
	"github.com/amasok/yugao/internal/i18n"
)

// The base an approval to publish binds is checked against GitHub (ADR 0100): it is
// GitHub's base, one of its ancestors, or a commit GitHub has. The screen says it before
// the approval; the sender holds the push when it is found after.

// localBaseAhead moves the local base (main and origin/main) to a commit GitHub has not.
func localBaseAhead(f *pubFix) string {
	x := f.git.commit("main", "not on GitHub")
	f.git.setTracking("origin/main", x)
	return x
}

// githubAhead moves GitHub's base to a commit on the base; fetched: the repository has it.
func githubAhead(f *pubFix, fetched bool) string {
	base, _ := f.remote.remoteOID("main")
	gh := f.git.commit("main", "merged on GitHub")
	f.git.setBranch("main", base)
	if !fetched {
		f.git.mu.Lock()
		delete(f.git.commits, gh)
		f.git.mu.Unlock()
	}
	f.remote.setBranch("main", gh)
	f.remote.addCommit(gh)
	return base
}

func TestPrepareRefusesBaseOffGitHub(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	for _, tc := range []struct {
		name string
		set  func(f *pubFix)
	}{
		{"local base ahead of GitHub's", func(f *pubFix) { localBaseAhead(f) }},
		{"local base beside GitHub's", func(f *pubFix) {
			githubAhead(f, true)
			localBaseAhead(f)
		}},
		{"local base ahead, GitHub's not fetched", func(f *pubFix) {
			githubAhead(f, false)
			localBaseAhead(f)
		}},
		{"local base ahead, no base on GitHub", func(f *pubFix) {
			localBaseAhead(f)
			f.remote.setBranch("main", "")
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			f := newPubFix(t)
			tc.set(f)
			_, err := f.publish.Prepare(ctx, pubUser, f.change, false)
			if !errors.Is(err, ErrBaseNotOnGitHub) {
				t.Fatalf("prepare = %v, want ErrBaseNotOnGitHub", err)
			}
			// The words say what to do.
			if msg := i18n.Message(i18n.Ja, err); !strings.Contains(msg, "git fetch") {
				t.Errorf("message = %q", msg)
			}
		})
	}
}

// The base as GitHub has it, or behind GitHub's (fetched or not), publishes as before.
func TestPublishBaseOnGitHub(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name  string
		set   func(f *pubFix)
		calls int // CommitExists
	}{
		{"GitHub's base", func(*pubFix) {}, 0},
		{"behind GitHub's, fetched", func(f *pubFix) { githubAhead(f, true) }, 0},
		{"behind GitHub's, not fetched", func(f *pubFix) { githubAhead(f, false) }, 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			f := newPubFix(t)
			tc.set(f)
			f.approve(t)
			if r := f.send(t); r.Sent != 2 || r.Stopped != "" {
				t.Errorf("send = %+v", r)
			}
			if !f.remotePushed("feat/x") {
				t.Error("not pushed")
			}
			f.remote.mu.Lock()
			n := f.remote.calls["CommitExists"]
			f.remote.mu.Unlock()
			if n != tc.calls {
				t.Errorf("CommitExists asked %d times, want %d", n, tc.calls)
			}
		})
	}
}

// GitHub not read on the screen: it does not open.
func TestPrepareGitHubBaseNotRead(t *testing.T) {
	t.Parallel()
	f := newPubFix(t)
	githubAhead(f, false)
	f.remote.commitErr = outbox.ErrOffline
	if _, err := f.publish.Prepare(context.Background(), pubUser, f.change, false); !errors.Is(err, outbox.ErrOffline) {
		t.Errorf("prepare = %v", err)
	}
}

// An approval of a base GitHub has not (the screen opened before the base moved, the
// values approved as they are now): the push is held, nothing sent.
func TestSendHoldsPushOffGitHubBase(t *testing.T) {
	t.Parallel()
	f := newPubFix(t)
	in := pubApproveInput(f.prepare(t))
	in.BaseOID = localBaseAhead(f)
	if _, err := f.publish.Approve(context.Background(), pubUser, in); err != nil {
		t.Fatal(err)
	}
	r := f.send(t)
	if r.Sent != 0 || !strings.Contains(r.Stopped, i18n.Message(i18n.Default(), ErrBaseNotOnGitHub)) {
		t.Errorf("send = %+v", r)
	}
	if got := f.states(t); got != "held,pending" {
		t.Errorf("ops = %s", got)
	}
	if f.remote.writes() != 0 {
		t.Error("something was sent")
	}
}

// gh switched after the approval, to an account that does not see the base on GitHub: the
// push is held for the account, not for the base, which is not even asked (#239).
func TestSendTellsTheAccountBeforeTheBase(t *testing.T) {
	t.Parallel()
	f := newPubFix(t)
	in := pubApproveInput(f.prepare(t))
	in.BaseOID = localBaseAhead(f)
	if _, err := f.publish.Approve(context.Background(), pubUser, in); err != nil {
		t.Fatal(err)
	}
	f.remote.setViewer("U_other", "other")
	asked := f.remote.calls["CommitExists"]
	r := f.send(t)
	if r.Sent != 0 || r.Stopped != viewerChanged("me", "other") {
		t.Errorf("send = %+v", r)
	}
	if got := f.states(t); got != "held,pending" {
		t.Errorf("ops = %s", got)
	}
	if n := f.remote.calls["CommitExists"]; n != asked || f.remote.writes() != 0 {
		t.Errorf("GitHub was asked for the base (%d, was %d) or written to", n, asked)
	}
}

// GitHub not read when sending (offline): the push is not sent and stays pending, and
// goes once GitHub answers.
func TestSendGitHubBaseNotRead(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name string
		set  func(f *pubFix, err error)
	}{
		{"the branch", func(f *pubFix, err error) { f.remote.setBranchErr("main", err) }},
		{"the commit", func(f *pubFix, err error) {
			f.remote.mu.Lock()
			f.remote.commitErr = err
			f.remote.mu.Unlock()
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			f := newPubFix(t)
			githubAhead(f, false)
			f.approve(t)
			tc.set(f, outbox.ErrOffline)
			if r := f.send(t); r.Sent != 0 {
				t.Errorf("send = %+v", r)
			}
			if got := f.states(t); got != "pending,pending" {
				t.Errorf("ops = %s", got)
			}
			if f.remote.writes() != 0 {
				t.Error("something was sent")
			}
			tc.set(f, nil)
			if r := f.send(t); r.Sent != 2 {
				t.Errorf("send again = %+v", r)
			}
		})
	}
}
