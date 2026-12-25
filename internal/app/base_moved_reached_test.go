package app

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/domain/outbox"
	"github.com/amasok/yugao/internal/domain/review"
)

// A base GitHub changed (#367) and what reached GitHub before, what cannot be read, the
// publish's review request, another person's push meanwhile, and the events
// (openspec/changes/archive/2026-12-25-stacked-prs design-base.md 3 章).

// A push that reached before its answer was lost is recorded done, not thrown away, though
// the base moved since: only what did not reach is thrown away.
func TestBaseMovedPushThatReachedIsDone(t *testing.T) {
	t.Parallel()
	f, _, fix := fixed(t)
	f.approveRespond(t, false)
	f.remote.on("Push", func(outbox.Op) (outbox.Report, bool) {
		f.remote.mu.Lock()
		defer f.remote.mu.Unlock()
		f.remote.branches["feat/x"] = fix // it reached; the answer is lost
		return outbox.Report{Outcome: outbox.Unsure, Message: "lost"}, true
	})
	f.send(t)
	f.remote.on("Push", nil)
	f.hub.edit(1, func(p *hubPR) { p.headOID = fix })
	f.moveBase(1, "release")
	f.clock.add(outbox.ResendAfter)
	f.send(t)
	if got := f.query1(t, `SELECT state FROM outbox WHERE kind = 'push_branch' AND approval_kind = 'respond_pr'`); got != "done" {
		t.Errorf("the push GitHub has = %s (%s)", got, f.rows(t))
	}
	// The rest, which did not reach, is not sent.
	if got := f.hub.opsOf(); got != "" {
		t.Errorf("GitHub got %s", got)
	}
	if n := f.countRows(t, `SELECT count(*) FROM outbox WHERE approval_kind = 'respond_pr' AND state IN ('pending', 'sending', 'held', 'failed')`); n != 0 {
		t.Errorf("%d operations left unfinished: %s", n, f.rows(t))
	}
}

// A push that was tried but did not reach (GitHub's head is not its commit) is thrown away.
func TestBaseMovedPushThatDidNotReachIsDiscarded(t *testing.T) {
	t.Parallel()
	f, _, fix := fixed(t)
	f.approveRespond(t, false)
	f.remote.on("Push", func(outbox.Op) (outbox.Report, bool) {
		return outbox.Report{Outcome: outbox.Unsure, Message: "lost"}, true
	})
	f.send(t)
	f.remote.on("Push", nil)
	f.moveBase(1, "release")
	f.clock.add(outbox.ResendAfter)
	f.send(t)
	if got := f.query1(t, `SELECT state FROM outbox WHERE kind = 'push_branch' AND approval_kind = 'respond_pr'`); got != "discarded" {
		t.Errorf("the push = %s (%s)", got, f.rows(t))
	}
	if got, _ := f.remote.remoteOID("feat/x"); got == fix {
		t.Errorf("pushed after the base moved")
	}
}

// The pending review made before its answer was lost is recorded done; nothing more is
// stacked on it once the base moved.
func TestBaseMovedPendingReviewThatReachedIsDone(t *testing.T) {
	t.Parallel()
	f, line, _ := fixed(t)
	if _, err := f.review.SetResolveOnSend(context.Background(), pubUser, line.ID, false); err != nil {
		t.Fatal(err)
	}
	f.approvePending(t, false)
	f.hub.cutAfter("AddPendingReview", 1)
	f.send(t)
	if f.hub.pendingOf(1) == nil {
		t.Fatal("no pending review made")
	}
	writes := len(f.hub.writesOf())
	f.moveBase(1, "release")
	f.clock.add(outbox.ResendAfter)
	f.send(t)
	if got := f.query1(t, `SELECT state FROM outbox WHERE kind = 'pending_review'`); got != "done" {
		t.Errorf("the pending review GitHub has = %s (%s)", got, f.rows(t))
	}
	if got := len(f.hub.writesOf()); got != writes {
		t.Errorf("written after the base moved: %s (%s)", f.hub.opsOf(), f.rows(t))
	}
}

// A pull request GitHub does not give has no base to compare: the push does not go, and is
// held to be looked at again (not thrown away: nothing says the base moved).
func TestBaseUnknownPullRequestNotReadIsHeld(t *testing.T) {
	t.Parallel()
	f, _, fix := fixed(t)
	f.approveRespond(t, false)
	f.hub.edit(1, func(p *hubPR) { p.id = "PR_gone" })
	f.send(t)
	if got, _ := f.remote.remoteOID("feat/x"); got == fix {
		t.Errorf("pushed with no pull request read: %s", f.rows(t))
	}
	if got := f.query1(t, `SELECT state FROM outbox WHERE kind = 'push_branch' AND approval_kind = 'respond_pr'`); got != "held" {
		t.Errorf("the push = %s (%s)", got, f.rows(t))
	}
	if got := f.hub.opsOf(); got != "" {
		t.Errorf("GitHub got %s", got)
	}
}

