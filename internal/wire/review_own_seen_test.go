package wire

import (
	"testing"
	"time"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/testsupport/fakegithub"
)

// #88: the review the user sent (its body and its line comments) comes back on the next
// sync as the viewer's own comments; they are not counted as new. Another person's comment
// still is.

func (w *theirsFixture) board(t *testing.T, id string) *readmodel.GHBoard {
	t.Helper()
	ov, err := w.s.Query.Overview(ctx, user, id)
	if err != nil {
		t.Fatal(err)
	}
	if ov.GH == nil {
		t.Fatal("no pull request side")
	}
	return ov.GH
}

func TestOwnReviewNotNewAfterSync(t *testing.T) {
	t.Parallel()
	w, _ := drafted(t)
	id := w.reviewID(t)
	conv := w.convThread(t, id)
	if _, err := w.s.Review.DraftReply(ctx, user, conv.ID, "全体として良いと思います"); err != nil {
		t.Fatal(err)
	}
	pv := w.prepareReview(t, id)
	if pv.Body == nil || len(pv.Lines) != 1 {
		t.Fatalf("body = %+v, lines = %+v", pv.Body, pv.Lines)
	}
	pv.Body.Selected, pv.Lines[0].Selected = true, true
	if _, err := w.s.Publish.ApproveReview(ctx, user, pv); err != nil {
		t.Fatalf("approve: %v", err)
	}
	if res := w.send(t); len(res.Reviewed) != 1 {
		t.Fatalf("send = %+v (%+v)", res, w.reviewOps(t, id))
	}
	res, err := w.s.Sync.SyncPR(ctx, user, id, app.SyncOptions{Force: true})
	if err != nil {
		t.Fatal(err)
	}
	// The viewer's own comments are no news to tell (#90); that they were read is told
	// by the thread below.
	if res.NewComments != 0 {
		t.Fatalf("own review counted in the sync's new comments: %+v", res)
	}
	if b := w.board(t, id); b.New != 0 || b.NewComments != 0 {
		t.Fatalf("own review counted as new: %+v", b)
	}
	view, err := w.s.Query.Thread(ctx, user, conv.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(view.Comments) == 0 {
		t.Fatal("the review body did not come in")
	}
	for _, c := range view.Comments {
		if c.New {
			t.Errorf("own comment new: %+v", c)
		}
	}

	// The viewer's own line comment edited on GitHub is new again: the editor may be
	// another with write access.
	edit := func(i int, body string) {
		w.pulls.EditReview(2, func(r *fakegithub.ReviewData) {
			c := &r.Threads[len(r.Threads)-1].Comments[i]
			c.Body, c.EditedAt = body, time.Date(2027, 1, 2, 0, 0, 0, 0, time.UTC)
		})
		if _, err := w.s.Sync.SyncPR(ctx, user, id, app.SyncOptions{Force: true}); err != nil {
			t.Fatal(err)
		}
	}
	edit(0, "名前が分かりにくい (直した)")
	if b := w.board(t, id); b.New != 1 || b.NewComments != 1 {
		t.Fatalf("own edited comment not new: %+v", b)
	}
	for _, th := range w.ghThreadsOf(t, id) {
		if err := w.s.Sync.MarkSeen(ctx, user, th); err != nil {
			t.Fatal(err)
		}
	}

	// Another person's reply on the line thread is new, as before.
	w.pulls.EditReview(2, func(r *fakegithub.ReviewData) {
		th := &r.Threads[len(r.Threads)-1]
		th.Comments = append(th.Comments, fakegithub.Comment{ID: "PRRC_other", URL: "https://example.invalid/c",
			Body: "直します", Author: "octocat", CreatedAt: time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)})
	})
	if _, err := w.s.Sync.SyncPR(ctx, user, id, app.SyncOptions{Force: true}); err != nil {
		t.Fatal(err)
	}
	if b := w.board(t, id); b.New != 1 || b.NewComments != 1 {
		t.Fatalf("another's comment not counted: %+v", b)
	}
	// Read, then edited by its author: new again.
	ths := w.ghThreadsOf(t, id)
	for _, th := range ths {
		if err := w.s.Sync.MarkSeen(ctx, user, th); err != nil {
			t.Fatal(err)
		}
	}
	if b := w.board(t, id); b.New != 0 {
		t.Fatalf("after seen: %+v", b)
	}
	edit(1, "直しました")
	if b := w.board(t, id); b.New != 1 || b.NewComments != 1 {
		t.Fatalf("another's edited comment not counted: %+v", b)
	}
}

// ghThreadsOf is the ids of change id's GitHub threads.
func (w *theirsFixture) ghThreadsOf(t *testing.T, id string) []string {
	t.Helper()
	ths, err := w.s.Query.Threads(ctx, user, id, app.ThreadFilter{State: "all"})
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, th := range ths {
		if th.IsGitHub() {
			out = append(out, th.ID)
		}
	}
	return out
}
