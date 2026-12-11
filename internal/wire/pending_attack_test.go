package wire

import (
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/domain/outbox"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/testsupport/fakegithub"
)

// Attacks on stacking the replies on the viewer's pending review (stage 1 of review-others).

// Not the viewer's pending review is nobody's to add to: it is not shown, nothing goes to it.
func TestPendingAttackForeignAuthorIgnored(t *testing.T) {
	t.Parallel()
	f, _, _ := fixed(t)
	conv := f.convThread(t)
	if _, err := f.s.Review.DraftReply(ctx, user, conv.ID, "全体へのお返事"); err != nil {
		t.Fatal(err)
	}
	if _, err := f.s.Review.PickReply(ctx, user, conv.ID, true); err != nil {
		t.Fatal(err)
	}
	f.pulls.SetPending(1, &fakegithub.Pending{ID: "PRR_stranger", Author: "stranger"})
	pv := f.preparePending(t, false)
	if pv.PendingReview != nil {
		t.Fatalf("a stranger's pending review is shown: %+v", pv.PendingReview)
	}
	if _, err := f.s.Publish.ApproveRespond(ctx, user, pv); err != nil {
		t.Fatal(err)
	}
	f.send(t)
	for _, w := range f.pulls.Writes() {
		if w.Review == "PRR_stranger" || w.Target == "PRR_stranger" {
			t.Errorf("wrote to the stranger's pending review: %+v", w)
		}
	}
	if pr := f.pulls.PendingOf(1); pr == nil || pr.Body != "" {
		t.Errorf("pending review = %+v", pr)
	}
}

// Submitted in the browser between the make and the reply: the reply is held, not added to
// a new review and not sent as a comment.
func TestPendingAttackSubmittedBeforeTheReply(t *testing.T) {
	t.Parallel()
	f, _, _ := fixed(t)
	stopAtReply(t, f)
	f.pulls.SubmitPending(1)
	if err := f.s.Publish.Retry(ctx, user, f.change); err != nil {
		t.Fatal(err)
	}
	f.send(t)
	if n := countWrites(f, "AddThreadReply"); n != 0 {
		t.Fatalf("replied %d times (%s)", n, f.states(t))
	}
	if n := countWrites(f, "AddPendingReview"); n != 1 {
		t.Errorf("made %d pending reviews", n)
	}
	if n := countWrites(f, "AddPRComment"); n != 0 {
		t.Errorf("commented %d times", n)
	}
	if f.pulls.PendingOf(1) != nil {
		t.Error("a pending review was made after the submit")
	}
}

// The answer of the reply to the pending review is lost: it is not stacked twice.
func TestPendingAttackLostReplyAnswer(t *testing.T) {
	t.Parallel()
	f, line, _ := fixed(t)
	f.approvePending(t, false)
	f.fake.CutAfter("AddThreadReply", 1)
	f.send(t)
	for i := 0; i < 2; i++ {
		f.send(t)
	}
	if n := countWrites(f, "AddThreadReply"); n != 1 {
		t.Errorf("replied %d times (%s)", n, f.states(t))
	}
	if n := countWrites(f, "AddPendingReview"); n != 1 {
		t.Errorf("made %d pending reviews", n)
	}
	if got, err := f.s.Query.Thread(ctx, user, line.ID); err != nil || got.ReplyDraft == nil || got.ReplyDraft.State != "posted" {
		t.Errorf("reply = %+v, %v (%s)", got.ReplyDraft, err, f.states(t))
	}
}

