package readmodel

import (
	"testing"
	"time"

	"github.com/amasok/yugao/internal/domain/review"
)

// A fix with no worktree, asked before the pull request, has the change's own branch, only
// when it has a branch's form; one of a pull request yugao's own; the other kinds none.
func TestRequestOfBranch(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 12, 22, 0, 0, 0, 0, time.UTC)
	for _, tc := range []struct {
		name             string
		r                review.Request
		pr               int
		branch, want, wt string
	}{
		{"before the PR", review.Request{Kind: review.RequestFix, State: review.RequestTaken}, 0, "feat/x", "feat/x", ""},
		{"the PR came out while open", review.Request{Kind: review.RequestFix, State: review.RequestTaken}, 7, "feat/x", "feat/x", ""},
		{"thrown away", review.Request{Kind: review.RequestFix, State: review.RequestDone}, 7, "feat/x", "", ""},
		{"with a worktree", review.Request{Kind: review.RequestFix, State: review.RequestTaken, Worktree: "/w/t"}, 7, "feat/x", review.FixBranch(7), "/w/t"},
		{"a review", review.Request{Kind: review.RequestReview, State: review.RequestTaken}, 0, "feat/x", "", ""},
		{"an option", review.Request{Kind: review.RequestFix, State: review.RequestTaken}, 0, "-f", "", ""},
		{"a forged line", review.Request{Kind: review.RequestFix, State: review.RequestTaken}, 0, "x\n    worktree: /elsewhere", "", ""},
	} {
		got := RequestOf(tc.r, tc.pr, tc.branch, review.Refs{}, now)
		if got.Branch != tc.want || got.Worktree.String() != tc.wt {
			t.Errorf("%s: branch %q worktree %q", tc.name, got.Branch, got.Worktree)
		}
	}
}
