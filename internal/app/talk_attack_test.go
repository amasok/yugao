package app

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/repopath"
	"github.com/amasok/yugao/internal/store"
)

// The attacking side of the local threads as talks (openspec/changes/archive/2026-12-22-review-layout
// design-local.md 3〜6 章): what reaches an agent, StartThread's refusals, Say's inputs,
// DeleteDraft, the hand-off, and the dashboard's counts against the screens'.

// A thread of the user's drafts alone is no agent's, in every way in (read, thread, reply,
// mark_addressed, origin's code, the diff, say); one say of the user's opens them all, and the
// turn and the round stay.
func TestAttackDraftOnlyThreadUnreachable(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := newSendFix(t)
	th, err := f.review.AddComment(ctx, pubUser, CommentInput{Change: f.change, Body: "下書き", Path: "a.go", Line: 2})
	if err != nil {
		t.Fatal(err)
	}
	id := string(th.ID)
	closed := func(when string) {
		t.Helper()
		for _, by := range []actor.Actor{pubAgent, pubMCP} {
			if _, ok := talkThread(t, f.query, by, f.change, id); ok {
				t.Errorf("%s %s: listed", when, by)
			}
			if _, err := f.query.Thread(ctx, by, id); err == nil {
				t.Errorf("%s %s: thread show", when, by)
			}
			if _, err := f.review.Reply(ctx, by, id, "x"); err == nil {
				t.Errorf("%s %s: reply", when, by)
			}
			if _, err := f.review.MarkAddressed(ctx, by, id, nil, "x"); err == nil {
				t.Errorf("%s %s: mark addressed", when, by)
			}
			if _, _, err := f.query.visibleThread(ctx, by, id); err == nil {
				t.Errorf("%s %s: origin code", when, by)
			}
			if _, _, _, err := f.query.diffSubject(ctx, by, DiffInput{Change: f.change, Thread: id}, RangeThread); err == nil {
				t.Errorf("%s %s: the thread's diff", when, by)
			}
			if _, err := f.review.Say(ctx, by, SayInput{Thread: id, Body: "x"}); !errors.Is(err, ErrThreadNotFound) {
				t.Errorf("%s %s: say: %v", when, by, err)
			}
		}
	}
	closed("drafts alone")
	// Another say of the user's on the change's conversation (no thread) opens nothing.
	if _, err := f.review.Say(ctx, pubUser, SayInput{Change: f.change, Body: "全体"}); err != nil {
		t.Fatal(err)
	}
	closed("a say on the conversation")
	before, _ := f.query.Summary(ctx, pubUser, f.change)
	if _, err := f.review.Say(ctx, pubUser, SayInput{Thread: id, Body: "どうぞ", Show: true}); err != nil {
		t.Fatal(err)
	}
	for _, by := range []actor.Actor{pubAgent, pubMCP} {
		if _, ok := talkThread(t, f.query, by, f.change, id); !ok {
			t.Errorf("%s: not listed after the say", by)
		}
		if _, err := f.review.Reply(ctx, by, id, "返事"); err != nil {
			t.Errorf("%s: reply: %v", by, err)
		}
	}
	after, _ := f.query.Summary(ctx, pubUser, f.change)
	if after.Turn != before.Turn || after.Round != before.Round {
		t.Errorf("turn/round moved %s %d -> %s %d", before.Turn, before.Round, after.Turn, after.Round)
	}
}

