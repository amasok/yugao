package app

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/readmodel"
)

// The agents' way into a thread's talk (openspec/changes/archive/2026-12-22-review-layout design-thread.md
// 2.1・5 章, design-local.md 4 章, stage 4): list_messages' and agent messages' thread,
// what is hidden from an agent, the wait on one thread and list_threads' messages.

// ids are the ids of ms.
func ids(ms []readmodel.Message) []string {
	var out []string
	for _, m := range ms {
		out = append(out, m.ID)
	}
	return out
}

// A thread's messages alone, with the change or the thread alone naming it; the agent's say
// on it takes the thread's place; list_threads counts what was said on it.
func TestThreadMessagesOneThread(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := newSendFix(t)
	th1, first, err := f.review.StartThread(ctx, pubUser, CommentInput{Change: f.change, Body: "一つ目", Path: "a.go", Line: 2})
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := f.review.StartThread(ctx, pubUser, CommentInput{Change: f.change, Body: "全体"}); err != nil {
		t.Fatal(err)
	}
	if _, err := f.review.Say(ctx, pubMCP, SayInput{Change: f.change, Body: "会話"}); err != nil {
		t.Fatal(err)
	}
	ans, err := f.review.Say(ctx, pubMCP, SayInput{Thread: string(th1.ID), Body: "答え"})
	if err != nil || ans.Path != "a.go" || ans.Line != 2 {
		t.Fatalf("the agent's answer = %+v, %v", ans, err)
	}
	for _, change := range []string{f.change, ""} {
		got, err := f.query.ThreadMessages(ctx, pubMCP, change, string(th1.ID), "")
		if err != nil {
			t.Fatalf("change %q: %v", change, err)
		}
		if g := ids(got.Messages); len(g) != 2 || g[0] != first.ID || g[1] != ans.ID || got.Hidden != 0 {
			t.Errorf("change %q: messages %v hidden %d", change, g, got.Hidden)
		}
		if got.ChangeID != f.change {
			t.Errorf("change %q: change_id %s", change, got.ChangeID)
		}
	}
	// after reads on within the thread.
	got, err := f.query.ThreadMessages(ctx, pubMCP, f.change, string(th1.ID), first.ID)
	if err != nil || len(got.Messages) != 1 || got.Messages[0].ID != ans.ID {
		t.Errorf("after: %+v %v", got.Messages, err)
	}
	// The whole conversation still has all four.
	all, err := f.query.Messages(ctx, pubMCP, f.change, "")
	if err != nil || len(all.Messages) != 4 || all.Hidden != 0 {
		t.Errorf("all: %v hidden %d %v", ids(all.Messages), all.Hidden, err)
	}
	// list_threads: messages counts the says on it.
	if lt, ok := talkThread(t, f.query, pubMCP, f.change, string(th1.ID)); !ok || lt.Messages != 2 {
		t.Errorf("list_threads' messages = %d (listed %v)", lt.Messages, ok)
	}
}

// A thread the agent does not reach (the user's drafts alone), of another change, or none:
// not found, as the same answer; the user reads any thread of the change.
func TestThreadMessagesNotReached(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := newSendFix(t)
	drafts, err := f.review.AddComment(ctx, pubUser, CommentInput{Change: f.change, Body: "下書き", Path: "a.go", Line: 2})
	if err != nil {
		t.Fatal(err)
	}
	for _, ref := range []string{string(drafts.ID), "th_01J0000000000000000000ZZZZ"} {
		if _, err := f.query.ThreadMessages(ctx, pubMCP, f.change, ref, ""); !errors.Is(err, ErrThreadNotFound) {
			t.Errorf("%s: %v", ref, err)
		}
		if _, err := f.query.WaitThreadMessages(ctx, pubMCP, f.change, ref, "", MinWait); !errors.Is(err, ErrThreadNotFound) {
			t.Errorf("wait %s: %v", ref, err)
		}
	}
	if _, err := f.query.ThreadMessages(ctx, pubUser, f.change, string(drafts.ID), ""); err != nil {
		t.Errorf("the user: %v", err)
	}
	if _, err := f.query.ThreadMessages(ctx, pubUser, "chg_01J0000000000000000000ZZZZ", string(drafts.ID), ""); err == nil {
		t.Error("the thread with another change")
	}
	if lt, ok := talkThread(t, f.query, pubMCP, f.change, string(drafts.ID)); ok {
		t.Errorf("the drafts' thread is listed to the agent: %+v", lt)
	}
}

