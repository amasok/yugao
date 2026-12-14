package wire

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/domain/outbox"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/testsupport/fakegithub"
)

// Attacks on #37: the review body of another person's pull request goes with the pending
// review's make (GitHub refuses to edit a body onto one made without it), and a reply sent
// at once while the viewer has a pending review is stacked all the same.

// convOf is the conversation thread of theirs change id, with a reply drafted and picked.
func (w *theirsFixture) draftBody(t *testing.T, id, text string) {
	t.Helper()
	ths, err := w.s.Query.Threads(ctx, user, id, app.ThreadFilter{State: "all"})
	if err != nil {
		t.Fatal(err)
	}
	for _, th := range ths {
		if th.GitHub != nil && th.GitHub.Subject == "conversation" {
			if _, err := w.s.Review.DraftReply(ctx, user, th.ID, text); err != nil {
				t.Fatal(err)
			}
			if _, err := w.s.Review.PickReply(ctx, user, th.ID, true); err != nil {
				t.Fatal(err)
			}
			return
		}
	}
	t.Fatal("no conversation thread")
}

// stackedWithBody is drafted() with a review body picked, the screen stacking.
func stackedWithBody(t *testing.T) (*theirsFixture, string, readmodel.ReviewPreview) {
	t.Helper()
	w, _ := drafted(t)
	id := w.reviewID(t)
	w.pulls.EditReview(2, func(r *fakegithub.ReviewData) {
		r.Comments = append(r.Comments, fakegithub.Comment{Author: "alice", Association: "MEMBER", Body: "見てください"})
	})
	time.Sleep(1100 * time.Millisecond) // GitHub's time is to the second
	if _, err := w.s.Sync.SyncPR(ctx, user, id, app.SyncOptions{Force: true}); err != nil {
		t.Fatal(err)
	}
	w.draftBody(t, id, "全体の感想です")
	return w, id, w.prepareReview(t, id)
}

func (w *theirsFixture) bodyOp(t *testing.T, id string) (readmodel.PublishOp, bool) {
	for _, o := range w.reviewOps(t, id) {
		if o.Kind == string(outbox.KindReviewBody) {
			return o, true
		}
	}
	return readmodel.PublishOp{}, false
}

// The body is sent once, with the pending review's make, marker at its end; the review_body
// is done and nothing edits a review.
func TestAttackTheirsBodyGoesWithThePendingMake(t *testing.T) {
	t.Parallel()
	w, id, pv := stackedWithBody(t)
	if pv.Body == nil {
		t.Fatal("no body on the screen")
	}
	pv.SendMode = readmodel.SendPending
	pv.Body.Selected = true
	pv.Lines[0].Selected = true
	if _, err := w.s.Publish.ApproveReview(ctx, user, pv); err != nil {
		t.Fatal(err)
	}
	w.send(t)
	w.send(t)
	if n := countWrites(w.pubFixture, "AddPendingReview"); n != 1 {
		t.Fatalf("made %d pending reviews", n)
	}
	if n := countWrites(w.pubFixture, "UpdateReviewBody"); n != 0 {
		t.Errorf("edited the body %d times", n)
	}
	pr := w.pulls.PendingOf(2)
	if pr == nil || strings.Count(pr.Body, "全体の感想です") != 1 || !strings.Contains(pr.Body, "<!-- yugao:op=") {
		t.Fatalf("pending = %+v", pr)
	}
	if o, ok := w.bodyOp(t, id); !ok || o.State != "done" {
		t.Errorf("review body = %+v (%v)", o, ok)
	}
}

