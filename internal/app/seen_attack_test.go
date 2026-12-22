package app

import (
	"context"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/readmodel"
)

// A plan and a reply draft are accepted and deleted as the screen has them: the body of the
// read model, through termsafe (#273, #274). A text termsafe changes must not make them
// impossible to take.
var seenBodies = []struct{ name, body string }{
	{"CRLF", "一行目\r\n二行目"},
	{"a zero width space", "直\u200bします"},
	{"a line separator", "一行目\u2028二行目"},
	{"a BOM", "\ufeff直します"},
}

func TestAttackAcceptPlanAsShown(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	for _, tc := range seenBodies {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			f := publishedReviewed(t, false)
			if _, err := f.review.HandOff(ctx, pubUser, f.change); err != nil {
				t.Fatal(err)
			}
			id := f.lineThread(t).ID
			if _, err := f.review.DraftReplyFor(ctx, pubAgent, id, "", tc.body, ""); err != nil {
				t.Fatal(err)
			}
			p := f.lineThread(t).Plan
			if _, err := f.review.AcceptPlan(ctx, pubUser, "", id, p.Body.String(), p.Version); err != nil {
				t.Errorf("accepting the plan as shown: %v", err)
			}
		})
	}
}

func TestAttackDeleteReplyAsShown(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	for _, tc := range seenBodies {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			f := publishedReviewed(t, false)
			id := f.lineThread(t).ID
			if _, err := f.review.DraftReply(ctx, pubUser, id, tc.body); err != nil {
				t.Fatal(err)
			}
			d := f.lineThread(t).ReplyDraft
			if err := f.review.DeleteReply(ctx, pubUser, id, d.Body.String(), d.Version); err != nil {
				t.Errorf("deleting the draft as shown: %v", err)
			}
		})
	}
}

// The wait on one thread ends when the user accepts its plan (a record, no say), not on
// another thread's; on a thread thrown away it is not found, and does not run on.
func TestAttackWaitThreadPlanAndGone(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := newSendFix(t)
	th, _, err := f.review.StartThread(ctx, pubUser, CommentInput{Change: f.change, Body: "一つ目", Path: "a.go", Line: 2})
	if err != nil {
		t.Fatal(err)
	}
	other, _, err := f.review.StartThread(ctx, pubUser, CommentInput{Change: f.change, Body: "二つ目"})
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range []review.ThreadID{review.ThreadID(th.ID), review.ThreadID(other.ID)} {
		if _, err := f.review.DraftReplyFor(ctx, pubMCP, string(id), "", "直します", ""); err != nil {
			t.Fatal(err)
		}
	}
	q := *f.query
	q.waitPoll = 20 * time.Millisecond
	ch := make(chan waitAnswer, 1)
	go func() {
		res, err := q.WaitThreadMessages(ctx, pubMCP, f.change, string(th.ID), "", 20*time.Second)
		ch <- waitAnswer{res, err}
	}()
	time.Sleep(200 * time.Millisecond)
	if _, err := f.review.AcceptPlan(ctx, pubUser, "", string(other.ID), "直します", 1); err != nil {
		t.Fatal(err)
	}
	time.Sleep(200 * time.Millisecond)
	select {
	case a := <-ch:
		t.Fatalf("woke by another thread's plan: %+v %v", a.res, a.err)
	default:
	}
	if _, err := f.review.AcceptPlan(ctx, pubUser, "", string(th.ID), "直します", 1); err != nil {
		t.Fatal(err)
	}
	select {
	case a := <-ch:
		if a.err != nil || a.res.Status != readmodel.MessagesSaid {
			t.Fatalf("the plan accepted: %+v %v", a.res, a.err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("the plan accepted did not end the wait")
	}

	gone := make(chan waitAnswer, 1)
	go func() {
		res, err := q.WaitThreadMessages(ctx, pubMCP, f.change, string(other.ID), "", 20*time.Second)
		gone <- waitAnswer{res, err}
	}()
	time.Sleep(200 * time.Millisecond)
	f.exec(t, `DELETE FROM thread_plans WHERE thread_id = '`+string(other.ID)+`'`)
	f.exec(t, `DELETE FROM agent_messages WHERE thread_id = '`+string(other.ID)+`'`)
	f.exec(t, `DELETE FROM comments WHERE thread_id = '`+string(other.ID)+`'`)
	f.exec(t, `DELETE FROM threads WHERE id = '`+string(other.ID)+`'`)
	f.say(t, "agent", "書き込み")
	select {
	case a := <-gone:
		if a.err == nil {
			t.Fatalf("the thread gone: %+v", a.res)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("the wait on a thread gone runs on")
	}
}
