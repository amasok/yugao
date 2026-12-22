package app

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/review"
)

// Breaking the requests before the pull request (local-canvas design-ask.md): refusals that
// write nothing, races, an agent's malformed commit and rows written into the store.

// threadDrafts is how many comments of thread id are still drafts.
func (f *sendFix) draftsOn(t *testing.T, id string) int {
	t.Helper()
	var n int
	if err := f.sqlDB(t).QueryRow(`SELECT count(*) FROM comments WHERE thread_id = ? AND state = 'draft'`, id).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

// lineDraft is a thread of one draft of the user's.
func (f *sendFix) lineDraft(t *testing.T) string {
	t.Helper()
	f.later(time.Second)
	th, err := f.review.AddComment(context.Background(), pubUser, CommentInput{Change: f.change, Body: "下書き", Path: "a.go", Line: 2})
	if err != nil {
		t.Fatal(err)
	}
	return string(th.ID)
}

func (f *sendFix) noRequest(t *testing.T) {
	t.Helper()
	var n int
	if err := f.sqlDB(t).QueryRow(`SELECT (SELECT count(*) FROM agent_requests) + (SELECT count(*) FROM agent_messages WHERE kind = 'request')`).Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != 0 {
		t.Errorf("a refused request wrote %d rows", n)
	}
}

// A thread refused after another's drafts were handed in the same transaction takes the
// hand-off back: no draft reaches the agent without its request.
func TestLocalFixAttackRefusedHandsNoDraft(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f, _, id := fixTalk(t, "直して")
	draft := f.lineDraft(t)
	resolved := f.startTalk(t, "済み")
	if _, err := f.review.Resolve(ctx, pubUser, resolved); err != nil {
		t.Fatal(err)
	}
	for _, bad := range []string{resolved, "th_01J0000000000000000000ZZZZ"} {
		_, err := f.review.Request(ctx, pubUser, RequestInput{Change: f.change, Kind: "fix", Threads: []string{draft, id, bad}, Show: true})
		if err == nil {
			t.Fatalf("asked with %s", bad)
		}
		if n := f.draftsOn(t, draft); n != 1 {
			t.Errorf("after a refusal for %s: %d drafts left, want 1", bad, n)
		}
	}
	f.noRequest(t)
}

// Between the screen and the write: drafts added, the change closed, the thread gone.
func TestLocalFixAttackRaces(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	run := func(t *testing.T, want error, meanwhile func(f *sendFix, id string)) {
		t.Helper()
		f, fg, id := fixTalk(t, "直して")
		rv := f.review
		real := rv.store
		rv.store = &beforeWrite{Store: real, fn: func() { meanwhile(f, id) }}
		_, err := rv.Request(ctx, pubUser, RequestInput{Change: f.change, Kind: "fix", Threads: []string{id}})
		rv.store = real
		if !errors.Is(err, want) || fg.adds != 0 {
			t.Errorf("err = %v, want %v (adds %d)", err, want, fg.adds)
		}
		f.noRequest(t)
	}
	t.Run("the change is closed", func(t *testing.T) {
		t.Parallel()
		run(t, review.ErrChangeClosed, func(f *sendFix, _ string) {
			if _, err := f.sqlDB(t).Exec(`UPDATE changes SET state = 'closed'`); err != nil {
				t.Error(err)
			}
		})
	})
	t.Run("a draft is added on the thread", func(t *testing.T) {
		t.Parallel()
		run(t, ErrThreadHasDrafts, func(f *sendFix, id string) {
			if _, err := f.sqlDB(t).Exec(`INSERT INTO comments (id, thread_id, author, body, state, created_at, updated_at)
  VALUES ('cm_01J0000000000000000000000A', ?, 'user:tui', 'late', 'draft', '2026-12-22T00:00:00Z', '2026-12-22T00:00:00Z')`, id); err != nil {
				t.Error(err)
			}
		})
	})
}

// Taking and cancelling a fix at once, and two asks at once: one request, one end.
func TestLocalFixAttackConcurrent(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f, _, id := fixTalk(t, "直して")
	other := f.startTalk(t, "もう一つ")
	var wg sync.WaitGroup
	errs := make([]error, 4)
	for i := range errs {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, errs[i] = f.review.Request(ctx, pubUser, RequestInput{Change: f.change, Kind: "fix", Threads: []string{id, other}})
		}()
	}
	wg.Wait()
	ok := 0
	for _, err := range errs {
		if err == nil {
			ok++
		}
	}
	rs, err := f.query.Requests(ctx, pubUser, f.change)
	if err != nil || ok != 1 || len(rs.Requests) != 1 {
		t.Fatalf("%d asked, %d queued (%v, errs %v)", ok, len(rs.Requests), err, errs)
	}
	req := rs.Requests[0].ID
	var takeErr, cancelErr error
	wg.Add(2)
	go func() { defer wg.Done(); _, takeErr = f.review.Take(ctx, pubMCP, req) }()
	go func() { defer wg.Done(); _, cancelErr = f.review.Cancel(ctx, pubUser, req) }()
	wg.Wait()
	if cancelErr != nil || (takeErr != nil && !errors.Is(takeErr, review.ErrRequestCanceled)) {
		t.Errorf("take %v, cancel %v", takeErr, cancelErr)
	}
	if _, err := f.review.Finish(ctx, pubMCP, FinishInput{Request: req, Result: "done"}); err == nil {
		t.Error("a canceled fix was finished")
	}
	// The user's cancel is no move of the agent's.
	if got := f.talkStage(t, id); got != review.TalkAwaitingAgent {
		t.Errorf("after the cancel: %s", got)
	}
}

