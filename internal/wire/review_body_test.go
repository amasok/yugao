package wire

import (
	"errors"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/domain/outbox"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/readmodel"
)

// The review's body on another person's pull request with nothing yet in its conversation
// (#41): the conversation's thread is there from the start, the agent and the user draft
// the body on it, and a review of only a body goes.

// convThread is the conversation's thread of change id, failing when there is none or more.
func (w *theirsFixture) convThread(t *testing.T, id string) readmodel.Thread {
	t.Helper()
	ths, err := w.s.Query.Threads(ctx, user, id, app.ThreadFilter{State: "all"})
	if err != nil {
		t.Fatal(err)
	}
	var conv []readmodel.Thread
	for _, th := range ths {
		if th.GitHub != nil && th.GitHub.Subject == string(review.SubjectConversation) {
			conv = append(conv, th)
		}
	}
	if len(conv) != 1 {
		t.Fatalf("conversation threads = %d (threads %+v)", len(conv), ths)
	}
	return conv[0]
}

func TestReviewBodyWithoutConversation(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name  string
		by    string // who drafts the body: agent or user
		event string
	}{
		{"agent drafts, approve", "agent", readmodel.ReviewApprove},
		{"user drafts, request changes", "user", readmodel.ReviewRequestChanges},
		{"user drafts, comment", "user", readmodel.ReviewComment},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w := newTheirs(t)
			c := w.start(t)
			conv := w.convThread(t, c.ID)
			if len(conv.Comments) != 0 {
				t.Fatalf("comments = %+v", conv.Comments)
			}
			// The empty conversation is not counted among the list's GitHub threads.
			if ov, err := w.s.Query.Overview(ctx, user, c.ID); err != nil {
				t.Fatal(err)
			} else if ov.GH == nil || ov.GH.Threads != 0 {
				t.Errorf("github threads = %+v", ov.GH)
			}
			// Synced again: still one.
			if _, err := w.s.Sync.SyncPR(ctx, user, c.ID, app.SyncOptions{Force: true}); err != nil {
				t.Fatal(err)
			}
			conv = w.convThread(t, c.ID)
			by := user
			if tc.by == "agent" {
				by = agent
			}
			if _, err := w.s.Review.DraftReply(ctx, by, conv.ID, "全体として良いと思います"); err != nil {
				t.Fatalf("draft the body: %v", err)
			}
			pv := w.prepareReview(t, c.ID)
			if pv.Body == nil || !pv.Body.CanSend || pv.Body.ThreadID != conv.ID || len(pv.Lines) != 0 {
				t.Fatalf("body = %+v, lines = %+v", pv.Body, pv.Lines)
			}
			pv.Body.Selected = true
			pv.Event = tc.event
			if _, err := w.s.Publish.ApproveReview(ctx, user, pv); err != nil {
				t.Fatalf("approve: %v", err)
			}
			if res := w.send(t); len(res.Reviewed) != 1 {
				t.Fatalf("send = %+v (%+v)", res, w.reviewOps(t, c.ID))
			}
			ws := w.pulls.ReviewWrites()
			if reviewWrites(ws) != "SubmitReview" {
				t.Fatalf("writes = %s", reviewWrites(ws))
			}
			if got := ws[0]; got.Event != tc.event || len(got.Threads) != 0 || !strings.Contains(got.Body, "全体として良いと思います") {
				t.Errorf("review = %+v", got)
			}
		})
	}
}

// With neither a body nor a line comment, a comment and a request for changes are refused
// here (GitHub refuses them as UNPROCESSABLE); an approval alone goes.
func TestReviewEmptyRefusedWithoutConversation(t *testing.T) {
	t.Parallel()
	for _, ev := range []string{readmodel.ReviewComment, readmodel.ReviewRequestChanges} {
		w := newTheirs(t)
		c := w.start(t)
		pv := w.prepareReview(t, c.ID)
		pv.Event = ev
		if _, err := w.s.Publish.ApproveReview(ctx, user, pv); !errors.Is(err, outbox.ErrReviewEmpty) {
			t.Errorf("%s: approve = %v, want ErrReviewEmpty", ev, err)
		}
		if n := len(w.pulls.ReviewWrites()); n != 0 {
			t.Errorf("%s: %d writes", ev, n)
		}
	}
	w := newTheirs(t)
	c := w.start(t)
	pv := w.prepareReview(t, c.ID)
	pv.Event = readmodel.ReviewApprove
	if _, err := w.s.Publish.ApproveReview(ctx, user, pv); err != nil {
		t.Fatalf("approve: %v", err)
	}
	w.send(t)
	if ws := w.pulls.ReviewWrites(); reviewWrites(ws) != "SubmitReview" || ws[0].Event != "APPROVE" {
		t.Errorf("writes = %+v", ws)
	}
}
