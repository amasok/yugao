package app

import (
	"context"
	"testing"

	"github.com/amasok/yugao/internal/domain/review"
)

// reachedEverywhere reads thread id as the user does in the overview, in the list of all
// threads and as one thread, and fails unless the three say the same Reached; it also
// checks that Reached is true exactly when the agent (the MCP) can read the thread
// (openspec/changes/archive/2026-12-22-review-layout design-thread.md 2.3: the TUI asks before it shows a
// thread the agent does not reach).
func (f *sendFix) reachedEverywhere(t *testing.T, id string) bool {
	t.Helper()
	ctx := context.Background()
	ov, err := f.query.Overview(ctx, pubUser, f.change)
	if err != nil {
		t.Fatal(err)
	}
	var fromOv, found bool
	for _, th := range ov.Threads {
		if th.ID == id {
			fromOv, found = th.Reached, true
		}
	}
	if !found {
		t.Fatalf("%s: not in the overview", id)
	}
	list, ok := talkThread(t, f.query, pubUser, f.change, id)
	if !ok {
		t.Fatalf("%s: not in the list", id)
	}
	one, err := f.query.Thread(ctx, pubUser, id)
	if err != nil {
		t.Fatal(err)
	}
	if fromOv != list.Reached || fromOv != one.Reached {
		t.Errorf("%s: Reached overview %v, list %v, thread %v", id, fromOv, list.Reached, one.Reached)
	}
	_, agentErr := f.query.Thread(ctx, pubMCP, id)
	if (agentErr == nil) != fromOv {
		t.Errorf("%s: Reached %v, the agent's read: %v", id, fromOv, agentErr)
	}
	return fromOv
}

// A local thread of one's own change: a lone draft is not reached; a word said (a thread
// started by a say) or a draft handed with Show is; the three reads agree.
func TestReachedLocalThreads(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := newSendFix(t)
	draft, err := f.review.AddComment(ctx, pubUser, CommentInput{Change: f.change, Body: "下書き", Path: "a.go", Line: 2})
	if err != nil {
		t.Fatal(err)
	}
	if f.reachedEverywhere(t, string(draft.ID)) {
		t.Error("a lone draft is reached")
	}
	started, _, err := f.review.StartThread(ctx, pubUser, CommentInput{Change: f.change, Body: "ここは?", Path: "a.go", Line: 2})
	if err != nil {
		t.Fatal(err)
	}
	if !f.reachedEverywhere(t, string(started.ID)) {
		t.Error("a thread started by a say is not reached")
	}
	// A draft on the started thread does not make it less reached; a say with Show hands it.
	if _, err := f.review.Say(ctx, pubUser, SayInput{Thread: string(draft.ID), Body: "渡す", Show: true}); err != nil {
		t.Fatal(err)
	}
	if !f.reachedEverywhere(t, string(draft.ID)) {
		t.Error("a thread the user said on with its draft handed is not reached")
	}
}

// A GitHub thread of one's own pull request: not reached while held (the mark of not
// handing it) and before the hand-off; reached once shown by a say with Show. The three reads
// agree on each step.
func TestReachedGitHubThread(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := publishedReviewed(t, false)
	line := f.lineThread(t)
	if _, err := f.review.SetHold(ctx, pubUser, line.ID, review.HoldHold); err != nil {
		t.Fatal(err)
	}
	if f.reachedEverywhere(t, line.ID) {
		t.Error("a held GitHub thread is reached")
	}
	if _, err := f.review.Say(ctx, pubUser, SayInput{Thread: line.ID, Body: "これは?", Show: true}); err != nil {
		t.Fatal(err)
	}
	if !f.reachedEverywhere(t, line.ID) {
		t.Error("a shown GitHub thread is not reached")
	}
}