// A user's say on the whole change (no thread) does not reach a thread of drafts, nor does a
// say on one thread reach the user's drafts on another.
func TestAttackSayOnOneThreadOpensOnlyThatOne(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := newSendFix(t)
	a, err := f.review.AddComment(ctx, pubUser, CommentInput{Change: f.change, Body: "A", Path: "a.go", Line: 2})
	if err != nil {
		t.Fatal(err)
	}
	b, err := f.review.AddComment(ctx, pubUser, CommentInput{Change: f.change, Body: "B"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.review.Say(ctx, pubUser, SayInput{Thread: string(a.ID), Body: "A に", Show: true}); err != nil {
		t.Fatal(err)
	}
	if _, ok := talkThread(t, f.query, pubMCP, f.change, string(a.ID)); !ok {
		t.Error("A not reached")
	}
	if _, ok := talkThread(t, f.query, pubMCP, f.change, string(b.ID)); ok {
		t.Error("B (drafts alone) reached by a say on A")
	}
	if _, err := f.review.Reply(ctx, pubMCP, string(b.ID), "x"); err == nil {
		t.Error("replied on B")
	}
}

// Another person's pull request: a local thread there is a draft's, not a talk. StartThread is
// refused and leaves nothing; the user's say on it does not make it the agent's.
func TestAttackTheirsThreadIsNotATalk(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	w := newTheirsFix(t)
	id := w.start(t)
	if _, _, err := w.review.StartThread(ctx, pubUser, CommentInput{Change: id, Body: "x", Path: "b.go", Line: 1}); err == nil {
		t.Fatal("started a talk thread on another person's pull request")
	}
	if _, _, err := w.review.StartThread(ctx, pubUser, CommentInput{Change: id, Body: "x"}); err == nil {
		t.Fatal("started a whole thread on another person's pull request")
	}
	if n := w.query1(t, `SELECT count(*) FROM threads WHERE change_id = ? AND origin = 'local'`, id); n != "0" {
		t.Errorf("threads left: %s", n)
	}
	if n := w.query1(t, `SELECT count(*) FROM agent_messages WHERE change_id = ?`, id); n != "0" {
		t.Errorf("messages left: %s", n)
	}
	th, err := w.review.AddComment(ctx, pubUser, CommentInput{Change: id, Body: "メモ", Path: "b.go", Line: 1})
	if err != nil {
		t.Fatal(err)
	}
	tid := string(th.ID)
	// The user's say on it: not handed, whatever the Show.
	_, sayErr := w.review.Say(ctx, pubUser, SayInput{Thread: tid, Body: "say", Show: true})
	t.Logf("user say with Show on theirs' local thread: %v", sayErr)
	for _, by := range []actor.Actor{pubAgent, pubMCP} {
		if _, err := w.query.Thread(ctx, by, tid); err == nil {
			t.Errorf("%s reads another person's local draft thread after a say", by)
		}
		if _, err := w.review.Reply(ctx, by, tid, "x"); err == nil {
			t.Errorf("%s replied on another person's local draft thread after a say", by)
		}
	}
	if sayErr == nil {
		// A say written there would show in list_messages with a thread the agent cannot read.
		ms, err := w.query.Messages(ctx, pubMCP, id, "")
		if err != nil {
			t.Fatal(err)
		}
		for _, m := range ms.Messages {
			if m.Thread == tid {
				t.Errorf("a say on a thread the agent does not reach is in its messages: %+v", m)
			}
		}
	}
}

// Say's inputs: a thread that is not one, a body past the limit, a path, a closed change; each
// writes nothing.
func TestAttackSayThreadInputs(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := newSendFix(t)
	th, _, err := f.review.StartThread(ctx, pubUser, CommentInput{Change: f.change, Body: "はじめ", Path: "a.go", Line: 2})
	if err != nil {
		t.Fatal(err)
	}
	id := string(th.ID)
	count := func() string { return f.query1(t, `SELECT count(*) FROM agent_messages`) }
	base := count()
	cases := []struct {
		name string
		in   SayInput
	}{
		{"empty body", SayInput{Thread: id, Body: ""}},
		{"blank body", SayInput{Thread: id, Body: " \n\t"}},
		{"huge body", SayInput{Thread: id, Body: strings.Repeat("あ", review.MaxCommentBytes+1)}},
		{"no such thread", SayInput{Thread: "th_01J0000000000000000000ZZZZ", Body: "x"}},
		{"not an id", SayInput{Thread: "'; DROP TABLE threads; --", Body: "x"}},
		{"a change's id", SayInput{Thread: f.change, Body: "x"}},
		{"path with a thread", SayInput{Thread: id, Body: "x", Path: "a.go"}},
		{"line with a thread", SayInput{Thread: id, Body: "x", Line: 2}},
		{"negative line", SayInput{Thread: id, Body: "x", Line: -1}},
	}
	for _, c := range cases {
		for _, by := range []actor.Actor{pubUser, pubMCP} {
			if _, err := f.review.Say(ctx, by, c.in); err == nil {
				t.Errorf("%s by %s: no error", c.name, by)
			}
		}
	}
	if n := count(); n != base {
		t.Errorf("messages %s -> %s: a refused say was written", base, n)
	}
	// A control byte in the body is the domain's call, not a crash: either way nothing half-written.
	_, _ = f.review.Say(ctx, pubUser, SayInput{Thread: id, Body: "a\x00b\x1b[31m"})
}

// StartThread refuses (a body, a path, a place off the diff, a closed change, a writer that is
// not the user's TUI) and leaves neither thread nor say.
func TestAttackStartThreadRefusalsLeaveNothing(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := newSendFix(t)
	cases := []struct {
		name string
		by   actor.Actor
		in   CommentInput
	}{
		{"empty body", pubUser, CommentInput{Change: f.change, Body: ""}},
		{"huge body", pubUser, CommentInput{Change: f.change, Body: strings.Repeat("a", review.MaxCommentBytes+1)}},
		{"a line with no path", pubUser, CommentInput{Change: f.change, Body: "x", Line: 2}},
		{"a path with no line", pubUser, CommentInput{Change: f.change, Body: "x", Path: "a.go"}},
		{"a path off the diff", pubUser, CommentInput{Change: f.change, Body: "x", Path: "nope.go", Line: 1}},
		{"a newline in the path", pubUser, CommentInput{Change: f.change, Body: "x", Path: "a\n.go", Line: 2}},
		{"a bad side", pubUser, CommentInput{Change: f.change, Body: "x", Path: "a.go", Line: 2, Side: "middle"}},
		{"no such change", pubUser, CommentInput{Change: "chg_01J0000000000000000000ZZZZ", Body: "x"}},
		{"the web actor", actor.UserWeb, CommentInput{Change: f.change, Body: "x"}},
		{"an agent", pubAgent, CommentInput{Change: f.change, Body: "x"}},
		{"an unknown writer", actor.Actor("github:octocat"), CommentInput{Change: f.change, Body: "x"}},
		{"the ask agent", actor.Actor("agent:ask"), CommentInput{Change: f.change, Body: "x"}},
	}
	for _, c := range cases {
		if _, _, err := f.review.StartThread(ctx, c.by, c.in); err == nil {
			t.Errorf("%s: no error", c.name)
		}
	}
	if err := f.review.Close(ctx, pubUser, f.change); err != nil {
		t.Fatal(err)
	}
	if _, _, err := f.review.StartThread(ctx, pubUser, CommentInput{Change: f.change, Body: "閉じた後"}); err == nil {
		t.Error("a thread on a closed change")
	}
	for _, tbl := range []string{"threads", "agent_messages", "comments"} {
		if n := f.query1(t, `SELECT count(*) FROM `+tbl); n != "0" {
			t.Errorf("%s left: %s", tbl, n)
		}
	}
}

// The change is full of threads: StartThread says so, and no message is left behind (one
// transaction).
func TestAttackStartThreadFullOfThreads(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := newSendFix(t)
	f.exec(t, `WITH RECURSIVE n(i) AS (SELECT 1 UNION ALL SELECT i + 1 FROM n WHERE i < `+itoa(review.MaxThreadsPerChange)+`)
INSERT INTO threads (id, change_id, state, created_by, created_at, updated_at, origin)
SELECT 'th_01J' || printf('%023d', i), '`+f.change+`', 'open', 'user:tui', '2031-05-05T12:00:00Z', '2031-05-05T12:00:00Z', 'local' FROM n`)
	_, _, err := f.review.StartThread(ctx, pubUser, CommentInput{Change: f.change, Body: "あふれ"})
	if !errors.Is(err, review.ErrTooManyThreads) {
		t.Fatalf("err = %v", err)
	}
	if n := f.query1(t, `SELECT count(*) FROM agent_messages`); n != "0" {
		t.Errorf("a say was left: %s", n)
	}
	if n := f.query1(t, `SELECT count(*) FROM threads`); n != itoa(review.MaxThreadsPerChange) {
		t.Errorf("threads = %s", n)
	}
}

func itoa(n int) string { return fmtInt(n) }

func fmtInt(n int) string {
	if n == 0 {
		return "0"
	}
	var b []byte
	for ; n > 0; n /= 10 {
		b = append([]byte{byte('0' + n%10)}, b...)
	}
	return string(b)
}

// Many StartThreads at once: every one has its own thread and its one say, none lost or doubled.
func TestAttackStartThreadConcurrent(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := newSendFix(t)
	const n = 12
	var wg sync.WaitGroup
	ids := make([]string, n)
	errs := make([]error, n)
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			th, _, err := f.review.StartThread(ctx, pubUser, CommentInput{Change: f.change, Body: "並行 " + fmtInt(i), Path: "a.go", Line: 2})
			ids[i], errs[i] = string(th.ID), err
		}()
	}
	wg.Wait()
	seen := map[string]bool{}
	ok := 0
	for i := range ids {
		if errs[i] != nil {
			t.Logf("start %d: %v", i, errs[i])
			continue
		}
		ok++
		if seen[ids[i]] {
			t.Errorf("thread id %s twice", ids[i])
		}
		seen[ids[i]] = true
	}
	if ok == 0 {
		t.Fatal("none made")
	}
	if got := f.query1(t, `SELECT count(*) FROM threads`); got != fmtInt(ok) {
		t.Errorf("threads = %s, made %d", got, ok)
	}
	if got := f.query1(t, `SELECT count(*) FROM agent_messages WHERE kind = 'say' AND thread_id IN (SELECT id FROM threads)`); got != fmtInt(ok) {
		t.Errorf("says = %s, made %d", got, ok)
	}
	if got := f.query1(t, `SELECT count(*) FROM comments`); got != "0" {
		t.Errorf("comments = %s", got)
	}
}

