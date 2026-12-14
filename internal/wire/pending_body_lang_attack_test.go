package wire

import (
	"errors"
	"testing"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/domain/outbox"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/testsupport/fakegithub"
)

// Attacks on stage 3 of #46: the callers compare a held reason with the one written in
// i18n.Default() (heldBodyWhy, the screen's BodyWhy); with English as the default they must
// still come out the same as with Japanese.

// inEnglish makes English the default language until t ends (the tests that call it run
// in a process of their own: inOwnProcess).
func inEnglish(t *testing.T) {
	t.Helper()
	i18n.SetDefaultForTests(t, i18n.En)
}

// The screen refuses a body on an empty pending review with the English reason, and the
// error still is app.ErrPendingNoBody.
func TestEnglishBodyBlockedOnEmptyPending(t *testing.T) {
	if !inOwnProcess(t) {
		return
	}
	inEnglish(t)
	w, id, _ := stackedWithBody(t)
	w.pulls.SetPending(2, &fakegithub.Pending{ID: "PRR_b", Commit: w.head})
	pv := w.prepareReview(t, id)
	pv.SendMode = readmodel.SendPending
	pv.Body.Selected = true
	if !pv.BodyBlocked() || pv.BodyWhy() != outbox.ErrPendingNoBody.In(i18n.En) || i18n.HasJapanese(pv.BodyWhy()) {
		t.Fatalf("blocked %v why %q", pv.BodyBlocked(), pv.BodyWhy())
	}
	_, err := w.s.Publish.ApproveReview(ctx, user, pv)
	if !errors.Is(err, app.ErrPendingNoBody) {
		t.Fatalf("approve = %v", err)
	}
	if got := i18n.Message(i18n.En, err); i18n.HasJapanese(got) {
		t.Errorf("error in English = %q", got)
	}
	if got := i18n.Message(i18n.Ja, err); got != outbox.ErrPendingNoBody.In(i18n.Ja) {
		t.Errorf("error in Japanese = %q", got)
	}
}

// An empty pending review appears after the approval: the body is held with the reason in
// the language of the process, and nothing is written.
func TestEnglishBodyHeldWhenEmptyPendingAppears(t *testing.T) {
	if !inOwnProcess(t) {
		return
	}
	inEnglish(t)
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
	o, ok := w.bodyOp(t, id)
	if !ok || o.State != "held" || string(o.Message) != outbox.ErrPendingNoBody.In(i18n.En) {
		t.Errorf("review body = %+v", o)
	}
}

// The body's draft changed after the approval: the held reason is the "changed" one, not the
// pending one, whatever the language (heldBodyWhy's comparison with the English reason).
func TestEnglishBodyChangedAfterApprovalIsNotTakenForEmptyPending(t *testing.T) {
	if !inOwnProcess(t) {
		return
	}
	inEnglish(t)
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
	if !ok || o.State != "held" || string(o.Message) == outbox.ErrPendingNoBody.In(i18n.En) {
		t.Errorf("review body = %+v", o)
	}
}
