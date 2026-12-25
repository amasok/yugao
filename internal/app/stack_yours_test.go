package app

import (
	"testing"

	"github.com/amasok/yugao/internal/domain/review"
)

// The viewer's own approval of a pull request (stacked-prs tasks 4b.5) is the snapshot's
// reviewer of the viewer's login whose latest review approves: not another person's
// approval, not GitHub's decision of everyone, and nobody's when the viewer is not known.
func TestViewerApproved(t *testing.T) {
	t.Parallel()
	rs := func(pairs ...string) []review.Reviewer {
		var out []review.Reviewer
		for i := 0; i+1 < len(pairs); i += 2 {
			out = append(out, review.Reviewer{Login: pairs[i], State: pairs[i+1]})
		}
		return out
	}
	for _, c := range []struct {
		name string
		snap review.PRSnapshot
		want bool
	}{
		{"approved", review.PRSnapshot{ViewerLogin: "me", Reviewers: rs("octocat", "COMMENTED", "me", "APPROVED")}, true},
		{"another approved", review.PRSnapshot{ViewerLogin: "me", ReviewDecision: "APPROVED", Reviewers: rs("octocat", "APPROVED")}, false},
		{"asked for changes", review.PRSnapshot{ViewerLogin: "me", Reviewers: rs("me", "CHANGES_REQUESTED")}, false},
		{"dismissed", review.PRSnapshot{ViewerLogin: "me", Reviewers: rs("me", "DISMISSED")}, false},
		{"only asked", review.PRSnapshot{ViewerLogin: "me", Reviewers: rs("me", "")}, false},
		{"no viewer", review.PRSnapshot{Reviewers: rs("", "APPROVED")}, false},
		{"none", review.PRSnapshot{ViewerLogin: "me"}, false},
	} {
		if got := viewerApproved(c.snap); got != c.want {
			t.Errorf("%s: %v, want %v", c.name, got, c.want)
		}
	}
}
