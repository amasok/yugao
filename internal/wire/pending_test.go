package wire

import (
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/readmodel"
)

// Stacking the replies on the viewer's pending review (openspec/changes/archive/2026-12-06-review-others
// design-pending.md, tasks 1.1〜1.10), through the fake GitHub. The rules of it are tested
// in app (pending_test.go, #136); here are the round trip through ghsync's pending review
// (made, stacked, submitted, read back by the sync) and ghsync's reading of the pending
// review on GitHub, and the helpers other wire tests use.

// preparePending opens the screen to respond and switches it to the pending review (the
// screen's p).
func (f *pubFixture) preparePending(t *testing.T, again bool) readmodel.RespondPreview {
	t.Helper()
	pv, err := f.s.Publish.PrepareRespond(ctx, user, f.change, again)
	if err != nil {
		t.Fatalf("prepare respond: %v", err)
	}
	pv.SendMode = readmodel.SendPending
	return pv
}

func (f *pubFixture) approvePending(t *testing.T, again bool) {
	t.Helper()
	if _, err := f.s.Publish.ApproveRespond(ctx, user, f.preparePending(t, again)); err != nil {
		t.Fatalf("approve: %v", err)
	}
}

// onPending is reply id's gh_replies.on_pending.
func (f *pubFixture) onPending(t *testing.T, threadID string) int {
	t.Helper()
	var n int
	if err := f.rawDB(t).QueryRow(`SELECT on_pending FROM gh_replies WHERE thread_id = ? AND state = 'posted'
  ORDER BY rowid DESC LIMIT 1`, threadID).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func (f *pubFixture) convThread(t *testing.T) readmodel.Thread {
	t.Helper()
	for _, th := range f.ghThreads(t) {
		if th.GitHub != nil && th.GitHub.Subject == "conversation" {
			return th
		}
	}
	t.Fatal("no conversation")
	return readmodel.Thread{}
}

// No pending review: one is made on the pushed head, and the reply is added to it; the
// resolve and the request still go at once. The reply is posted and stacked, not a
// comment of the thread, and the thread does not wait for the agent.
func TestPendingMakesOneAndStacks(t *testing.T) {
	t.Parallel()
	f, line, fix := fixed(t)
	if _, err := f.s.Review.SetResolveOnSend(ctx, user, line.ID, false); err != nil {
		t.Fatal(err)
	}
	pv := f.preparePending(t, false)
	if pv.PendingReview != nil {
		t.Fatalf("pending review = %+v", pv.PendingReview)
	}
	if _, err := f.s.Publish.ApproveRespond(ctx, user, pv); err != nil {
		t.Fatal(err)
	}
	if res := f.send(t); len(res.Responded) == 0 {
		t.Fatalf("send = %+v (%s)", res, f.states(t))
	}
	ws := f.pulls.Writes()
	if got := writeOps(ws); got != "AddPendingReview,AddThreadReply,RequestReviews" {
		t.Fatalf("writes = %s", got)
	}
	pr := f.pulls.PendingOf(1)
	if pr == nil || ws[0].Body != fix || pr.Commit != fix {
		t.Fatalf("pending review = %+v, made on %s", pr, ws[0].Body)
	}
	if ws[1].Review != pr.ID {
		t.Errorf("the reply went to %q, not the pending review %q", ws[1].Review, pr.ID)
	}
	got, err := f.s.Query.Thread(ctx, user, line.ID)
	if err != nil {
		t.Fatal(err)
	}
	if r := got.ReplyDraft; r == nil || r.State != "posted" || !r.OnPending {
		t.Fatalf("reply = %+v", got.ReplyDraft)
	}
	if got.NeedsAgent {
		t.Error("a thread with a stacked reply waits for the agent")
	}
	for _, c := range got.Comments {
		if c.Author == "github:me" && strings.HasPrefix(string(c.Body), "2 にしました") {
			t.Errorf("the stacked reply is a comment of the thread: %+v", c)
		}
	}
	if n := f.onPending(t, line.ID); n != 1 {
		t.Errorf("on_pending = %d", n)
	}
	// A sync does not copy the viewer's pending comment, and keeps the reply stacked.
	f.sync(t)
	if n := f.onPending(t, line.ID); n != 1 {
		t.Errorf("on_pending after a sync = %d", n)
	}
	// Submitted on GitHub: the sync copies it and the reply is no more stacked.
	f.pulls.SubmitPending(1)
	f.sync(t)
	if n := f.onPending(t, line.ID); n != 0 {
		t.Errorf("on_pending after the submit = %d", n)
	}
	got, _ = f.s.Query.Thread(ctx, user, line.ID)
	if got.ReplyDraft != nil {
		t.Errorf("reply after the submit = %+v", got.ReplyDraft)
	}
}

// stopAtReply sends an approval to the pending review until its reply fails (the pull
// request locked), then opens it again: the pending review is there, the reply failed.
func stopAtReply(t *testing.T, f *pubFixture) {
	t.Helper()
	f.approvePending(t, false)
	f.pulls.Lock(1, true)
	f.send(t)
	f.pulls.Lock(1, false)
	if f.pulls.PendingOf(1) == nil || countWrites(f, "AddThreadReply") != 0 {
		t.Fatalf("pending %+v, writes %s (%s)", f.pulls.PendingOf(1), writeOps(f.pulls.Writes()), f.states(t))
	}
}

// The pending review's id the store keeps, rewritten (from the sandbox), is not where the
// reply goes: ghsync reads the one on GitHub.
func TestPendingStoreIDNotUsed(t *testing.T) {
	t.Parallel()
	f, _, _ := fixed(t)
	stopAtReply(t, f)
	real := f.pulls.PendingOf(1).ID
	if _, err := f.rawDB(t).Exec(`UPDATE outbox SET result = '{"node_id":"PRR_other"}' WHERE kind = 'pending_review'`); err != nil {
		t.Fatal(err)
	}
	if err := f.s.Publish.Retry(ctx, user, f.change); err != nil {
		t.Fatal(err)
	}
	if res := f.send(t); len(res.Responded) == 0 {
		t.Fatalf("send = %+v (%s)", res, f.states(t))
	}
	for _, w := range f.pulls.Writes() {
		if w.Op == "AddThreadReply" && w.Review != real {
			t.Errorf("reply went to %q, not %q", w.Review, real)
		}
	}
}
