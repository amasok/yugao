package app

import (
	"context"
	"testing"

	"github.com/amasok/yugao/internal/domain/outbox"
	"github.com/amasok/yugao/internal/readmodel"
)

// Attacks on a base GitHub changed (#367, openspec/changes/archive/2026-12-25-stacked-prs design-base.md 3 章):
// each kind of operation, on its own, with the earlier ones of its approval already sent.
// The sender stops at the first operation it throws away, so a base moved before the first
// send only ever exercises the first one's check.

// moveMidway sends with GitHub not reached by the write stuck, so that the approval stops
// there, moves pull request pr's base, and sends again: nothing more is written, what was
// done stays done, and all the rest is thrown away with why.
func (f *sendFix) moveMidway(t *testing.T, pr int, stuck string) {
	t.Helper()
	f.hub.fail(stuck, &outbox.Report{Outcome: outbox.NotSent, Message: "offline"})
	f.send(t)
	f.hub.fail(stuck, nil)
	if n := f.hub.wrote(stuck); n != 1 {
		t.Fatalf("%s asked %d times before the base moved: %s", stuck, n, f.rows(t))
	}
	done := f.countRows(t, `SELECT count(*) FROM outbox WHERE state = 'done'`)
	writes := len(f.hub.writesOf())
	f.moveBase(pr, "release")
	// A reply first sent is not sent again before ResendAfter: past it, so that only the
	// base keeps it back.
	f.clock.add(outbox.ResendAfter)
	f.send(t)
	if got := len(f.hub.writesOf()); got != writes {
		t.Errorf("written after the base moved: %s (%s)", f.hub.opsOf(), f.rows(t))
	}
	if got := f.countRows(t, `SELECT count(*) FROM outbox WHERE state = 'done'`); got != done {
		t.Errorf("done %d, was %d: %s", got, done, f.rows(t))
	}
	f.allDiscardedForBase(t)
}

func TestAttackBaseMovedRespondEachKind(t *testing.T) {
	t.Parallel()
	for _, stuck := range []string{"AddThreadReply", "ResolveThread", "RequestReviews"} {
		t.Run(stuck, func(t *testing.T) {
			t.Parallel()
			f, _, _ := fixed(t)
			f.approveRespond(t, false)
			f.moveMidway(t, 1, stuck)
		})
	}
}

func TestAttackBaseMovedRespondComment(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f, _, _ := fixed(t)
	var conv string
	for _, th := range f.ghThreads(t) {
		if th.GitHub != nil && th.GitHub.Subject == "conversation" {
			conv = th.ID
		}
	}
	if _, err := f.review.DraftReply(ctx, pubUser, conv, "全体へのお返事"); err != nil {
		t.Fatal(err)
	}
	if _, err := f.review.PickReply(ctx, pubUser, conv, true); err != nil {
		t.Fatal(err)
	}
	f.approveRespond(t, false)
	f.moveMidway(t, 1, "AddPRComment")
}

// The operations that stack on the pending review, its making among them (which has no
// target of its own: LookPR).
func TestAttackBaseMovedRespondPendingEachKind(t *testing.T) {
	t.Parallel()
	for _, stuck := range []string{"AddPendingReview", "AddThreadReply", "RequestReviews"} {
		t.Run(stuck, func(t *testing.T) {
			t.Parallel()
			f, line, _ := fixed(t)
			if _, err := f.review.SetResolveOnSend(context.Background(), pubUser, line.ID, false); err != nil {
				t.Fatal(err)
			}
			f.approvePending(t, false)
			f.moveMidway(t, 1, stuck)
		})
	}
}

func TestAttackBaseMovedTheirsReviewEachKind(t *testing.T) {
	t.Parallel()
	for stuck, mode := range map[string]string{
		"SubmitReview":     "",
		"AddPendingReview": readmodel.SendPending,
		"AddReviewThread":  readmodel.SendPending,
	} {
		t.Run(stuck, func(t *testing.T) {
			t.Parallel()
			w, id, _ := drafted(t)
			w.approveLine(t, id, mode)
			w.moveMidway(t, 2, stuck)
		})
	}
}

// A reply and a resolve of the viewer's thread on another person's pull request, sent
// without a review (sendReviewThread).
func TestAttackBaseMovedTheirsThreadEachKind(t *testing.T) {
	t.Parallel()
	for _, stuck := range []string{"AddThreadReply", "ResolveThread"} {
		t.Run(stuck, func(t *testing.T) {
			t.Parallel()
			ctx := context.Background()
			w := newThreadsFix(t)
			mine := w.thread(t, "PRRT_mine")
			if _, err := w.review.DraftReply(ctx, pubUser, mine.ID, "確認しました"); err != nil {
				t.Fatal(err)
			}
			if _, err := w.review.PickReply(ctx, pubUser, mine.ID, true); err != nil {
				t.Fatal(err)
			}
			if _, err := w.review.SetResolveOnSend(ctx, pubUser, mine.ID, true); err != nil {
				t.Fatal(err)
			}
			w.approve(t, w.prepareReview(t, w.id))
			w.moveMidway(t, 2, stuck)
		})
	}
}