// The answer of the make is lost: the body is not put twice, nor a second pending review.
func TestAttackTheirsBodyLostMakeAnswer(t *testing.T) {
	t.Parallel()
	w, id, pv := stackedWithBody(t)
	pv.SendMode = readmodel.SendPending
	pv.Body.Selected = true
	if _, err := w.s.Publish.ApproveReview(ctx, user, pv); err != nil {
		t.Fatal(err)
	}
	w.fake.CutAfter("AddPendingReview", 1)
	for i := 0; i < 3; i++ {
		w.send(t)
	}
	if n := countWrites(w.pubFixture, "AddPendingReview"); n != 1 {
		t.Errorf("made %d pending reviews", n)
	}
	if n := countWrites(w.pubFixture, "UpdateReviewBody"); n != 0 {
		t.Errorf("edited the body %d times", n)
	}
	pr := w.pulls.PendingOf(2)
	if pr == nil || strings.Count(pr.Body, "全体の感想です") != 1 {
		t.Errorf("pending = %+v", pr)
	}
	if o, ok := w.bodyOp(t, id); !ok || o.State != "done" {
		t.Errorf("review body = %+v", o)
	}
}

// A pending review without a body there when the screen opens: no body may be picked.
func TestAttackTheirsBodyBlockedOnEmptyPending(t *testing.T) {
	t.Parallel()
	w, id, _ := stackedWithBody(t)
	w.pulls.SetPending(2, &fakegithub.Pending{ID: "PRR_b", Commit: w.head})
	pv := w.prepareReview(t, id)
	pv.SendMode = readmodel.SendPending
	pv.Body.Selected = true
	if !pv.BodyBlocked() || pv.BodyWhy() != outbox.ErrPendingNoBody.In(i18n.Ja) {
		t.Fatalf("blocked %v why %q", pv.BodyBlocked(), pv.BodyWhy())
	}
	if _, err := w.s.Publish.ApproveReview(ctx, user, pv); !errors.Is(err, app.ErrPendingNoBody) {
		t.Fatalf("approve = %v", err)
	}
	w.send(t)
	if len(w.pulls.Writes()) != 0 {
		t.Errorf("writes = %s", writeOps(w.pulls.Writes()))
	}
}

// A pending review with a body: the reason is the body's own.
func TestAttackTheirsBodyBlockedOnPendingWithBody(t *testing.T) {
	t.Parallel()
	w, id, _ := stackedWithBody(t)
	w.pulls.SetPending(2, &fakegithub.Pending{ID: "PRR_b", Body: "書きかけ", Commit: w.head})
	pv := w.prepareReview(t, id)
	pv.SendMode = readmodel.SendPending
	pv.Body.Selected = true
	if !pv.BodyBlocked() || pv.BodyWhy() != readmodel.MsgPendingHasBody {
		t.Fatalf("why %q", pv.BodyWhy())
	}
	if _, err := w.s.Publish.ApproveReview(ctx, user, pv); !errors.Is(err, app.ErrPendingHasBody) {
		t.Fatalf("approve = %v", err)
	}
}

// An empty pending review made in the browser after the approval: the body is held with why,
// nothing is written to it, and the lines are stacked on it.
func TestAttackTheirsBodyHeldWhenEmptyPendingAppears(t *testing.T) {
	t.Parallel()
	w, id, pv := stackedWithBody(t)
	pv.SendMode = readmodel.SendPending
	pv.Body.Selected = true
	pv.Lines[0].Selected = true
	if _, err := w.s.Publish.ApproveReview(ctx, user, pv); err != nil {
		t.Fatal(err)
	}
	w.pulls.SetPending(2, &fakegithub.Pending{ID: "PRR_b", Commit: w.head})
	w.send(t)
	if n := countWrites(w.pubFixture, "AddPendingReview") + countWrites(w.pubFixture, "UpdateReviewBody"); n != 0 {
		t.Errorf("writes = %s", writeOps(w.pulls.Writes()))
	}
	if pr := w.pulls.PendingOf(2); pr == nil || pr.Body != "" {
		t.Errorf("pending = %+v", pr)
	}
	o, ok := w.bodyOp(t, id)
	if !ok || o.State != "held" || string(o.Message) != outbox.ErrPendingNoBody.In(i18n.Ja) {
		t.Errorf("review body = %+v", o)
	}
}

