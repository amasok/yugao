package wire

import (
	"errors"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/testsupport/fakegithub"
)

// GitHub said the merge failed, so it is not at it: sent again after a commit here, it is
// held at once, and can be thrown away.
func TestStackMergeFailedThenChanged(t *testing.T) {
	t.Parallel()
	f := stacked(t)
	f.approveStack(t, 2)
	f.send(t)
	f.hub.FailMerge("a check failed")
	f.send(t)
	f.wantOp(t, "failed", "a check failed")
	f.repo.Git("checkout", "-q", "feat/y")
	f.repo.Write("more.txt", "a\n")
	f.repo.Commit("more")
	f.repo.Git("checkout", "-q", "main")
	if err := f.s.Publish.Retry(ctx, user, f.ids[1]); err != nil {
		t.Fatal(err)
	}
	f.send(t)
	f.wantOp(t, "held", "")
	if n := len(f.hub.Asks()); n != 1 {
		t.Errorf("asked %d times", n)
	}
	if err := f.s.Publish.Discard(ctx, user, f.ids[1]); err != nil {
		t.Errorf("not discarded: %v", err)
	}
}

// The answer to the asking was lost and then something changed: GitHub may be at the merge,
// so the operation waits, cannot be thrown away, and ends by what the pull requests say
// (openspec/changes/archive/2026-12-25-stacked-prs design-github.md 3.4).
func TestStackMergeAnswerLostThenChanged(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct{ change, back func(f *stackFixture) }{
		"a commit here": {change: func(f *stackFixture) {
			f.repo.Git("checkout", "-q", "feat/y")
			f.repo.Write("more.txt", "a\n")
			f.repo.Commit("more")
			f.repo.Git("checkout", "-q", "main")
		}},
		"a push below": {change: func(f *stackFixture) {
			f.pulls.EditReview(1, func(r *fakegithub.ReviewData) { r.HeadOID = strings.Repeat("d", 40) })
		}},
		"another account": {change: func(f *stackFixture) { f.pulls.SetViewer("U_other", "other") },
			back: func(f *stackFixture) { f.pulls.SetViewer("U_me", "me") }},
		"the bottom in already": {change: func(f *stackFixture) { f.pulls.MergeStack(1) }},
	} {
		for _, in := range []bool{true, false} {
			t.Run(name+map[bool]string{true: ", merged", false: ", not merged"}[in], func(t *testing.T) {
				t.Parallel()
				f := stacked(t)
				f.approveStack(t, 2)
				f.hub.NextAsk(fakegithub.StackFault{Cut: true})
				f.send(t)
				tc.change(f)
				f.send(t)
				f.wantOp(t, "waiting", "")
				if err := f.s.Publish.Discard(ctx, user, f.ids[1]); !errors.Is(err, app.ErrNothingToDiscard) {
					t.Errorf("discarded: %v", err)
				}
				if n := len(f.hub.Asks()); n != 1 {
					t.Errorf("asked %d times", n)
				}
				if tc.back != nil {
					tc.back(f)
					f.s = f.open(t) // the account of a token is asked once
				}
				if in {
					f.hub.Finish()
					f.send(t)
					f.wantOp(t, "done", "")
					if got := f.layerStates(t); got != twoIn {
						t.Errorf("changes = %s", got)
					}
					return
				}
				// GitHub may still be at it; long after, it is told to have failed.
				f.send(t)
				f.wantOp(t, "waiting", "")
				f.rewrite(t, `UPDATE outbox SET updated_at = '2026-12-01T00:00:00.000000000Z' WHERE state = 'waiting'`)
				f.send(t)
				f.wantOp(t, "failed", "")
				want := noneIn
				if name == "the bottom in already" {
					want = strings.Replace(noneIn, "published", "closed", 1)
				}
				if got := f.layerStates(t); got != want {
					t.Errorf("changes = %s, want %s", got, want)
				}
			})
		}
	}
}
