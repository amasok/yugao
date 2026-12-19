package app

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/anchor"
	"github.com/amasok/yugao/internal/domain/review"
)

// The table of ADR 0101 over every use case of the review and three writers (design.md 10
// 章), on the ports' fakes (moved from wire's TestWriterTable, #156 段 a). Which kind may do
// an op is actor's TestCan; here every use case asks actor (an allowed writer goes through,
// a refused one gets actor.ErrUserOnly / ErrAgentOnly) and a refused call changes nothing.
//
// wire's table, case by case (the same 13 ops × user:tui, agent:cli, agent:mcp:claude-code,
// the same state before each: a change on feat/x started by the agent, an agent's thread, a
// user's draft; the agent's thread resolved for Reopen; handed off for TakeBack and
// RequestReview; feat/y for StartReview), and the same checks: allowed → no error; refused →
// ErrUserOnly or ErrAgentOnly, and Threads(all) + Changes the same before and after. wire
// keeps the user's Resolve and the agent's MarkAddressed (wire's TestWriterTable).

// writerFix is a review on the fakes: main, feat/x (checked out, a.go's line 2 changed) and
// feat/y one commit each on main; the change of feat/x started by the agent, with a thread of
// the agent's and a draft of the user's on a.go:2.
type writerFix struct {
	review *Review
	query  *Query
	change review.Change
	thread review.Thread // the agent's
	draft  string        // the user's draft comment
}

func newWriterFix(t *testing.T, op actor.Op) *writerFix {
	t.Helper()
	ctx := context.Background()
	g := newGit()
	base := g.commit("main", "base")
	g.setTracking("origin/main", base)
	g.setBranch("feat/x", base)
	g.commit("feat/x", "x")
	g.setBranch("feat/y", base)
	g.commit("feat/y", "y")
	g.current = "feat/x"
	g.diff = []anchor.File{changedLine("a.go")}
	clock := newClock(time.Date(2031, 5, 5, 12, 0, 0, 0, time.UTC))
	clock.tick = time.Millisecond
	rv, q := New(testStore{openStore(t)}, g, clock, fakeLinks{})
	c, err := rv.StartReview(ctx, pubAgent, StartInput{Title: "X を足す"})
	if err != nil {
		t.Fatal(err)
	}
	th, err := rv.AddComment(ctx, pubAgent, CommentInput{Change: string(c.ID), Body: "エージェントの指摘", Path: "a.go", Line: 2})
	if err != nil {
		t.Fatal(err)
	}
	if op == actor.OpReopen {
		if _, err := rv.Resolve(ctx, pubUser, string(th.ID)); err != nil {
			t.Fatal(err)
		}
	}
	dth, err := rv.AddComment(ctx, pubUser, CommentInput{Change: string(c.ID), Body: "ユーザーの下書き", Path: "a.go", Line: 2})
	if err != nil {
		t.Fatal(err)
	}
	cms, err := q.Thread(ctx, pubUser, string(dth.ID))
	if err != nil {
		t.Fatal(err)
	}
	if op == actor.OpTakeBack || op == actor.OpRequestReview {
		if _, err := rv.HandOff(ctx, pubUser, string(c.ID)); err != nil {
			t.Fatal(err)
		}
	}
	return &writerFix{review: rv, query: q, change: c, thread: th, draft: cms.Comments[0].ID}
}

