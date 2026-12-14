package app

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/domain/outbox"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/readmodel"
)

// Stacking the replies on the viewer's pending review (openspec/changes/archive/2026-12-06-review-others
// design-pending.md, tasks 1.1〜1.10) on the ports' fakes: the hub keeps the pending review.

// No pending review: one is made on the pushed head, and the reply is added to it; the
// resolve and the request still go at once. The reply is posted and stacked, not a
// comment of the thread, and the thread does not wait for the agent.
func TestPendingMakesOneAndStacks(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f, line, fix := fixed(t)
	if _, err := f.review.SetResolveOnSend(ctx, pubUser, line.ID, false); err != nil {
		t.Fatal(err)
	}
	pv := f.preparePending(t, false)
	if pv.PendingReview != nil {
		t.Fatalf("pending review = %+v", pv.PendingReview)
	}
	if _, err := f.publish.ApproveRespond(ctx, pubUser, pv); err != nil {
		t.Fatal(err)
	}
	if res := f.send(t); len(res.Responded) == 0 {
		t.Fatalf("send = %+v (%s)", res, f.states(t))
	}
	ws := f.hub.writesOf()
	if got := f.hub.opsOf(); got != "AddPendingReview,AddThreadReply,RequestReviews" {
		t.Fatalf("writes = %s", got)
	}
	pr := f.hub.pendingOf(1)
	if pr == nil || ws[0].commit != fix || pr.commit != fix {
		t.Fatalf("pending review = %+v, made on %s", pr, ws[0].commit)
	}
	if c := f.hub.pendingIn(1, "PRRT_1"); c == nil || !strings.HasPrefix(c.body, "2 にしました") {
		t.Errorf("the reply is not on the pending review: %+v", c)
	}
	got := f.thread(t, line.ID)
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
	f.syncPR(t)
	if n := f.onPending(t, line.ID); n != 1 {
		t.Errorf("on_pending after a sync = %d", n)
	}
	// Submitted on GitHub: the sync copies it and the reply is no more stacked.
	f.hub.submitPending(1)
	f.syncPR(t)
	if n := f.onPending(t, line.ID); n != 0 {
		t.Errorf("on_pending after the submit = %d", n)
	}
	if got := f.thread(t, line.ID); got.ReplyDraft != nil {
		t.Errorf("reply after the submit = %+v", got.ReplyDraft)
	}
}

// A pending review there already (the browser's, say) is added to, not made again.
func TestPendingAddsToTheOneThere(t *testing.T) {
	t.Parallel()
	f, line, _ := fixed(t)
	f.hub.setPending(1, &hubPending{id: "PRR_browser"})
	pv := f.preparePending(t, false)
	if pv.PendingReview == nil || pv.PendingReview.NodeID != "PRR_browser" {
		t.Fatalf("pending review = %+v", pv.PendingReview)
	}
	if _, err := f.publish.ApproveRespond(context.Background(), pubUser, pv); err != nil {
		t.Fatal(err)
	}
	if res := f.send(t); len(res.Responded) == 0 {
		t.Fatalf("send = %+v (%s)", res, f.states(t))
	}
	if n := f.hub.wrote("AddPendingReview"); n != 0 {
		t.Errorf("made %d pending reviews", n)
	}
	if p := f.hub.pendingOf(1); p == nil || p.id != "PRR_browser" || f.hub.pendingIn(1, "PRRT_1") == nil {
		t.Errorf("the reply is not on the browser's pending review: %+v", p)
	}
	if n := f.onPending(t, line.ID); n != 1 {
		t.Errorf("on_pending = %d", n)
	}
}

// The answer of the make is lost: the next send reads the pending review and does not make
// another.
func TestPendingLostAnswer(t *testing.T) {
	t.Parallel()
	f, _, _ := fixed(t)
	f.approvePending(t, false)
	f.hub.cutAfter("AddPendingReview", 1)
	if res := f.send(t); len(res.Responded) > 0 {
		t.Fatalf("send = %+v", res)
	}
	if res := f.send(t); len(res.Responded) == 0 {
		t.Fatalf("second send = %+v (%s)", res, f.states(t))
	}
	if n := f.hub.wrote("AddPendingReview"); n != 1 {
		t.Errorf("made %d times", n)
	}
	if n := f.hub.wrote("AddThreadReply"); n != 1 {
		t.Errorf("replied %d times", n)
	}
}