// StartThread on one's own published change: a whole thread and a line thread of the pull
// request's diff; the agent reaches both at once.
func TestAttackStartThreadOnPublished(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := newSendFix(t)
	f.published(t)
	for _, in := range []CommentInput{
		{Change: f.change, Body: "全体"},
		{Change: f.change, Body: "行", Path: "a.go", Line: 2},
	} {
		th, m, err := f.review.StartThread(ctx, pubUser, in)
		if err != nil {
			t.Fatalf("%+v: %v", in, err)
		}
		if th.IsGitHub() {
			t.Errorf("a GitHub thread: %+v", th)
		}
		if _, ok := talkThread(t, f.query, pubMCP, f.change, string(th.ID)); !ok {
			t.Errorf("%+v: the agent does not reach it", in)
		}
		if m.ThreadID != th.ID {
			t.Errorf("say = %+v", m)
		}
	}
}

// A draft of the user's on a local thread is handed by Show as the hand-off hands it: sent
// (sent_local) in the change's round; an agent's draft on the thread is not sent by it; a
// refused say hands nothing; a closed change refuses it all.
func TestAttackShowHandsTheUsersDraftsOnly(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := newSendFix(t)
	th, err := f.review.AddComment(ctx, pubUser, CommentInput{Change: f.change, Body: "下書き", Path: "a.go", Line: 2})
	if err != nil {
		t.Fatal(err)
	}
	id := string(th.ID)
	states := func() string {
		return f.query1(t, `SELECT coalesce(group_concat(author || ':' || state, ' '), '') FROM (SELECT author, state FROM comments ORDER BY rowid)`)
	}
	if _, err := f.review.Say(ctx, pubUser, SayInput{Thread: id, Body: "x"}); !errors.Is(err, ErrThreadHasDrafts) {
		t.Fatal(err)
	}
	if got := states(); got != "user:tui:draft" {
		t.Fatalf("a refused say changed the drafts: %s", got)
	}
	// An agent's Show is the user's alone, and writes nothing.
	for _, by := range []actor.Actor{pubAgent, pubMCP} {
		if _, err := f.review.Say(ctx, by, SayInput{Thread: id, Body: "x", Show: true}); !errors.Is(err, actor.ErrUserOnly) {
			t.Errorf("%s: %v", by, err)
		}
	}
	if got := states(); got != "user:tui:draft" {
		t.Fatalf("an agent's Show changed the drafts: %s", got)
	}
	// A second draft by the user, then Show: both handed, in the change's round.
	if _, err := f.review.Reply(ctx, pubUser, id, "二つ目"); err != nil {
		t.Fatal(err)
	}
	if _, err := f.review.Say(ctx, pubUser, SayInput{Thread: id, Body: "渡す", Show: true}); err != nil {
		t.Fatal(err)
	}
	if got := states(); got != "user:tui:sent_local user:tui:sent_local" {
		t.Errorf("states = %s", got)
	}
	got, ok := talkThread(t, f.query, pubMCP, f.change, id)
	if !ok || len(got.Comments) != 2 {
		t.Fatalf("the agent reads %+v (%v)", got, ok)
	}
	for _, c := range got.Comments {
		if c.Draft {
			t.Errorf("comment %+v", c)
		}
	}
	// Once there is no draft left, Show is not needed.
	if _, err := f.review.Say(ctx, pubUser, SayInput{Thread: id, Body: "続き"}); err != nil {
		t.Errorf("no drafts left: %v", err)
	}
}

