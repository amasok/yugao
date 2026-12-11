package wire

import (
	"errors"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/domain/outbox"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/testsupport/fakegithub"
)

// Stacking the replies on the viewer's pending review (openspec/changes/archive/2026-12-06-review-others
// design-pending.md, tasks 1.1〜1.10), through the fake GitHub.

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
		if c.Author == "github:me" && strings.HasPrefix(c.Body, "2 にしました") {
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

// A pending review there already (the browser's, say) is added to, not made again.
func TestPendingAddsToTheOneThere(t *testing.T) {
	t.Parallel()
	f, line, _ := fixed(t)
	f.pulls.SetPending(1, &fakegithub.Pending{ID: "PRR_browser"})
	pv := f.preparePending(t, false)
	if pv.PendingReview == nil || pv.PendingReview.NodeID != "PRR_browser" {
		t.Fatalf("pending review = %+v", pv.PendingReview)
	}
	if _, err := f.s.Publish.ApproveRespond(ctx, user, pv); err != nil {
		t.Fatal(err)
	}
	if res := f.send(t); len(res.Responded) == 0 {
		t.Fatalf("send = %+v (%s)", res, f.states(t))
	}
	if n := countWrites(f, "AddPendingReview"); n != 0 {
		t.Errorf("made %d pending reviews", n)
	}
	for _, w := range f.pulls.Writes() {
		if w.Op == "AddThreadReply" && w.Review != "PRR_browser" {
			t.Errorf("reply went to %q", w.Review)
		}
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
	f.fake.CutAfter("AddPendingReview", 1)
	if res := f.send(t); len(res.Responded) > 0 {
		t.Fatalf("send = %+v", res)
	}
	if res := f.send(t); len(res.Responded) == 0 {
		t.Fatalf("second send = %+v (%s)", res, f.states(t))
	}
	if n := countWrites(f, "AddPendingReview"); n != 1 {
		t.Errorf("made %d times", n)
	}
	if n := countWrites(f, "AddThreadReply"); n != 1 {
		t.Errorf("replied %d times", n)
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

// The pending review deleted in the browser before a reply is stacked: the reply is held,
// never added elsewhere.
func TestPendingGoneBeforeTheReply(t *testing.T) {
	t.Parallel()
	f, _, _ := fixed(t)
	stopAtReply(t, f)
	f.pulls.DeletePending(1)
	if err := f.s.Publish.Retry(ctx, user, f.change); err != nil {
		t.Fatal(err)
	}
	f.send(t)
	if n := countWrites(f, "AddThreadReply"); n != 0 {
		t.Fatalf("replied %d times", n)
	}
	held := false
	for _, o := range f.ops(t) {
		if o.Kind == string(outbox.KindReply) && o.State == "held" && strings.Contains(o.Message, "下書きのレビューがなくなりました") {
			held = true
		}
	}
	if !held {
		t.Errorf("ops = %+v", f.ops(t))
	}
}

// The pending review's id the store keeps, rewritten (from the sandbox), is not where the
// reply goes: it goes to the one read on GitHub.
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

// A stacked reply done and put back to pending in the store is found by its marker among
// the thread's comments (the viewer's pending ones too), not stacked twice.
func TestPendingDoneSetPendingAgain(t *testing.T) {
	t.Parallel()
	f, _, _ := fixed(t)
	f.approvePending(t, false)
	if res := f.send(t); len(res.Responded) == 0 {
		t.Fatalf("send = %+v", res)
	}
	if _, err := f.rawDB(t).Exec(`UPDATE outbox SET state = 'pending', result = NULL WHERE kind IN ('reply_thread', 'pending_review')`); err != nil {
		t.Fatal(err)
	}
	f.send(t)
	if n := countWrites(f, "AddThreadReply"); n != 1 {
		t.Errorf("replied %d times", n)
	}
	if n := countWrites(f, "AddPendingReview"); n != 1 {
		t.Errorf("made %d pending reviews", n)
	}
}

// The conversation's reply is the pending review's body (no comment on the pull request);
// the order is the pending review, the reply, the body, the resolve, the request.
func TestPendingReviewBody(t *testing.T) {
	t.Parallel()
	f, _, _ := fixed(t)
	conv := f.convThread(t)
	if _, err := f.s.Review.DraftReply(ctx, user, conv.ID, "全体へのお返事"); err != nil {
		t.Fatal(err)
	}
	if _, err := f.s.Review.PickReply(ctx, user, conv.ID, true); err != nil {
		t.Fatal(err)
	}
	f.approvePending(t, false)
	if res := f.send(t); len(res.Responded) == 0 {
		t.Fatalf("send = %+v (%s)", res, f.states(t))
	}
	// The body goes as the pending review is made (#37: GitHub refuses to put one on a
	// pending review made without it); nothing writes it afterwards.
	ws := f.pulls.Writes()
	if got := writeOps(ws); got != "AddPendingReview,AddThreadReply,ResolveThread,RequestReviews" {
		t.Fatalf("writes = %s", got)
	}
	pr := f.pulls.PendingOf(1)
	if pr == nil || !strings.HasPrefix(pr.Body, "全体へのお返事\n\n<!-- yugao:op=") {
		t.Errorf("pending = %+v", pr)
	}
	for _, o := range f.ops(t) {
		if o.Kind == string(outbox.KindReviewBody) && o.State != "done" {
			t.Errorf("review body = %+v", o)
		}
	}
	var nodeID string
	if err := f.rawDB(t).QueryRow(`SELECT posted_node_id FROM gh_replies WHERE thread_id = ? AND state = 'posted'`, conv.ID).Scan(&nodeID); err != nil || nodeID != pr.ID {
		t.Errorf("posted node = %q, %v", nodeID, err)
	}
	if n := f.onPending(t, conv.ID); n != 1 {
		t.Errorf("on_pending = %d", n)
	}
	// Submitted: the body is a review of that node id, read by the sync.
	f.pulls.SubmitPending(1)
	f.sync(t)
	if n := f.onPending(t, conv.ID); n != 0 {
		t.Errorf("on_pending after the submit = %d", n)
	}
}

// A body on the pending review: the conversation's reply is not approved to it; and one
// written after the approval holds the review body, never written over.
func TestPendingReviewBodyNotOverAnother(t *testing.T) {
	t.Parallel()
	f, _, _ := fixed(t)
	conv := f.convThread(t)
	if _, err := f.s.Review.DraftReply(ctx, user, conv.ID, "全体へのお返事"); err != nil {
		t.Fatal(err)
	}
	if _, err := f.s.Review.PickReply(ctx, user, conv.ID, true); err != nil {
		t.Fatal(err)
	}
	f.pulls.SetPending(1, &fakegithub.Pending{ID: "PRR_b", Body: "ブラウザで書いた本文"})
	pv := f.preparePending(t, false)
	if !pv.BodyBlocked() {
		t.Fatalf("pending = %+v", pv.PendingReview)
	}
	if _, err := f.s.Publish.ApproveRespond(ctx, user, pv); !errors.Is(err, app.ErrPendingHasBody) {
		t.Fatalf("approve = %v", err)
	}
	// An empty one is blocked too (#37): GitHub would refuse to put a body on it.
	f.pulls.SetPending(1, &fakegithub.Pending{ID: "PRR_b"})
	pv = f.preparePending(t, false)
	if !pv.BodyBlocked() || !strings.Contains(pv.BodyWhy(), "本文がないため") {
		t.Fatalf("pending = %+v, why %q", pv.PendingReview, pv.BodyWhy())
	}
	if _, err := f.s.Publish.ApproveRespond(ctx, user, pv); !errors.Is(err, app.ErrPendingNoBody) {
		t.Fatalf("approve = %v", err)
	}
	// None when approved, made with a body in the browser before it is sent.
	f.pulls.SetPending(1, nil)
	f.approvePending(t, false)
	f.pulls.SetPending(1, &fakegithub.Pending{ID: "PRR_b", Body: "あとから書いた"})
	f.send(t)
	if n := countWrites(f, "UpdateReviewBody"); n != 0 {
		t.Fatalf("wrote the body %d times", n)
	}
	if pr := f.pulls.PendingOf(1); pr.Body != "あとから書いた" {
		t.Errorf("body = %q", pr.Body)
	}
	held := false
	for _, o := range f.ops(t) {
		if o.Kind == string(outbox.KindReviewBody) && o.State == "held" && strings.Contains(o.Message, "本文があります") {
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
	n := len(f.pulls.Writes())
	f.pulls.DeletePending(1)
	f.sync(t)
	if got := f.onPending(t, line.ID); got != int(review.GonePending) {
		t.Errorf("on_pending = %d", got)
	}
	// It is shown as gone (not answered), to the user and the agent.
	ths, err := f.s.Query.Threads(ctx, agent, f.change, app.ThreadFilter{State: "all", Origin: "github"})
	if err != nil {
		t.Fatal(err)
	}
	shown := false
	for _, th := range ths {
		if l := th.Lost(); l != nil && l.State == "posted" && l.Body != "" && th.Stacked() == nil && th.Draft() == nil {
			shown = true
		}
	}
	if !shown {
		t.Errorf("the gone reply is not shown: %+v", ths)
	}
	f.send(t)
	if len(f.pulls.Writes()) != n {
		t.Errorf("sent again: %s", writeOps(f.pulls.Writes()))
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
	f.pulls.DeletePending(1)
	f.pulls.SetPending(1, &fakegithub.Pending{})
	f.sync(t)
	if got := f.onPending(t, line.ID); got != int(review.GonePending) {
		t.Errorf("on_pending = %d, want gone", got)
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
	f.sync(t)
	if got := f.onPending(t, line.ID); got != int(review.StackedPending) {
		t.Errorf("on_pending = %d, want stacked", got)
	}
}

// The settings' send mode is the screen's at first and what get_review shows; it is in
// the approval's fingerprint (the screen at once does not stack).
func TestPendingSettings(t *testing.T) {
	t.Parallel()
	f, _, _ := fixed(t)
	pv := f.prepareRespond(t)
	if pv.SendMode != readmodel.SendSubmit {
		t.Fatalf("send mode = %q", pv.SendMode)
	}
	f.s.Publish.WithSendMode("pending")
	f.s.Query.WithSendMode("pending")
	pv = f.prepareRespond(t)
	if !pv.IsPending() {
		t.Fatalf("send mode = %q", pv.SendMode)
	}
	d, err := f.s.Query.Detail(ctx, agent, f.change)
	if err != nil {
		t.Fatal(err)
	}
	if d.PR == nil || d.PR.SendMode != "pending" {
		t.Fatalf("pr = %+v", d.PR)
	}
	pv.SendMode = readmodel.SendSubmit // p on the screen
	ops, err := f.s.Publish.ApproveRespond(ctx, user, pv)
	if err != nil {
		t.Fatal(err)
	}
	for _, o := range ops {
		if o.Kind == outbox.KindPendingReview || o.Respond.Mode != "" {
			t.Errorf("an approval at once has %s %+v", o.Kind, o.Respond)
		}
	}
	if pv.SendMode = "draft"; true {
		if _, err := f.s.Publish.ApproveRespond(ctx, user, pv); err == nil {
			t.Error("an unknown send mode approved")
		}
	}
}