// The pending review deleted in the browser before a reply is stacked: the reply is held,
// never added elsewhere.
func TestPendingGoneBeforeTheReply(t *testing.T) {
	t.Parallel()
	f, _, _ := fixed(t)
	f.stopAtReply(t)
	f.hub.deletePending(1)
	if err := f.publish.Retry(context.Background(), pubUser, f.change); err != nil {
		t.Fatal(err)
	}
	f.send(t)
	if n := f.hub.wrote("AddThreadReply"); n != 0 {
		t.Fatalf("replied %d times", n)
	}
	held := false
	for _, o := range f.ops(t) {
		if o.Kind == string(outbox.KindReply) && o.State == "held" && strings.Contains(string(o.Message), "下書きのレビューがなくなりました") {
			held = true
		}
	}
	if !held {
		t.Errorf("ops = %+v", f.ops(t))
	}
}

// The pending review's id the store keeps, rewritten (from the sandbox), is not what the
// reply is sent with: it goes to the one on GitHub.
func TestPendingStoreIDNotUsed(t *testing.T) {
	t.Parallel()
	f, _, _ := fixed(t)
	f.stopAtReply(t)
	real := f.hub.pendingOf(1).id
	f.exec(t, `UPDATE outbox SET result = '{"node_id":"PRR_other"}' WHERE kind = 'pending_review'`)
	if err := f.publish.Retry(context.Background(), pubUser, f.change); err != nil {
		t.Fatal(err)
	}
	if res := f.send(t); len(res.Responded) == 0 {
		t.Fatalf("send = %+v (%s)", res, f.states(t))
	}
	if p := f.hub.pendingOf(1); p == nil || p.id != real || f.hub.pendingIn(1, "PRRT_1") == nil {
		t.Errorf("the reply is not on GitHub's pending review %q: %+v", real, p)
	}
}

// A stacked reply done and put back to pending in the store is found by its marker among
// the thread's comments (the viewer's pending ones too), not stacked twice.
func TestPendingDoneSetPendingAgain(t *testing.T) {
	t.Parallel()
	f, _, _ := fixed(t)
	f.approvePending(t, false)
	if res := f.send(t); len(res.Responded) == 0 {
		t.Fatalf("send = %+v", res)
	}
	f.exec(t, `UPDATE outbox SET state = 'pending', result = NULL WHERE kind IN ('reply_thread', 'pending_review')`)
	f.send(t)
	if n := f.hub.wrote("AddThreadReply"); n != 1 {
		t.Errorf("replied %d times", n)
	}
	if n := f.hub.wrote("AddPendingReview"); n != 1 {
		t.Errorf("made %d pending reviews", n)
	}
}

// The conversation's reply is the pending review's body (no comment on the pull request);
// the order is the pending review, the reply, the body, the resolve, the request.
func TestPendingReviewBody(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f, _, _ := fixed(t)
	conv := f.convThread(t)
	if _, err := f.review.DraftReply(ctx, pubUser, conv.ID, "全体へのお返事"); err != nil {
		t.Fatal(err)
	}
	if _, err := f.review.PickReply(ctx, pubUser, conv.ID, true); err != nil {
		t.Fatal(err)
	}
	f.approvePending(t, false)
	if res := f.send(t); len(res.Responded) == 0 {
		t.Fatalf("send = %+v (%s)", res, f.states(t))
	}
	// The body goes as the pending review is made (#37: GitHub refuses to put one on a
	// pending review made without it); nothing writes it afterwards.
	if got := f.hub.opsOf(); got != "AddPendingReview,AddThreadReply,ResolveThread,RequestReviews" {
		t.Fatalf("writes = %s", got)
	}
	pr := f.hub.pendingOf(1)
	if pr == nil || !strings.HasPrefix(pr.body, "全体へのお返事\n\n<!-- yugao:op=") {
		t.Errorf("pending = %+v", pr)
	}
	for _, o := range f.ops(t) {
		if o.Kind == string(outbox.KindReviewBody) && o.State != "done" {
			t.Errorf("review body = %+v", o)
		}
	}
	var nodeID string
	if err := f.db(t).QueryRowContext(ctx, `SELECT posted_node_id FROM gh_replies WHERE thread_id = ? AND state = 'posted'`, conv.ID).Scan(&nodeID); err != nil || nodeID != pr.id {
		t.Errorf("posted node = %q, %v", nodeID, err)
	}
	if n := f.onPending(t, conv.ID); n != 1 {
		t.Errorf("on_pending = %d", n)
	}
	// Submitted: the body is a review of that node id, read by the sync.
	f.hub.submitPending(1)
	f.syncPR(t)
	if n := f.onPending(t, conv.ID); n != 0 {
		t.Errorf("on_pending after the submit = %d", n)
	}
}

