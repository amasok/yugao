package app

import (
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/i18n"
)

// The screen link_pr tells a git that failed from a branch whose name cannot be used.
func TestLinkTellsAFailedGitFromAMissingBranch(t *testing.T) {
	t.Parallel()
	noBranch := i18n.Message(i18n.Default(), &MineStartError{Reason: MineNoBranch, Number: 7, Head: "feat/x"})
	for name, tc := range map[string]struct {
		err  error
		want string
	}{
		"git stopped":        {errors.New("git was stopped"), "git was stopped"},
		"a name git refuses": {review.ErrBadBranch, noBranch},
	} {
		f := linkable(t)
		f.git.branchErr = map[string]error{"feat/x": tc.err}
		_, err := f.sync.PrepareLink(context.Background(), pubUser, f.change)
		var lb *LinkBlockedError
		if !errors.As(err, &lb) || !slices.Equal(lb.Reasons, []string{tc.want}) {
			t.Errorf("%s: %v, want %q", name, err, tc.want)
		}
	}
}