// The answer of the review body's write is lost: it is found by its marker and not
// written again (nor written over).
func TestPendingAttackLostBodyAnswer(t *testing.T) {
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
	// The body goes with the pending review's make (#37): its answer is lost.
	f.fake.CutAfter("AddPendingReview", 1)
	f.send(t)
	for i := 0; i < 2; i++ {
		f.send(t)
	}
	if n := countWrites(f, "AddPendingReview"); n != 1 {
		t.Errorf("made %d times (%s)", n, f.states(t))
	}
	if n := countWrites(f, "UpdateReviewBody"); n != 0 {
		t.Errorf("wrote the body %d times (%s)", n, f.states(t))
	}
	for _, o := range f.ops(t) {
		if o.Kind == string(outbox.KindReviewBody) && o.State != "done" {
			t.Errorf("review body = %+v", o)
		}
	}
	pr := f.pulls.PendingOf(1)
	if pr == nil || strings.Count(pr.Body, "全体へのお返事") != 1 {
		t.Errorf("pending review = %+v", pr)
	}
	if n := countWrites(f, "AddThreadReply"); n != 1 {
		t.Errorf("replied %d times", n)
	}
}

// The answer of the make is lost and the pending review is deleted in the browser: nothing
// is stacked twice and nothing goes to a review that is not the viewer's now.
func TestPendingAttackLostMakeThenDeleted(t *testing.T) {
	t.Parallel()
	f, _, _ := fixed(t)
	f.approvePending(t, false)
	f.fake.CutAfter("AddPendingReview", 1)
	f.send(t)
	f.pulls.DeletePending(1)
	for i := 0; i < 3; i++ {
		f.send(t)
	}
	if n := countWrites(f, "AddThreadReply"); n > 1 {
		t.Errorf("replied %d times (%s)", n, f.states(t))
	}
	if n := countWrites(f, "AddPendingReview"); n > 2 {
		t.Errorf("made %d pending reviews", n)
	}
	for _, w := range f.pulls.Writes() {
		if w.Op == "AddThreadReply" {
			if pr := f.pulls.PendingOf(1); pr == nil || w.Review != pr.ID {
				t.Errorf("reply went to %q, pending now %+v", w.Review, pr)
			}
		}
	}
}

// An incomplete reading does not tell the stacked replies gone, even when it saw no pending
// review; a complete one does.
func TestPendingAttackIncompleteReadNotGone(t *testing.T) {
	t.Parallel()
	f, line, _ := fixed(t)
	f.approvePending(t, false)
	if res := f.send(t); len(res.Responded) == 0 {
		t.Fatalf("send = %+v (%s)", res, f.states(t))
	}
	f.pulls.DeletePending(1)
	// More than 40 queries: the reading is not complete.
	f.pulls.EditReview(1, func(r *fakegithub.ReviewData) {
		r.Threads = nil
		for i := 0; i < 60; i++ {
			var cs []fakegithub.Comment
			for j := 0; j < 150; j++ {
				cs = append(cs, fakegithub.Comment{Author: "rev", Body: "x"})
			}
			r.Threads = append(r.Threads, fakegithub.Thread{Path: "a.go", Line: 2, Comments: cs})
		}
	})
	if res := f.sync(t); res.Complete {
		t.Fatalf("complete: %+v", res)
	}
	if n := f.onPending(t, line.ID); n != int(review.StackedPending) {
		t.Fatalf("on_pending = %d after an incomplete reading", n)
	}
	f.pulls.EditReview(1, func(r *fakegithub.ReviewData) { r.Threads = nil })
	if res := f.sync(t); !res.Complete {
		t.Fatalf("not complete: %+v", res)
	}
	if n := f.onPending(t, line.ID); n != int(review.GonePending) {
		t.Errorf("on_pending = %d after a complete reading", n)
	}
	// A gone one is not made stacked again by another sync.
	f.sync(t)
	if n := f.onPending(t, line.ID); n != int(review.GonePending) {
		t.Errorf("on_pending = %d", n)
	}
}

// Submitting the review with a stacked reply and a stacked body tells both submitted (0),
// and a later deletion does not turn them gone.
func TestPendingAttackSubmitBothThenNothing(t *testing.T) {
	t.Parallel()
	f, line, _ := fixed(t)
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
	f.pulls.SubmitPending(1)
	f.sync(t)
	for _, id := range []string{line.ID, conv.ID} {
		if n := f.onPending(t, id); n != int(review.NotPending) {
			t.Errorf("%s on_pending = %d", id, n)
		}
	}
	f.sync(t)
	for _, id := range []string{line.ID, conv.ID} {
		if n := f.onPending(t, id); n != int(review.NotPending) {
			t.Errorf("%s on_pending = %d after another sync", id, n)
		}
	}
}

