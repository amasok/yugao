package app

import (
	"context"
	"errors"
	"testing"

	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/readmodel"
)

// The local threads as talks with the agent (openspec/changes/archive/2026-12-22-review-layout design-local.md
// 3〜6 章, design-thread.md 2.1・2.3): StartThread, Say on a thread, what reaches an agent,
// the state of four.

// talkThread is thread id as by reads it in the list of all threads (false: not listed).
func talkThread(t *testing.T, q *Query, by actor.Actor, change, id string) (readmodel.Thread, bool) {
	t.Helper()
	ths, err := q.Threads(context.Background(), by, change, ThreadFilter{State: "all"})
	if err != nil {
		t.Fatal(err)
	}
	for _, th := range ths {
		if th.ID == id {
			return th, true
		}
	}
	return readmodel.Thread{}, false
}

// c on a line: one transaction makes the thread and its first say on it (no comment), at
// the thread's place; the turn and the round stay. The agent reaches the thread at once:
// it is listed, read, answered (reply, mark_addressed) and its origin's code read.
func TestStartThreadLine(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := newSendFix(t)
	before, err := f.query.Summary(ctx, pubUser, f.change)
	if err != nil {
		t.Fatal(err)
	}
	th, m, err := f.review.StartThread(ctx, pubUser, CommentInput{Change: f.change, Body: "ここは nil で良い?", Path: "a.go", Line: 2})
	if err != nil {
		t.Fatal(err)
	}
	if m.ThreadID != th.ID || m.Kind != review.MessageSay || m.Path != "a.go" || m.Line != 2 || m.Author != pubUser {
		t.Errorf("the first say = %+v", m)
	}
	ms, err := f.query.Messages(ctx, pubUser, f.change, "")
	if err != nil || len(ms.Messages) != 1 || ms.Messages[0].Thread != string(th.ID) {
		t.Fatalf("messages = %+v, %v", ms.Messages, err)
	}
	after, err := f.query.Summary(ctx, pubUser, f.change)
	if err != nil {
		t.Fatal(err)
	}
	if after.Turn != before.Turn || after.Round != before.Round {
		t.Errorf("turn/round moved: %s %d -> %s %d", before.Turn, before.Round, after.Turn, after.Round)
	}
	got, ok := talkThread(t, f.query, pubUser, f.change, string(th.ID))
	if !ok || len(got.Comments) != 0 {
		t.Fatalf("the user's thread = %+v (%v)", got, ok)
	}
	if got.Talk == nil || got.Talk.State != string(review.TalkAwaitingAgent) || got.Talk.Says != 1 ||
		got.Talk.First == nil || got.Talk.First.Body != "ここは nil で良い?" {
		t.Errorf("talk = %+v", got.Talk)
	}
	if !got.NeedsAgent || len(got.Status) != 1 || got.Status[0] != string(review.StatusWaiting) {
		t.Errorf("needs_agent %v status %v", got.NeedsAgent, got.Status)
	}
	for _, by := range []actor.Actor{pubAgent, pubMCP} {
		if _, ok := talkThread(t, f.query, by, f.change, string(th.ID)); !ok {
			t.Errorf("%s: not listed", by)
		}
		if _, err := f.query.Thread(ctx, by, string(th.ID)); err != nil {
			t.Errorf("%s: thread show: %v", by, err)
		}
		// The origin's code and the thread's diff read the thread as these do (git aside).
		if _, _, err := f.query.visibleThread(ctx, by, string(th.ID)); err != nil {
			t.Errorf("%s: origin code: %v", by, err)
		}
		if _, _, _, err := f.query.diffSubject(ctx, by, DiffInput{Change: f.change, Thread: string(th.ID)}, RangeThread); err != nil {
			t.Errorf("%s: the thread's diff: %v", by, err)
		}
	}
	if _, err := f.review.Reply(ctx, pubMCP, string(th.ID), "呼ぶ側で見ています"); err != nil {
		t.Fatalf("reply: %v", err)
	}
	if got, _ := talkThread(t, f.query, pubUser, f.change, string(th.ID)); got.Talk.State != string(review.TalkOpen) || got.NeedsAgent {
		t.Errorf("after the agent's reply: %+v needs %v", got.Talk, got.NeedsAgent)
	}
	if _, err := f.review.MarkAddressed(ctx, pubMCP, string(th.ID), nil, "直しました"); err != nil {
		t.Fatalf("mark addressed: %v", err)
	}
}

