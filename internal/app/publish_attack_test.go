package app

import (
	"context"
	"strings"
	"testing"
	"time"
	"unicode"

	"github.com/amasok/yugao/internal/domain/outbox"
	"github.com/amasok/yugao/internal/domain/review"
)

// Attacks on sending what was approved, on the ports' fakes (wire's keep the ones through
// the real git, the send lock's file and a fake GitHub).

// createNotMade answers the first create as a 502 that did not make the pull request
// (ghsync: Unsure, nothing made).
func (f *pubFix) createNotMade() {
	f.makeOnce(func(outbox.Op) outbox.Report {
		return outbox.Report{Outcome: outbox.Unsure, Message: saidUnsure}
	})
}

// githubClock makes GitHub's time its own, moved by the test (not the computer's).
func (f *pubFix) githubClock() *fakeClock {
	gh := newClock(time.Date(2031, 5, 5, 12, 0, 0, 0, time.UTC))
	f.remote.clock = gh
	return gh
}

// A create whose answer is a 502 that did not make the pull request: the look finds
// nothing, but the minute since it was first sent (by GitHub's time, not this computer's)
// has not passed, so nothing is sent again. After the minute, one pull request is made, not
// two.
func TestAttackResendWaitsAMinuteOfGitHubTime(t *testing.T) {
	t.Parallel()
	f := newPubFix(t)
	gh := f.githubClock()
	f.approve(t)
	f.createNotMade()
	f.send(t)
	if n := f.remote.called("Create"); n != 1 {
		t.Fatalf("creates = %d", n)
	}
	// This computer's clock says much later: it does not count.
	f.clock.add(time.Hour)
	gh.add(59 * time.Second)
	r := f.send(t)
	if n := f.remote.called("Create"); n != 1 || r.PRNumber != 0 || !strings.Contains(r.Stopped, "確かめています") {
		t.Fatalf("within the minute: creates %d, %+v", n, r)
	}
	gh.add(2 * time.Second)
	if r := f.send(t); r.PRNumber != 1 {
		t.Fatalf("after the minute: %+v", r)
	}
	if f.remote.called("Create") != 2 || f.remote.pullCount() != 1 {
		t.Errorf("creates %d, pulls %d", f.remote.called("Create"), f.remote.pullCount())
	}
}

// The same for "もう一度" from failed: the wait since the first send is kept.
func TestAttackRetryFromFailedKeepsTheWait(t *testing.T) {
	t.Parallel()
	f := newPubFix(t)
	gh := f.githubClock()
	f.approve(t)
	f.createNotMade()
	f.send(t)
	// The looks fail until the create is failed.
	f.failLooks()
	for i := 0; i < outbox.MaxAttempts; i++ {
		f.send(t)
	}
	if ops := f.ops(t); ops[1].State != "failed" {
		t.Fatalf("ops = %+v", ops)
	}
	f.remote.setFind(nil)
	if err := f.publish.Retry(context.Background(), pubUser, f.change); err != nil {
		t.Fatal(err)
	}
	r := f.send(t)
	if n := f.remote.called("Create"); n != 1 || !strings.Contains(r.Stopped, "確かめています") {
		t.Fatalf("retry within the minute: creates %d, %+v", n, r)
	}
	gh.add(61 * time.Second)
	if r := f.send(t); r.PRNumber != 1 {
		t.Fatalf("after the minute: %+v", r)
	}
	if f.remote.pullCount() != 1 {
		t.Errorf("pulls = %d", f.remote.pullCount())
	}
}