// A commit of any form on a fix with no worktree writes nothing; neither does an agent
// that did not take it.
func TestLocalFixAttackCommitValues(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f, _, id := fixTalk(t, "直して")
	f.later(time.Second)
	req, err := f.review.Request(ctx, pubUser, RequestInput{Change: f.change, Kind: "fix", Threads: []string{id}})
	if err != nil {
		t.Fatal(err)
	}
	// Not taken yet.
	if _, err := f.review.Finish(ctx, pubMCP, FinishInput{Request: req.ID, Result: "done", Commit: "x"}); err == nil {
		t.Error("finished a queued request")
	}
	if _, err := f.review.Take(ctx, pubMCP, req.ID); err != nil {
		t.Fatal(err)
	}
	for _, commit := range []string{"HEAD", " ", "\x00", "\x1b[2J", "-x", strings.Repeat("a", 1<<20), strings.Repeat("0", 40)} {
		_, err := f.review.Finish(ctx, pubMCP, FinishInput{Request: req.ID, Result: "done", Commit: commit})
		if !errors.Is(err, review.ErrRequestCommitHere) {
			t.Errorf("commit %q: %v", commit[:min(len(commit), 20)], err)
			continue
		}
		if strings.ContainsAny(err.Error(), "\x00\x1b") || len(err.Error()) > 1000 {
			t.Errorf("the error echoes the commit: %q", err.Error()[:min(len(err.Error()), 200)])
		}
		if _, err := f.review.Finish(ctx, actor.AgentCLI, FinishInput{Request: req.ID, Result: "done", Commit: commit}); err == nil {
			t.Error("another agent finished it")
		}
	}
	var state, result, note string
	if err := f.sqlDB(t).QueryRow(`SELECT state, ifnull(result_oid, ''), ifnull(result_note, '') FROM agent_requests`).Scan(&state, &result, &note); err != nil {
		t.Fatal(err)
	}
	if state != "taken" || result != "" || note != "" {
		t.Errorf("state %q, result %q, note %q", state, result, note)
	}
}

// Rows written into the store past the use cases: a result on a fix with no worktree is
// not accepted, a list of threads that is no JSON and broken dates do not break the views,
// and a thread of another change named by a request does not move.
func TestLocalFixAttackForgedRows(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f, fg, id := fixTalk(t, "直して")
	req := f.takenLocalFix(t, id)
	if _, err := f.review.Finish(ctx, pubMCP, FinishInput{Request: req.ID, Result: "done"}); err != nil {
		t.Fatal(err)
	}
	db := f.sqlDB(t)
	head := f.git.oid("feat/x")
	exec := func(q string, args ...any) {
		t.Helper()
		if _, err := db.Exec(q, args...); err != nil {
			t.Fatal(err)
		}
	}
	exec(`UPDATE agent_requests SET result_oid = ?`, head)
	if _, err := f.review.AcceptFix(ctx, pubUser, req.ID); err == nil {
		t.Error("accepted a result on a fix with no worktree")
	}
	var accepted string
	if err := db.QueryRow(`SELECT ifnull(accepted_oid, '') FROM agent_requests`).Scan(&accepted); err != nil || accepted != "" {
		t.Errorf("accepted_oid %q %v", accepted, err)
	}
	if err := f.review.DiscardFix(ctx, pubUser, req.ID); err == nil || len(fg.removed) != 0 {
		t.Errorf("discard: %v, removed %v", err, fg.removed)
	}
	for _, q := range []string{
		`UPDATE agent_requests SET threads = 'not json'`,
		`UPDATE agent_requests SET threads = '{"a":1}'`,
		`UPDATE agent_requests SET threads = '["` + id + `"]', updated_at = 'yesterday'`,
		`UPDATE agent_requests SET kind = 'reply'`,
	} {
		exec(q)
		if got := f.talkStage(t, id); got != review.TalkAwaitingAgent {
			t.Errorf("after %s: %s", q, got)
		}
		if _, err := f.query.Requests(ctx, pubUser, f.change); err != nil {
			t.Errorf("after %s: %v", q, err)
		}
	}
	// A request of another change that names the thread.
	exec(`UPDATE agent_requests SET state = 'done', updated_at = '2099-01-01T00:00:00Z', change_id = 'chg_01J0000000000000000000000Z'`)
	if got := f.talkStage(t, id); got != review.TalkAwaitingAgent {
		t.Errorf("another change's request moved the thread: %s", got)
	}
}

// 50 threads are taken, 51 are refused and write nothing.
func TestLocalFixAttackThreadCount(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f, _, id := fixTalk(t, "直して")
	ids := []string{id}
	for range review.MaxRequestThreads {
		ids = append(ids, f.startTalk(t, "x"))
	}
	if _, err := f.review.Request(ctx, pubUser, RequestInput{Change: f.change, Kind: "fix", Threads: ids}); !errors.Is(err, review.ErrRequestThreads) {
		t.Errorf("51 threads: %v", err)
	}
	f.noRequest(t)
	got, err := f.review.Request(ctx, pubUser, RequestInput{Change: f.change, Kind: "fix", Threads: ids[:review.MaxRequestThreads]})
	if err != nil || len(got.Threads) != review.MaxRequestThreads {
		t.Errorf("50 threads: %d %v", len(got.Threads), err)
	}
}
