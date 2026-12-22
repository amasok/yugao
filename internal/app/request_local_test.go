package app

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/review"
)

// The requests before the pull request (local-canvas design-ask.md): a review of the change,
// and a fix of its local threads committed on its own branch, with no worktree.

// localTalk is a change before its pull request with a local thread the user said body on,
// its fixes' git recorded.
func fixTalk(t *testing.T, body string) (*sendFix, *fakeFixGit, string) {
	t.Helper()
	f := newSendFix(t)
	fg := newFakeFixGit(f.git)
	f.review.WithFixTrees(fg)
	f.publish.WithFixTrees(fg)
	return f, fg, f.startTalk(t, body)
}

// startTalk starts a local thread with the user's say body.
func (f *sendFix) startTalk(t *testing.T, body string) string {
	t.Helper()
	f.later(time.Second)
	th, _, err := f.review.StartThread(context.Background(), pubUser, CommentInput{Change: f.change, Body: body, Path: "a.go", Line: 2})
	if err != nil {
		t.Fatal(err)
	}
	return string(th.ID)
}

// talkStage is local thread id's state.
func (f *sendFix) talkStage(t *testing.T, id string) review.TalkState {
	t.Helper()
	th, ok := talkThread(t, f.query, pubUser, f.change, id)
	if !ok || th.Talk == nil {
		t.Fatalf("no talk of %s", id)
	}
	return review.TalkState(th.Talk.State)
}

// takenLocalFix asks a fix of threads ids and has the agent take it.
func (f *sendFix) takenLocalFix(t *testing.T, ids ...string) review.Request {
	t.Helper()
	ctx := context.Background()
	f.later(time.Second)
	req, err := f.review.Request(ctx, pubUser, RequestInput{Change: f.change, Kind: "fix", Threads: ids})
	if err != nil {
		t.Fatalf("ask: %v", err)
	}
	f.later(time.Second)
	if _, err := f.review.Take(ctx, pubMCP, req.ID); err != nil {
		t.Fatalf("take: %v", err)
	}
	return req
}

// The whole way with an agent: asked, taken with the change's branch and no worktree, a
// commit naming the thread, finished without commit; the thread is unresolved with the fix.
// No worktree, no branch and no commit of yugao's is made on the way.
func TestLocalFixRoundTrip(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f, fg, id := fixTalk(t, "ここは 503 だけ")
	branches := len(f.git.branches)
	req := f.takenLocalFix(t, id)
	if req.Worktree != "" || fg.adds != 0 || len(f.git.branches) != branches {
		t.Fatalf("worktree %q, adds %d, branches %v", req.Worktree, fg.adds, f.git.branches)
	}
	if got := f.talkStage(t, id); got != review.TalkAwaitingAgent {
		t.Errorf("asked: %s", got)
	}
	taken, err := f.query.RequestTaken(ctx, pubMCP, req.ID)
	if err != nil || taken.Request.Branch != "feat/x" || taken.Request.Worktree != "" || taken.Request.PR != 0 {
		t.Fatalf("taken = %+v %v", taken.Request, err)
	}
	if len(taken.Threads) != 1 || taken.Threads[0].ID != id || taken.Threads[0].Messages != 1 {
		t.Fatalf("threads = %+v", taken.Threads)
	}
	f.later(time.Second)
	fix := f.git.commit("feat/x", "fix", id)
	if _, err := f.review.Refresh(ctx, pubUser, f.change); err != nil {
		t.Fatal(err)
	}
	f.later(time.Second)
	got, err := f.review.Finish(ctx, pubMCP, FinishInput{Request: req.ID, Result: "done", Note: "直しました"})
	if err != nil || got.State != review.RequestDone || got.ResultOID != "" {
		t.Fatalf("finish = %+v %v", got, err)
	}
	th, _ := talkThread(t, f.query, pubUser, f.change, id)
	if th.State == string(review.ThreadResolved) || th.Talk.State != string(review.TalkOpen) || len(th.FixCommits) != 1 || th.FixCommits[0].OID != fix {
		t.Errorf("after: state %s, talk %+v, fixes %+v", th.State, th.Talk, th.FixCommits)
	}
	// Nothing to accept or to throw away.
	if _, err := f.review.AcceptFix(ctx, pubUser, req.ID); err == nil {
		t.Error("a fix with no worktree was accepted")
	}
	if err := f.review.DiscardFix(ctx, pubUser, req.ID); err == nil || len(fg.removed) != 0 {
		t.Errorf("discard: %v, removed %v", err, fg.removed)
	}
}