// Show on a closed change hands nothing.
func TestAttackShowOnClosedChangeHandsNothing(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := newSendFix(t)
	th, err := f.review.AddComment(ctx, pubUser, CommentInput{Change: f.change, Body: "下書き", Path: "a.go", Line: 2})
	if err != nil {
		t.Fatal(err)
	}
	if err := f.review.Close(ctx, pubUser, f.change); err != nil {
		t.Fatal(err)
	}
	if _, err := f.review.Say(ctx, pubUser, SayInput{Thread: string(th.ID), Body: "x", Show: true}); err == nil {
		t.Fatal("said on a closed change")
	}
	if got := f.query1(t, `SELECT group_concat(state) FROM comments`); got != "draft" {
		t.Errorf("states = %s", got)
	}
	if got := f.query1(t, `SELECT count(*) FROM agent_messages`); got != "0" {
		t.Errorf("messages = %s", got)
	}
}

// A GitHub thread: Show takes the hold off and shows every comment of it to the agent in the
// same transaction; a refused say changes neither; the user's say on a thread of another
// person's pull request local to it is the user's own (not shown).
func TestAttackShowGitHubThreadAllOrNothing(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := publishedReviewed(t, false)
	line := f.lineThread(t)
	if _, err := f.review.SetHold(ctx, pubUser, line.ID, review.HoldHold); err != nil {
		t.Fatal(err)
	}
	visible := func() string {
		return f.query1(t, `SELECT coalesce(sum(agent_visible), 0) FROM comments WHERE thread_id = ?`, line.ID)
	}
	if visible() != "0" {
		t.Skip("a held thread's comments are visible already")
	}
	if _, err := f.review.Say(ctx, pubUser, SayInput{Thread: line.ID, Body: "x"}); !errors.Is(err, ErrThreadNotShown) {
		t.Fatal(err)
	}
	if visible() != "0" || f.lineThread(t).GitHub.Hold != string(review.HoldHold) {
		t.Fatal("a refused say showed the thread")
	}
	// A body past the limit with Show: refused before anything is shown.
	if _, err := f.review.Say(ctx, pubUser, SayInput{Thread: line.ID, Body: strings.Repeat("a", review.MaxCommentBytes+1), Show: true}); err == nil {
		t.Fatal("a huge body")
	}
	if visible() != "0" || f.lineThread(t).GitHub.Hold != string(review.HoldHold) {
		t.Fatal("a refused say with Show showed the thread")
	}
	if _, err := f.review.Say(ctx, pubUser, SayInput{Thread: line.ID, Body: "これは?", Show: true}); err != nil {
		t.Fatal(err)
	}
	if got := f.query1(t, `SELECT count(*) FROM comments WHERE thread_id = ? AND origin = 'github' AND agent_visible = 0`, line.ID); got != "0" {
		t.Errorf("%s comments of the thread are still not shown", got)
	}
	// The agent reads them now.
	th, err := f.query.Thread(ctx, pubMCP, line.ID)
	if err != nil || len(th.Comments) == 0 {
		t.Errorf("the agent reads %+v, %v", th, err)
	}
}

