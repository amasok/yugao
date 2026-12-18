package app

import (
	"context"
	"regexp"
	"testing"

	"github.com/amasok/yugao/internal/readmodel"
)

// review_pr's pending review and recorded.ops[].url / pending (hub-feed design.md 1.3,
// #214): stacked, then submitted, then read back by the sync.

var reviewPlaceRE = regexp.MustCompile(`^https://github\.com/acme/api/pull/2#(discussion_r|pullrequestreview-|issuecomment-)[0-9]+$`)

// showRecordedOf reads change id's approval show with acme/api registered.
func (w *theirsFix) showRecordedOf(t *testing.T, id string) *readmodel.ApprovalRecorded {
	t.Helper()
	show := NewApprovalShow(approvalOpenerFix{w.sendFix}, w.hgit, w.clock, "/home/x", nil).WithRegisteredRepo(fixedRegistry("acme/api"))
	a, err := show.Show(context.Background(), id)
	if err != nil {
		t.Fatal(err)
	}
	if a.Recorded == nil {
		t.Fatalf("no record: %+v", a)
	}
	return a.Recorded
}

// A line comment stacked on the pending review: pending, no url; once the review is
// submitted and read back: a url on the registered page, no pending. Version 1 too.
func TestAttackReviewLineStackedThenSubmitted(t *testing.T) {
	t.Parallel()
	w, id, _ := drafted(t)
	w.approveLine(t, id, readmodel.SendPending)
	if res := w.send(t); len(res.Reviewed) != 1 || !res.Stacked {
		t.Fatalf("send = %+v", res)
	}
	r := w.showRecordedOf(t, id)
	lines := opsWith(r, "review_thread")
	if len(lines) != 1 || !lines[0].Pending || lines[0].URL != "" {
		t.Fatalf("stacked = %+v", r.Ops)
	}
	for _, o := range r.Ops {
		if o.URL != "" {
			t.Errorf("a url while stacked: %+v", o)
		}
	}
	// A sync before the submit changes nothing.
	w.syncTheirs(t, id)
	if o := opsWith(w.showRecordedOf(t, id), "review_thread"); len(o) != 1 || !o[0].Pending || o[0].URL != "" {
		t.Errorf("after a sync = %+v", o)
	}
	w.hub.submitPending(2)
	w.syncTheirs(t, id)
	r = w.showRecordedOf(t, id)
	if o := opsWith(r, "review_thread"); len(o) != 1 || o[0].Pending || !reviewPlaceRE.MatchString(o[0].URL) {
		t.Errorf("submitted = %+v", r.Ops)
	}
	show := NewApprovalShow(approvalOpenerFix{w.sendFix}, w.hgit, w.clock, "/home/x", nil).WithRegisteredRepo(fixedRegistry("acme/api"))
	a, err := show.ShowAt(context.Background(), id, 1)
	if err != nil || a.Recorded == nil {
		t.Fatalf("version 1: %+v, %v", a, err)
	}
	if o := opsWith(a.Recorded, "review_thread"); len(o) != 1 || !reviewPlaceRE.MatchString(o[0].URL) {
		t.Errorf("version 1 = %+v", o)
	}
}

// The review's body made with the pending review is no operation of its own.
func TestAttackReviewBodyMadeWithPending(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	w := newTheirsFix(t)
	id := w.start(t)
	w.bodyDrafted(t, id, "本文です")
	pv := w.prepareReview(t, id)
	pv.SendMode = readmodel.SendPending
	if pv.Body == nil || !pv.Body.Selected {
		t.Fatalf("body = %+v", pv.Body)
	}
	if _, err := w.publish.ApproveReview(ctx, pubUser, pv); err != nil {
		t.Fatal(err)
	}
	w.send(t)
	// The body goes with the pending review's make (pending_review): no review_body op,
	// and nothing is placed before or after the submit.
	w.hub.submitPending(2)
	w.syncTheirs(t, id)
	for _, o := range w.showRecordedOf(t, id).Ops {
		if o.URL != "" || o.Pending {
			t.Errorf("placed: %+v", o)
		}
	}
}

// A review submitted at once (not stacked): submit_review has a url of the review and the
// line has one of the line; nothing is pending.
func TestAttackReviewSubmittedAtOnce(t *testing.T) {
	t.Parallel()
	w, id, _ := drafted(t)
	w.approveLine(t, id, "")
	if res := w.send(t); len(res.Reviewed) != 1 {
		t.Fatalf("send = %+v", res)
	}
	r := w.showRecordedOf(t, id)
	for _, o := range r.Ops {
		if o.Pending {
			t.Errorf("pending: %+v", o)
		}
	}
	if o := opsWith(r, "submit_review"); len(o) != 1 || !regexp.MustCompile(`#pullrequestreview-[0-9]+$`).MatchString(o[0].URL) || !reviewPlaceRE.MatchString(o[0].URL) {
		t.Errorf("submit = %+v", r.Ops)
	}
}

// A stacked reply with no gh_replies row (the draft changed before the send): still
// pending from the operation alone, and linked once submitted.
func TestAttackStackedReplyWithoutRow(t *testing.T) {
	t.Parallel()
	f, _, _ := fixed(t)
	f.approvePending(t, false)
	if res := f.send(t); len(res.Responded) == 0 {
		t.Fatalf("send = %+v", res)
	}
	f.exec(t, `DELETE FROM gh_replies`)
	if o := opsWith(f.showRecorded(t, fixedRegistry("acme/api")), "reply_thread"); len(o) != 1 || !o[0].Pending || o[0].URL != "" {
		t.Fatalf("stacked = %+v", o)
	}
	f.hub.submitPending(1)
	f.syncPR(t)
	if o := opsWith(f.showRecorded(t, fixedRegistry("acme/api")), "reply_thread"); len(o) != 1 || o[0].Pending || !placeRE.MatchString(o[0].URL) {
		t.Errorf("submitted = %+v", o)
	}
}

// The pending review deleted on GitHub: what was stacked is neither pending nor linked.
func TestAttackReviewStackedThenDeleted(t *testing.T) {
	t.Parallel()
	w, id, _ := drafted(t)
	w.approveLine(t, id, readmodel.SendPending)
	w.send(t)
	w.hub.deletePending(2)
	w.syncTheirs(t, id)
	for _, o := range w.showRecordedOf(t, id).Ops {
		if o.URL != "" {
			t.Errorf("url of a deleted pending review: %+v", o)
		}
	}
}