// Without thread, what was said on a thread the agent does not reach (a GitHub thread not
// handed over) is not shown, body, path nor line: only counted in hidden. The user reads
// it; a wait from now does not name it as the cursor, and a word on it does not wake the
// agent.
func TestMessagesHideThreadsNotReached(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := publishedReviewed(t, false)
	line := f.lineThread(t)
	open := f.say(t, "agent", "open words")
	f.exec(t, `INSERT INTO agent_messages (id, change_id, author, kind, body, path, line, thread_id, created_at)
		VALUES ('msg_01J00000000000000000000HXD', '`+f.change+`', 'user:tui', 'say', '渡していないスレッドの文', 'secret.go', 7, '`+line.ID+`', '2031-05-05T12:00:00Z')`)
	got, err := f.query.Messages(ctx, pubMCP, f.change, "")
	if err != nil {
		t.Fatal(err)
	}
	if g := ids(got.Messages); len(g) != 1 || g[0] != open.ID || got.Hidden != 1 {
		t.Errorf("the agent reads %v hidden %d", g, got.Hidden)
	}
	if _, err := f.query.ThreadMessages(ctx, pubMCP, f.change, line.ID, ""); !errors.Is(err, ErrThreadNotFound) {
		t.Errorf("the thread itself: %v", err)
	}
	user, err := f.query.Messages(ctx, pubUser, f.change, "")
	if err != nil || len(user.Messages) != 2 || user.Hidden != 0 {
		t.Errorf("the user reads %v hidden %d %v", ids(user.Messages), user.Hidden, err)
	}
	if lt, ok := talkThread(t, f.query, pubUser, f.change, line.ID); !ok || lt.Messages != 1 {
		t.Errorf("the user's list_threads messages = %d", lt.Messages)
	}
	// A wait from now: the cursor is the last message shown, not the hidden one.
	res, err := f.query.WaitMessages(ctx, pubMCP, f.change, "", MinWait)
	if err != nil || res.Status != readmodel.MessagesTimeout || res.Cursor != open.ID {
		t.Errorf("wait from now: %+v %v", res, err)
	}
	// A word on it after after does not wake the agent.
	f.exec(t, `INSERT INTO agent_messages (id, change_id, author, kind, body, thread_id, created_at)
		VALUES ('msg_01J00000000000000000000HX2', '`+f.change+`', 'user:tui', 'say', 'もう一つ', '`+line.ID+`', '2031-05-05T12:00:01Z')`)
	res, err = f.query.WaitMessages(ctx, pubMCP, f.change, open.ID, MinWait)
	if err != nil || res.Status != readmodel.MessagesTimeout || len(res.Messages) != 0 {
		t.Errorf("a hidden word woke the wait: %+v %v", res, err)
	}
}

// A wait on a thread returns on the user's word on that thread only (not on another
// thread's, nor on the conversation's), with what was said on it.
func TestWaitThreadMessages(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := newSendFix(t)
	th1, _, err := f.review.StartThread(ctx, pubUser, CommentInput{Change: f.change, Body: "一つ目", Path: "a.go", Line: 2})
	if err != nil {
		t.Fatal(err)
	}
	th2, _, err := f.review.StartThread(ctx, pubUser, CommentInput{Change: f.change, Body: "二つ目"})
	if err != nil {
		t.Fatal(err)
	}
	type answer struct {
		res readmodel.Messages
		err error
	}
	ch := make(chan answer, 1)
	go func() {
		res, err := f.query.WaitThreadMessages(ctx, pubMCP, f.change, string(th1.ID), "", 10*time.Second)
		ch <- answer{res, err}
	}()
	time.Sleep(300 * time.Millisecond)
	if _, err := f.review.Say(ctx, pubUser, SayInput{Thread: string(th2.ID), Body: "別のスレッド"}); err != nil {
		t.Fatal(err)
	}
	f.say(t, "user", "会話")
	time.Sleep(300 * time.Millisecond)
	select {
	case a := <-ch:
		t.Fatalf("woke on another thread: %+v %v", a.res, a.err)
	default:
	}
	q, err := f.review.Say(ctx, pubUser, SayInput{Thread: string(th1.ID), Body: "このスレッド"})
	if err != nil {
		t.Fatal(err)
	}
	a := <-ch
	if a.err != nil {
		t.Fatal(a.err)
	}
	if g := ids(a.res.Messages); a.res.Status != readmodel.MessagesSaid || len(g) != 1 || g[0] != q.ID || a.res.Cursor != q.ID {
		t.Errorf("wait: status %s messages %v cursor %s", a.res.Status, g, a.res.Cursor)
	}
}