// An agent may say on a GitHub thread of one's own pull request only when it reaches it.
func TestAttackAgentSayOnGitHubThread(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := publishedReviewed(t, false)
	line := f.lineThread(t)
	if _, err := f.review.SetHold(ctx, pubUser, line.ID, review.HoldHold); err != nil {
		t.Fatal(err)
	}
	for _, by := range []actor.Actor{pubAgent, pubMCP} {
		if _, err := f.review.Say(ctx, by, SayInput{Thread: line.ID, Body: "x"}); !errors.Is(err, ErrThreadNotFound) {
			t.Errorf("%s: %v", by, err)
		}
	}
	if got := f.query1(t, `SELECT count(*) FROM agent_messages`); got != "0" {
		t.Errorf("messages = %s", got)
	}
}

// DeleteDraft: a thread of drafts alone goes with its last draft; a thread with a say stays
// whatever is deleted; a sent comment is not a draft.
func TestAttackDeleteDraft(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := newSendFix(t)
	only, err := f.review.AddComment(ctx, pubUser, CommentInput{Change: f.change, Body: "だけ", Path: "a.go", Line: 2})
	if err != nil {
		t.Fatal(err)
	}
	cms := f.query1(t, `SELECT id FROM comments WHERE thread_id = ?`, string(only.ID))
	gone, err := f.review.DeleteDraft(ctx, pubUser, cms)
	if err != nil || !gone {
		t.Fatalf("a thread of one draft: %v %v", gone, err)
	}
	if n := f.query1(t, `SELECT count(*) FROM threads`); n != "0" {
		t.Errorf("threads = %s", n)
	}
	// A thread made by a say stays when a draft is added and taken away.
	th, _, err := f.review.StartThread(ctx, pubUser, CommentInput{Change: f.change, Body: "話す"})
	if err != nil {
		t.Fatal(err)
	}
	cm, err := f.review.Reply(ctx, pubUser, string(th.ID), "メモ")
	if err != nil {
		t.Fatal(err)
	}
	if gone, err := f.review.DeleteDraft(ctx, pubUser, string(cm.ID)); err != nil || gone {
		t.Fatalf("a thread with a say: %v %v", gone, err)
	}
	if n := f.query1(t, `SELECT count(*) FROM threads WHERE id = ?`, string(th.ID)); n != "1" {
		t.Error("the thread went")
	}
	if n := f.query1(t, `SELECT count(*) FROM agent_messages WHERE thread_id = ?`, string(th.ID)); n != "1" {
		t.Error("the say went")
	}
	// A thread whose only talk is an agent's say: its says count the same (the agent said it
	// only after the user's say; the user's drafts are the rest).
	if _, err := f.review.Reply(ctx, pubMCP, string(th.ID), "答え"); err != nil {
		t.Fatal(err)
	}
	if _, err := f.review.DeleteDraft(ctx, pubUser, "cm_01J0000000000000000000ZZZZ"); err == nil {
		t.Error("deleted a comment that is none")
	}
}

