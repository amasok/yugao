package wire

import (
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/testsupport/fakegithub"
)

// Sending the review of another person's pull request (openspec/changes/archive/2026-12-06-review-others
// design-review.md, tasks 3.1〜3.9), through the fake GitHub: the agent drafts line comments,
// only the user picks the kind and approves, and GitHub gets it once.

// drafted is newTheirs with the change started, handed to the agent, a line comment drafted
// by the agent on b.go:1 and the turn given back.
func drafted(t *testing.T) (*theirsFixture, string) {
	t.Helper()
	w := newTheirs(t)
	c := w.start(t)
	giveTheirs(t, w, string(c.ID))
	th, _, err := w.s.Review.DraftReplyAt(ctx, agent, app.DraftAtInput{Change: string(c.ID), Path: "b.go", Line: 1, Body: "名前が分かりにくい"})
	if err != nil {
		t.Fatalf("draft at: %v", err)
	}
	if _, _, err := w.s.Review.RequestReview(ctx, agent, "", string(c.ID), "読みました"); err != nil {
		t.Fatal(err)
	}
	return w, string(th.ID)
}

// giveTheirs gives the change to the agent with a whole comment of the user's.
func giveTheirs(t *testing.T, w *theirsFixture, id string) {
	t.Helper()
	if _, err := w.s.Review.AddComment(ctx, user, app.CommentInput{Change: id, Body: "読んで"}); err != nil {
		t.Fatal(err)
	}
	if _, err := w.s.Review.HandOff(ctx, user, id); err != nil {
		t.Fatal(err)
	}
}

func (w *theirsFixture) prepareReview(t *testing.T, id string) readmodel.ReviewPreview {
	t.Helper()
	pv, err := w.s.Publish.PrepareReview(ctx, user, id, false)
	if err != nil {
		t.Fatalf("prepare review: %v", err)
	}
	return pv
}

func (w *theirsFixture) reviewOps(t *testing.T, id string) []readmodel.PublishOp {
	t.Helper()
	ov, err := w.s.Query.Overview(ctx, user, id)
	if err != nil {
		t.Fatal(err)
	}
	return ov.Outbox
}

func reviewWrites(ws []fakegithub.ReviewWrite) string {
	var s []string
	for _, w := range ws {
		s = append(s, w.Op)
	}
	return strings.Join(s, ",")
}

// The agent's line draft goes as one submitted review of the kind the user picked, on the
// head, with the marker; a second send sends nothing more.
func TestReviewSubmittedOnce(t *testing.T) {
	t.Parallel()
	w, thread := drafted(t)
	id := w.reviewID(t)
	pv := w.prepareReview(t, id)
	if len(pv.Lines) != 1 || !pv.Lines[0].CanSend || pv.Lines[0].Path != "b.go" || pv.Lines[0].Line != 1 {
		t.Fatalf("lines = %+v", pv.Lines)
	}
	if pv.Event != readmodel.ReviewComment {
		t.Errorf("event at first = %q", pv.Event)
	}
	pv.Lines[0].Selected = true
	pv.Event, pv.EventPicked = readmodel.ReviewRequestChanges, true
	if _, err := w.s.approveScreen(ctx, user, pv); err != nil {
		t.Fatalf("approve: %v", err)
	}
	res := w.send(t)
	if len(res.Reviewed) != 1 {
		t.Fatalf("send = %+v (%+v)", res, w.reviewOps(t, id))
	}
	ws := w.pulls.ReviewWrites()
	if reviewWrites(ws) != "SubmitReview" {
		t.Fatalf("writes = %s", reviewWrites(ws))
	}
	got := ws[0]
	if got.Event != "REQUEST_CHANGES" || got.Commit != w.head || len(got.Threads) != 1 {
		t.Fatalf("review = %+v", got)
	}
	if th := got.Threads[0]; th.Path != "b.go" || th.Line != 1 || !strings.Contains(th.Body, "名前が分かりにくい") ||
		!strings.Contains(th.Body, "<!-- yugao:op=") {
		t.Errorf("thread = %+v", th)
	}
	w.send(t)
	if n := len(w.pulls.ReviewWrites()); n != 1 {
		t.Errorf("sent %d times", n)
	}
	view, err := w.s.Query.Thread(ctx, user, thread)
	if err != nil {
		t.Fatal(err)
	}
	if view.ReplyDraft != nil && view.ReplyDraft.State == "draft" {
		t.Errorf("the draft is still a draft: %+v", view.ReplyDraft)
	}
}

// reviewID is the theirs change's id.
func (w *theirsFixture) reviewID(t *testing.T) string {
	t.Helper()
	c, err := w.s.Query.Overview(ctx, user, "pr:2")
	if err != nil {
		t.Fatal(err)
	}
	return c.ID
}