// A body on the pending review: the conversation's reply is not approved to it; and one
// written after the approval holds the review body, never written over.
func TestPendingReviewBodyNotOverAnother(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f, _, _ := fixed(t)
	conv := f.convThread(t)
	if _, err := f.review.DraftReply(ctx, pubUser, conv.ID, "全体へのお返事"); err != nil {
		t.Fatal(err)
	}
	if _, err := f.review.PickReply(ctx, pubUser, conv.ID, true); err != nil {
		t.Fatal(err)
	}
	f.hub.setPending(1, &hubPending{id: "PRR_b", body: "ブラウザで書いた本文"})
	pv := f.preparePending(t, false)
	if !pv.BodyBlocked() {
		t.Fatalf("pending = %+v", pv.PendingReview)
	}
	if _, err := f.publish.ApproveRespond(ctx, pubUser, pv); !errors.Is(err, ErrPendingHasBody) {
		t.Fatalf("approve = %v", err)
	}
	// An empty one is blocked too (#37): GitHub would refuse to put a body on it.
	f.hub.setPending(1, &hubPending{id: "PRR_b"})
	pv = f.preparePending(t, false)
	if !pv.BodyBlocked() || !strings.Contains(pv.BodyWhy(), "本文がないため") {
		t.Fatalf("pending = %+v, why %q", pv.PendingReview, pv.BodyWhy())
	}
	if _, err := f.publish.ApproveRespond(ctx, pubUser, pv); !errors.Is(err, ErrPendingNoBody) {
		t.Fatalf("approve = %v", err)
	}
	// None when approved, made with a body in the browser before it is sent.
	f.hub.setPending(1, nil)
	f.approvePending(t, false)
	f.hub.setPending(1, &hubPending{id: "PRR_b", body: "あとから書いた"})
	f.send(t)
	if pr := f.hub.pendingOf(1); pr.body != "あとから書いた" {
		t.Errorf("body = %q", pr.body)
	}
	held := false
	for _, o := range f.ops(t) {
		if o.Kind == string(outbox.KindReviewBody) && o.State == "held" && strings.Contains(string(o.Message), "本文があります") {
			held = true
		}
	}
	if !held {
		t.Errorf("ops = %+v", f.ops(t))
	}
}

// Deleted in the browser after the replies were stacked: a complete sync marks them gone
// (2), sends nothing.
func TestPendingDeletedMarksGone(t *testing.T) {
	t.Parallel()
	f, line, _ := fixed(t)
	f.approvePending(t, false)
	if res := f.send(t); len(res.Responded) == 0 {
		t.Fatalf("send = %+v", res)
	}
	n := len(f.hub.writesOf())
	f.hub.deletePending(1)
	f.syncPR(t)
	if got := f.onPending(t, line.ID); got != int(review.GonePending) {
		t.Errorf("on_pending = %d", got)
	}
	// It is shown as gone (not answered), to the user and the agent.
	shown := false
	for _, th := range f.agentThreads(t, pubAgent, ThreadFilter{State: "all", Origin: "github"}) {
		if l := th.Lost(); l != nil && l.State == "posted" && l.Body != "" && th.Stacked() == nil && th.Draft() == nil {
			shown = true
		}
	}
	if !shown {
		t.Error("the gone reply is not shown")
	}
	f.send(t)
	if len(f.hub.writesOf()) != n {
		t.Errorf("sent again: %s", f.hub.opsOf())
	}
}

