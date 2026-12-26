package app

import (
	"context"
	"errors"
	"testing"

	"github.com/amasok/yugao/internal/domain/review"
)

// openPRs is GitHub's side with the open pull requests N reads.
type openPRs struct {
	*ghReads
	open []review.OpenPR
}

func (r openPRs) OpenPRs(context.Context, string, string) ([]review.OpenPR, error) {
	return r.open, nil
}

// A pull request is left out of N's list when its branch is not here or has a name that
// cannot be used. A git that failed says neither, so the list fails with its error.
func TestStartCandidatesTellAFailedGitFromAMissingBranch(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := newSyncFix(t)
	f.branchY()
	gh := openPRs{f.gh, []review.OpenPR{mine(2, "feat/gone", "main", "gone"), mine(3, "bad..name", "main", "bad"), mine(4, "feat/y", "main", "y")}}
	s := NewSync(testStore{f.st}, f.git, f.clock, gh, fakeLinks{}).WithSigner(fakeLinks{})
	got, err := s.StartCandidates(ctx, pubUser)
	if err != nil || len(got) != 1 || got[0].Number != 4 {
		t.Fatalf("candidates = %+v, %v, want #4 alone", got, err)
	}

	stopped := errors.New("git was stopped")
	f.git.oidErr = map[string]error{"feat/gone": stopped}
	if got, err := s.StartCandidates(ctx, pubUser); !errors.Is(err, stopped) {
		t.Errorf("BranchOID's git stopped: %+v, %v", got, err)
	}
	f.git.oidErr, f.git.branchErr = nil, map[string]error{"feat/gone": stopped}
	if got, err := s.StartCandidates(ctx, pubUser); !errors.Is(err, stopped) {
		t.Errorf("CheckBranch's git stopped: %+v, %v", got, err)
	}
}
