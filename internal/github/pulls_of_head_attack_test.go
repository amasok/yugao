package github

import (
	"context"
	"testing"

	"github.com/amasok/yugao/internal/testsupport/fakegithub"
)

// Anyone may open pull requests from a fork's branch of the same name. However many there
// are, they must not hide the open pull request of the repository's own branch: an empty
// answer would let the merge's guard through. (An error would do too.)
func TestAttackPullRequestsOfHeadForksDoNotHideOwn(t *testing.T) {
	_, p, c := fakePulls(t)
	own := p.Add(fakegithub.PR{Head: "feat/x", Base: "main"})
	for range FindPage {
		p.Add(fakegithub.PR{Head: "feat/x", Base: "main", Cross: true})
	}
	got, err := c.PullRequestsOfHead(context.Background(), "octo", "hello", "feat/x")
	if err != nil {
		return
	}
	for _, pr := range got.Pulls {
		if pr.Number == own.Number {
			return
		}
	}
	t.Errorf("#%d is open from feat/x and is not told: %+v", own.Number, got)
}