// #43 の 3: deleted in the browser and begun anew after the replies were stacked: what was
// stacked is not on the new pending review, so a complete sync marks it gone all the same.
func TestPendingMadeAgainMarksGone(t *testing.T) {
	t.Parallel()
	f, line, _ := fixed(t)
	f.approvePending(t, false)
	if res := f.send(t); len(res.Responded) == 0 {
		t.Fatalf("send = %+v", res)
	}
	f.hub.deletePending(1)
	f.hub.setPending(1, &hubPending{id: "PRR_again"})
	f.syncPR(t)
	if got := f.onPending(t, line.ID); got != int(review.GonePending) {
		t.Errorf("on_pending = %d, want gone", got)
	}
}

// An incomplete reading does not tell the stacked replies gone, even when it saw no pending
// review and no thread; a complete one does, and a later sync does not make them stacked
// again. (The reading met its bound of queries: ghsync's TestImporterQueryBound.)
func TestPendingIncompleteReadNotGone(t *testing.T) {
	t.Parallel()
	f, line, _ := fixed(t)
	f.approvePending(t, false)
	if res := f.send(t); len(res.Responded) == 0 {
		t.Fatalf("send = %+v", res)
	}
	f.hub.deletePending(1)
	f.hub.edit(1, func(p *hubPR) { p.threads = nil })
	f.hub.setIncomplete(true)
	if res := f.syncPR(t); res.Complete {
		t.Fatalf("complete: %+v", res)
	}
	if n := f.onPending(t, line.ID); n != int(review.StackedPending) {
		t.Fatalf("on_pending = %d after an incomplete reading", n)
	}
	f.hub.setIncomplete(false)
	if res := f.syncPR(t); !res.Complete {
		t.Fatalf("not complete: %+v", res)
	}
	if n := f.onPending(t, line.ID); n != int(review.GonePending) {
		t.Errorf("on_pending = %d after a complete reading", n)
	}
	f.syncPR(t)
	if n := f.onPending(t, line.ID); n != int(review.GonePending) {
		t.Errorf("on_pending = %d after another sync", n)
	}
}

// What was stacked stays stacked while it is on the pending review read.
func TestPendingStillThereStaysStacked(t *testing.T) {
	t.Parallel()
	f, line, _ := fixed(t)
	f.approvePending(t, false)
	if res := f.send(t); len(res.Responded) == 0 {
		t.Fatalf("send = %+v", res)
	}
	f.syncPR(t)
	if got := f.onPending(t, line.ID); got != int(review.StackedPending) {
		t.Errorf("on_pending = %d, want stacked", got)
	}
}

// The settings' send mode is the screen's at first and what get_review shows; it is in
// the approval's fingerprint (the screen at once does not stack).
func TestPendingSettings(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f, _, _ := fixed(t)
	pv := f.prepareRespond(t)
	if pv.SendMode != readmodel.SendSubmit {
		t.Fatalf("send mode = %q", pv.SendMode)
	}
	f.publish.WithSendMode("pending")
	f.query.WithSendMode("pending")
	pv = f.prepareRespond(t)
	if !pv.IsPending() {
		t.Fatalf("send mode = %q", pv.SendMode)
	}
	d, err := f.query.Detail(ctx, pubAgent, f.change)
	if err != nil {
		t.Fatal(err)
	}
	if d.PR == nil || d.PR.SendMode != "pending" {
		t.Fatalf("pr = %+v", d.PR)
	}
	pv.SendMode = readmodel.SendSubmit // p on the screen
	ops, err := f.publish.ApproveRespond(ctx, pubUser, pv)
	if err != nil {
		t.Fatal(err)
	}
	for _, o := range ops {
		if o.Kind == outbox.KindPendingReview || o.Respond.Mode != "" {
			t.Errorf("an approval at once has %s %+v", o.Kind, o.Respond)
		}
	}
	pv.SendMode = "draft"
	if _, err := f.publish.ApproveRespond(ctx, pubUser, pv); err == nil {
		t.Error("an unknown send mode approved")
	}
}