// state is what a refused call must not change: every thread and the list of changes.
func (f *writerFix) state(t *testing.T) string {
	t.Helper()
	ctx := context.Background()
	ths, err := f.query.Threads(ctx, pubUser, string(f.change.ID), ThreadFilter{State: "all"})
	if err != nil {
		t.Fatal(err)
	}
	sums, err := f.query.Changes(ctx, pubUser)
	if err != nil {
		t.Fatal(err)
	}
	b, err := json.Marshal([]any{ths, sums})
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// writerUseCases are the 13 use cases of wire's table, by op.
var writerUseCases = []struct {
	op  actor.Op
	run func(ctx context.Context, f *writerFix, by actor.Actor) error
}{
	{actor.OpStartReview, func(ctx context.Context, f *writerFix, by actor.Actor) error {
		_, err := f.review.StartReview(ctx, by, StartInput{Head: "feat/y", Title: "Y"})
		return err
	}},
	{actor.OpUpdateDescription, func(ctx context.Context, f *writerFix, by actor.Actor) error {
		_, err := f.review.UpdateDescription(ctx, by, "", string(f.change.ID), new("新しい題"), nil)
		return err
	}},
	{actor.OpComment, func(ctx context.Context, f *writerFix, by actor.Actor) error {
		_, err := f.review.AddComment(ctx, by, CommentInput{Change: string(f.change.ID), Body: "x"})
		return err
	}},
	{actor.OpEditDraft, func(ctx context.Context, f *writerFix, by actor.Actor) error {
		_, err := f.review.EditDraft(ctx, by, f.draft, "直した下書き")
		return err
	}},
	{actor.OpDeleteDraft, func(ctx context.Context, f *writerFix, by actor.Actor) error {
		_, err := f.review.DeleteDraft(ctx, by, f.draft)
		return err
	}},
	{actor.OpHandOff, func(ctx context.Context, f *writerFix, by actor.Actor) error {
		_, err := f.review.HandOff(ctx, by, string(f.change.ID))
		return err
	}},
	{actor.OpTakeBack, func(ctx context.Context, f *writerFix, by actor.Actor) error {
		return f.review.TakeBack(ctx, by, string(f.change.ID))
	}},
	{actor.OpRequestReview, func(ctx context.Context, f *writerFix, by actor.Actor) error {
		_, _, err := f.review.RequestReview(ctx, by, "", string(f.change.ID), "")
		return err
	}},
	{actor.OpResolve, func(ctx context.Context, f *writerFix, by actor.Actor) error {
		_, err := f.review.Resolve(ctx, by, string(f.thread.ID))
		return err
	}},
	{actor.OpReopen, func(ctx context.Context, f *writerFix, by actor.Actor) error {
		_, err := f.review.Reopen(ctx, by, string(f.thread.ID))
		return err
	}},
	{actor.OpClose, func(ctx context.Context, f *writerFix, by actor.Actor) error {
		return f.review.Close(ctx, by, string(f.change.ID))
	}},
	{actor.OpRefresh, func(ctx context.Context, f *writerFix, by actor.Actor) error {
		_, err := f.review.Refresh(ctx, by, string(f.change.ID))
		return err
	}},
	{actor.OpMarkAddressed, func(ctx context.Context, f *writerFix, by actor.Actor) error {
		_, err := f.review.MarkAddressed(ctx, by, string(f.thread.ID), nil, "直しました")
		return err
	}},
}

func TestWriterTable(t *testing.T) {
	t.Parallel()
	if len(writerUseCases) != 13 {
		t.Fatalf("%d use cases, want wire's 13", len(writerUseCases))
	}
	for _, uc := range writerUseCases {
		for _, by := range []actor.Actor{pubUser, pubAgent, pubMCP} {
			t.Run(string(uc.op)+"/"+string(by), func(t *testing.T) {
				t.Parallel()
				f := newWriterFix(t, uc.op)
				before := f.state(t)
				err := uc.run(context.Background(), f, by)
				if by.Can(uc.op) {
					if err != nil {
						t.Errorf("allowed, but %v", err)
					}
					return
				}
				if !errors.Is(err, actor.ErrUserOnly) && !errors.Is(err, actor.ErrAgentOnly) {
					t.Fatalf("not allowed, but %v", err)
				}
				if after := f.state(t); after != before {
					t.Errorf("a refused call changed the review:\n%s\n%s", before, after)
				}
			})
		}
	}
}