// C on the whole change: a thread with no place, its say with no line; the user's overview
// and the agent's list show it.
func TestStartThreadWhole(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := newSendFix(t)
	th, m, err := f.review.StartThread(ctx, pubUser, CommentInput{Change: f.change, Body: "全体として"})
	if err != nil {
		t.Fatal(err)
	}
	if th.Anchor != nil || m.Path != "" || m.Line != 0 {
		t.Errorf("thread %+v say %+v", th, m)
	}
	ov, err := f.query.Overview(ctx, pubUser, f.change)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, x := range ov.Threads {
		found = found || x.ID == string(th.ID)
	}
	if !found {
		t.Error("not in the overview")
	}
	if _, ok := talkThread(t, f.query, pubMCP, f.change, string(th.ID)); !ok {
		t.Error("not in the agent's list")
	}
}

// StartThread is the user's; a refusal leaves nothing (the conversation full: no thread).
func TestStartThreadRefusals(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := newSendFix(t)
	for _, by := range []actor.Actor{pubAgent, pubMCP} {
		if _, _, err := f.review.StartThread(ctx, by, CommentInput{Change: f.change, Body: "x"}); !errors.Is(err, actor.ErrUserOnly) {
			t.Errorf("%s: %v", by, err)
		}
	}
	if _, _, err := f.review.StartThread(ctx, pubUser, CommentInput{Change: f.change, Body: "x", Path: "a.go", Line: 99}); err == nil {
		t.Error("a line not in the diff")
	}
	for i := 0; i < review.MaxMessagesPerChange; i++ {
		if _, err := f.review.Say(ctx, pubUser, SayInput{Change: f.change, Body: "u"}); err != nil {
			t.Fatal(err)
		}
	}
	if _, _, err := f.review.StartThread(ctx, pubUser, CommentInput{Change: f.change, Body: "x"}); !errors.Is(err, review.ErrTooManyMessages) {
		t.Fatalf("full: %v", err)
	}
	ths, err := f.query.Threads(ctx, pubUser, f.change, ThreadFilter{State: "all"})
	if err != nil || len(ths) != 0 {
		t.Errorf("a thread was left: %d %v", len(ths), err)
	}
}

// r on a local thread: a say on the thread (no path with it; its place from the thread),
// a resolved thread opened again, the turn and the round still; refused once the change is
// closed. An agent says on it once it reaches it, and only the user may say Show.
func TestSayOnLocalThread(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := newSendFix(t)
	th, _, err := f.review.StartThread(ctx, pubUser, CommentInput{Change: f.change, Body: "一つ目", Path: "a.go", Line: 2})
	if err != nil {
		t.Fatal(err)
	}
	id := string(th.ID)
	if _, err := f.review.Say(ctx, pubUser, SayInput{Thread: id, Body: "x", Path: "a.go", Line: 2}); err == nil {
		t.Error("a thread with a path")
	}
	if _, err := f.review.Say(ctx, pubMCP, SayInput{Thread: id, Body: "x", Show: true}); !errors.Is(err, actor.ErrUserOnly) {
		t.Errorf("an agent's Show: %v", err)
	}
	m, err := f.review.Say(ctx, pubMCP, SayInput{Thread: id, Body: "答えます"})
	if err != nil || m.ThreadID != th.ID || m.Path != "a.go" || m.Line != 2 {
		t.Fatalf("the agent's say = %+v, %v", m, err)
	}
	if _, err := f.review.Resolve(ctx, pubUser, id); err != nil {
		t.Fatal(err)
	}
	before, _ := f.query.Summary(ctx, pubUser, f.change)
	if _, err := f.review.Say(ctx, pubUser, SayInput{Thread: id, Body: "やはり"}); err != nil {
		t.Fatal(err)
	}
	got, _ := talkThread(t, f.query, pubUser, f.change, id)
	if got.State != string(review.ThreadOpen) || got.Talk.State != string(review.TalkAwaitingAgent) || got.Talk.Says != 3 {
		t.Errorf("after the user's say on the resolved thread: state %s talk %+v", got.State, got.Talk)
	}
	after, _ := f.query.Summary(ctx, pubUser, f.change)
	if after.Turn != before.Turn || after.Round != before.Round {
		t.Error("the turn or the round moved")
	}
	// Another change named with the thread: not found.
	if _, err := f.review.Say(ctx, pubUser, SayInput{Change: "chg_01J0000000000000000000ZZZZ", Thread: id, Body: "x"}); err == nil {
		t.Error("another change's thread")
	}
	if err := f.review.Close(ctx, pubUser, f.change); err != nil {
		t.Fatal(err)
	}
	if _, err := f.review.Say(ctx, pubUser, SayInput{Thread: id, Body: "閉じた後"}); err == nil {
		t.Error("said on a closed change")
	}
}

