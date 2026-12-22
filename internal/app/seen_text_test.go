package app

import (
	"context"
	"errors"
	"testing"

	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/review"
)

// The user's a and D act on the text the user read only (#273, #274).

// acceptPlanV accepts the plan of thread id as version seen, with the text it has now (a
// screen just read), for the tests that are not of the text.
func acceptPlanV(r *Review, ctx context.Context, by actor.Actor, lane review.Lane, id string, seen int) (review.ThreadPlan, error) {
	var p review.ThreadPlan
	if err := r.store.View(ctx, func(tx ReadTx) (err error) {
		p, _, err = tx.Plan(review.ThreadID(id))
		return err
	}); err != nil {
		return p, err
	}
	return r.AcceptPlan(ctx, by, lane, id, p.Body, seen)
}

// deleteReplyNow deletes the reply draft of thread id as it is now.
func deleteReplyNow(r *Review, ctx context.Context, by actor.Actor, id string) error {
	var cur review.GHReply
	if err := r.store.View(ctx, func(tx ReadTx) (err error) {
		cur, _, err = tx.LiveReply(review.ThreadID(id))
		return err
	}); err != nil {
		return err
	}
	return r.DeleteReply(ctx, by, id, cur.Body, cur.Version)
}

// PickReply is PickSeen of the thread's reply draft as it is now (a screen just read), for
// the tests that are not of the text.
func (r *Review) PickReply(ctx context.Context, by actor.Actor, id string, on bool) (review.GHReply, error) {
	var cur review.GHReply
	if err := r.store.View(ctx, func(tx ReadTx) (err error) {
		cur, _, err = tx.LiveReply(review.ThreadID(id))
		return err
	}); err != nil {
		return cur, err
	}
	return r.PickSeen(ctx, by, id, cur.Body, cur.Version, on)
}

// a puts in what to send only the draft on show: the user's own written over elsewhere, or an
// agent's proposal put in the place of one deleted, is refused and not put in (#260).
func TestPickReplyOtherDraft(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := publishedReviewed(t, false)
	id := f.lineThread(t).ID
	if _, err := f.review.HandOff(ctx, pubUser, f.change); err != nil {
		t.Fatal(err)
	}
	put := func(by actor.Actor, body string) int {
		t.Helper()
		if _, err := f.review.DraftReply(ctx, by, id, body); err != nil {
			t.Fatal(err)
		}
		return f.thread(t, id).Draft().Version
	}
	refused := func(when, seen string, v int, on bool) {
		t.Helper()
		before := f.thread(t, id).Draft()
		if _, err := f.review.PickSeen(ctx, pubUser, id, seen, v, on); !errors.Is(err, review.ErrProposalMoved) {
			t.Errorf("%s: %v", when, err)
		}
		if d := f.thread(t, id).Draft(); d == nil || d.Picked != before.Picked || d.Body != before.Body {
			t.Errorf("%s: the draft is %+v, was %+v", when, d, before)
		}
	}
	v := put(pubUser, "私の下書き")
	if _, err := f.review.PickSeen(ctx, pubUser, id, "私の下書き", v, false); err != nil {
		t.Fatal(err)
	}
	put(pubUser, "ほかの画面で直した")
	if _, err := f.review.PickSeen(ctx, pubUser, id, "ほかの画面で直した", v, false); err != nil {
		t.Fatal(err)
	}
	refused("put in as the text before", "私の下書き", v, true)
	if _, err := f.review.PickSeen(ctx, pubUser, id, "ほかの画面で直した", v, true); err != nil {
		t.Fatal(err)
	}
	refused("taken out as the text before", "私の下書き", v, false)
	if err := f.review.DeleteReply(ctx, pubUser, id, "ほかの画面で直した", v); err != nil {
		t.Fatal(err)
	}
	put(pubMCP, "agent の案")
	refused("the proposal in its place", "ほかの画面で直した", v, true)
	refused("the proposal in its place, the same text", "agent の案", v, true)
}

// A plan is accepted only with the text read: another under the same version is refused and
// waits on.
func TestAcceptPlanOtherText(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f, id := localTalk(t)
	if err := f.putPlan(t, pubMCP, id, "こう直す"); err != nil {
		t.Fatal(err)
	}
	records := f.countRows(t, `SELECT count(*) FROM agent_messages`)
	for _, seen := range []string{"別の文", "", "こう直す "} {
		if _, err := f.review.AcceptPlan(ctx, pubUser, "", id, seen, 1); !errors.Is(err, review.ErrProposalChanged) {
			t.Errorf("accept with %q read: %v", seen, err)
		}
	}
	// Another version is told as such, whatever the text.
	if _, err := f.review.AcceptPlan(ctx, pubUser, "", id, "こう直す", 2); !errors.Is(err, review.ErrProposalMoved) {
		t.Errorf("accept of another version: %v", err)
	}
	if p := f.plan(t, id); p == nil || p.State != string(review.PlanWaiting) {
		t.Fatalf("after the refusals: %+v", p)
	}
	if n := f.countRows(t, `SELECT count(*) FROM agent_messages`); n != records {
		t.Errorf("%d records written by refused accepts", n-records)
	}
	if _, err := f.review.AcceptPlan(ctx, pubUser, "", id, "こう直す", 1); err != nil {
		t.Fatal(err)
	}
}

// D deletes only the draft on show when it was asked: one written over it, or put in its
// place, stays.
func TestDeleteReplyOtherDraft(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := publishedReviewed(t, false)
	id := f.lineThread(t).ID
	if _, err := f.review.HandOff(ctx, pubUser, f.change); err != nil {
		t.Fatal(err)
	}
	put := func(by actor.Actor, body string) int {
		t.Helper()
		if _, err := f.review.DraftReply(ctx, by, id, body); err != nil {
			t.Fatal(err)
		}
		return f.thread(t, id).Draft().Version
	}
	stays := func(when, body string) {
		t.Helper()
		if d := f.thread(t, id).Draft(); d == nil || d.Body.String() != body {
			t.Errorf("%s: the draft is %+v, want %q", when, d, body)
		}
	}
	v := put(pubUser, "私の下書き")
	put(pubUser, "ほかの画面で直した") // (the user's own edit keeps the version)
	if err := f.review.DeleteReply(ctx, pubUser, id, "私の下書き", v); !errors.Is(err, review.ErrProposalMoved) {
		t.Errorf("deleted as the text before: %v", err)
	}
	stays("written over", "ほかの画面で直した")

	if err := f.review.DeleteReply(ctx, pubUser, id, "ほかの画面で直した", v); err != nil {
		t.Fatal(err)
	}
	// An agent's proposal of the same text in its place: another version.
	put(pubMCP, "ほかの画面で直した")
	if err := f.review.DeleteReply(ctx, pubUser, id, "ほかの画面で直した", v); !errors.Is(err, review.ErrProposalMoved) {
		t.Errorf("deleted the next draft: %v", err)
	}
	stays("put in its place", "ほかの画面で直した")
}