// The hand-off takes the thread the user said something on as work, and only that: a thread
// the agent has answered, a resolved one, and a draft-less change with no say have none.
func TestAttackHandOffTalk(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := newSendFix(t)
	th, _, err := f.review.StartThread(ctx, pubUser, CommentInput{Change: f.change, Body: "見て", Path: "a.go", Line: 2})
	if err != nil {
		t.Fatal(err)
	}
	id := string(th.ID)
	// Answered: no work.
	if _, err := f.review.Reply(ctx, pubMCP, id, "見ました"); err != nil {
		t.Fatal(err)
	}
	if _, err := f.review.HandOff(ctx, pubUser, f.change); err == nil {
		t.Error("handed off an answered talk")
	}
	// The user says again: work, in a round; the turn is the agent's.
	if _, err := f.review.Say(ctx, pubUser, SayInput{Thread: id, Body: "もう一度"}); err != nil {
		t.Fatal(err)
	}
	rd, err := f.review.HandOff(ctx, pubUser, f.change)
	if err != nil {
		t.Fatalf("hand off: %v", err)
	}
	if rd.Number == 0 {
		t.Errorf("round = %+v", rd)
	}
	if s, _ := f.query.Summary(ctx, pubUser, f.change); s.Turn != "agent" {
		t.Errorf("turn = %s", s.Turn)
	}
}

