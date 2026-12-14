package wire

import (
	"errors"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/domain/outbox"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/testsupport/fakegithub"
)

// What GitHub was seen to do (#37), through the fake GitHub that now does the same.

// Approved with no pending review, and one without a body made in the browser before it is
// sent: GitHub would refuse a body on it, so the conversation's reply is held with why and
// nothing writes a body; the replies are stacked on it.
func TestPendingEmptyAfterApprovalHoldsBody(t *testing.T) {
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
	f.pulls.SetPending(1, &fakegithub.Pending{ID: "PRR_b"})
	f.send(t)
	if n := countWrites(f, "AddPendingReview") + countWrites(f, "UpdateReviewBody"); n != 0 {
		t.Fatalf("writes = %s", writeOps(f.pulls.Writes()))
	}
	if pr := f.pulls.PendingOf(1); pr == nil || pr.Body != "" {
		t.Errorf("pending = %+v", pr)
	}
	held := false
	for _, o := range f.ops(t) {
		if o.Kind == string(outbox.KindReviewBody) && o.State == "held" && string(o.Message) == outbox.ErrPendingNoBody.In(i18n.Ja) {
			held = true
		}
	}
	if !held {
		t.Errorf("ops = %+v", f.ops(t))
	}
	for _, w := range f.pulls.Writes() {
		if w.Op == "AddThreadReply" && w.Review != "PRR_b" {
			t.Errorf("reply went to %q", w.Review)
		}
	}
}

// Sent at once while the viewer has a pending review: the screen stops it, as the review
// of another person's pull request does (GitHub would stack the reply on it).
func TestSubmitRefusedWithPendingOnScreen(t *testing.T) {
	t.Parallel()
	f, _, _ := fixed(t)
	f.pulls.SetPending(1, &fakegithub.Pending{ID: "PRR_b"})
	pv := f.prepareRespond(t)
	if pv.IsPending() || !pv.SubmitBlocked() {
		t.Fatalf("mode %q, pending = %+v", pv.SendMode, pv.PendingReview)
	}
	if _, err := f.s.Publish.ApproveRespond(ctx, user, pv); !errors.Is(err, app.ErrPendingExists) {
		t.Fatalf("approve = %v", err)
	}
	if ws := f.pulls.Writes(); len(ws) != 0 {
		t.Errorf("writes = %s", writeOps(ws))
	}
}

// The same, with the reply's answer lost: the look finds it in the pending review and
// records it stacked, not sent at once; it is not sent again.
func TestSubmitStackedFoundByTheLook(t *testing.T) {
	t.Parallel()
	f, line, _ := fixed(t)
	if _, err := f.s.Publish.ApproveRespond(ctx, user, f.prepareRespond(t)); err != nil {
		t.Fatal(err)
	}
	f.pulls.SetPending(1, &fakegithub.Pending{ID: "PRR_b"})
	f.fake.CutAfter("AddThreadReply", 1)
	f.send(t)
	for i := 0; i < 2; i++ {
		f.send(t)
	}
	if n := countWrites(f, "AddThreadReply"); n != 1 {
		t.Fatalf("replied %d times (%s)", n, f.states(t))
	}
	if n := f.onPending(t, line.ID); n != 1 {
		t.Errorf("on_pending = %d (%s)", n, f.states(t))
	}
}

// A pending review made after an approval to send at once: GitHub stacks the reply on it.
// The reply is recorded stacked (on_pending) and the user told so; it is not sent twice.
func TestSubmitStackedByAPendingAfterApproval(t *testing.T) {
	t.Parallel()
	f, line, _ := fixed(t)
	pv := f.prepareRespond(t)
	if pv.SubmitBlocked() {
		t.Fatal("blocked with no pending review")
	}
	if _, err := f.s.Publish.ApproveRespond(ctx, user, pv); err != nil {
		t.Fatal(err)
	}
	f.pulls.SetPending(1, &fakegithub.Pending{ID: "PRR_b"})
	res := f.send(t)
	if len(res.Responded) == 0 || !res.Stacked {
		t.Fatalf("send = %+v (%s)", res, f.states(t))
	}
	f.send(t)
	if n := countWrites(f, "AddThreadReply"); n != 1 {
		t.Fatalf("replied %d times", n)
	}
	for _, w := range f.pulls.Writes() {
		if w.Op == "AddThreadReply" && w.Review != "" {
			t.Errorf("sent at once with a review's id %q", w.Review)
		}
	}
	if n := f.onPending(t, line.ID); n != 1 {
		t.Errorf("on_pending = %d", n)
	}
	// Submitted in the browser: the sync reads it as sent.
	f.pulls.SubmitPending(1)
	f.sync(t)
	if n := f.onPending(t, line.ID); n != 0 {
		t.Errorf("on_pending after the submit = %d", n)
	}
	if !strings.Contains(f.states(t), "done") {
		t.Errorf("states = %s", f.states(t))
	}
}
