package wire

import (
	"testing"

	"github.com/amasok/yugao/internal/app"
)

// A LEFT line is a line of the merge-base: when main changes that very line and the
// branch takes it in, the thread is outdated, and it stays so.
func TestAttackLeftLineChangedOnMain(t *testing.T) {
	t.Parallel()
	r, s, c, _ := setup60(t)
	left, err := s.Review.AddComment(ctx, agent, app.CommentInput{Change: string(c.ID), Body: "元の 42 行目", Path: "a.go", Line: 42, Side: "LEFT"})
	if err != nil {
		t.Fatal(err)
	}
	r.Switch("main")
	r.Write("a.go", lines(60, map[int]string{42: "main edit 42"}))
	r.Commit("main edits 42")
	r.Switch("feat/x")
	// The merge conflicts on line 42: resolve it by keeping the branch's.
	if out, err := r.TryGit("merge", "-q", "--no-edit", "main"); err != nil {
		r.Write("a.go", lines(60, with(nil)))
		r.Git("add", "a.go")
		r.Git("commit", "-q", "--no-edit")
		_ = out
	}
	if _, err := s.Review.Refresh(ctx, agent, string(c.ID)); err != nil {
		t.Fatal(err)
	}
	if a := oneThread(t, s, string(left.ID)).Anchor; !a.Outdated || a.Current != nil {
		t.Fatalf("a LEFT line that main changed: %+v (current %+v)", a, a.Current)
	}
}

// A rebase onto a main that put lines at the top: RIGHT and LEFT threads follow.
func TestAttackRebaseOntoMovedMain(t *testing.T) {
	t.Parallel()
	r, s, c, th := setup60(t)
	left, err := s.Review.AddComment(ctx, agent, app.CommentInput{Change: string(c.ID), Body: "元の 42 行目", Path: "a.go", Line: 42, Side: "LEFT"})
	if err != nil {
		t.Fatal(err)
	}
	r.Switch("main")
	r.Write("a.go", "top 1\ntop 2\ntop 3\n"+lines(60, nil))
	r.Commit("top")
	r.Switch("feat/x")
	r.Git("rebase", "-q", "main")
	if _, err := s.Review.Refresh(ctx, agent, string(c.ID)); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{string(th.ID), string(left.ID)} {
		a := oneThread(t, s, id).Anchor
		if a.Outdated || a.Current == nil || a.Current.Line != 45 {
			t.Errorf("%s: %+v (current %+v)", id, a, a.Current)
		}
	}
}