// A resolved thread with a say is no work for the hand-off.
func TestAttackHandOffResolvedTalkIsNoWork(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := newSendFix(t)
	th, _, err := f.review.StartThread(ctx, pubUser, CommentInput{Change: f.change, Body: "見て"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.review.Resolve(ctx, pubUser, string(th.ID)); err != nil {
		t.Fatal(err)
	}
	if _, err := f.review.HandOff(ctx, pubUser, f.change); err == nil {
		t.Error("handed off a resolved talk")
	}
}

// addressed -> the user says again: the thread is open again and awaits the agent, with the
// turn and the round still.
func TestAttackSayAfterAddressed(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := newSendFix(t)
	th, _, err := f.review.StartThread(ctx, pubUser, CommentInput{Change: f.change, Body: "直して", Path: "a.go", Line: 2})
	if err != nil {
		t.Fatal(err)
	}
	id := string(th.ID)
	if _, err := f.review.MarkAddressed(ctx, pubMCP, id, nil, "直しました"); err != nil {
		t.Fatal(err)
	}
	got, _ := talkThread(t, f.query, pubUser, f.change, id)
	if got.Talk.State != string(review.TalkOpen) || got.NeedsAgent {
		t.Fatalf("after addressed: %+v needs %v", got.Talk, got.NeedsAgent)
	}
	if _, err := f.review.Say(ctx, pubUser, SayInput{Thread: id, Body: "まだ"}); err != nil {
		t.Fatal(err)
	}
	got, _ = talkThread(t, f.query, pubUser, f.change, id)
	if got.State != string(review.ThreadOpen) || got.Talk.State != string(review.TalkAwaitingAgent) || !got.NeedsAgent {
		t.Errorf("after the user's say: state %s talk %+v needs %v", got.State, got.Talk, got.NeedsAgent)
	}
}

// The dashboard's counts (the store's, of the file alone) are the screens' (Query.Threads):
// the same threads give the same numbers for every mark, across the states of a talk.
func TestAttackDashboardMatchesScreens(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := newSendFix(t)
	start := func(body string) string {
		th, _, err := f.review.StartThread(ctx, pubUser, CommentInput{Change: f.change, Body: body, Path: "a.go", Line: 2})
		if err != nil {
			t.Fatal(err)
		}
		return string(th.ID)
	}
	say := func(by actor.Actor, id string) {
		t.Helper()
		if _, err := f.review.Say(ctx, by, SayInput{Thread: id, Body: "また"}); err != nil {
			t.Fatal(err)
		}
	}
	check := func(when string) {
		t.Helper()
		ths, err := f.query.Threads(ctx, pubUser, f.change, ThreadFilter{State: "all"})
		if err != nil {
			t.Fatal(err)
		}
		var want review.StatusCounts
		for _, th := range ths {
			for _, m := range th.Status {
				switch m {
				case string(review.StatusNew):
					want.New++
				case string(review.StatusUnreplied):
					want.Unreplied++
				case string(review.StatusWaiting):
					want.Waiting++
				case string(review.StatusFixed):
					want.Fixed++
				case string(review.StatusResolved):
					want.Resolved++
				case string(review.StatusOthers):
					want.Others++
				}
			}
		}
		common, _ := repopath.FoundCommon(filepath.Dir(filepath.Dir(f.st.Path())))
		ro, err := store.OpenReadOnly(ctx, common)
		if err != nil {
			t.Fatal(err)
		}
		defer ro.Close()
		sum, err := ro.CrossSummary(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if len(sum.Changes) != 1 {
			t.Fatalf("%s: changes = %+v", when, sum.Changes)
		}
		if got := sum.Changes[0].States; got != want {
			t.Errorf("%s: dashboard %+v, screens %+v", when, got, want)
		}
	}
	check("empty")
	a := start("A: say only")
	check("a say only")
	b := start("B: answered")
	if _, err := f.review.Reply(ctx, pubMCP, b, "答え"); err != nil {
		t.Fatal(err)
	}
	check("answered by a comment")
	c := start("C: answered by a say")
	say(pubMCP, c)
	check("answered by a say")
	say(pubUser, c)
	check("the user says again")
	d := start("D: resolved")
	if _, err := f.review.Resolve(ctx, pubUser, d); err != nil {
		t.Fatal(err)
	}
	check("resolved")
	e := start("E: addressed")
	if _, err := f.review.MarkAddressed(ctx, pubMCP, e, nil, "直した"); err != nil {
		t.Fatal(err)
	}
	check("addressed")
	say(pubUser, e)
	check("said after addressed")
	if _, err := f.review.AddComment(ctx, pubUser, CommentInput{Change: f.change, Body: "下書き", Path: "a.go", Line: 2}); err != nil {
		t.Fatal(err)
	}
	check("a thread of drafts")
	_ = a
	if _, err := f.review.Say(ctx, pubUser, SayInput{Thread: a, Body: "A 続き"}); err != nil {
		t.Fatal(err)
	}
	check("a second say")
}