// A stacked reply is never sent again after the submit: a retry of the approval's rows
// writes nothing.
func TestPendingAttackNoSendAfterSubmit(t *testing.T) {
	t.Parallel()
	f, _, _ := fixed(t)
	f.approvePending(t, false)
	f.send(t)
	n := len(f.pulls.Writes())
	f.pulls.SubmitPending(1)
	f.sync(t)
	f.send(t)
	if len(f.pulls.Writes()) != n {
		t.Errorf("sent again: %s", writeOps(f.pulls.Writes()[n:]))
	}
}

// What the approval says about how it sends is signed: the rows written from elsewhere to
// send at once, to another commit, or to stack as another kind are not sent.
func TestPendingAttackSendModeTampered(t *testing.T) {
	t.Parallel()
	for name, q := range map[string]string{
		"send mode removed":     `UPDATE outbox SET payload = json_remove(payload, '$.send_mode')`,
		"send mode submit":      `UPDATE outbox SET payload = json_set(payload, '$.send_mode', 'submit')`,
		"pending commit":        `UPDATE outbox SET payload = json_set(payload, '$.pending_commit', 'cafe')`,
		"reply not stacked":     `UPDATE outbox SET payload = json_remove(payload, '$.pending') WHERE kind = 'reply_thread'`,
		"pending review as req": `UPDATE outbox SET kind = 'request_reviews' WHERE kind = 'pending_review'`,
	} {
		t.Run(name, func(t *testing.T) {
			f, _, _ := fixed(t)
			f.approvePending(t, false)
			if _, err := f.rawDB(t).Exec(q); err != nil {
				t.Fatal(err)
			}
			f.send(t)
			if n := len(f.pulls.Writes()); n != 0 {
				t.Errorf("sent %s (%s)", writeOps(f.pulls.Writes()), f.states(t))
			}
		})
	}
}

// An unknown send mode, in the settings or on the screen, is not an approval to stack, and
// nothing unknown is shown.
func TestPendingAttackUnknownSendMode(t *testing.T) {
	t.Parallel()
	f, _, _ := fixed(t)
	f.s.Publish.WithSendMode("draft\x1b]52;c;x\x07")
	f.s.Query.WithSendMode("draft\x1b]52;c;x\x07")
	pv := f.prepareRespond(t)
	if pv.SendMode != readmodel.SendSubmit {
		t.Errorf("send mode = %q", pv.SendMode)
	}
	d, err := f.s.Query.Detail(ctx, agent, f.change)
	if err != nil {
		t.Fatal(err)
	}
	if d.PR != nil && d.PR.SendMode != "" && d.PR.SendMode != "submit" {
		t.Errorf("get_review shows send mode %q", d.PR.SendMode)
	}
	ops, err := f.s.Publish.ApproveRespond(ctx, user, pv)
	if err != nil {
		t.Fatal(err)
	}
	for _, o := range ops {
		if o.Kind == outbox.KindPendingReview || o.Respond.Mode != "" {
			t.Errorf("approved to stack: %+v", o.Respond)
		}
	}
}

// The agent cannot approve to stack, nor change the send mode of an approval.
func TestPendingAttackAgentCannotApprove(t *testing.T) {
	t.Parallel()
	f, _, _ := fixed(t)
	pv := f.preparePending(t, false)
	if _, err := f.s.Publish.ApproveRespond(ctx, mcp, pv); err == nil {
		t.Fatal("an agent approved to stack")
	}
	if len(f.pulls.Writes()) != 0 {
		t.Errorf("writes = %s", writeOps(f.pulls.Writes()))
	}
}