// Two processes send at once while a create is in flight: the second finds the lock
// taken and sends nothing; one pull request.
func TestAttackConcurrentSendsOnePullRequest(t *testing.T) {
	t.Parallel()
	f := newPubFix(t)
	other := f.open(t)
	f.approve(t)
	inCreate := make(chan struct{})
	release := make(chan struct{})
	f.makeOnce(func(o outbox.Op) outbox.Report {
		close(inCreate)
		<-release
		n := f.remote.addPull(fakePull{head: o.Create.Head, base: o.Create.Base, marker: o.Marker, authorID: o.Viewer.ID, open: true})
		return outbox.Report{Outcome: outbox.Sent, Result: pullResult(n)}
	})
	done := make(chan struct{})
	go func() {
		defer close(done)
		f.send(t)
	}()
	select {
	case <-inCreate:
	case <-time.After(20 * time.Second):
		t.Fatal("the create was not reached")
	}
	for i := 0; i < 3; i++ {
		r, err := other.publish.Send(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		if !r.Busy || r.Sent != 0 {
			t.Errorf("the other send = %+v", r)
		}
	}
	close(release)
	<-done
	if f.remote.called("Create") != 1 || f.remote.pullCount() != 1 {
		t.Errorf("creates %d", f.remote.called("Create"))
	}
}

// What is approved but then changed is held, whatever changed: the base, the description.
func TestAttackHeldAfterOtherChanges(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name  string
		after func(t *testing.T, f *pubFix)
		want  string
	}{
		{"body", func(t *testing.T, f *pubFix) {
			b := "承認のあとで変えた本文"
			if _, err := f.review.UpdateDescription(context.Background(), pubMCP, "", f.change, nil, &b); err != nil {
				t.Fatal(err)
			}
		}, "本文"},
		{"title", func(t *testing.T, f *pubFix) {
			b := "承認のあとの題"
			if _, err := f.review.UpdateDescription(context.Background(), pubMCP, "", f.change, &b, nil); err != nil {
				t.Fatal(err)
			}
		}, "題"},
		{"base", func(t *testing.T, f *pubFix) {
			f.git.setTracking("origin/main", f.git.oid("feat/x"))
		}, ""},
		// What runs on push changed after the approval (a setting or a hook: gitrepo's
		// TestAttackPushRunsDigestChanges has each of them change the digest, #156).
		{"push runs", func(t *testing.T, f *pubFix) {
			f.git.mu.Lock()
			f.git.runs = append(f.git.runs, outbox.PushRun{Kind: outbox.RunConfig, Name: "credential.helper",
				Value: "!echo hi", Scope: "local", Origin: ".git/config", InRepo: true})
			f.git.mu.Unlock()
		}, "push のときに動くもの"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			f := newPubFix(t)
			f.approve(t)
			tc.after(t, f)
			r := f.send(t)
			if r.Sent != 0 || !strings.Contains(r.Stopped, "承認したあとに内容が変わりました") || !strings.Contains(r.Stopped, tc.want) {
				t.Errorf("send = %+v", r)
			}
			if got := f.states(t); got != "held,pending" {
				t.Errorf("ops = %s", got)
			}
			if f.remote.writes() != 0 {
				t.Error("something was sent")
			}
		})
	}
}

// What GitHub says (a refusal, a URL) is never read by a terminal as it is, even when the
// adapter let it through.
func TestAttackTerminalSafeFromGitHub(t *testing.T) {
	t.Parallel()
	bad := func(s string) bool {
		for _, r := range s {
			if unicode.IsControl(r) && r != '\n' || r == 0x1b || (r >= 0x202a && r <= 0x202e) || (r >= 0xe0000 && r <= 0xe007f) {
				return true
			}
		}
		return false
	}
	t.Run("refusal", func(t *testing.T) {
		t.Parallel()
		f := newPubFix(t)
		f.approve(t)
		f.makeOnce(func(outbox.Op) outbox.Report {
			return outbox.Report{Outcome: outbox.Refused, Message: "\x1b[2J\x1b]0;pwn\x07evil‮\U000e0041" + strings.Repeat("x", 500)}
		})
		r := f.send(t)
		// How long it may be is the adapter's clip and Apply's (wire's test, and
		// TestAttackPublishRefusalMessageIsClipped): here only what a terminal reads.
		if bad(r.Stopped) {
			t.Errorf("stopped = %q", r.Stopped)
		}
		for _, o := range f.ops(t) {
			if bad(string(o.Message)) || bad(string(o.Warning)) {
				t.Errorf("message = %q", o.Message)
			}
		}
	})
	t.Run("pull request's URL", func(t *testing.T) {
		t.Parallel()
		f := newPubFix(t)
		f.approve(t)
		// The look links a pull request of the branch whose URL is full of escapes.
		f.loseCreateAnswer()
		f.send(t)
		f.remote.setFind(func(outbox.Op, []string, time.Time) (outbox.Lookup, bool) {
			return outbox.Lookup{Found: &outbox.Result{Number: 1, NodeID: "PR_1",
				URL: "https://github.com/octo/hello/pull/1\x1b[2Jx", Warning: "\x1b]0;pwn\x07"}}, true
		})
		r := f.send(t)
		if r.PRNumber != 1 || bad(string(r.PRURL)) {
			t.Errorf("send = %+v", r)
		}
		if c := f.changeState(t); bad(c.PRURL) {
			t.Errorf("change url = %q", c.PRURL)
		}
		for _, o := range f.ops(t) {
			if bad(string(o.PRURL)) || bad(string(o.Warning)) {
				t.Errorf("op = %+v", o)
			}
		}
	})
}

// A process that ended while the create was sent (and made): the next send finds it.
func TestAttackRecoverCreateSending(t *testing.T) {
	t.Parallel()
	f := newPubFix(t)
	f.approve(t)
	f.loseCreateAnswer()
	f.send(t) // made; answer lost
	// The process ended before it wrote the outcome: the create is "sending".
	f.beginFirst(t)
	if r := f.send(t); r.PRNumber != 1 {
		t.Fatalf("send = %+v", r)
	}
	if f.remote.called("Create") != 1 || f.changeState(t).State != review.StatePublished {
		t.Errorf("creates %d", f.remote.called("Create"))
	}
}