// A local thread with the user's drafts (made before the talk): the user's say is refused
// until it says Show, which hands the drafts to the agent in the same transaction. A thread
// of drafts alone is not the agent's to say on.
func TestSayOnThreadWithDrafts(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := newSendFix(t)
	th, err := f.review.AddComment(ctx, pubUser, CommentInput{Change: f.change, Body: "下書き", Path: "a.go", Line: 2})
	if err != nil {
		t.Fatal(err)
	}
	id := string(th.ID)
	if _, err := f.review.Say(ctx, pubMCP, SayInput{Thread: id, Body: "見えない"}); !errors.Is(err, ErrThreadNotFound) {
		t.Errorf("the agent on a thread of drafts: %v", err)
	}
	if _, err := f.review.Say(ctx, pubUser, SayInput{Thread: id, Body: "書く"}); !errors.Is(err, ErrThreadHasDrafts) {
		t.Fatalf("without Show: %v", err)
	}
	if got, _ := talkThread(t, f.query, pubUser, f.change, id); got.Talk.Says != 0 {
		t.Fatal("a refused say was written")
	}
	if _, err := f.review.Say(ctx, pubUser, SayInput{Thread: id, Body: "書く", Show: true}); err != nil {
		t.Fatal(err)
	}
	got, ok := talkThread(t, f.query, pubMCP, f.change, id)
	if !ok || len(got.Comments) != 1 || got.Comments[0].Draft {
		t.Errorf("the draft was not handed: %+v", got)
	}
}

// DeleteDraft keeps a thread that has a talk: only a thread of drafts alone goes.
func TestDeleteDraftKeepsTalk(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := newSendFix(t)
	th, _, err := f.review.StartThread(ctx, pubUser, CommentInput{Change: f.change, Body: "話す", Path: "a.go", Line: 2})
	if err != nil {
		t.Fatal(err)
	}
	cm, err := f.review.Reply(ctx, pubUser, string(th.ID), "下書きも")
	if err != nil {
		t.Fatal(err)
	}
	gone, err := f.review.DeleteDraft(ctx, pubUser, string(cm.ID))
	if err != nil || gone {
		t.Fatalf("deleted the thread: %v %v", gone, err)
	}
	if _, ok := talkThread(t, f.query, pubUser, f.change, string(th.ID)); !ok {
		t.Error("the thread went")
	}
}

// The hand-off (s) takes a thread the user said something on as work: its needs_agent
// counts the says (design-local.md 6.2).
func TestHandOffCountsTalk(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := newSendFix(t)
	if _, err := f.review.HandOff(ctx, pubUser, f.change); err == nil {
		t.Fatal("handed off with nothing to do")
	}
	if _, _, err := f.review.StartThread(ctx, pubUser, CommentInput{Change: f.change, Body: "見て"}); err != nil {
		t.Fatal(err)
	}
	if _, err := f.review.HandOff(ctx, pubUser, f.change); err != nil {
		t.Fatalf("hand off: %v", err)
	}
}

// A GitHub thread not handed to the agent: the user's say on it is refused until Show,
// which shows its comments to the agent (and takes off the mark of not handing it) in the
// same transaction; the turn and the round stay.
func TestSayOnGitHubThreadShows(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := publishedReviewed(t, false)
	line := f.lineThread(t)
	if _, err := f.review.SetHold(ctx, pubUser, line.ID, review.HoldHold); err != nil {
		t.Fatal(err)
	}
	if _, err := f.review.Say(ctx, pubMCP, SayInput{Thread: line.ID, Body: "x"}); !errors.Is(err, ErrThreadNotFound) {
		t.Errorf("the agent on a thread not handed: %v", err)
	}
	if _, err := f.review.Say(ctx, pubUser, SayInput{Thread: line.ID, Body: "これは?"}); !errors.Is(err, ErrThreadNotShown) {
		t.Fatalf("without Show: %v", err)
	}
	before, _ := f.query.Summary(ctx, pubUser, f.change)
	m, err := f.review.Say(ctx, pubUser, SayInput{Thread: line.ID, Body: "これは?", Show: true})
	if err != nil {
		t.Fatal(err)
	}
	if m.ThreadID != review.ThreadID(line.ID) {
		t.Errorf("say = %+v", m)
	}
	got := f.lineThread(t)
	if got.GitHub.Hold != string(review.HoldAuto) {
		t.Errorf("hold = %s", got.GitHub.Hold)
	}
	if _, err := f.query.Thread(ctx, pubMCP, line.ID); err != nil {
		t.Errorf("the agent does not reach it: %v", err)
	}
	if _, err := f.review.Say(ctx, pubUser, SayInput{Thread: line.ID, Body: "もう一つ"}); err != nil {
		t.Errorf("once shown: %v", err)
	}
	after, _ := f.query.Summary(ctx, pubUser, f.change)
	if after.Turn != before.Turn || after.Round != before.Round {
		t.Error("the turn or the round moved")
	}
}