// A review takes no threads and needs no pull request.
func TestLocalReviewRoundTrip(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := newSendFix(t)
	req, err := f.review.Request(ctx, pubUser, RequestInput{Change: f.change, Kind: "review"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.review.Take(ctx, pubMCP, req.ID); err != nil {
		t.Fatal(err)
	}
	if taken, err := f.query.RequestTaken(ctx, pubMCP, req.ID); err != nil || taken.Request.Branch != "" || len(taken.Threads) != 0 {
		t.Errorf("taken = %+v %v", taken, err)
	}
	if _, err := f.review.AddComment(ctx, pubMCP, CommentInput{Change: f.change, Body: "気づいたこと", Path: "a.go", Line: 2}); err != nil {
		t.Fatal(err)
	}
	if _, err := f.review.Finish(ctx, pubMCP, FinishInput{Request: req.ID, Result: "done"}); err != nil {
		t.Fatal(err)
	}
	if _, err := f.review.Request(ctx, pubUser, RequestInput{Change: f.change, Kind: "reply", Threads: []string{f.startTalk(t, "x")}}); !errors.Is(err, review.ErrRequestNoPR) {
		t.Errorf("replies before the PR: %v", err)
	}
}

// commit given on finishing a fix with no worktree is refused whatever the result, writes
// nothing and leaves the request taken; without it, it ends.
func TestLocalFixFinishCommitRefused(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f, _, id := fixTalk(t, "直して")
	req := f.takenLocalFix(t, id)
	head := f.git.oid("feat/x")
	for _, result := range []string{"done", "failed", "withdraw"} {
		_, err := f.review.Finish(ctx, pubMCP, FinishInput{Request: req.ID, Result: result, Commit: head})
		var ie *InputError
		if !errors.Is(err, review.ErrRequestCommitHere) || !errors.As(err, &ie) || ie.Field != "commit" {
			t.Errorf("%s with a commit: %v", result, err)
		}
	}
	if _, err := f.review.Finish(ctx, pubMCP, FinishInput{Request: req.ID, Result: "release", Note: "x", Commit: head}); !errors.Is(err, review.ErrRequestReleaseCommit) {
		t.Errorf("release with a commit: %v", err)
	}
	rs, err := f.query.Requests(ctx, pubUser, f.change)
	if err != nil || len(rs.Requests) != 1 || rs.Requests[0].State != "taken" || rs.Requests[0].ResultNote != "" {
		t.Fatalf("requests = %+v %v", rs, err)
	}
	// Another agent does not end it, with a commit or without.
	if _, err := f.review.Finish(ctx, actor.AgentMCP("other"), FinishInput{Request: req.ID, Result: "done"}); !errors.Is(err, review.ErrRequestNotYours) {
		t.Errorf("another agent: %v", err)
	}
	if got, err := f.review.Finish(ctx, pubMCP, FinishInput{Request: req.ID, Result: "done"}); err != nil || got.State != review.RequestDone {
		t.Errorf("finish = %+v %v", got, err)
	}
}

// How each end of a fix leaves its thread: the agent's end is a move of the agent's, the
// user's cancel is none, a release keeps the request waiting; the user's say after the end
// waits for the agent again.
func TestLocalFixEndsMoveTheThread(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	for _, tc := range []struct {
		result string
		want   review.TalkState
	}{
		{"done", review.TalkOpen},
		{"failed", review.TalkOpen},
		{"withdraw", review.TalkOpen},
		{"cancel", review.TalkAwaitingAgent},
		{"release", review.TalkAwaitingAgent},
	} {
		t.Run(tc.result, func(t *testing.T) {
			t.Parallel()
			f, _, id := fixTalk(t, "直して")
			req := f.takenLocalFix(t, id)
			// The user writes after it was taken: the end still counts as the agent's move.
			f.later(time.Second)
			if _, err := f.review.Say(ctx, pubUser, SayInput{Thread: id, Body: "急ぎで"}); err != nil {
				t.Fatal(err)
			}
			f.later(time.Second)
			var err error
			if tc.result == "cancel" {
				_, err = f.review.Cancel(ctx, pubUser, req.ID)
			} else {
				_, err = f.review.Finish(ctx, pubMCP, FinishInput{Request: req.ID, Result: tc.result, Note: "n"})
			}
			if err != nil {
				t.Fatal(err)
			}
			if got := f.talkStage(t, id); got != tc.want {
				t.Errorf("after %s: %s, want %s", tc.result, got, tc.want)
			}
			f.later(time.Second)
			if _, err := f.review.Say(ctx, pubUser, SayInput{Thread: id, Body: "まだです"}); err != nil {
				t.Fatal(err)
			}
			if got := f.talkStage(t, id); got != review.TalkAwaitingAgent {
				t.Errorf("said after %s: %s", tc.result, got)
			}
		})
	}
}

// The threads a fix before the pull request takes: local ones of the change, not resolved,
// that the agent reaches. A refused request writes nothing.
func TestLocalFixThreadsRefused(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f, fg, id := fixTalk(t, "直して")
	resolved := f.startTalk(t, "済み")
	if _, err := f.review.Resolve(ctx, pubUser, resolved); err != nil {
		t.Fatal(err)
	}
	draft, err := f.review.AddComment(ctx, pubUser, CommentInput{Change: f.change, Body: "下書き", Path: "a.go", Line: 2})
	if err != nil {
		t.Fatal(err)
	}
	ask := func(ths ...string) error {
		_, err := f.review.Request(ctx, pubUser, RequestInput{Change: f.change, Kind: "fix", Threads: ths})
		return err
	}
	if err := ask(id, "th_01J0000000000000000000ZZZZ"); !errors.Is(err, ErrThreadNotFound) {
		t.Errorf("a thread not of the change: %v", err)
	}
	if err := ask(id, resolved); !errors.Is(err, errRequestThreadResolved) {
		t.Errorf("a resolved thread: %v", err)
	}
	if err := ask(id, string(draft.ID)); !errors.Is(err, ErrThreadHasDrafts) {
		t.Errorf("drafts without Show: %v", err)
	}
	if err := ask(); !errors.Is(err, review.ErrRequestNeedsThreads) {
		t.Errorf("no thread: %v", err)
	}
	if rs, err := f.query.Requests(ctx, pubUser, f.change); err != nil || len(rs.Requests) != 0 || fg.adds != 0 {
		t.Errorf("a refused fix left %+v %v, adds %d", rs, err, fg.adds)
	}
	if _, ok := talkThread(t, f.query, pubMCP, f.change, string(draft.ID)); ok {
		t.Error("a refused fix handed the draft")
	}
}

// With Show, the user's drafts on the thread are handed with the request.
func TestLocalFixHandsDrafts(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f, _, _ := fixTalk(t, "別の話")
	draft, err := f.review.AddComment(ctx, pubUser, CommentInput{Change: f.change, Body: "下書きの指摘", Path: "a.go", Line: 2})
	if err != nil {
		t.Fatal(err)
	}
	id := string(draft.ID)
	req, err := f.review.Request(ctx, pubUser, RequestInput{Change: f.change, Kind: "fix", Threads: []string{id}, Show: true})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.review.Take(ctx, pubMCP, req.ID); err != nil {
		t.Fatal(err)
	}
	taken, err := f.query.RequestTaken(ctx, pubMCP, req.ID)
	if err != nil || len(taken.Threads) != 1 || len(taken.Threads[0].Comments) != 1 || taken.Threads[0].Comments[0].Draft {
		t.Errorf("taken = %+v %v", taken, err)
	}
}

// beforeWrite runs fn once, before the next write: another process between a use case's
// read and its transaction.
type beforeWrite struct {
	Store
	fn func()
}

func (s *beforeWrite) Update(ctx context.Context, fn func(Tx) error) error {
	if do := s.fn; do != nil {
		s.fn = nil
		do()
	}
	return s.Store.Update(ctx, fn)
}

// Meanwhile the change got its pull request, or a thread was resolved: the fix is not
// queued (no fix of a pull request without its worktree).
func TestLocalFixRaces(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	t.Run("the pull request is made", func(t *testing.T) {
		t.Parallel()
		f, fg, id := fixTalk(t, "直して")
		rv := f.review
		real := rv.store
		rv.store = &beforeWrite{Store: real, fn: func() { f.published(t) }}
		_, err := rv.Request(ctx, pubUser, RequestInput{Change: f.change, Kind: "fix", Threads: []string{id}})
		rv.store = real
		if !errors.Is(err, ErrChanged) || fg.adds != 0 {
			t.Errorf("err = %v, adds %d", err, fg.adds)
		}
		if rs, _ := f.query.Requests(ctx, pubUser, f.change); len(rs.Requests) != 0 {
			t.Errorf("queued: %+v", rs.Requests)
		}
	})
	t.Run("the thread is resolved", func(t *testing.T) {
		t.Parallel()
		f, _, id := fixTalk(t, "直して")
		rv := f.review
		real := rv.store
		rv.store = &beforeWrite{Store: real, fn: func() {
			other := f.open(t)
			if _, err := other.review.Resolve(ctx, pubUser, id); err != nil {
				t.Error(err)
			}
		}}
		_, err := rv.Request(ctx, pubUser, RequestInput{Change: f.change, Kind: "fix", Threads: []string{id}})
		rv.store = real
		if !errors.Is(err, errRequestThreadResolved) {
			t.Errorf("err = %v", err)
		}
	})
}

// Taken before the pull request, finished after it: still no commit is taken and the branch
// shown while it is open is the change's own; an ended one makes no later fix of the pull
// request use a branch of the user's that has the fix's name.
func TestLocalFixFinishedAfterPublish(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f, fg, id := fixTalk(t, "直して")
	req := f.takenLocalFix(t, id)
	f.published(t)
	rs, err := f.query.Requests(ctx, pubUser, f.change)
	if err != nil || len(rs.Requests) != 1 || rs.Requests[0].Branch != "feat/x" || rs.Requests[0].PR != 1 {
		t.Fatalf("requests = %+v %v", rs, err)
	}
	if _, err := f.review.Finish(ctx, pubMCP, FinishInput{Request: req.ID, Result: "done", Commit: f.git.oid("feat/x")}); !errors.Is(err, review.ErrRequestCommitHere) {
		t.Errorf("with a commit: %v", err)
	}
	if _, err := f.review.Finish(ctx, pubMCP, FinishInput{Request: req.ID, Result: "done"}); err != nil {
		t.Fatal(err)
	}
	f.reviewed()
	f.viewerStarts()
	f.syncPR(t)
	if _, err := f.review.HandOff(ctx, pubUser, f.change); err != nil {
		t.Fatal(err)
	}
	f.review.WithFixTrees(fg)
	f.git.setBranch("yugao/fix-1", f.git.oid("main"))
	_, err = f.review.Request(ctx, pubUser, RequestInput{Change: f.change, Kind: "fix", Threads: []string{f.lineThread(t).ID}})
	if err == nil || err.Error() != review.ErrFixBranchMoved("yugao/fix-1").Error() {
		t.Errorf("the user's branch of the fix's name: %v", err)
	}
	if slices.Contains(fg.removed, fixPath) {
		t.Error("removed")
	}
}
