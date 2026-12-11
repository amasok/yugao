package wire

import (
	"testing"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/testsupport/fakegithub"
)

// #43 の 3・7: attacks on marking the stacked replies gone and opening the line thread again.

func (w *theirsFixture) onPendings(t *testing.T) []int {
	t.Helper()
	rows, err := w.rawDB(t).Query(`SELECT on_pending FROM gh_replies WHERE state = 'posted' ORDER BY rowid`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var out []int
	for rows.Next() {
		var n int
		if err := rows.Scan(&n); err != nil {
			t.Fatal(err)
		}
		out = append(out, n)
	}
	return out
}

func (w *theirsFixture) syncAgain(t *testing.T, id string) {
	t.Helper()
	w.s = w.open(t)
	if _, err := w.s.Sync.SyncPR(ctx, user, id, app.SyncOptions{Force: true}); err != nil {
		t.Fatal(err)
	}
}

func (w *theirsFixture) threadState(t *testing.T, thID string) string {
	t.Helper()
	th, err := w.s.Query.Thread(ctx, user, thID)
	if err != nil {
		t.Fatal(err)
	}
	return th.State
}

// stackedLine is drafted() with its line comment stacked on a pending review (sent).
func stackedLine(t *testing.T) (*theirsFixture, string, string) {
	t.Helper()
	w, thID := drafted(t)
	id := w.reviewID(t)
	pv := w.prepareReview(t, id)
	pv.SendMode = readmodel.SendPending
	pv.Lines[0].Selected = true
	if _, err := w.s.Publish.ApproveReview(ctx, user, pv); err != nil {
		t.Fatal(err)
	}
	if res := w.send(t); !res.Stacked {
		t.Fatalf("send = %+v", res)
	}
	return w, id, thID
}

// The pending review is still there with the comment: a sync marks nothing gone and opens
// no thread.
func TestFix43AttackStackedStaysWhilePendingHolds(t *testing.T) {
	t.Parallel()
	w, id, thID := stackedLine(t)
	before := w.threadState(t, thID)
	for i := 0; i < 2; i++ {
		w.syncAgain(t, id)
	}
	if got := w.onPendings(t); len(got) != 1 || got[0] != 1 {
		t.Errorf("on_pending = %v, want [1]", got)
	}
	if after := w.threadState(t, thID); after != before {
		t.Errorf("thread state %q -> %q", before, after)
	}
}

// Submitted in the browser: submitted (0), not gone, and the thread is not opened again.
func TestFix43AttackSubmittedIsNotGone(t *testing.T) {
	t.Parallel()
	w, id, thID := stackedLine(t)
	before := w.threadState(t, thID)
	w.pulls.SubmitPending(2)
	w.syncAgain(t, id)
	if got := w.onPendings(t); len(got) != 1 || got[0] != 0 {
		t.Errorf("on_pending = %v, want [0]", got)
	}
	if after := w.threadState(t, thID); after == "open" && before != "open" {
		t.Errorf("thread reopened after a submit: %q -> %q", before, after)
	}
}

// Deleted and made again with another pending review (no comment of ours): gone (2) and
// the thread is open again.
func TestFix43AttackPendingMadeAgainIsGone(t *testing.T) {
	t.Parallel()
	w, id, thID := stackedLine(t)
	w.pulls.DeletePending(2)
	w.pulls.SetPending(2, &fakegithub.Pending{ID: "PRR_again", Commit: w.head})
	w.syncAgain(t, id)
	if got := w.onPendings(t); len(got) != 1 || got[0] != 2 {
		t.Errorf("on_pending = %v, want [2]", got)
	}
	if st := w.threadState(t, thID); st != "open" {
		t.Errorf("thread state = %q, want open", st)
	}
	// A second sync changes nothing more.
	w.syncAgain(t, id)
	if got := w.onPendings(t); len(got) != 1 || got[0] != 2 {
		t.Errorf("on_pending after 2nd sync = %v", got)
	}
}

// A review body stacked with a line, the pending review still there: neither is gone.
func TestFix43AttackBodyStaysWhilePendingThere(t *testing.T) {
	t.Parallel()
	w, id, pv := stackedWithBody(t)
	pv.SendMode = readmodel.SendPending
	pv.Body.Selected = true
	pv.Lines[0].Selected = true
	if _, err := w.s.Publish.ApproveReview(ctx, user, pv); err != nil {
		t.Fatal(err)
	}
	w.send(t)
	for i := 0; i < 2; i++ {
		w.syncAgain(t, id)
	}
	for _, n := range w.onPendings(t) {
		if n == 2 {
			t.Fatalf("on_pending = %v: something was marked gone though the pending review is there", w.onPendings(t))
		}
	}
	// Then the pending review is submitted: the body is read as a review and is submitted (0).
	w.pulls.SubmitPending(2)
	w.syncAgain(t, id)
	for _, n := range w.onPendings(t) {
		if n != 0 {
			t.Errorf("on_pending after the submit = %v", w.onPendings(t))
		}
	}
}