// The review request of the publish, still to send when the base moved, is not sent.
func TestBaseMovedPublishRequestNotSent(t *testing.T) {
	t.Parallel()
	f := newSendFix(t)
	f.hub.knows("hubot")
	f.withReviewers("hubot")
	p := f.prepare(t)
	in := pubApproveInput(p)
	in.Reviewers = p.Reviewers
	for i := range in.Reviewers {
		in.Reviewers[i].Selected = true
	}
	if _, err := f.publish.Approve(context.Background(), pubUser, in); err != nil {
		t.Fatal(err)
	}
	f.hub.fail("RequestReviews", &outbox.Report{Outcome: outbox.NotSent, Message: "offline"})
	f.send(t)
	f.hub.fail("RequestReviews", nil)
	writes := len(f.hub.writesOf())
	f.moveBase(1, "release")
	f.clock.add(outbox.ResendAfter)
	if res := f.send(t); !strings.Contains(res.Stopped, "base が変わりました") {
		t.Errorf("send = %+v", res)
	}
	if got := len(f.hub.writesOf()); got != writes {
		t.Errorf("requested after the base moved: %s (%s)", f.hub.opsOf(), f.rows(t))
	}
	if got := f.requestState(t); got != "discarded" {
		t.Errorf("the request = %s (%s)", got, f.rows(t))
	}
}

// With the base as it was made, the publish's request goes as before; a pull request GitHub
// does not give holds it.
func TestPublishRequestReadsThePullRequest(t *testing.T) {
	t.Parallel()
	for _, gone := range []bool{false, true} {
		f := newSendFix(t)
		f.hub.knows("hubot")
		f.withReviewers("hubot")
		p := f.prepare(t)
		in := pubApproveInput(p)
		in.Reviewers = p.Reviewers
		for i := range in.Reviewers {
			in.Reviewers[i].Selected = true
		}
		if _, err := f.publish.Approve(context.Background(), pubUser, in); err != nil {
			t.Fatal(err)
		}
		f.hub.fail("RequestReviews", &outbox.Report{Outcome: outbox.NotSent, Message: "offline"})
		f.send(t)
		f.hub.fail("RequestReviews", nil)
		if gone {
			f.hub.failRead("LookLinked", nil)
			f.hub.edit(1, func(p *hubPR) { p.id = "PR_gone" })
		}
		f.clock.add(outbox.ResendAfter)
		f.send(t)
		want := map[bool]string{false: "done", true: "held"}[gone]
		if got := f.requestState(t); got != want {
			t.Errorf("gone %v: the request = %s, want %s (%s)", gone, got, want, f.rows(t))
		}
	}
}

// An approval thrown away for a base moved is told once in the events, as one that failed:
// who waits for it learns that it ended.
func TestBaseMovedDiscardIsAnEvent(t *testing.T) {
	t.Parallel()
	f, _, _ := fixed(t)
	f.approveRespond(t, false)
	before := f.events(t)
	f.moveBase(1, "release")
	f.send(t)
	f.send(t)
	after := f.events(t)
	var added []string
	for _, e := range after[len(before):] {
		if strings.HasPrefix(e, "approval_") {
			added = append(added, e)
		}
	}
	if !slices.Equal(added, []string{"approval_failed/respond_pr/failed//0/user"}) {
		t.Errorf("events = %q", added)
	}
}

// Another person's pull request: a push made while GitHub has it on another base is not
// followed (its diff would start from that base, and stay so were the base put back); once
// the base is the change's again the push is followed, from the change's base.
func TestBaseMovedTheirsPushIsNotFollowed(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	w := newTheirsFix(t)
	id := w.start(t)
	sync := func() ([]string, string, string) {
		t.Helper()
		w.reopen(t)
		res, err := w.sync.SyncPR(ctx, pubUser, id, SyncOptions{Force: true})
		if err != nil {
			t.Fatalf("sync: %v", err)
		}
		sum, err := w.query.Summary(ctx, pubUser, id)
		if err != nil {
			t.Fatal(err)
		}
		return res.Warnings, sum.HeadOID, sum.BaseOID
	}
	_, head0, base0 := sync()
	// The author moves the base to a branch that has the first commit, then pushes.
	w.git.setBranch("release", head0)
	w.hub.edit(2, func(p *hubPR) { p.base, p.baseOID = "release", head0 })
	head1 := w.push(addedFile("c.go", 1))
	warnings, head, base := sync()
	if head != head0 || base != base0 {
		t.Fatalf("followed on another base: head %s base %s (was %s, %s)", head, base, head0, base0)
	}
	if !slices.ContainsFunc(warnings, func(s string) bool { return strings.Contains(s, "base が変わっているので追いません") }) {
		t.Errorf("warnings = %q", warnings)
	}
	if _, err := w.sync.FetchTheirs(ctx, pubUser, id, nil); !errors.Is(err, review.ErrBaseMoved) {
		t.Errorf("F fetched to follow on another base: %v", err)
	}
	// Back on the change's base: followed, from that base.
	w.hub.edit(2, func(p *hubPR) { p.base, p.baseOID = "main", base0 })
	_, head, base = sync()
	if head != head1 || base != base0 {
		t.Errorf("after the base is back: head %s base %s, want %s, %s", head, base, head1, base0)
	}
	if bm := w.baseMoved(t, id); bm != nil {
		t.Errorf("base moved = %+v", bm)
	}
}
