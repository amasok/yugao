package app

import (
	"context"
	"errors"
	"testing"
)

// ThreadFilter.Thread (#259): the thread alone, with or without its change, by its id or its
// last characters, whatever its state unless State is given.
func TestThreadsOne(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := newSendFix(t)
	th, _, err := f.review.StartThread(ctx, pubUser, CommentInput{Change: f.change, Body: "一つ目", Path: "a.go", Line: 2})
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := f.review.StartThread(ctx, pubUser, CommentInput{Change: f.change, Body: "全体"}); err != nil {
		t.Fatal(err)
	}
	id := string(th.ID)
	if _, err := f.review.Resolve(ctx, pubUser, id); err != nil {
		t.Fatal(err)
	}
	yes := true
	for _, c := range []struct {
		change string
		f      ThreadFilter
		n      int
	}{
		{f.change, ThreadFilter{Thread: id}, 1},
		{"", ThreadFilter{Thread: id}, 1},
		{"", ThreadFilter{Thread: id[len(id)-6:]}, 1},
		{"", ThreadFilter{Thread: id, State: "all"}, 1},
		{"", ThreadFilter{Thread: id, State: "resolved", Origin: "local"}, 1},
		// The filters given still narrow.
		{"", ThreadFilter{Thread: id, State: "open"}, 0},
		{"", ThreadFilter{Thread: id, NeedsAgent: &yes}, 0},
		{"", ThreadFilter{Thread: id, Origin: "github"}, 0},
	} {
		got, err := f.query.Threads(ctx, pubMCP, c.change, c.f)
		if err != nil || got == nil || len(got) != c.n || c.n == 1 && got[0].ID != id {
			t.Errorf("change %q %+v: %+v, %v", c.change, c.f, got, err)
		}
	}
	if _, err := f.query.Threads(ctx, pubMCP, "", ThreadFilter{Thread: id, State: "x"}); !errors.Is(err, errBadState) {
		t.Errorf("a bad state: %v", err)
	}
}

// A thread the agent does not reach (the user's draft alone, a GitHub thread not handed
// over) is not found, with the very answer of a thread that is not there, whatever else is
// asked; nor is one looked for in another change.
func TestThreadsOneNotReached(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	const none = "th_01J0000000000000000000ZZZZ"
	yes, no := true, false
	check := func(q *Query, change, ref string) {
		t.Helper()
		for _, c := range []string{change, ""} {
			for _, flt := range []ThreadFilter{{}, {State: "all"}, {State: "resolved"}, {NeedsAgent: &yes}, {NeedsAgent: &no}, {Origin: "local"}, {Origin: "github"}} {
				flt.Thread = none
				_, want := q.Threads(ctx, pubMCP, c, flt)
				flt.Thread = ref
				got, err := q.Threads(ctx, pubMCP, c, flt)
				if !errors.Is(err, ErrThreadNotFound) || want == nil || err.Error() != want.Error() || got != nil {
					t.Errorf("change %q %+v: %+v, %v; want %v", c, flt, got, err, want)
				}
			}
		}
	}
	f := newSendFix(t)
	draft, err := f.review.AddComment(ctx, pubUser, CommentInput{Change: f.change, Body: "下書き", Path: "a.go", Line: 2})
	if err != nil {
		t.Fatal(err)
	}
	check(f.query, f.change, string(draft.ID))
	check(f.query, f.change, string(draft.ID)[len(draft.ID)-6:])

	g := publishedReviewed(t, false)
	line := g.lineThread(t)
	check(g.query, g.change, line.ID)
	if got, err := g.query.Threads(ctx, pubUser, "", ThreadFilter{Thread: line.ID}); err != nil || len(got) != 1 {
		t.Errorf("the user: %+v %v", got, err)
	}
	if _, err := g.query.Threads(ctx, pubUser, "chg_01J0000000000000000000ZZZZ", ThreadFilter{Thread: line.ID}); err == nil {
		t.Error("the thread with another change")
	}
}