// The body's draft written again after the approval (in the store: the screens refuse it while
// it is being sent): the pending review is made without it, and the body is held as changed
// since the approval, not as a pending review without a body (#42).
func TestTheirsBodyChangedAfterApprovalSaysSo(t *testing.T) {
	t.Parallel()
	w, id, pv := stackedWithBody(t)
	pv.SendMode = readmodel.SendPending
	pv.Body.Selected = true
	pv.Lines[0].Selected = true
	if _, err := w.s.Publish.ApproveReview(ctx, user, pv); err != nil {
		t.Fatal(err)
	}
	r, err := w.rawDB(t).ExecContext(ctx, `UPDATE gh_replies SET body = '書き直した感想です' WHERE body = '全体の感想です' AND state = 'draft'`)
	if err != nil {
		t.Fatal(err)
	}
	if n, _ := r.RowsAffected(); n != 1 {
		t.Fatalf("update: %d rows", n)
	}
	w.send(t)
	o, ok := w.bodyOp(t, id)
	if !ok || o.State != "held" || !strings.HasPrefix(string(o.Message), "承認したあとに内容が変わりました") {
		t.Errorf("review body = %+v", o)
	}
}

// A reply and a resolve sent at once, then a pending review appears before the send: the reply
// is stacked by GitHub, so it is recorded stacked, told so, and not sent twice.
func TestAttackTheirsReplyStackedByLatePending(t *testing.T) {
	t.Parallel()
	w := newThreadsFixture(t)
	mine := w.thread(t, "PRRT_mine")
	if _, err := w.s.Review.DraftReply(ctx, user, mine.ID, "確認しました"); err != nil {
		t.Fatal(err)
	}
	if _, err := w.s.Review.PickReply(ctx, user, mine.ID, true); err != nil {
		t.Fatal(err)
	}
	if _, err := w.s.Review.SetResolveOnSend(ctx, user, mine.ID, true); err != nil {
		t.Fatal(err)
	}
	pv := w.prepareReview(t, w.id)
	if pv.SubmitBlocked() {
		t.Fatal("blocked with no pending")
	}
	if _, err := w.s.Publish.ApproveReview(ctx, user, pv); err != nil {
		t.Fatal(err)
	}
	w.pulls.SetPending(2, &fakegithub.Pending{ID: "PRR_b", Commit: w.head})
	res := w.send(t)
	if !res.Stacked {
		t.Fatalf("send = %+v (%+v)", res, w.reviewOps(t, w.id))
	}
	w.send(t)
	if n := countWrites(w.pubFixture, "AddThreadReply"); n != 1 {
		t.Errorf("replied %d times", n)
	}
	if n := w.onPending(t, mine.ID); n != 1 {
		t.Errorf("on_pending = %d", n)
	}
}

// The screen refuses to send a reply at once while the viewer has a pending review.
func TestAttackTheirsReplyRefusedWithPendingOnScreen(t *testing.T) {
	t.Parallel()
	w := newThreadsFixture(t)
	mine := w.thread(t, "PRRT_mine")
	if _, err := w.s.Review.DraftReply(ctx, user, mine.ID, "確認しました"); err != nil {
		t.Fatal(err)
	}
	if _, err := w.s.Review.PickReply(ctx, user, mine.ID, true); err != nil {
		t.Fatal(err)
	}
	w.pulls.SetPending(2, &fakegithub.Pending{ID: "PRR_b", Commit: w.head})
	pv := w.prepareReview(t, w.id)
	if !pv.SubmitBlocked() {
		t.Fatal("not blocked")
	}
	if _, err := w.s.Publish.ApproveReview(ctx, user, pv); err == nil {
		t.Error("approved")
	}
	if n := len(w.pulls.Writes()); n != 0 {
		t.Errorf("writes = %s", writeOps(w.pulls.Writes()))
	}
}
