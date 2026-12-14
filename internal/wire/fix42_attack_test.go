package wire

import (
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/domain/outbox"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/testsupport/fakegithub"
)

// Attacks on #42 (8, 10) through the fake GitHub.

// 10, the respond_pr way: the conversation's reply is stacked on a draft review as its body;
// the draft is written again after the approval, so the body is held as changed since the
// approval, not as a pending review without a body.
func TestAttackRespondBodyChangedAfterApprovalSaysSo(t *testing.T) {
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
	r, err := f.rawDB(t).ExecContext(ctx, `UPDATE gh_replies SET body = '書き直したお返事' WHERE thread_id = ? AND state IN ('draft', 'queued', 'sending')`, conv.ID)
	if err != nil {
		t.Fatal(err)
	}
	if n, _ := r.RowsAffected(); n != 1 {
		t.Fatalf("update: %d rows", n)
	}
	f.send(t)
	held := ""
	for _, o := range f.ops(t) {
		if o.Kind == string(outbox.KindReviewBody) {
			held = o.State + ":" + string(o.Message)
		}
	}
	if !strings.HasPrefix(held, "held:承認したあとに内容が変わりました") {
		t.Errorf("review body = %q (ops %+v)", held, f.ops(t))
	}
}

// 10: nothing changed, a pending review without a body made in the browser: the old reason stays.
func TestAttackRespondBodyUnchangedKeepsOldReason(t *testing.T) {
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
	for _, o := range f.ops(t) {
		if o.Kind == string(outbox.KindReviewBody) && o.State == "held" && string(o.Message) != outbox.ErrPendingNoBody.In(i18n.Ja) {
			t.Errorf("reason = %q", o.Message)
		}
	}
}

// 8: a reply and a line comment in one approval to review is a review (Reviewed), not Responded.
func TestAttackMixedReviewAndReplyStaysReviewed(t *testing.T) {
	t.Parallel()
	w := newThreadsFixture(t)
	mine := w.thread(t, "PRRT_mine")
	if _, err := w.s.Review.DraftReply(ctx, user, mine.ID, "確認しました"); err != nil {
		t.Fatal(err)
	}
	if _, err := w.s.Review.PickReply(ctx, user, mine.ID, true); err != nil {
		t.Fatal(err)
	}
	if _, err := w.draftAt(t, w.id, app.DraftAtInput{Path: "b.go", Line: 1, Body: "ここも"}); err != nil {
		t.Fatal(err)
	}
	pv := w.prepareReview(t, w.id)
	if len(pv.Lines) != 1 || len(pv.Replies) != 1 {
		t.Fatalf("lines %d replies %d", len(pv.Lines), len(pv.Replies))
	}
	pv.Lines[0].Selected = true
	if _, err := w.s.Publish.ApproveReview(ctx, user, pv); err != nil {
		t.Fatal(err)
	}
	res := w.send(t)
	if len(res.Reviewed) != 1 || len(res.Responded) != 0 {
		t.Fatalf("send = %+v (%+v)", res, w.reviewOps(t, w.id))
	}
}