// A thread resolved on GitHub already is recorded done, whatever the base is now.
func TestAttackBaseMovedResolvedAlreadyIsDone(t *testing.T) {
	t.Parallel()
	f, _, _ := fixed(t)
	f.approveRespond(t, false)
	f.hub.fail("ResolveThread", &outbox.Report{Outcome: outbox.NotSent, Message: "offline"})
	f.send(t)
	f.hub.fail("ResolveThread", nil)
	f.hub.editThread(1, "PRRT_1", func(th *hubThread) { th.resolved = true })
	f.moveBase(1, "release")
	f.send(t)
	if got := f.query1(t, `SELECT state FROM outbox WHERE kind = 'resolve_thread'`); got != "done" {
		t.Errorf("the resolve GitHub has = %s (%s)", got, f.rows(t))
	}
	if n := f.hub.wrote("ResolveThread"); n != 1 {
		t.Errorf("resolved %d times", n)
	}
}

// A reply that reached GitHub with its answer lost is recorded done although the base moved;
// the rest of the approval is thrown away.
func TestAttackBaseMovedLostReplyIsDone(t *testing.T) {
	t.Parallel()
	f, _, _ := fixed(t)
	f.approveRespond(t, false)
	f.hub.cutAfter("AddThreadReply", 1)
	f.send(t)
	f.moveBase(1, "release")
	f.send(t)
	f.send(t)
	if got := f.query1(t, `SELECT state FROM outbox WHERE kind = 'reply_thread'`); got != "done" {
		t.Errorf("the reply GitHub has = %s (%s)", got, f.rows(t))
	}
	if f.hub.wrote("AddThreadReply") != 1 || f.hub.wrote("ResolveThread") != 0 || f.hub.wrote("RequestReviews") != 0 {
		t.Errorf("writes = %s", f.hub.opsOf())
	}
}

// Only what was surely never sent is thrown away with the operation the base stops: one of
// the rest that may have reached GitHub stays, to be looked for.
func TestAttackBaseMovedTriedOfTheRestStays(t *testing.T) {
	t.Parallel()
	f, _, _ := fixed(t)
	f.approveRespond(t, false)
	if _, err := f.db(t).Exec(`UPDATE outbox SET attempts = 1 WHERE kind = 'request_reviews'`); err != nil {
		t.Fatal(err)
	}
	f.moveBase(1, "release")
	f.send(t)
	if got := f.query1(t, `SELECT state FROM outbox WHERE kind = 'request_reviews'`); got == "discarded" || got == "done" {
		t.Errorf("an operation tried once = %s (%s)", got, f.rows(t))
	}
	if got := f.hub.opsOf(); got != "" {
		t.Errorf("GitHub got %s", got)
	}
	if n := f.countRows(t, `SELECT count(*) FROM outbox WHERE state = 'discarded'`); n != 3 {
		t.Errorf("%d discarded: %s", n, f.rows(t))
	}
}

// A base written to the store's change, GitHub's unchanged, is not GitHub changing it: the
// link does not check out, and the operation is held as before, not thrown away as moved.
func TestAttackBaseMovedUnsignedBaseIsHeldNotDiscarded(t *testing.T) {
	t.Parallel()
	f, _, _ := fixed(t)
	f.approveRespond(t, false)
	if _, err := f.db(t).Exec(`UPDATE changes SET base_branch = 'other'`); err != nil {
		t.Fatal(err)
	}
	f.send(t)
	if got := f.query1(t, `SELECT state FROM outbox WHERE kind = 'push_branch' AND approval_kind = 'respond_pr'`); got != "held" {
		t.Errorf("the push = %s (%s)", got, f.rows(t))
	}
	if n := f.countRows(t, `SELECT count(*) FROM outbox WHERE state = 'discarded'`); n != 0 {
		t.Errorf("%d discarded: %s", n, f.rows(t))
	}
}

// The base written to the store's change as GitHub has it now does not make it the user's:
// the link's signature no longer checks out, and the operation is held, not sent.
func TestAttackBaseMovedStoreRewrittenDoesNotSend(t *testing.T) {
	t.Parallel()
	for _, stuck := range []string{"ResolveThread", "RequestReviews"} {
		t.Run(stuck, func(t *testing.T) {
			t.Parallel()
			f, _, _ := fixed(t)
			f.approveRespond(t, false)
			f.hub.fail(stuck, &outbox.Report{Outcome: outbox.NotSent, Message: "offline"})
			f.send(t)
			f.hub.fail(stuck, nil)
			writes := len(f.hub.writesOf())
			f.moveBase(1, "release")
			if _, err := f.db(t).Exec(`UPDATE changes SET base_branch = 'release'`); err != nil {
				t.Fatal(err)
			}
			f.send(t)
			if got := len(f.hub.writesOf()); got != writes {
				t.Errorf("written: %s (%s)", f.hub.opsOf(), f.rows(t))
			}
		})
	}
}
