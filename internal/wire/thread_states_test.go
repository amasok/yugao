package wire

import (
	"testing"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/readmodel"
)

// The threads' states that status / get_status give for a repository (repos[].threads, read
// from the store without bodies, store.readonly_states.go) are the user's board's
// thread_counts (app.Query, from the whole rows): the two readings count the same.
func TestStatusThreadsAreTheBoards(t *testing.T) {
	t.Parallel()
	f := published(t)
	s := f.s
	// An agent's thread (unreplied), one resolved, one the user wrote a draft on, a line
	// thread of the agent's, and the user's own draft thread.
	for i, body := range []string{"一つ目", "解く", "下書きを足す"} {
		th, err := s.Review.AddComment(ctx, agent, app.CommentInput{Change: f.change, Body: body})
		if err != nil {
			t.Fatal(err)
		}
		switch i {
		case 1:
			if _, err := s.Review.Resolve(ctx, user, string(th.ID)); err != nil {
				t.Fatal(err)
			}
		case 2:
			if _, err := s.Review.Reply(ctx, user, string(th.ID), "返す"); err != nil {
				t.Fatal(err)
			}
		}
	}
	if _, err := s.Review.AddComment(ctx, user, app.CommentInput{Change: f.change, Body: "自分の"}); err != nil {
		t.Fatal(err)
	}
	board, err := s.Query.Board(ctx, user)
	if err != nil {
		t.Fatal(err)
	}
	var want readmodel.ThreadStateCounts
	for _, it := range board {
		want = want.Plus(it.ThreadStates)
	}
	if want.Unreplied == 0 || want.Resolved == 0 {
		t.Fatalf("board counts = %+v, want unreplied and resolved", want)
	}
	got := readStatus(t, f.repo.Dir)
	if len(got.Repos) != 1 || got.Repos[0].Threads == nil {
		t.Fatalf("status = %+v", got)
	}
	if *got.Repos[0].Threads != want {
		t.Errorf("status threads = %+v, board = %+v", *got.Repos[0].Threads, want)
	}
}
